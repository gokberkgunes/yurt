package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/config"
)

// A profile error leaves the editor available, but never broadens a scan.
func (a *App) loadProfiles() {
	c, err := config.Load(a.cfgPath)
	if err == nil {
		a.applyConfig(c)
		a.st.Profiles, err = config.ReadProfiles(a.st.M.Repo, c.Profiles)
	}
	a.st.ProfileErr = err
}

// Pending actions must not outlive the rules used to build their file list.
func (a *App) profilesCurrent(before config.Profiles) bool {
	a.loadProfiles()
	if a.st.ProfileErr == nil && before.SameSelection(a.st.Profiles) {
		return true
	}
	a.rescan()
	if a.st.ProfileErr == nil {
		a.fail(errors.New("profiles changed, review the files again"))
	}
	return false
}

func profilePreview(a *App, rows int) []term.Line {
	p := a.st.Profiles
	lines := []string{"Active: " + p.Selection()}
	if a.st.ProfileErr != nil {
		lines = []string{a.st.ProfileErr.Error()}
	}
	if len(p.Names) == 0 {
		lines = append(lines, "Press e in Profiles to edit .yurt.")
	}
	for _, name := range p.Names {
		lines = append(lines, fmt.Sprintf("%s (%d rules)", name, len(p.Rules[name])))
	}
	return textLines(lines)
}

type profileView struct {
	c cursor
	pane
	// Nonempty when the file browser is assigning paths to a profile.
	rules       []string
	files       bool
	fileCursor  cursor
	fileList    []string
	fileGen     int
	fileProfile string
}

func (v *profileView) cur() *cursor {
	if v.files {
		return &v.fileCursor
	}
	return &v.c
}
func (v *profileView) Hints(a *App) []string {
	if v.files {
		return []string{"j/k: move", "h: back"}
	}
	if len(v.rules) > 0 {
		return []string{"enter: assign paths", "e: edit .yurt", "h: back"}
	}
	return []string{"space: toggle", "l: files", "e: edit .yurt", "a: all files", "h: back"}
}

func (v *profileView) Draw(a *App, w, h int) []term.Line {
	p := a.st.Profiles
	rows := paneRows(h)
	title := "profiles • " + p.Selection()
	if len(v.rules) > 0 {
		title = "assign paths to profile"
	}
	if len(p.Names) == 0 {
		v.files = false
		return frame(a, w, h, title, textLines([]string{"No profiles yet.", "Press e to edit .yurt.", "", "[terminal]", "~/.bashrc", "~/.config/nvim/"}), nil)
	}
	var left []term.Line
	for _, name := range p.Names {
		if slices.Contains(p.Active, name) {
			left = append(left, term.Text(" [x] "+name, sGreen))
		} else {
			left = append(left, term.Text(" [ ] "+name, term.Plain))
		}
	}
	left = v.c.rows(fitAll(left, leftWidth(w)), rows)
	name := p.Names[v.c.Index]
	if v.files {
		if v.fileGen != a.gen || v.fileProfile != name {
			v.fileList = a.st.ProfileFiles(name)
			v.fileGen, v.fileProfile = a.gen, name
		}
		files := v.fileList
		if len(files) == 0 {
			files = []string{"No matching files in this mode."}
		}
		lines := fitAll(textLines(files), w-2)
		return frame(a, w, h, name+" • stored files", v.fileCursor.rows(lines, rows), nil)
	}
	right := textLines(p.Rules[name])
	if len(right) == 0 {
		right = textLines([]string{"No paths yet. Use p in Add files."})
	}
	return frame(a, w, h, title, left, v.pane.rows(name, nil, right, rows))
}

func (v *profileView) Key(a *App, k string) {
	p := a.st.Profiles
	if k == "h" || k == "esc" || k == "left" {
		if v.files {
			v.files = false
		} else {
			a.pop()
		}
		return
	}
	if v.files {
		v.fileCursor.move(k, v.fileCursor.n, page(a))
		return
	}
	if v.c.move(k, len(p.Names), page(a)) || v.scrollKey(k, page(a)) {
		return
	}
	if k == "e" {
		if err := os.MkdirAll(a.st.M.Repo, 0700); err != nil {
			a.fail(err)
			return
		}
		path := filepath.Join(a.st.M.Repo, ".yurt")
		if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
			a.fail(errors.New(".yurt must be a regular file"))
			return
		}
		if err := a.runEditor(append(editorArgs(), path)); err != nil {
			a.fail(err)
			return
		}
		a.rescan()
		a.refreshGit()
		return
	}
	if k == "a" && len(v.rules) == 0 {
		a.selectProfiles(nil)
		return
	}
	if v.c.Index >= len(p.Names) {
		return
	}
	name := p.Names[v.c.Index]
	if len(v.rules) > 0 {
		if k != "enter" && k != "l" && k != "right" {
			return
		}
		a.confirmYes(append([]string{"Save these paths in .yurt under [" + name + "]? [y/n]", "Anyone with the repository can read the names."}, v.rules...), func() {
			if err := p.AddRules(a.st.M.Repo, name, v.rules); err != nil {
				a.fail(err)
				return
			}
			a.pop()
			a.rescan()
			a.refreshGit()
			if a.st.ProfileErr == nil {
				a.say("updated .yurt. Active: %s", a.st.Profiles.Selection())
			}
		})
		return
	}
	switch k {
	case "l", "enter", "right":
		v.files = true
		v.fileCursor = cursor{}
	case " ":
		names := slices.Clone(p.Active)
		if i := slices.Index(names, name); i >= 0 {
			names = slices.Delete(names, i, i+1)
			if len(names) == 0 {
				names = []string{"-"}
			}
		} else {
			names = append(names, name)
		}
		a.selectProfiles(names)
	}
}

func (a *App) selectProfiles(names []string) {
	if _, err := config.ReadProfiles(a.st.M.Repo, names); err != nil {
		a.fail(err)
		return
	}
	if err := config.SetProfiles(a.cfgPath, names); err != nil {
		a.fail(err)
		return
	}
	a.rescan()
	if !a.msgErr {
		a.say("active: %s", a.st.Profiles.Selection())
	}
}

func (a *App) assignProfiles(targets []string) {
	if a.st.ProfileErr != nil {
		a.fail(a.st.ProfileErr)
		return
	}
	if len(targets) == 0 {
		return
	}
	var rules []string
	for _, p := range targets {
		st, err := os.Stat(p)
		if err != nil {
			a.fail(err)
			return
		}
		rule := a.ignorePattern(p, st.IsDir())
		if strings.ContainsAny(rule, "\r\n") {
			a.fail(errors.New("profile paths must fit on one line"))
			return
		}
		rules = append(rules, rule)
	}
	a.push(&profileView{rules: rules})
}
