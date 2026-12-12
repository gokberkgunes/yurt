#!/usr/bin/env python3
"""Checks yurt's terminal behavior on real pseudo-terminals.

    make && python3 audit/belgi/pty_check.py ./yurt
    python3 audit/belgi/pty_check.py --self-test

Every run gets a new temporary HOME and XDG folders holding only
doc/yurt.conf, so yurt never sees your files, config or keys. The one key
made (by the prompt check) is a throwaway inside that folder, with a dummy
passphrase. Only the Python standard library is used, and only processes
this script started are signalled.

What is checked is what a user would see and get, not escape-sequence
fragments: a small screen model replays yurt's output, and the terminal
settings are compared field by field with those saved before yurt
started. Job control runs under a real interactive bash. Each check
prints PASS or FAIL; the exit status is the number of failures.

--self-test runs the checks that apply to any program against stand-in
programs: a correct one must pass them all, and each broken one, missing
one behavior (or, like the audit's M7 double, most of them), must fail the
check for what it lacks. That shows the checks can fail.

The original, weaker script is kept as pty_check_original.py.
"""
import fcntl
import os
import re
import select
import shutil
import signal
import struct
import sys
import tempfile
import termios
import time
import unicodedata

MENU = ["Sync", "Status", "Tracked", "Add files", "Encryption", "Edit config", "Quit"]
SELECTED_BG = 238  # yurt's selection bar background
results = []


def check(name, ok, detail=""):
    results.append((name, bool(ok)))
    print(f"{'PASS' if ok else 'FAIL'}  {name}" + (f"  ({detail})" if detail and not ok else ""))
    return ok


# ---- a small screen model ----

def cell_width(ch):
    if unicodedata.combining(ch) or unicodedata.category(ch) in ("Mn", "Me", "Cf"):
        return 0
    return 2 if unicodedata.east_asian_width(ch) in ("W", "F") else 1


class Screen:
    """Replays the cursor moves, text, clears and modes belgi writes."""

    def __init__(self, rows, cols):
        self.rows, self.cols = rows, cols
        self.modes = set()  # private modes now on: 1049, 2004, 25, 1004
        self.seen = set()   # private modes ever turned on
        self.pending = ""
        self.clear()
        self.x = self.y = 0
        self.bg = 0

    def clear(self):
        self.text = [[" "] * self.cols for _ in range(self.rows)]
        self.back = [[0] * self.cols for _ in range(self.rows)]

    def resize(self, rows, cols):
        self.rows, self.cols = rows, cols
        self.clear()

    def feed(self, data):
        s = self.pending + data
        self.pending = ""
        i = 0
        while i < len(s):
            ch = s[i]
            if ch == "\x1b":
                m = re.match(r"\x1b\[([?0-9;]*)([@-~])", s[i:])
                if not m:
                    if len(s) - i < 32:
                        self.pending = s[i:]
                        return
                    i += 1
                    continue
                self.csi(m.group(1), m.group(2))
                i += m.end()
                continue
            if ch == "\x18":  # CAN ends an escape sequence
                i += 1
                continue
            if ch in "\r\n":
                self.x = 0 if ch == "\r" else self.x
                self.y = min(self.y + 1, self.rows - 1) if ch == "\n" else self.y
                i += 1
                continue
            if ord(ch) < 32:
                i += 1
                continue
            self.put(ch)
            i += 1

    def put(self, ch):
        w = cell_width(ch)
        if w == 0:
            if self.x > 0:
                self.text[self.y][self.x - 1] += ch
            return
        if self.y >= self.rows or self.x + w > self.cols:
            return
        self.text[self.y][self.x] = ch
        self.back[self.y][self.x] = self.bg
        if w == 2:
            self.text[self.y][self.x + 1] = ""
            self.back[self.y][self.x + 1] = self.bg
        self.x += w

    def csi(self, params, final):
        if params.startswith("?"):
            for p in params[1:].split(";"):
                if final == "h":
                    self.modes.add(p)
                    self.seen.add(p)
                    if p == "1049":
                        self.clear()
                elif final == "l":
                    self.modes.discard(p)
            return
        nums = [int(p) if p else 0 for p in params.split(";")] if params else []
        if final == "H":
            self.y = max(nums[0] - 1, 0) if nums else 0
            self.x = max(nums[1] - 1, 0) if len(nums) > 1 else 0
        elif final == "J" and nums and nums[0] == 2:
            self.clear()
        elif final == "K":
            for x in range(self.x, self.cols):
                self.text[self.y][x], self.back[self.y][x] = " ", self.bg
        elif final == "m":
            self.sgr(nums or [0])

    def sgr(self, nums):
        i = 0
        while i < len(nums):
            n = nums[i]
            if n == 0:
                self.bg = 0
            elif 40 <= n <= 47:
                self.bg = n - 40
            elif 100 <= n <= 107:
                self.bg = n - 100 + 8
            elif n == 48 and i + 2 < len(nums) and nums[i + 1] == 5:
                self.bg = nums[i + 2]
                i += 2
            elif n == 48 and i + 4 < len(nums) and nums[i + 1] == 2:
                i += 4
            elif n == 38 and i + 1 < len(nums):
                i += 2 if nums[i + 1] == 5 else 4
            i += 1

    def line(self, y):
        return "".join(self.text[y])

    def cursor(self):
        """Where the terminal's cursor is, or None while it is hidden."""
        return (self.y, self.x) if "25" in self.modes else None

    def all_text(self):
        return "\n".join(self.line(y) for y in range(self.rows))

    def selected(self):
        """The menu label under the selection bar, or None."""
        for y in range(self.rows):
            if sum(1 for b in self.back[y] if b == SELECTED_BG) > 3:
                for label in MENU:
                    if label in self.line(y):
                        return label
                return self.line(y).strip()
        return None


# ---- processes on a pty ----

def make_home():
    home = tempfile.mkdtemp(prefix="yurt-pty-check-")
    for d in (".config/yurt", ".local/share", ".local/state", ".cache", "run"):
        os.makedirs(os.path.join(home, d), exist_ok=True)
    os.chmod(os.path.join(home, "run"), 0o700)
    repo = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    conf = os.path.join(repo, "doc", "yurt.conf")
    if os.path.exists(conf):
        shutil.copy(conf, os.path.join(home, ".config", "yurt"))
    return home


def child_env(home):
    env = {k: v for k, v in os.environ.items() if not k.startswith(("XDG_", "EDITOR", "VISUAL"))}
    env.update(HOME=home, XDG_CONFIG_HOME=f"{home}/.config", XDG_DATA_HOME=f"{home}/.local/share",
               XDG_STATE_HOME=f"{home}/.local/state", XDG_CACHE_HOME=f"{home}/.cache",
               XDG_RUNTIME_DIR=f"{home}/run", TERM="xterm-256color", LANG="C.UTF-8")
    return env


class Proc:
    """A program on its own pty, as the session leader. The slave stays
    open here, so the terminal settings can be read at any time."""

    def __init__(self, argv, home, rows=30, cols=100, paused=False):
        self.master, self.slave = os.openpty()
        fcntl.ioctl(self.slave, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
        self.baseline = termios.tcgetattr(self.slave)
        if paused:
            termios.tcflow(self.slave, termios.TCOOFF)
        self.screen = Screen(rows, cols)
        self.status = None
        self.stop_signal = None
        env = child_env(home)
        self.pid = os.fork()
        if self.pid == 0:
            try:
                os.setsid()
                fcntl.ioctl(self.slave, termios.TIOCSCTTY, 0)
                for fd in (0, 1, 2):
                    os.dup2(self.slave, fd)
                os.closerange(3, 256)
                os.execve(argv[0], argv, env)
            finally:
                os._exit(127)

    def pump(self, seconds):
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            if select.select([self.master], [], [], 0.02)[0]:
                try:
                    data = os.read(self.master, 65536)
                except OSError:
                    return
                if not data:
                    return
                self.screen.feed(data.decode(errors="replace"))

    def until(self, cond, seconds=3.0):
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            if cond():
                return True
            self.pump(0.05)
        return cond()

    def send(self, data):
        os.write(self.master, data)

    def tty(self):
        return termios.tcgetattr(self.slave)

    def raw(self):
        return not self.tty()[3] & (termios.ICANON | termios.ECHO)

    def restored(self):
        """The full terminal settings equal those from before the start."""
        return self.tty() == self.baseline

    def poll(self):
        if self.status is None:
            pid, st = os.waitpid(self.pid, os.WNOHANG | os.WUNTRACED)
            if pid:
                if os.WIFSTOPPED(st):
                    self.stop_signal = os.WSTOPSIG(st)
                    return None
                self.status = os.waitstatus_to_exitcode(st)
        return self.status

    def stopped(self, seconds=3.0):
        self.stop_signal = None
        self.until(lambda: self.poll() is not None or self.stop_signal is not None, seconds)
        return self.stop_signal

    def exited(self, seconds=3.0):
        self.until(lambda: self.poll() is not None, seconds)
        return self.status

    def resize(self, rows, cols):
        fcntl.ioctl(self.slave, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
        self.screen.resize(rows, cols)
        kill(self, signal.SIGWINCH)

    def close(self):
        if self.status is None:
            try:
                termios.tcflow(self.slave, termios.TCOON)
                os.kill(self.pid, signal.SIGKILL)
                os.waitpid(self.pid, 0)
            except (OSError, termios.error):
                pass
        for fd in (self.master, self.slave):
            try:
                os.close(fd)
            except OSError:
                pass


def kill(p, sig):
    """Signals p, unless it has already exited (a broken program may)."""
    if p.poll() is None:
        try:
            os.kill(p.pid, sig)
        except ProcessLookupError:
            pass


def ready(name, ok):
    """Records whether a section's starting point was reached; its other
    checks are only meaningful if it was."""
    return check(f"{name}: ready", ok)


def frame_ok(screen):
    """The frame's corners are where the screen size puts them."""
    r, c = screen.rows - 2, screen.cols - 1  # the last row is the status line
    t = screen.text
    return t[0][0] == "┌" and t[0][c] == "┐" and t[r][0] == "└" and t[r][c] == "┘"


def menu_ok(screen):
    text = screen.all_text()
    return all(label in text for label in MENU)


# ---- the checks ----

def section(argv, home, body, **kw):
    """Runs body on a fresh process, which is always reaped after."""
    p = Proc(argv, home, **kw)
    try:
        body(p)
    finally:
        p.close()


def generic_checks(argv, home):
    """Checks for any program that should behave like yurt's menu. Each
    section starts a new process, so one failure can't hide the rest."""

    def start(p):
        # Not gated: what start draws is what these checks are about.
        p.until(lambda: menu_ok(p.screen) and frame_ok(p.screen))
        check("start: alternate screen on", "1049" in p.screen.modes)
        check("start: bracketed paste on", "2004" in p.screen.modes)
        check("start: all menu entries drawn", menu_ok(p.screen), p.screen.all_text()[:200])
        check("start: frame fits 100x30", frame_ok(p.screen))
        check("start: terminal raw while running", p.raw())
        check("start: a menu entry is selected", p.screen.selected() in MENU, p.screen.selected())
        p.resize(40, 120)
        ok = p.until(lambda: frame_ok(p.screen) and menu_ok(p.screen))
        check("resize: frame and menu repainted at 120x40", ok)

    def split_paste(p):
        if not ready("split paste", p.until(lambda: menu_ok(p.screen))):
            return
        before = p.screen.selected()
        p.send(b"\x1b[20")
        time.sleep(0.15)
        p.send(b"0~q\x1b[201~")
        p.pump(0.5)
        alive = p.poll() is None
        check("paste split by a delay: pasted q not run", alive, f"exit {p.status}")
        check("paste: selection unchanged", alive and p.screen.selected() == before,
              f"{before} -> {p.screen.selected()}")
        if alive:
            p.send(b"j")
        moved = alive and p.until(lambda: p.screen.selected() not in (None, before), 2)
        check("paste: a key afterwards still works", moved, f"selection {p.screen.selected()}")

    def interrupted_paste(p):
        if not ready("interrupted paste", p.until(lambda: menu_ok(p.screen))):
            return
        p.send(b"\x1b[200~abc")
        p.pump(0.2)
        kill(p, signal.SIGTSTP)
        check("paste interrupted by SIGTSTP: stops with SIGSTOP", p.stopped() == signal.SIGSTOP)
        kill(p, signal.SIGCONT)
        p.pump(0.5)
        if p.poll() is None:
            p.send(b"q\x1b[201~")
        p.pump(0.5)
        check("paste interrupted by SIGTSTP: rest not run as keys", p.poll() is None, f"exit {p.status}")

    def ctrl_z_and_q(p):
        if not ready("ctrl-z", p.until(lambda: menu_ok(p.screen))):
            return
        p.send(b"\x1a")
        check("ctrl-z: stops with SIGSTOP", p.stopped() == signal.SIGSTOP, f"stop signal {p.stop_signal}")
        check("ctrl-z: terminal settings restored while stopped", p.stop_signal and p.restored())
        check("ctrl-z: alternate screen left while stopped", p.stop_signal and "1049" not in p.screen.modes)
        kill(p, signal.SIGCONT)
        ok = p.until(lambda: p.poll() is None and p.raw() and "1049" in p.screen.modes and menu_ok(p.screen))
        check("fg: raw again, menu repainted", ok)
        if p.poll() is None:
            p.send(b"q")
        check("q: exits with status 0", p.exited() == 0, f"status {p.status}")
        p.pump(0.2)
        check("q: terminal settings fully restored", p.restored())
        check("q: alternate screen and bracketed paste turned off",
              not p.screen.modes & {"1049", "2004"} and {"1049", "2004"} <= p.screen.seen)

    def slow_paste(p):
        if not ready("slow paste", p.until(lambda: menu_ok(p.screen))):
            return
        p.send(b"\x1b[200~abc")
        p.pump(1.3)  # longer than any quiet timer a parser might use
        p.send(b"q\x1b[201~")
        p.pump(0.5)
        check("paste with a 1.3 s pause inside: rest not run as keys", p.poll() is None, f"exit {p.status}")

    def stop_paused(p):
        if not ready("ctrl-z, output paused", p.until(lambda: menu_ok(p.screen))):
            return
        termios.tcflow(p.slave, termios.TCOOFF)
        p.send(b"\x1a")
        time.sleep(0.5)
        stopped = p.stopped(2) == signal.SIGSTOP
        termios.tcflow(p.slave, termios.TCOON)
        check("ctrl-z with output paused: still stops", stopped, f"status {p.status}")
        p.screen.clear()  # so the menu seen next is drawn after resuming
        kill(p, signal.SIGCONT)
        back = p.until(lambda: p.poll() is None and p.raw() and menu_ok(p.screen))
        if back:  # and it responds
            before = p.screen.selected()
            p.send(b"j")
            back = p.until(lambda: p.screen.selected() not in (None, before), 2)
        check("ctrl-z with output paused: resumes and works", back, f"status {p.status}")

    def resized_while_stopped(p):
        if not ready("resize while stopped", p.until(lambda: menu_ok(p.screen))):
            return
        kill(p, signal.SIGSTOP)
        if not check("resize while stopped: stopped first", p.stopped() == signal.SIGSTOP):
            return
        for rows, cols in ((12, 35), (30, 100)):  # shrink and grow back
            fcntl.ioctl(p.slave, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
            kill(p, signal.SIGWINCH)
        p.screen.clear()  # what the shrink may have done to the screen
        kill(p, signal.SIGCONT)
        ok = p.until(lambda: menu_ok(p.screen) and frame_ok(p.screen))
        check("resized while stopped, same size again: repainted", ok)

    for body in (start, split_paste, interrupted_paste, slow_paste, stop_paused, resized_while_stopped,
                 ctrl_z_and_q):
        section(argv, home, body)

    for sig in (signal.SIGTERM, signal.SIGHUP, signal.SIGINT, signal.SIGQUIT):
        p = Proc(argv, home)
        try:
            if not ready(sig.name, p.until(lambda: menu_ok(p.screen))):
                continue
            kill(p, sig)
            status = p.exited()
            p.pump(0.2)
            check(f"{sig.name}: exits 0 with settings and screen restored",
                  status == 0 and p.restored() and "1049" not in p.screen.modes, f"status {status}")
        finally:
            p.close()

    p = Proc(argv, home)
    try:
        ok = ready("closed pty", p.until(lambda: menu_ok(p.screen)))
        os.close(p.master)  # the terminal window is closed: a real hangup
        p.master = os.open("/dev/null", os.O_RDONLY)
        os.close(p.slave)
        p.slave = os.open("/dev/null", os.O_RDONLY)
        if ok:
            check("closed pty (real hangup): exits", p.exited(5) is not None)
    finally:
        p.close()

    def stalled(name, p, ok):
        """The first SIGTERM must end a stalled program with status 0. If it
        doesn't, a second signal must force the exit with 128 plus its
        number, and the settings restored either way."""
        if not ready(name, ok):
            return
        time.sleep(0.2)
        kill(p, signal.SIGTERM)
        status = p.exited(3)
        check(f"{name}: first SIGTERM exits 0 with settings restored", status == 0 and p.restored(),
              f"status {status}")
        if status is None:
            kill(p, signal.SIGHUP)
            status = p.exited(3)
            check(f"{name}: a second signal forces exit 129 with settings restored",
                  status == 128 + signal.SIGHUP and p.restored(), f"status {status}")

    p = Proc(argv, home)
    try:
        ok = p.until(lambda: menu_ok(p.screen))
        termios.tcflow(p.slave, termios.TCOOFF)  # the terminal stops reading
        p.send(b"jjjj")
        stalled("stalled output", p, ok)
    finally:
        p.close()

    p = Proc(argv, home, paused=True)
    try:
        stalled("stalled start", p, p.until(lambda: p.raw(), 5))
    finally:
        p.close()


def new_passphrase(binary, home):
    """yurt at Encryption, m: the New passphrase prompt, or None."""
    p = Proc([binary], home)
    if not p.until(lambda: menu_ok(p.screen)):
        return p, False
    goto(p, "Encryption")
    p.send(b"\r")
    p.until(lambda: "make key" in p.screen.all_text())
    p.send(b"m")
    return p, p.until(lambda: "New passphrase" in p.screen.all_text())


def yurt_checks(binary, home):
    """Checks of yurt's own screens."""
    key = os.path.join(home, ".config", "yurt", "key.age")
    p, ok = new_passphrase(binary, home)
    try:
        if ready("prompt", ok):
            start = p.screen.cursor()
            check("prompt: the terminal cursor is shown", start is not None)
            for ch in b"dum":
                p.send(bytes([ch]))
                p.pump(0.1)
            check("prompt: hidden, the cursor doesn't move as you type", p.screen.cursor() == start,
                  f"{start} -> {p.screen.cursor()}")
            p.send(b"\x15")  # ctrl-u
            # The paste comes in pieces, its opener split, as over a slow
            # link: it must still be one paste, with no Escape closing the
            # prompt, and its line break must not submit it.
            for piece in (b"\x1b[20", b"0~dummy", b"-pass\n", b"\x1b[201~"):
                p.send(piece)
                p.pump(0.2)
            check("prompt: a fragmented paste keeps the prompt open", "New passphrase" in p.screen.all_text())
            check("prompt: a pasted passphrase is not shown", "dummy-pass" not in p.screen.all_text())
            p.send(b"\r")
            ok = p.until(lambda: "Repeat" in p.screen.all_text())
            check("prompt: enter submits, Repeat asks again", ok)
            p.send(b"dummy-pass\r")
            made = p.until(lambda: "key made" in p.screen.all_text(), 15)
            check("prompt: matching passphrases make the key", made and os.path.exists(key))
            p.send(b"q")
            p.exited()
    finally:
        p.close()
    if os.path.exists(key):
        os.remove(key)

    # Typed text that can't be part of a passphrase must be refused, not
    # dropped: with x U+0085 y or x NUL y typed, enter must leave the
    # prompt open with the refusal on screen, and ctrl-u must recover.
    for name, typed in (("U+0085", "x\u0085y".encode()), ("NUL", b"x\x00y")):
        p, ok = new_passphrase(binary, home)
        try:
            if ready(f"typed {name}", ok):
                p.send(typed + b"\r")
                refused = p.until(lambda: "ctrl-u" in p.screen.line(p.screen.rows - 1))
                check(f"prompt: typed {name} is refused, with the message shown",
                      refused and p.poll() is None and "New passphrase" in p.screen.all_text())
                p.send(b"\x15xy\r")
                check(f"prompt: after typed {name}, ctrl-u recovers", p.until(lambda: "Repeat" in p.screen.all_text()))
                check(f"prompt: typed {name} made no key", not os.path.exists(key))
        finally:
            p.close()
        if os.path.exists(key):
            os.remove(key)

    # RECHECK-2 A: paste framing read together with ctrl-z, or held across
    # it, survives the stop: the pasted q must not quit yurt afterwards.
    for name, before, after in (
            ("lone Escape, partial marker, then a stop", None, b"0~q\x1b[201~"),
            ("ctrl-z with an opener behind it", b"\x1a\x1b[200~abc", b"q\x1b[201~"),
            ("ctrl-z with a key and a partial opener behind it", b"\x1aj\x1b[20", b"0~q\x1b[201~")):
        p = Proc([binary], home)
        try:
            if not ready(name, p.until(lambda: menu_ok(p.screen))):
                continue
            if before is None:
                p.send(b"\x1b")
                p.pump(0.13)
                p.send(b"[20")
                p.pump(0.12)
                kill(p, signal.SIGTSTP)
            else:
                p.send(before)
            stopped = p.stopped() == signal.SIGSTOP
            kill(p, signal.SIGCONT)
            back = p.until(lambda: p.raw() and menu_ok(p.screen))
            if stopped and back:
                p.pump(0.2)
                p.send(after)
                p.pump(0.5)
            check(f"{name}: pasted q not run", stopped and back and p.poll() is None, f"exit {p.status}")
            if p.poll() is None:
                p.send(b"q")
            check(f"{name}: a real q then quits", p.exited() == 0)
        finally:
            p.close()

    p = Proc([binary], home)
    try:
        if not ready("browser", p.until(lambda: menu_ok(p.screen))):
            return
        goto(p, "Add files")
        p.send(b"\r")
        p.pump(0.5)
        p.send(b"/")
        p.pump(0.2)
        p.send(b"\x1b[200~abc\x1b[201~")
        ok = p.until(lambda: "/abc" in p.screen.line(p.screen.rows - 1))
        check("browser: a paste goes into the / text", ok, p.screen.line(p.screen.rows - 1))
        p.send(b"\x1b\x1b")
        p.pump(0.2)
        p.send(b"q")
        p.exited()
    finally:
        p.close()


def goto(p, label):
    """Moves the selection to a menu entry with j and k."""
    for _ in range(20):
        sel = p.screen.selected()
        if sel == label:
            return True
        p.send(b"j" if MENU.index(label) > MENU.index(sel or "Sync") else b"k")
        p.pump(0.15)
    return False


def job_checks(binary, home):
    """Under a real interactive bash with job control."""
    p = Proc(["/bin/bash", "--norc", "--noprofile", "-i"], home)
    out = []

    def expect(text, seconds=4.0):
        end = time.monotonic() + seconds
        buf = ""
        while time.monotonic() < end:
            if select.select([p.master], [], [], 0.05)[0]:
                try:
                    data = os.read(p.master, 65536).decode(errors="replace")
                except OSError:
                    break
                buf += data
                p.screen.feed(data)
                if text in buf:
                    out.append(buf)
                    return True
        out.append(buf)
        return False

    try:
        os.write(p.master, b"PS1='PROMPT> '\n")
        expect("PROMPT> ")
        os.write(p.master, f"exec 2>&1; {binary}\n".encode())
        check("bash: yurt starts", p.until(lambda: menu_ok(p.screen), 5))
        os.write(p.master, b"\x1a")
        check("bash: ctrl-z gives the shell the prompt", expect("PROMPT> "))
        os.write(p.master, b"bg; sleep 0.5; jobs; echo END-$((40+2))\n")
        ok = expect("END-42")
        check("bash: bg leaves yurt stopped without the terminal",
              ok and "Stopped" in out[-1] and "\x1b[?1049h" not in out[-1], out[-1][-200:])
        os.write(p.master, b"fg\n")
        check("bash: fg brings yurt back", p.until(lambda: menu_ok(p.screen), 5))
        os.write(p.master, b"q")
        check("bash: q returns to the prompt", expect("PROMPT> "))

        # A real external program: Edit config runs EDITOR. Ctrl-Z stops
        # both, fg resumes, ctrl-c ends only the editor, q ends yurt.
        editor = os.path.join(home, "slow-editor")
        with open(editor, "w") as f:
            f.write("#!/bin/sh\necho EDIT-UP\nexec sleep 30\n")
        os.chmod(editor, 0o755)
        os.write(p.master, f"EDITOR={editor} {binary}\n".encode())
        if ready("bash editor", p.until(lambda: menu_ok(p.screen), 5)):
            goto(p, "Edit config")
            os.write(p.master, b"\r")
            check("bash: Edit config starts the editor", expect("EDIT-UP"))
            os.write(p.master, b"\x1a")
            check("bash: ctrl-z in the editor gives the shell the prompt", expect("PROMPT> "))
            os.write(p.master, b"fg\n")
            time.sleep(0.5)
            os.write(p.master, b"\x03")
            back = p.until(lambda: menu_ok(p.screen), 5)
            check("bash: ctrl-c ends only the editor; yurt is back", back and not expect("PROMPT> ", 0.5))
            os.write(p.master, b"q")
            check("bash: then q returns to the prompt", expect("PROMPT> "))
    finally:
        p.close()


# ---- the self-test ----

STAND_IN = r'''
import os, sys, signal, termios, tty, time, struct, fcntl, select
broken = set(sys.argv[1].split(",")) - {""}
out = os.open("/proc/self/fd/1", os.O_WRONLY | os.O_NONBLOCK | os.O_NOCTTY)
def w(s):
    # Like belgi: don't wait long on a terminal that isn't reading.
    data, end = s.encode(), time.monotonic() + 0.2
    while data and time.monotonic() < end:
        try:
            data = data[os.write(out, data):]
        except BlockingIOError:
            time.sleep(0.01)
        except InterruptedError:
            pass
    return not data
menu = ["Sync", "Status", "Tracked", "Add files", "Encryption", "Edit config", "Quit"]
sel, quit_count = 0, [0]
saved = termios.tcgetattr(0)
def size():
    r, c, _, _ = struct.unpack("HHHH", fcntl.ioctl(0, termios.TIOCGWINSZ, b"\0" * 8))
    return r, c
def draw():
    if "repaint" in broken: return
    r, c = size()
    out = "\x1b[2J\x1b[1;1H" + "┌" + "─" * (c - 2) + "┐"
    for y in range(1, r - 2):
        out += f"\x1b[{y+1};1H│" + " " * (c - 2) + "│"
    out += f"\x1b[{r-1};1H└" + "─" * (c - 2) + "┘"
    for i, m in enumerate(menu):
        if "menu" in broken and i > 1: break
        bg = "\x1b[48;5;238m" if i == sel and "select" not in broken else "\x1b[0m"
        out += f"\x1b[{i+2};2H{bg}{m:<20}\x1b[0m"
    w(out)
def enter():
    if "raw" not in broken: tty.setraw(0)
    w("\x1b[?1049h" + ("" if "paste" in broken else "\x1b[?2004h"))
    draw()
def leave():
    if "restore" not in broken: termios.tcsetattr(0, termios.TCSAFLUSH, saved)
    return w("\x1b[?2004l\x1b[?1049l")
def stop(*_):
    leave(); os.kill(os.getpid(), signal.SIGSTOP); enter()
def quit_(*_):
    if "signals" in broken: os._exit(1)
    written = leave()
    if "badexit" in broken and not written: os._exit(7)  # restored, but fails
    os._exit(0)
for s in (signal.SIGTERM, signal.SIGHUP, signal.SIGINT, signal.SIGQUIT): signal.signal(s, quit_)
signal.signal(signal.SIGTSTP, stop if "stop" not in broken else signal.SIG_IGN)
signal.signal(signal.SIGWINCH, lambda *_: draw())
enter()
buf = b""
while True:
    try:
        if not select.select([0], [], [], 0.1)[0]: continue
        data = os.read(0, 1024)
    except InterruptedError:
        continue
    except OSError:
        os._exit(0)
    if not data: os._exit(0)
    buf += data
    if "pastekeys" not in broken:
        while b"\x1b[200~" in buf:
            a = buf.index(b"\x1b[200~"); b_ = buf.find(b"\x1b[201~", a)
            if b_ < 0: break
            buf = buf[:a] + buf[b_ + 6:]
        if buf.startswith(b"\x1b[") and (b"\x1b[200~".startswith(buf) or b"\x1b[200~" in buf): continue
        if b"\x1b[200~" in buf: continue
        buf = buf.replace(b"\x1b[20", b"")
        if buf.startswith(b"0~"): buf = buf[buf.find(b"\x1b[201~") + 6:] if b"\x1b[201~" in buf else b""
    for ch in buf.decode(errors="replace"):
        if ch == "q": leave(); os._exit(0)
        if ch == "j": sel = min(sel + 1, len(menu) - 1); draw()
        if ch == "\x1a" and "stop" not in broken: stop()
    buf = b""
'''

M7_DOUBLE = r'''
import os, sys, signal, tty, termios
w = lambda s: os.write(1, s.encode())
saved = termios.tcgetattr(0)
tty.setraw(0)
w("\x1b[?1049h\x1b[2J┌ yurt")
def bye(*_):
    a = termios.tcgetattr(0); a[3] |= termios.ECHO; termios.tcsetattr(0, termios.TCSANOW, a)
    w("\x1b[?1049l"); os._exit(0)
for s in (signal.SIGTERM, signal.SIGHUP, signal.SIGINT, signal.SIGQUIT): signal.signal(s, bye)
signal.signal(signal.SIGWINCH, lambda *_: w("\x1b[2J"))
while True:
    c = os.read(0, 1)
    if c == b"q": bye()
    if c == b"\x1a": os.kill(os.getpid(), signal.SIGSTOP)
'''

# Which check each broken stand-in must fail, by a word in its name.
BREAKS = {
    "menu": "all menu entries drawn",
    "select": "a menu entry is selected",
    "raw": "terminal raw while running",
    "paste": "bracketed paste on",
    "repaint": "frame and menu repainted",
    "pastekeys": "pasted q not run",
    "stop": "ctrl-z: stops with SIGSTOP",
    "restore": "terminal settings fully restored",
    "signals": "SIGTERM: exits 0",
    "badexit": "stalled output: first SIGTERM exits 0",
}


def self_test():
    global results
    tmp = tempfile.mkdtemp(prefix="yurt-pty-selftest-")
    failures = 0
    try:
        stand_in = os.path.join(tmp, "stand_in.py")
        open(stand_in, "w").write(STAND_IN)
        double = os.path.join(tmp, "m7_double.py")
        open(double, "w").write(M7_DOUBLE)
        py = sys.executable
        runs = [("correct stand-in", [py, stand_in, ""], None)]
        runs += [(f"stand-in without {b}", [py, stand_in, b], want) for b, want in BREAKS.items()]
        runs += [("the audit's M7 double", [py, double], "all menu entries drawn")]
        summary = []
        for name, argv, want in runs:
            print(f"\n== {name}")
            results = []
            home = make_home()
            try:
                generic_checks(argv, home)
            finally:
                shutil.rmtree(home, ignore_errors=True)
            failed = [n for n, ok in results if not ok]
            if want is None:
                good = not failed
                summary.append((name, good, "passes every check" if good else f"fails: {failed}"))
            else:
                good = any(want in n for n in failed)
                summary.append((name, good, f"fails '{want}'" if good else f"did not fail '{want}'"))
        print("\n== self-test")
        for name, good, what in summary:
            print(f"{'PASS' if good else 'FAIL'}  {name}: {what}")
            failures += not good
    finally:
        shutil.rmtree(tmp, ignore_errors=True)
    print(f"\n{failures} self-test failures")
    sys.exit(failures)


def main():
    if sys.argv[1:] == ["--self-test"]:
        self_test()
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    binary = os.path.abspath(sys.argv[1])
    home = make_home()
    try:
        generic_checks([binary], home)
        yurt_checks(binary, home)
        if shutil.which("bash"):
            job_checks(binary, home)
        else:
            print("SKIP  bash job control: no bash")
    finally:
        shutil.rmtree(home, ignore_errors=True)
    failed = sum(1 for _, ok in results if not ok)
    print(f"\n{len(results) - failed} passed, {failed} failed")
    sys.exit(failed)


if __name__ == "__main__":
    main()
