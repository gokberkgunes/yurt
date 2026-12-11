package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/diff"
	"yurt/internal/fsx"
	"yurt/internal/paths"
	"yurt/internal/state"
)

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
	a.top().Key(a, "n")
	v, ok := a.top().(*diffView)
	if !ok || v.e.Rel != "bashrc.dot" {
		t.Fatalf("want the plain file reviewed after no, got %#v", a.top())
	}
	v.sync.key(a, v.e, "n")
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
