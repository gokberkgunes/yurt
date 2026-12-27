package ui

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/fsx"
	"yurt/internal/paths"
	"yurt/internal/state"
)

// syncFirst starts a sync and opens the diff of its first file.
func syncFirst(a *App) (*diffView, bool) {
	a.sync()
	if r, ok := a.top().(*syncRun); ok {
		r.Key(a, "enter")
	}
	v, ok := a.top().(*diffView)
	return v, ok
}

// syncApp has files a, b and c changed here, and gone missing locally.
func syncApp(t *testing.T) (a *App, read func(string) string) {
	t.Helper()
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	a = &App{
		t:       &term.Term{},
		st:      &state.Store{M: paths.Mapper{Home: home, Repo: repo}, L: &fsx.Local{}},
		cfgPath: filepath.Join(t.TempDir(), "yurt.conf"),
		views:   []View{&menuView{}},
	}
	a.conf()
	for _, name := range []string{"a", "b", "c", "gone"} {
		p := filepath.Join(home, name)
		if err := os.WriteFile(p, []byte("old\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := a.st.Add(p, false, nil); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("new "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	os.Remove(filepath.Join(home, "gone"))
	return a, func(p string) string {
		b, err := os.ReadFile(filepath.Join(home, p))
		if err != nil {
			return "none"
		}
		return string(b)
	}
}

func TestSyncListKeepsSelectionAndUndoes(t *testing.T) {
	a, read := syncApp(t)
	a.sync()
	r, ok := a.top().(*syncRun)
	if !ok || len(r.items) != 4 {
		t.Fatalf("want a list of 4 files, got %#v", a.top())
	}
	r.Draw(a, 80, 20)
	typeKeys(a, " ", "j", " ", " ") // a, c and gone
	if r.marked() != 3 {
		t.Fatalf("selected %d", r.marked())
	}
	typeKeys(a, "l")
	if read("repo/a") != "new a\n" || read("repo/b") != "old\n" || read("repo/c") != "new c\n" {
		t.Fatalf("repo: %q %q %q", read("repo/a"), read("repo/b"), read("repo/c"))
	}
	if a.msg != "kept local 2, left 1 missing locally" || r.marked() != 1 {
		t.Fatalf("msg %q, %d still selected", a.msg, r.marked())
	}
	typeKeys(a, "d") // the missing one, still selected
	if read("repo/gone") != "none" {
		t.Fatal("d left the repo copy")
	}
	r.Draw(a, 80, 20)
	typeKeys(a, "u")
	if read("repo/gone") != "old\n" || read("gone") != "none" {
		t.Fatal("undo didn't bring the repo copy back")
	}
	typeKeys(a, "u")
	if read("repo/a") != "old\n" || read("repo/c") != "old\n" || read("a") != "new a\n" {
		t.Fatal("the selection was not undone as one change")
	}
	typeKeys(a, "u")
	if a.msg != "nothing to undo" {
		t.Fatalf("msg %q", a.msg)
	}
	a.msg = ""
	typeKeys(a, " ", "u")
	if r.marked() != 0 || a.msg != "" {
		t.Fatalf("u left %d selected, msg %q", r.marked(), a.msg)
	}
	typeKeys(a, "esc")
	if _, ok := a.top().(*menuView); !ok || a.msg != "synced 0" {
		t.Fatalf("after esc: %T %q", a.top(), a.msg)
	}
}

func TestSyncDiffUndo(t *testing.T) {
	a, read := syncApp(t)
	syncFirst(a)
	typeKeys(a, "r")
	if v, ok := a.top().(*diffView); !ok || filepath.Base(v.e.Local) != "b" || read("a") != "old\n" {
		t.Fatalf("want the diff of b next, got %#v", a.top())
	}
	typeKeys(a, "u")
	if v, ok := a.top().(*diffView); !ok || filepath.Base(v.e.Local) != "a" || read("a") != "new a\n" {
		t.Fatalf("want a back as it was, got %q", read("a"))
	}
	// After a selection is undone from the diff, the list shows.
	typeKeys(a, "esc", " ", " ", "l", "enter", "u")
	if r, ok := a.top().(*syncRun); !ok || r.row().item != 0 || read("repo/a") != "old\n" || read("repo/b") != "old\n" {
		t.Fatalf("after undoing a selection: %#v", a.top())
	}
	// The last file's change can be undone too.
	typeKeys(a, "enter", "l", "l", "l", "d")
	if _, ok := a.top().(*syncRun); !ok || read("repo/gone") != "none" {
		t.Fatalf("want the list after the last file, got %#v", a.top())
	}
	typeKeys(a, "u")
	if read("repo/gone") != "old\n" {
		t.Fatal("the last change was not undone")
	}
}

// Undo never overwrites an edit made after the choice.
func TestSyncUndoKeepsLaterEdit(t *testing.T) {
	a, read := syncApp(t)
	a.sync()
	typeKeys(a, "r")
	if err := os.WriteFile(filepath.Join(a.st.M.Home, "a"), []byte("later\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	typeKeys(a, "u")
	if read("a") != "later\n" || !a.msgErr || !strings.Contains(a.msg, "changed since") {
		t.Fatalf("a = %q, msg %q", read("a"), a.msg)
	}
}

// belgi gives these a cell and terminals don't, which left stray letters.
func TestShowInvisible(t *testing.T) {
	cached := term.Text("𝐶\u2062𝐷\u2061 e\u0301 a\u200bb", term.Plain)
	lines := []term.Line{cached}
	showInvisible(lines)
	if got := lines[0][0].Text; got != "𝐶?𝐷? e\u0301 a\u200bb" {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(cached[0].Text, "\u2062") {
		t.Fatal("changed a line the view keeps")
	}
	if term.Width(lines[0][0].Text) != term.Width(cached[0].Text) {
		t.Fatal("the row changed width")
	}
}

func TestGroupDirs(t *testing.T) {
	want := map[string]string{
		"/h/.local/share/raf/raf/a.raf": "/h/.local/share/raf",
		"/h/.local/share/raf/pdf/a.pdf": "/h/.local/share/raf",
		"/h/.config/nvim/lua/x/a.lua":   "/h/.config/nvim",
		"/h/.config/nvim/init.lua":      "/h/.config/nvim",
		"/h/.config/one/conf":           "/h/.config", // alone in their folders
		"/h/.config/two/conf":           "/h/.config",
		"/h/.local/share/lone/x":        "/h",
		"/h/.bashrc":                    "/h",
		"/etc/keyd/layouts/a":           "/etc/keyd",
		"/etc/keyd/b":                   "/etc/keyd",
		"/etc/fstab":                    "/",
	}
	files := slices.Sorted(maps.Keys(want))
	for i, dir := range groupDirs(files, "/h") {
		if dir != want[files[i]] {
			t.Errorf("%s is under %s, want %s", files[i], dir, want[files[i]])
		}
	}
}

func TestSyncFolderRow(t *testing.T) {
	a, read := syncApp(t)
	a.sync()
	r := a.top().(*syncRun)
	typeKeys(a, "h") // from the first file to its folder
	if r.row().item != -1 {
		t.Fatalf("h went to %v", r.row())
	}
	typeKeys(a, " ")
	if r.marked() != 4 {
		t.Fatalf("space selected %d", r.marked())
	}
	typeKeys(a, "u", "enter")
	if r.marked() != 0 || len(r.rows) != 1 {
		t.Fatalf("%d selected, %d rows after folding", r.marked(), len(r.rows))
	}
	if got := show(r.Draw(a, 90, 12)); !strings.Contains(got, " gone ") {
		t.Fatalf("a folded folder should preview its names:\n%s", got)
	}
	typeKeys(a, "l")
	if read("repo/a") != "new a\n" || read("repo/c") != "new c\n" || a.msg != "kept local 3, left 1 missing locally" {
		t.Fatalf("msg %q", a.msg)
	}
	typeKeys(a, "u")
	if read("repo/a") != "old\n" || len(r.rows) != 1 || r.row().item != -1 {
		t.Fatalf("undo: %q, %d rows, at %v", read("repo/a"), len(r.rows), r.row())
	}
}

// t hides the list: only diffs show, and the last one can still be undone.
func TestSyncWithoutList(t *testing.T) {
	a, read := syncApp(t)
	a.sync()
	typeKeys(a, "t")
	if v, ok := a.top().(*diffView); !ok || filepath.Base(v.e.Local) != "a" || len(a.views) != 2 {
		t.Fatalf("t should leave only the diff, got %#v", a.top())
	}
	typeKeys(a, "l", "n", "n", "d")
	if _, ok := a.top().(*confirmView); !ok || read("repo/gone") != "none" {
		t.Fatalf("want the end question, got %#v", a.top())
	}
	typeKeys(a, "u")
	if v, ok := a.top().(*diffView); !ok || filepath.Base(v.e.Local) != "gone" || read("repo/gone") != "old\n" {
		t.Fatalf("want the last file back, got %#v", a.top())
	}
	typeKeys(a, "d", "enter")
	if _, ok := a.top().(*menuView); !ok || len(a.views) != 1 || a.msg != "synced 2" {
		t.Fatalf("after the end: %#v %q", a.top(), a.msg)
	}
	a.sync() // still hidden
	if _, ok := a.top().(*diffView); !ok {
		t.Fatalf("the list came back: %#v", a.top())
	}
	typeKeys(a, "t") // shown again, at the same file
	if r, ok := a.top().(*syncRun); !ok || a.hideList || r.row().item != 0 || len(a.views) != 2 {
		t.Fatalf("t should show the list, got %#v", a.top())
	}
	typeKeys(a, "enter", "t") // over the list, t goes back to it
	if _, ok := a.top().(*syncRun); !ok || len(a.views) != 2 {
		t.Fatalf("got %#v", a.top())
	}
	typeKeys(a, "h", "enter", "t") // from a folded folder: its first file
	if v, ok := a.top().(*diffView); !ok || filepath.Base(v.e.Local) != "b" {
		t.Fatalf("got %#v", a.top())
	}
	typeKeys(a, "esc")
	if len(a.views) != 1 || a.msg != "synced 0" {
		t.Fatalf("esc: %d views, %q", len(a.views), a.msg)
	}
}

// Big folders split by subfolder and start folded, and a long name never
// pushes the state out of the row.
func TestSyncBigFolders(t *testing.T) {
	r := &syncRun{}
	add := func(p string) {
		r.items = append(r.items, syncItem{e: state.Entry{Local: p, Status: state.LocalChanged}})
	}
	for i := range 12 {
		add(fmt.Sprintf("/h/.local/share/raf/raf/%02d-a-very-long-name-that-does-not-fit-in-the-pane.raf", i))
	}
	add("/h/.local/share/raf/pdf/a.pdf")
	add("/h/.local/share/raf/pdf/b.pdf")
	add("/h/.bashrc")
	a := &App{t: &term.Term{}, st: &state.Store{M: paths.Mapper{Home: "/h"}, L: &fsx.Local{}}, views: []View{&menuView{}}}
	r.group("/h")
	r.goNear(0)
	a.push(r)
	got := show(r.Draw(a, 100, 20))
	for _, want := range []string{"- ~/ ", "/share/raf/pdf/ ", "/share/raf/raf/ ", "12 changed here"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if len(r.rows) != 6 {
		t.Errorf("%d rows, want the big folder folded", len(r.rows))
	}
	typeKeys(a, "G", "enter")
	for _, l := range r.Draw(a, 100, 30)[8:13] {
		if n := strings.Count(show([]term.Line{l}), "changed here"); n != 2 {
			t.Errorf("want the state in both panes: %q", show([]term.Line{l}))
		}
	}
}
