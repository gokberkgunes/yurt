package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/config"
	"yurt/internal/fsx"
	"yurt/internal/paths"
	"yurt/internal/state"
)

func profileApp(t *testing.T) *App {
	t.Helper()
	a := &App{t: &term.Term{}, st: &state.Store{M: paths.Mapper{Home: t.TempDir(), Repo: t.TempDir()}, L: &fsx.Local{}}, cfgPath: filepath.Join(t.TempDir(), "yurt.conf"), views: []View{&menuView{}}}
	for name, body := range map[string]string{".yurt": "[terminal]\n~/.bashrc\n~/.vimrc\n[desktop]\n~/.desktop\n", "bashrc.dot": "shell", "vimrc.dot": "vim", "desktop.dot": "gui"} {
		if err := os.WriteFile(filepath.Join(a.st.M.Repo, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a.rescan()
	return a
}

func TestProfileMenuAndRestoreAll(t *testing.T) {
	a := profileApp(t)
	if len(a.entries) != 3 {
		t.Fatal(a.entries)
	}
	for _, item := range a.top().(*menuView).items(a) {
		if item.label == "Profiles" {
			item.do(a)
			break
		}
	}
	v := a.top().(*profileView)
	v.Key(a, " ")
	if len(a.entries) != 2 || a.st.Profiles.Selection() != "terminal" {
		t.Fatal(a.entries)
	}
	v.Key(a, "l")
	if got := show(v.Draw(a, 90, 16)); !strings.Contains(got, ".bashrc") || strings.Contains(got, ".desktop") {
		t.Fatal(got)
	}
	v.Key(a, "esc")
	v.Key(a, "j")
	v.Key(a, " ")
	if len(a.entries) != 3 {
		t.Fatal(a.entries)
	}
	v.Key(a, " ")
	v.Key(a, "h")
	a.sync()
	a.top().(*syncRun).Key(a, "R")
	a.top().Key(a, "esc")
	for _, name := range []string{".bashrc", ".vimrc"} {
		if _, err := os.Stat(filepath.Join(a.st.M.Home, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(a.st.M.Home, ".desktop")); !os.IsNotExist(err) {
		t.Fatal("inactive file restored")
	}
	v.c.Index = 0
	v.Key(a, " ")
	if !a.st.Profiles.Empty() || len(a.entries) != 0 {
		t.Fatal("last toggle enabled everything")
	}
	if _, err := os.Stat(filepath.Join(a.st.M.Home, ".bashrc")); err != nil {
		t.Fatal(err)
	}
	v.Key(a, "a")
	if len(a.entries) != 3 {
		t.Fatal("reset did not show all")
	}
}

func TestChangedProfilesCancelWrites(t *testing.T) {
	a := profileApp(t)
	a.sync()
	if err := config.SetProfiles(a.cfgPath, []string{"desktop"}); err != nil {
		t.Fatal(err)
	}
	a.top().Key(a, "R")
	if !a.msgErr || len(a.views) != 1 {
		t.Fatal(a.msg)
	}
	if files, _ := os.ReadDir(a.st.M.Home); len(files) != 0 {
		t.Fatal(files)
	}
	confirmRemove(a, a.entries)
	if err := config.SetProfiles(a.cfgPath, []string{"terminal"}); err != nil {
		t.Fatal(err)
	}
	a.top().Key(a, "y")
	if _, err := os.Stat(filepath.Join(a.st.M.Repo, "desktop.dot")); err != nil {
		t.Fatal(err)
	}
	if err := config.SetProfiles(a.cfgPath, []string{"typo"}); err != nil {
		t.Fatal(err)
	}
	a.sync()
	if len(a.entries) != 0 || !strings.Contains(a.msg, "unknown profile") || len(a.views) != 1 {
		t.Fatal(a.msg)
	}
}

func TestProfileAssignment(t *testing.T) {
	a := profileApp(t)
	a.selectProfiles([]string{"terminal"})
	local := filepath.Join(a.st.M.Home, "test[1]")
	if err := os.WriteFile(local, []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	v := newBrowser(a, browseAll)
	a.push(v)
	v.Key(a, "p")
	a.top().Key(a, "enter")
	a.top().Key(a, "y")
	if !a.st.InScope(local) || a.st.InScope(filepath.Join(a.st.M.Home, "test1")) {
		t.Fatal("literal path rule")
	}
	if _, err := os.Stat(filepath.Join(a.st.M.Repo, "test[1]")); !os.IsNotExist(err) {
		t.Fatal("assignment copied contents")
	}
	v.Key(a, "a")
	if _, err := os.Stat(filepath.Join(a.st.M.Repo, "test[1]")); err != nil {
		t.Fatal(err)
	}
}
