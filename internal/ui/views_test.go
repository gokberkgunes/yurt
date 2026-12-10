package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yurt/internal/crypt"
	"yurt/internal/fsx"
	"yurt/internal/paths"
	"yurt/internal/state"
	"yurt/internal/term"
)

func TestCursorHighlightPreservesMark(t *testing.T) {
	marked := term.Line{{Text: " ", St: term.Style{FG: -1, BG: cMark}}, {Text: "file", St: term.Plain}}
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
			write := func(name string) string {
				t.Helper()
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, []byte("PRIVATE KEY"), 0o600); err != nil {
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
			original := write("original.conf")
			v.addSelection(a, []string{dir, original}, state.AddPlain)
			prompt, ok := a.top().(*confirmView)
			if !ok || !strings.HasPrefix(prompt.lines[0], "1 looks secret:") {
				t.Fatalf("want a single secret warning, got %#v", a.top())
			}
			late := write("late.conf")
			prompt.Key(a, tc.choice)
			if len(a.entries) != 1 || a.entries[0].Local != original || a.entries[0].Enc != tc.encrypted {
				t.Fatalf("want only the reviewed file, got %+v and %q", a.entries, a.msg)
			}
			if _, err := os.Stat(late); err != nil {
				t.Fatal(err)
			}
			if files, err := os.ReadDir(filepath.Join(repo, "app")); err != nil || len(files) != 1 {
				t.Fatalf("want one repo file, got %v and %v", files, err)
			}
		})
	}
}
