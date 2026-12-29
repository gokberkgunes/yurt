// Package ui is the yurt TUI.
package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/config"
	"yurt/internal/crypt"
	"yurt/internal/fsx"
	"yurt/internal/paths"
	"yurt/internal/state"
)

// Colors. 0-15 are the terminal theme's own colors, so yurt matches
// git, lf and the rest of the terminal.
var (
	cGreen   = term.Idx(2)
	cRed     = term.Idx(1)
	cYellow  = term.Idx(3)
	cBlue    = term.Idx(4)
	cMagenta = term.Idx(5)
	cScary   = term.Idx(52) // system mode background (256-color dark red)
)

var (
	sBold    = term.Style{Bold: true}
	sDim     = term.Style{Dim: true}
	sGreen   = term.Style{FG: cGreen, Bold: true}
	sRed     = term.Style{FG: cRed, Bold: true}
	sYellow  = term.Style{FG: cYellow}
	sBlue    = term.Style{FG: cBlue, Bold: true}
	sMagenta = term.Style{FG: cMagenta}
	sAdd     = term.Style{FG: cGreen}               // diff: local
	sDel     = term.Style{FG: cRed}                 // diff: repo
	sEnc     = term.Style{FG: cMagenta, Bold: true} // tracked, encrypted
	sChanged = term.Style{FG: cYellow, Bold: true}  // tracked, changed
)

// View is one screen.
type View interface {
	Draw(a *App, w, h int) []term.Line
	Key(a *App, k string)
}

// App is the running program.
type App struct {
	t           *term.Term
	st          *state.Store
	cfg         config.Config
	keyPath     string
	cfgPath     string
	host        string // the hostname, read once
	entries     []state.Entry
	cands       []string
	views       []View
	msg         string
	msgErr      bool
	quit        bool
	bg          term.Color // screen background, 0 for the terminal's
	gen         int        // bumped on every rescan, so views know to refresh
	byPath      map[string]state.Entry
	gitStatus   gitStatus
	gitFetch    <-chan error
	gitFetchErr error
	gitErr      error
	pulled      int                   // commits the current sync pulled
	runJob      func(*exec.Cmd) error // stands in for the terminal in tests
	hideList    bool                  // sync shows only diffs; t toggles it
}

func repoDir(home string) string {
	base := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "yurt")
}

// Run starts the TUI.
func Run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	cfgDir := os.Getenv("XDG_CONFIG_HOME")
	if cfgDir == "" {
		cfgDir = filepath.Join(home, ".config")
	}
	cfgDir = filepath.Join(cfgDir, "yurt")
	cfgPath := filepath.Join(cfgDir, "yurt.conf")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err // before the TUI starts, so it prints plainly
	}

	a := &App{cfg: cfg, cfgPath: cfgPath, keyPath: filepath.Join(cfgDir, "key.age")}
	a.st = &state.Store{
		M:         paths.Mapper{Home: home, Repo: repoDir(home)},
		L:         &fsx.Local{Auth: a.sudoAuth},
		Ignore:    paths.NewIgnore(cfg.Ignore),
		VaultPath: filepath.Join(cfgDir, "vault.age"),
	}
	a.host, _ = os.Hostname()

	a.t, err = term.Open()
	if errors.Is(err, term.ErrInterrupted) {
		// A quit signal while starting: go quietly. The terminal may not
		// be reading, so an error printed on it could hang yurt.
		return nil
	}
	if err != nil {
		return err
	}
	defer a.t.Close()
	// Ask the terminal not to send the wheel as arrow keys, until yurt ends.
	fmt.Print("\x1b[?1007s\x1b[?1007l")
	defer fmt.Print("\x1b[?1007r")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.startGitFetch(ctx, a.t.Wake)

	a.views = []View{&menuView{}}
	a.rescan()
	for !a.quit && len(a.views) > 0 {
		a.finishGitFetch()
		lines := a.frame()
		a.placeCursor()
		if _, err := a.t.Draw(lines, a.bg); err != nil {
			if errors.Is(err, term.ErrInterrupted) {
				return nil // a quit signal, and the terminal stopped reading
			}
			return err
		}

		ev, err := a.t.Next(0)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch ev.Kind {
		case term.EventKey:
		case term.EventPaste:
			a.paste(ev.Text, ev.Lossy)
			continue
		case term.EventInvalid:
			if in, ok := a.top().(invalidTaker); ok {
				in.Invalid(a)
			}
			continue
		case term.EventQuit:
			// SIGTERM, SIGHUP and the like: close the terminal and go.
			return nil
		case term.EventFocusIn, term.EventFocusOut:
			unfocused = ev.Kind == term.EventFocusOut
			// Back in the window: pick up changes made elsewhere. Not in
			// system mode, where it could ask for a password.
			if !unfocused {
				a.refreshGit()
				if !a.st.System {
					a.rescan()
				}
			}
			continue
		default: // a resize or a wake: draw again
			continue
		}
		k := ev.Text
		a.msg, a.msgErr = "", false
		if k == "ctrl-c" {
			break
		}
		if t, ok := a.top().(typer); k == "q" && !(ok && t.Typing()) {
			break
		}
		a.top().Key(a, k)
	}
	return nil
}

// frame is the screen: the view on top, cut or padded to fit, with its
// key menu over it, and the bottom line.
func (a *App) frame() []term.Line {
	hints := a.conf().Hints // before the bottom line, so a bad file shows
	w, h := a.t.Size()
	h-- // the bottom line
	if l, ok := a.top().(lister); ok {
		l.cur().n = 0 // set again by the draw, if it shows a list
	}
	lines := a.top().Draw(a, w, h)
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, nil)
	}
	if km, ok := a.top().(keyMenu); ok {
		if p, pairs := km.KeyMenu(); p != "" {
			overlayKeys(lines, pairs, w)
		}
	}
	st := sDim
	if a.msgErr {
		st = sRed
	}
	bottom := term.Text(a.msg, st)
	if hv, ok := a.top().(hinter); ok && a.msg == "" && hints {
		bottom = hintLine(hv.Hints(a))
	}
	lines = append(lines, spread(bottom, status(a.top()), w))
	showInvisible(lines)
	return lines
}

// placeCursor shows the terminal's cursor where the view on top types,
// and hides it otherwise.
func (a *App) placeCursor() {
	if tc, ok := a.top().(textCursor); ok {
		if row, col, ok := tc.TextCursor(); ok {
			a.t.ShowCursor(row, col)
			return
		}
	}
	a.t.HideCursor()
}

// paste gives pasted text to the view on top, if it takes text. A view
// clears the message only if it takes the paste: a refused paste
// changes nothing.
func (a *App) paste(text string, lossy bool) {
	if p, ok := a.top().(paster); ok {
		p.Paste(a, text, lossy)
	}
}

func (a *App) top() View   { return a.views[len(a.views)-1] }
func (a *App) push(v View) { a.views = append(a.views, v) }
func (a *App) pop() {
	if len(a.views) > 1 {
		a.views = a.views[:len(a.views)-1]
	}
}

func (a *App) say(f string, args ...any) { a.msg, a.msgErr = fmt.Sprintf(f, args...), false }
func (a *App) fail(err error)            { a.msg, a.msgErr = err.Error(), true }

// typer is a view that may be taking text, where q is just a letter.
type typer interface{ Typing() bool }

// paster is a view that takes pasted text. lossy says part of it was
// lost: bytes that were not UTF-8, or text past belgi's 64 KiB.
type paster interface {
	Paste(a *App, text string, lossy bool)
}

// invalidTaker is a view that must know when typed bytes were not UTF-8.
type invalidTaker interface{ Invalid(a *App) }

// textCursor is a view that shows the terminal's cursor where text goes.
// row and col count from the top left of the screen.
type textCursor interface {
	TextCursor() (row, col int, ok bool)
}

func (v *inputView) Typing() bool { return true }

// conf reads the config from disk every time, so a change from sync or
// the editor counts at once. A bad file keeps the last good one.
func (a *App) conf() config.Config {
	c, err := config.Load(a.cfgPath)
	if err != nil {
		a.fail(err)
		return a.cfg
	}
	a.applyConfig(c)
	return c
}

func (a *App) applyConfig(c config.Config) {
	a.cfg = c
	a.st.Ignore = paths.NewIgnore(c.Ignore)
	a.st.MtimeFrom = c.MtimeFrom
	a.st.Template = c.TemplateMode
	a.st.CopyDir = copyDir(c.TemplateCopies)
	if dir := copyDir("state"); dir != "" {
		a.st.SyncedDir = filepath.Join(dir, "records")
	}
	a.st.TrustOver = int64(c.TrustMtimeOverMB) << 20
	a.st.TrustExt = c.TrustMtimeFor
	a.st.TrustBinaries = c.TrustMtimeForBinaries
	a.st.Computer = c.Computer
	if c.Computer == "" {
		a.st.Computer = config.HostName(a.host)
	}
}

// copyDir is where template_copies keeps this computer's version of
// each template. "" for disabled.
func copyDir(where string) string {
	env, dir := "XDG_STATE_HOME", ".local/state"
	switch where {
	case "cache":
		env, dir = "XDG_CACHE_HOME", ".cache"
	case "disabled":
		return ""
	}
	base := os.Getenv(env)
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, dir)
	}
	return filepath.Join(base, "yurt")
}

// rescan checks files quickly: only those whose size or time changed
// are read.
func (a *App) rescan() { a.scan(false) }

// scan reads the state again. full reads every file.
func (a *App) scan(full bool) {
	a.loadProfiles()
	a.gen++
	e, err := a.st.Scan(full)
	a.entries = e
	a.labelNewer()
	a.byPath = map[string]state.Entry{}
	for _, x := range e {
		a.byPath[x.Local] = x
	}
	a.cands = a.st.Candidates(e)
	if err != nil {
		a.fail(err)
	}
}

// managed is every tracked file by local path, made once per scan.
func (a *App) managed() map[string]state.Entry { return a.byPath }

func (a *App) setSystem() {
	a.st.System = true
	a.st.L.System = true
	a.bg = cScary
}

func (a *App) sudoAuth() error {
	cmd := exec.Command("sudo", "-v")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return a.t.Run(cmd) // a job of its own, so ctrl-c reaches sudo alone
}

// enterSystem switches to system mode. Only called on a key press.
func (a *App) enterSystem() {
	if a.st.System {
		a.st.System, a.st.L.System, a.bg = false, false, 0
		a.rescan()
		a.say("user mode")
		return
	}
	if err := a.sudoAuth(); err != nil {
		a.fail(errors.New("sudo failed"))
		return
	}
	a.setSystem()
	a.rescan()
	a.say("system mode")
}

// unlock loads the age key, or offers to make one, then runs then.
func (a *App) unlock(then func()) { a.unlockOr(then, nil) }

// unlockOr is unlock, with skip run if the user leaves the prompt.
func (a *App) unlockOr(then, skip func()) {
	if a.st.Key != nil {
		then()
		return
	}
	if !crypt.Exists(a.keyPath) {
		a.confirmYes([]string{"No age key.", "Make one? [y/n]"}, func() { a.newKey(then) })
		return
	}
	if p, ok := a.cmdPassphrase(); ok {
		k, err := crypt.Load(a.keyPath, p)
		if err == nil {
			a.st.Key = k
			a.rescan()
			then()
			return
		}
		a.fail(fmt.Errorf("passphrase_command: %v", err)) // then ask
	}
	a.push(&inputView{label: "Passphrase", hidden: true, skip: skip, done: func(p string) {
		k, err := crypt.Load(a.keyPath, p)
		if err != nil {
			a.unlockOr(then, skip) // ask again
			a.fail(err)
			return
		}
		a.st.Key = k
		a.rescan()
		then()
	}})
}

// cmdPassphrase runs passphrase_command, if set. ok is false when it is
// unset, fails or prints nothing; then the user is asked.
func (a *App) cmdPassphrase() (string, bool) {
	cmd := a.conf().PassphraseCommand
	if cmd == "" {
		return "", false
	}
	out, err := exec.Command("sh", "-c", cmd).Output()
	p := strings.TrimRight(string(out), "\r\n")
	return p, err == nil && p != ""
}

func (a *App) newKey(then func()) {
	a.askNew(func(p string) {
		k, err := crypt.Generate(a.keyPath, p)
		if err != nil {
			a.fail(err)
			return
		}
		a.st.Key = k
		a.rescan()
		a.say("key made")
		then()
	})
}

// askNew asks for a new passphrase twice, then runs done with it.
func (a *App) askNew(done func(p string)) {
	a.push(&inputView{label: "New passphrase", hidden: true, done: func(p1 string) {
		if p1 == "" {
			a.fail(errors.New("empty passphrase"))
			return
		}
		a.push(&inputView{label: "Repeat", hidden: true, done: func(p2 string) {
			if p1 != p2 {
				a.fail(errors.New("passphrases differ"))
				return
			}
			done(p1)
		}})
	}})
}
