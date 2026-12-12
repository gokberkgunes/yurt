#!/usr/bin/env python3
"""Checks yurt's terminal behavior on a real pseudo-terminal.

    make && python3 audit/belgi/pty_check_original.py ./yurt

yurt runs with HOME set to a new temporary folder holding only
doc/yurt.conf, so it never sees your files or your config. Only the
Python standard library is used. Each check prints PASS or FAIL, and the
exit status is the number of failures.
"""
import os
import pty
import re
import select
import shutil
import signal
import struct
import sys
import tempfile
import termios
import fcntl
import time

ALT_ON, ALT_OFF = "\x1b[?1049h", "\x1b[?1049l"
failures = 0


def check(name, ok, detail=""):
    global failures
    failures += not ok
    print(f"{'PASS' if ok else 'FAIL'}  {name}" + (f"  ({detail})" if detail and not ok else ""))


class Yurt:
    def __init__(self, binary, home, rows=30, cols=100):
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            os.environ.update(HOME=home, XDG_CONFIG_HOME=os.path.join(home, ".config"),
                              TERM="xterm-256color", LANG="C.UTF-8")
            os.execv(binary, [binary])
        self.resize(rows, cols, signal_it=False)
        self.status = None

    def resize(self, rows, cols, signal_it=True):
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
        if signal_it:
            os.kill(self.pid, signal.SIGWINCH)

    def read(self, seconds=0.5):
        out, end = b"", time.time() + seconds
        while time.time() < end:
            if select.select([self.fd], [], [], 0.05)[0]:
                try:
                    data = os.read(self.fd, 65536)
                except OSError:
                    break
                if not data:
                    break
                out += data
        return out.decode(errors="replace")

    def send(self, data):
        os.write(self.fd, data)

    def raw_mode(self):
        """Whether the terminal is in raw mode, read from our side of the pty."""
        lflag = termios.tcgetattr(self.fd)[3]
        return not lflag & termios.ICANON and not lflag & termios.ECHO

    def wait_stopped(self, seconds=2.0):
        end = time.time() + seconds
        while time.time() < end:
            pid, st = os.waitpid(self.pid, os.WUNTRACED | os.WNOHANG)
            if pid:
                return os.WIFSTOPPED(st)
            time.sleep(0.02)
        return False

    def exited(self, seconds):
        """The exit status if yurt exits within seconds, else None."""
        end = time.time() + seconds
        while time.time() < end:
            pid, st = os.waitpid(self.pid, os.WNOHANG)
            if pid:
                self.status = os.waitstatus_to_exitcode(st)
                return self.status
            time.sleep(0.02)
        return None

    def wait_exit(self, seconds=3.0):
        """Like exited, but kills a yurt that is still running."""
        status = self.exited(seconds)
        if status is None:
            os.kill(self.pid, signal.SIGKILL)
            os.waitpid(self.pid, 0)
        return status


def text(s):
    return re.sub(r"\x1b\[[0-9;?]*[A-Za-z]", " ", s)


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    binary = os.path.abspath(sys.argv[1])
    repo = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    home = tempfile.mkdtemp(prefix="yurt-pty-check-")
    try:
        os.makedirs(os.path.join(home, ".config", "yurt"))
        shutil.copy(os.path.join(repo, "doc", "yurt.conf"), os.path.join(home, ".config", "yurt"))
        run(binary, home)
    finally:
        shutil.rmtree(home, ignore_errors=True)
    print(f"\n{failures} failed")
    sys.exit(failures)


def run(binary, home):
    # Start, draw, resize, quit.
    y = Yurt(binary, home)
    first = y.read(1.0)
    check("starts on the alternate screen and draws the menu", ALT_ON in first and "yurt" in text(first))
    check("the terminal is in raw mode while yurt runs", y.raw_mode())
    check("the frame starts with belgi's border, ┌ then the title", "┌ yurt" in text(first).replace("  ", " "))
    y.resize(40, 120)
    again = y.read(0.6)
    check("a resize clears the screen and repaints it", "\x1b[2J" in again)
    # A bracketed paste outside a prompt must not act as keys: "q" would quit.
    y.send(b"\x1b[200~q\x1b[201~")
    y.read(0.4)
    status = y.exited(0.3)
    check("pasted text in the menu is not run as keys", status is None, f"yurt quit with status {status}")
    if status is not None:  # go on with a new yurt
        y = Yurt(binary, home)
        y.read(1.0)
    y.send(b"q")
    out = y.read(0.4)
    check("q quits with status 0", y.wait_exit() == 0, f"status {y.status}")
    check("q leaves the alternate screen", ALT_OFF in out)
    check("q restores the terminal (not raw)", not y.raw_mode())

    # Ctrl-Z, fg, a SIGTSTP from outside, fg.
    y = Yurt(binary, home)
    y.read(1.0)
    y.send(b"\x1a")
    out = y.read(0.3)
    check("ctrl-z stops yurt", y.wait_stopped())
    check("ctrl-z gives the shell a normal terminal", ALT_OFF in out and not y.raw_mode())
    os.kill(y.pid, signal.SIGCONT)
    out = y.read(0.6)
    check("after fg yurt redraws in raw mode", ALT_ON in out and "yurt" in text(out) and y.raw_mode())
    os.kill(y.pid, signal.SIGTSTP)
    check("a SIGTSTP from outside stops yurt too", y.wait_stopped())
    os.kill(y.pid, signal.SIGCONT)
    y.read(0.5)
    y.send(b"q")
    y.read(0.3)
    check("q quits after two stops", y.wait_exit() == 0, f"status {y.status}")

    # Quit signals close yurt cleanly.
    for sig in (signal.SIGTERM, signal.SIGHUP, signal.SIGINT):
        y = Yurt(binary, home)
        y.read(1.0)
        os.kill(y.pid, sig)
        out = y.read(0.5)
        status = y.wait_exit()
        restored = ALT_OFF in out
        if sig != signal.SIGHUP:  # after a hangup the pty is gone for us too
            restored = restored and not y.raw_mode()
        check(f"{sig.name} closes yurt with status 0 and restores the terminal",
              status == 0 and restored, f"status {status}")


if __name__ == "__main__":
    main()
