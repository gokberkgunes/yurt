package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/crypt"
	"yurt/internal/diff"
	"yurt/internal/fsx"
	"yurt/internal/paths"
	"yurt/internal/state"
)

// TestMain keeps the tests' sync records and template copies out of the
// user's state and cache folders.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "yurt-ui-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	os.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// show writes lines as text: a colored background is [..], plain red or
// green is left as is.
func show(lines []term.Line) string {
	var b strings.Builder
	for _, l := range lines {
		for _, s := range l {
			if s.St.BG != 0 {
				b.WriteString("[" + s.Text + "]")
			} else {
				b.WriteString(s.Text)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestLineLines(t *testing.T) {
	rows := diff.Lines("a\nx = /.local/etc/ssh\ny = 1\nold\nb\n", "a\nx = /.config/ssh\ny = 2\nb\nnew\n")
	got := show(lineLines(rows))
	want := "  a\n" +
		"- x = /.[local/etc]/ssh\n" +
		"- y = [1]\n" +
		"- old\n" +
		"+ x = /.[config]/ssh\n" +
		"+ y = [2]\n" +
		"  b\n" +
		"+ new\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A locked vault asks once; no still syncs the plain files.
func TestSyncLockedAsksOnce(t *testing.T) {
	home, repo, cfg := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(p, data string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(repo, "bashrc.dot"), "repo\n")
	write(filepath.Join(home, ".bashrc"), "local\n")
	vault, key := filepath.Join(cfg, "vault.age"), filepath.Join(cfg, "key.age")
	write(vault, "sealed")
	write(key, "sealed")
	newApp := func() *App {
		return &App{
			t:       &term.Term{},
			st:      &state.Store{M: paths.Mapper{Home: home, Repo: repo}, L: &fsx.Local{}, VaultPath: vault},
			cfgPath: filepath.Join(cfg, "yurt.conf"),
			keyPath: key,
			views:   []View{&menuView{}},
		}
	}

	a := newApp()
	a.sync()
	if c, ok := a.top().(*confirmView); !ok || !strings.Contains(strings.Join(c.lines, " "), "Unlock? [Y/n]") {
		t.Fatalf("want one unlock question, got %#v", a.top())
	}
	typeKeys(a, "n", "enter")
	v, ok := a.top().(*diffView)
	if !ok || v.e.Rel != "bashrc.dot" {
		t.Fatalf("want the plain file reviewed after no, got %#v", a.top())
	}
	typeKeys(a, "n", "esc")
	if a.msg != "synced 0, skipped 1 locked" {
		t.Fatalf("summary = %q", a.msg)
	}

	a = newApp()
	a.sync()
	a.top().Key(a, "enter")
	if in, ok := a.top().(*inputView); !ok || in.label != "Passphrase" {
		t.Fatalf("enter should unlock, got %#v", a.top())
	}
}

// Both computers changed the file on different lines: sync shows it as
// both changed, and m writes the merge to both sides.
func TestSyncMergesBothChanges(t *testing.T) {
	home, cfg := t.TempDir(), t.TempDir()
	repo := filepath.Join(home, "repo")
	a := &App{
		t:       &term.Term{},
		st:      &state.Store{M: paths.Mapper{Home: home, Repo: repo}, L: &fsx.Local{}},
		cfgPath: filepath.Join(cfg, "yurt.conf"),
		views:   []View{&menuView{}},
	}
	a.conf()
	if !strings.HasPrefix(a.st.SyncedDir, os.Getenv("XDG_STATE_HOME")) {
		t.Fatalf("the sync record goes to %q", a.st.SyncedDir)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.MkdirAll(repo, 0o700)
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	local := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(local, []byte("a\nb\nc\nd\ne\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Add(local, false, nil); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(repo, "zshrc.dot"), []byte("a\nb\nc\nd\nE\n"), 0o600)
	os.WriteFile(local, []byte("A\nb\nc\nd\ne\n"), 0o600)
	earlier := time.Now().Add(-time.Minute) // edited here before the pull
	os.Chtimes(local, earlier, earlier)

	v, ok := syncFirst(a)
	if !ok || v.e.Status != state.Merged || !strings.HasPrefix(strings.Join(v.Hints(a), " "), "m: merge both") {
		t.Fatalf("want the file shown as both changed, got %#v", a.top())
	}
	typeKeys(a, "m", "esc")
	for _, p := range []string{local, filepath.Join(repo, "zshrc.dot")} {
		if b, _ := os.ReadFile(p); string(b) != "A\nb\nc\nd\nE\n" {
			t.Fatalf("%s = %q", p, b)
		}
	}
	if a.msg != "synced 1" {
		t.Fatalf("summary = %q", a.msg)
	}
}

func TestMissingEncryptedRestore(t *testing.T) {
	home, repo, cfg := t.TempDir(), t.TempDir(), t.TempDir()
	a := &App{t: &term.Term{}, st: &state.Store{M: paths.Mapper{Home: home, Repo: repo}, L: &fsx.Local{}}, cfgPath: filepath.Join(cfg, "yurt.conf"), keyPath: filepath.Join(cfg, "key.age"), views: []View{&menuView{}}}
	key, err := crypt.Generate(a.keyPath, "pw")
	if err != nil {
		t.Fatal(err)
	}
	a.st.Key = key
	for _, name := range []string{"one", "two"} {
		p := filepath.Join(home, name)
		if err := os.WriteFile(p, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := a.st.Add(p, true, nil); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	a.st.Key = nil
	a.sync()
	if _, ok := a.top().(*confirmView); !ok {
		t.Fatalf("expected unlock prompt, got %T", a.top())
	}
	a.top().Key(a, "enter")
	typeKeys(a, "p", "w", "enter", "enter")
	v, ok := a.top().(*diffView)
	if !ok || v.e.Status != state.Missing {
		t.Fatalf("expected missing after unlock, got %T", a.top())
	}
	typeKeys(a, "R")
	for _, name := range []string{"one", "two"} {
		data, err := os.ReadFile(filepath.Join(home, name))
		if err != nil || string(data) != name {
			t.Fatalf("%s: %q %v", name, data, err)
		}
	}
}

func TestSyncMissingOriginalKey(t *testing.T) {
	repo := t.TempDir()
	a := &App{t: &term.Term{}, st: &state.Store{M: paths.Mapper{Home: t.TempDir(), Repo: repo}, L: &fsx.Local{}}, cfgPath: filepath.Join(t.TempDir(), "yurt.conf"), keyPath: filepath.Join(t.TempDir(), "key.age"), views: []View{&menuView{}}}
	if err := os.WriteFile(filepath.Join(repo, "file.age"), []byte("sealed"), 0600); err != nil {
		t.Fatal(err)
	}
	a.sync()
	a.top().Key(a, "enter")
	if !a.msgErr || !strings.Contains(a.msg, "original key") || len(a.views) != 1 {
		t.Fatalf("expected restore instructions, got %q", a.msg)
	}
}
