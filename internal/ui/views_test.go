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
