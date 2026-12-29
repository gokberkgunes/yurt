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

func TestSyncListSelectionAndSecondThoughts(t *testing.T) {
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
	typeKeys(a, "x") // the missing one, still selected
	if read("repo/gone") != "none" {
		t.Fatal("x left the repo copy")
	}
	// Going back to a file and choosing again replaces the first choice.
	r.goTo(3)
	typeKeys(a, "r")
	if read("repo/gone") != "old\n" || read("gone") != "old\n" {
		t.Fatalf("r after x: %q (%s)", read("gone"), a.msg)
	}
	r.goTo(3)
	typeKeys(a, "x")
	if read("repo/gone") != "none" || read("gone") != "none" {
		t.Fatalf("x after r: %q (%s)", read("gone"), a.msg)
	}
	r.goTo(0)
	if got := show(r.Draw(a, 100, 20)); !strings.Contains(got, "new a") || !strings.Contains(got, "- old") {
		t.Fatalf("a settled file should still show its diff:\n%s", got)
	}
	typeKeys(a, "r")
	if read("repo/a") != "old\n" || read("a") != "old\n" {
		t.Fatalf("r after l: %q (%s)", read("a"), a.msg)
	}
	r.goTo(0)
	typeKeys(a, "l")
	if read("repo/a") != "new a\n" || read("a") != "new a\n" {
		t.Fatalf("l after r: %q (%s)", read("a"), a.msg)
	}
	r.goTo(1)
	a.msg = ""
	typeKeys(a, " ", "u")
	if r.marked() != 0 || a.msg != "" {
		t.Fatalf("u left %d selected, msg %q", r.marked(), a.msg)
	}
	typeKeys(a, "esc")
	if _, ok := a.top().(*menuView); !ok || a.msg != "synced 3" {
		t.Fatalf("after esc: %T %q", a.top(), a.msg)
	}
}

// A later choice never overwrites an edit made after the first.
func TestSyncKeepsLaterEdit(t *testing.T) {
	a, read := syncApp(t)
	a.sync()
	typeKeys(a, "r")
	if err := os.WriteFile(filepath.Join(a.st.M.Home, "a"), []byte("later\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.top().(*syncRun).goTo(0)
	typeKeys(a, "l")
	if read("a") != "later\n" || read("repo/a") != "old\n" || !a.msgErr || !strings.Contains(a.msg, "edited after") {
		t.Fatalf("a = %q, msg %q", read("a"), a.msg)
	}
}

// The dates stay on top however far a diff is scrolled.
func TestDatesStayOnTop(t *testing.T) {
	a, _ := syncApp(t)
	long := ""
	for i := range 200 {
		long += fmt.Sprintf("line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(a.st.M.Home, "a"), []byte(long), 0o600); err != nil {
		t.Fatal(err)
	}
	a.sync()
	r := a.top().(*syncRun)
	const w, h = 120, 24
	draw := func() string { return show(a.top().Draw(a, w, h-1)) }
	dated := func() {
		t.Helper()
		if got := draw(); !strings.Contains(got, "--- repo  20") || !strings.Contains(got, "+++ local 20") {
			t.Fatalf("no dates in\n%s", got)
		}
	}
	at := r.c.Index
	dated()
	r.scroll(3)
	if dated(); r.off != 3 || r.c.Index != at {
		t.Fatalf("offset %d, cursor %d", r.off, r.c.Index)
	}
	typeKeys(a, "j")
	if draw(); r.off != 0 {
		t.Fatalf("the next file starts at %d", r.off)
	}
	typeKeys(a, "k", "enter")
	draw()
	typeKeys(a, "G")
	if dated(); !strings.Contains(draw(), "line 199") {
		t.Fatal("G didn't reach the end")
	}
	typeKeys(a, "esc")
	r.goTo(3)
	if got := draw(); !strings.Contains(got, "--- repo  20") || !strings.Contains(got, "missing locally") {
		t.Fatalf("no date for a missing file:\n%s", got)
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
}

// t hides the list: only diffs show, and the last choice can still be changed.
func TestSyncWithoutList(t *testing.T) {
	a, read := syncApp(t)
	a.sync()
	typeKeys(a, "t")
	if v, ok := a.top().(*diffView); !ok || filepath.Base(v.e.Local) != "a" || len(a.views) != 2 {
		t.Fatalf("t should leave only the diff, got %#v", a.top())
	}
	typeKeys(a, "l", "n", "n", "x")
	if _, ok := a.top().(*confirmView); !ok || read("repo/gone") != "none" {
		t.Fatalf("want the end question, got %#v", a.top())
	}
	typeKeys(a, "t", "enter", "r")
	if read("gone") != "old\n" || read("repo/gone") != "old\n" {
		t.Fatalf("want the last choice changed, got %q (%s)", read("gone"), a.msg)
	}
	typeKeys(a, "t", "esc")
	if _, ok := a.top().(*menuView); !ok || len(a.views) != 1 || a.msg != "synced 2" {
		t.Fatalf("after the end: %#v %q", a.top(), a.msg)
	}
	a.hideList = true
	a.sync()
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
