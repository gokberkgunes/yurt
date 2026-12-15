package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/crypt"
	"yurt/internal/fsx"
	"yurt/internal/paths"
	"yurt/internal/state"
)

func TestCursorHighlightPreservesMark(t *testing.T) {
	marked := term.Line{{Text: " ", St: term.Style{BG: cMark}}, {Text: "file", St: term.Plain}}
	items := []term.Line{marked, term.Text("other", term.Plain)}
	var c cursor
	rows := c.rows(items, 2)
	if rows[0][0].St.BG != cMark || rows[0][1].St.BG != cSel {
		t.Fatalf("marked row under cursor: %+v", rows[0])
	}
	c.move("down", len(items), 2)
	rows = c.rows(items, 2)
	if rows[0][0].St.BG != cMark || rows[0][1].St != term.Plain || rows[1][0].St.BG != cSel {
		t.Fatalf("after moving cursor: %+v", rows)
	}
}

// The cursor is belgi's. Two changes from yurt's old one: a list that
// shrinks scrolls back so no rows are left empty below it, and the page
// keys move at least one row in a one-row pane.
func TestCursorChangesFromBelgi(t *testing.T) {
	items := make([]term.Line, 10)
	var c cursor
	c.move("G", len(items), 4)
	if rows := c.rows(items[:6], 4); len(rows) != 4 || c.Offset != 2 {
		t.Fatalf("after the list shrank: %d rows from %d", len(rows), c.Offset)
	}
	c = cursor{}
	if c.move("ctrl-d", len(items), 1); c.Index != 1 {
		t.Fatalf("ctrl-d in a one-row pane moved to %d", c.Index)
	}
}

func TestBrowserRefreshesLinkedFolderListing(t *testing.T) {
	home, target := t.TempDir(), t.TempDir()
	link := filepath.Join(home, "linked")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(target, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	write("ignored")
	a := &App{st: &state.Store{M: paths.Mapper{Home: home}, Ignore: paths.NewIgnore([]string{"ignored"})}}
	v := &browserView{root: home}
	check := func(count string, names ...string) {
		t.Helper()
		if len(v.items) != 1 || !v.items[0].IsDir() || v.info[0] != count {
			t.Fatalf("want linked folder with count %s, got %v with counts %v", count, v.items, v.info)
		}
		var preview []string
		for _, line := range v.dirPreview(a, link, 10) {
			preview = append(preview, strings.TrimSpace(line[0].Text))
		}
		if !slices.Equal(preview, names) {
			t.Fatalf("preview %v, want %v", preview, names)
		}
	}
	v.open(a, home, "")
	write("second")
	check("1", "first")
	v.refresh(a)
	check("2", "first", "second")
	v.open(a, link, "")
	if v.dir != link || len(v.items) != 2 {
		t.Fatalf("want two visible entries inside the symlink, got %s %v", v.dir, v.items)
	}
}

func TestAddUsesFilesFromSecretWarning(t *testing.T) {
	for _, tc := range []struct {
		name, choice string
		encrypted    bool
	}{
		{"plain", "y", false},
		{"encrypted", "e", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			home, repo := filepath.Join(root, "home"), filepath.Join(root, "repo")
			dir := filepath.Join(home, "app")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			write := func(name, contents string) string {
				t.Helper()
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, []byte(contents), 0o600); err != nil {
					t.Fatal(err)
				}
				return p
			}
			var key *crypt.Key
			if tc.encrypted {
				var err error
				key, err = crypt.Generate(filepath.Join(root, "key.age"), "test passphrase")
				if err != nil {
					t.Fatal(err)
				}
			}
			v := &browserView{}
			a := &App{
				st:      &state.Store{M: paths.Mapper{Home: home, Repo: repo}, L: &fsx.Local{}, Key: key},
				cfgPath: filepath.Join(root, "yurt.conf"),
				views:   []View{v},
			}
			original := write("original.conf", "PRIVATE KEY")
			ordinary := write("ordinary.conf", "regular settings")
			changed := write("settings.conf", "regular settings")
			v.addSelection(a, []string{dir, original}, state.AddPlain)
			prompt, ok := a.top().(*confirmView)
			if !ok || !strings.HasPrefix(prompt.lines[0], "1 looks secret:") {
				t.Fatalf("want a single secret warning, got %#v", a.top())
			}
			late := write("late.conf", "PRIVATE KEY")
			write("settings.conf", "PRIVATE KEY")
			prompt.Key(a, tc.choice)
			want := []string{ordinary, original}
			if tc.encrypted {
				want = append(want, changed)
			} else if !a.msgErr || !strings.Contains(a.msg, "new secret content in ~/app/settings.conf") {
				t.Fatalf("want a warning about the changed file, got %q", a.msg)
			}
			var got []string
			for _, entry := range a.entries {
				if entry.Enc != tc.encrypted {
					t.Fatalf("unexpected encryption state: %+v", entry)
				}
				got = append(got, entry.Local)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("added %v, want %v", got, want)
			}
			if _, err := os.Stat(late); err != nil {
				t.Fatal(err)
			}
			if files, err := os.ReadDir(filepath.Join(repo, "app")); err != nil || len(files) != len(want) {
				t.Fatalf("want %d repo files, got %v and %v", len(want), files, err)
			}
		})
	}
}

// The prompt edits with belgi's editor and puts the terminal's cursor
// after the text before it, inside the frame.
func TestInputViewEditsAndPlacesCursor(t *testing.T) {
	a := &App{st: &state.Store{}}
	var got string
	v := &inputView{label: "Name", done: func(s string) { got = s }}
	a.push(&menuView{})
	a.push(v)
	for _, k := range []string{"a", "c", "left", "b", "end", "x", "backspace"} {
		v.Key(a, k)
	}
	v.Draw(a, 40, 10)
	// " Name: " is 7 cells after the border; the cursor is after "abc".
	if row, col, ok := v.TextCursor(); !ok || row != 1 || col != 1+7+3 {
		t.Fatalf("cursor at %d,%d (%v)", row, col, ok)
	}
	v.Key(a, "enter")
	if got != "abc" {
		t.Fatalf("submitted %q", got)
	}
}

// Paste goes into the / query while typing it, and is dropped otherwise,
// so pasted text never runs as commands.
func TestBrowserPaste(t *testing.T) {
	home := t.TempDir()
	a := &App{st: &state.Store{M: paths.Mapper{Home: home}, Ignore: paths.NewIgnore(nil)}}
	v := &browserView{root: home, filter: true}
	v.open(a, home, "")
	a.push(&menuView{})
	a.push(v)
	a.say("dotfiles shown")
	a.paste("dd", false)
	if a.msg != "dotfiles shown" {
		t.Fatalf("ignored paste changed message to %q", a.msg)
	}
	if v.query != "" || v.typing {
		t.Fatalf("paste outside typing changed the query to %q", v.query)
	}
	v.typing = true
	a.paste("a b\tc\n", false)
	if a.msg != "/a b c" {
		t.Fatalf("message after paste: %q", a.msg)
	}
	if v.query != "a b c" {
		t.Fatalf("query = %q", v.query)
	}
}

// typeKeys sends each key to the view on top.
func typeKeys(a *App, keys ...string) {
	for _, k := range keys {
		a.top().Key(a, k)
	}
}

// A valid U+FFFD is part of the passphrase. "x�y" and "xy"
// must not confirm each other. No key is written: askNew only calls back.
func TestNewPassphraseKeepsReplacementCharacter(t *testing.T) {
	a := &App{st: &state.Store{}}
	a.push(&menuView{})
	var got []string
	a.askNew(func(p string) { got = append(got, p) })
	typeKeys(a, "x", "�", "y", "enter", "x", "y", "enter")
	if len(got) != 0 || !a.msgErr {
		t.Fatalf("different passphrases confirmed: %q (msg %q)", got, a.msg)
	}
	a.askNew(func(p string) { got = append(got, p) })
	typeKeys(a, "x", "�", "y", "enter", "x", "�", "y", "enter")
	if len(got) != 1 || got[0] != "x�y" {
		t.Fatalf("matching passphrases gave %q", got)
	}
}

// Input that lost something on its way in, malformed bytes or a cut
// paste, is refused until ctrl-u clears the line, in every prompt. A
// hidden prompt also refuses a paste it would have to change.
func TestPromptRefusesChangedInput(t *testing.T) {
	for _, c := range []struct {
		name    string
		hidden  bool
		input   func(a *App, v *inputView)
		refuse  bool
		message string
	}{
		{"malformed typed bytes", false, func(a *App, v *inputView) { v.Invalid(a); typeKeys(a, "a") }, true, ""},
		{"malformed typed bytes, hidden", true, func(a *App, v *inputView) { typeKeys(a, "a"); v.Invalid(a) }, true, "the terminal sent something that can't be typed here. ctrl-u clears the line"},
		{"lossy paste", false, func(a *App, v *inputView) { v.Paste(a, "ab", true) }, true, ""},
		{"lossy paste, hidden", true, func(a *App, v *inputView) { v.Paste(a, "ab", true) }, true, "the paste may be incomplete. ctrl-u clears the line"},
		{"tab in a hidden paste", true, func(a *App, v *inputView) { v.Paste(a, "a\tb", false) }, true, ""},
		{"line break inside a hidden paste", true, func(a *App, v *inputView) { v.Paste(a, "a\nb", false) }, true, ""},
		{"tab in a visible paste becomes a space", false, func(a *App, v *inputView) { v.Paste(a, "a\tb", false) }, false, ""},
		{"trailing line break, hidden", true, func(a *App, v *inputView) { v.Paste(a, "ab\r\n", false) }, false, ""},
		{"U+FFFD, hidden", true, func(a *App, v *inputView) { v.Paste(a, "a\ufffdb", false) }, false, ""},
		// A typed character the editor won't take is refused,
		// not dropped; an editing key it doesn't use is just ignored.
		{"typed C1 control, hidden", true, func(a *App, v *inputView) { typeKeys(a, "x", "\u0085", "y") }, true, ""},
		{"typed NUL arrives as invalid", true, func(a *App, v *inputView) { typeKeys(a, "x"); v.Invalid(a); typeKeys(a, "y") }, true, ""},
		{"an unused editing key", true, func(a *App, v *inputView) { typeKeys(a, "a", "up", "tab", "b") }, false, ""},
	} {
		a := &App{st: &state.Store{}}
		a.push(&menuView{})
		var got []string
		v := &inputView{label: "P", hidden: c.hidden, done: func(s string) { got = append(got, s) }}
		a.push(v)
		c.input(a, v)
		if c.message != "" && a.msg != c.message {
			t.Fatalf("%s: %q", c.name, a.msg)
		}
		typeKeys(a, "enter")
		if refused := len(got) == 0; refused != c.refuse {
			t.Errorf("%s: refused %v, want %v (got %q, msg %q)", c.name, refused, c.refuse, got, a.msg)
			continue
		}
		if !c.refuse {
			continue
		}
		if !a.msgErr || a.top() != v {
			t.Errorf("%s: refused without an error, or the prompt closed (msg %q)", c.name, a.msg)
		}
		typeKeys(a, "a") // still refused: only clearing the line helps
		if typeKeys(a, "enter"); len(got) != 0 {
			t.Errorf("%s: accepted after more typing: %q", c.name, got)
		}
		typeKeys(a, "ctrl-u", "o", "k", "enter")
		if len(got) != 1 || got[0] != "ok" {
			t.Errorf("%s: after ctrl-u got %q", c.name, got)
		}
	}
}

// A passphrase typed through the prompt unlocks a key made with the
// same characters, U+FFFD included. A throwaway key in a temp folder.
func TestPromptPassphraseUnlocksKey(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "key.age")
	secret := "pä�ss 日本"
	if _, err := crypt.Generate(keyPath, secret); err != nil {
		t.Fatal(err)
	}
	a := &App{st: &state.Store{}}
	a.push(&menuView{})
	var typed string
	a.push(&inputView{label: "Passphrase", hidden: true, done: func(p string) { typed = p }})
	for _, r := range secret {
		typeKeys(a, string(r))
	}
	typeKeys(a, "enter")
	if _, err := crypt.Load(keyPath, typed); err != nil {
		t.Fatalf("the typed passphrase did not unlock the key: %v", err)
	}
}

// A hidden prompt's whole frame and cursor are the same whatever the
// secret, at every size, including a combining mark before a base.
func TestHiddenFramesIgnoreTheSecret(t *testing.T) {
	secrets := []string{"", "a", "short", "日本語のパス", strings.Repeat("long", 200), "́"}
	for _, size := range [][2]int{{20, 6}, {40, 10}, {8, 3}, {6, 3}, {100, 30}} {
		var want []term.Line
		var wantRow, wantCol int
		var wantOK bool
		for i, secret := range secrets {
			a := &App{st: &state.Store{}}
			v := &inputView{label: "New passphrase", hidden: true, done: func(string) {}}
			a.push(&menuView{})
			a.push(v)
			v.Paste(a, secret+"\r\n", false)
			if v.ed.Text() != secret {
				t.Fatalf("paste changed secret %d", i)
			}
			if i != 0 {
				typeKeys(a, "ctrl-a", "a")
			}
			lines := v.Draw(a, size[0], size[1])
			row, col, ok := v.TextCursor()
			if i == 0 {
				want, wantRow, wantCol, wantOK = lines, row, col, ok
				continue
			}
			if !slices.EqualFunc(lines, want, slices.Equal) || row != wantRow || col != wantCol || ok != wantOK {
				t.Errorf("size %v: secret %d changed the frame or cursor (%d,%d,%v vs %d,%d,%v)", size, i, row, col, ok, wantRow, wantCol, wantOK)
			}
		}
	}
}

func TestModeSwitchAndHomeBoundary(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "private"), []byte("home"), 0600); err != nil {
		t.Fatal(err)
	}
	a := &App{t: &term.Term{}, st: &state.Store{M: paths.Mapper{Home: home, Repo: t.TempDir()}, L: &fsx.Local{}}, cfgPath: filepath.Join(t.TempDir(), "yurt.conf")}
	a.setSystem()
	v := &browserView{dir: root, root: "/", marks: map[string]bool{root: true}}
	if len(v.list(a, root).entries) != 0 {
		t.Fatal("home visible in system mode")
	}
	if files, err := a.st.Files(root, nil); err != nil || len(files) != 0 {
		t.Fatalf("system add crossed home: %v %v", files, err)
	}
	v.Key(a, "~")
	if v.dir != root {
		t.Fatal("~ entered home in system mode")
	}
	v.Key(a, "R")
	if v.dir != home || v.root != home || len(v.marks) != 0 || a.st.System {
		t.Fatal("browser did not reset on mode switch")
	}
}

func TestIgnoreExactAndGlob(t *testing.T) {
	home := t.TempDir()
	a := &App{st: &state.Store{M: paths.Mapper{Home: home, Repo: t.TempDir()}, L: &fsx.Local{}}, cfgPath: filepath.Join(t.TempDir(), "yurt.conf")}
	if err := os.WriteFile(a.cfgPath, []byte("[ignore]\n*.log\n~/demo.log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.toggleIgnore([]string{filepath.Join(home, "demo.log")})
	if a.st.Ignore.Match("demo.log", false) || !a.st.Ignore.Match("other.log", false) {
		t.Fatal("explicit rule should become an exception")
	}
}

func TestWaitingPathsInPreview(t *testing.T) {
	a := &App{t: &term.Term{}, st: &state.Store{}, gitStatus: gitStatus{behind: 1, conflicts: gitConflicts{"first", "second", "last"}}}
	v := &menuView{}
	got := show(syncPreview(a, 1))
	for _, path := range a.gitStatus.conflicts {
		if !strings.Contains(got, path) {
			t.Errorf("missing %q from %q", path, got)
		}
	}
	v.Draw(a, 100, 4)
	v.Key(a, "]")
	if v.previewOffset == 0 {
		t.Fatal("preview did not scroll")
	}
	v.Key(a, "[")
	if v.previewOffset != 0 {
		t.Fatal("preview did not return to top")
	}
}
