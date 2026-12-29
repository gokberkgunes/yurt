package ui

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/config"
	"yurt/internal/paths"
	"yurt/internal/state"
)

// menuView is the main page: the menu on the left, a preview of the
// selected item on the right.
type menuView struct {
	c             cursor
	previewOffset int
	previewLimit  int
}

type menuItem struct {
	label string
	style *term.Style
	do    func(a *App)
	prev  func(a *App, rows int) []term.Line // right pane, nil for none
}

func (a *App) syncItem() menuItem {
	if a.gitStatus.needsUpdate() {
		return menuItem{label: "Git & Sync", style: &sRed, do: (*App).sync, prev: syncPreview}
	}
	return menuItem{label: "Sync", do: (*App).sync, prev: syncPreview}
}

// pushItems is Git Push, below Sync, while there is something to push.
func (a *App) pushItems() []menuItem {
	if a.gitStatus.needsUpdate() || !a.gitStatus.needsPush() {
		return nil
	}
	return []menuItem{{label: "Git Push", style: &sGreen, do: func(a *App) {
		if err := a.gitPush(); err != nil {
			a.fail(err)
			return
		}
		a.say("pushed to Git")
	}, prev: func(a *App, rows int) []term.Line {
		return append([]term.Line{term.Text(" "+a.gitStatus.pushNotice(), sGreen)}, textLines(a.gitStatus.changes)...)
	}}}
}

func (v *menuView) items(a *App) []menuItem {
	mode, modeText := "System mode", []string{"Files outside your home.", "Asks for sudo."}
	if a.st.System {
		mode, modeText = "User mode", []string{"Files in your home."}
	}
	return append(append([]menuItem{a.syncItem()}, a.pushItems()...), []menuItem{
		{label: "Status", do: func(a *App) { a.push(&homeView{}) }, prev: statusPreview},
		{label: "Tracked", do: func(a *App) { a.push(newBrowser(a, browseTracked)) }, prev: func(a *App, rows int) []term.Line {
			root := a.startDir()
			b := &browserView{showAdded: true, only: onlySet(maps.Keys(a.managed()), root)}
			return b.dirPreview(a, root, rows)
		}},
		{label: "Add files", do: func(a *App) { a.push(newBrowser(a, browseAll)) }, prev: func(a *App, rows int) []term.Line {
			return (&browserView{}).defaults(a).dirPreview(a, a.startDir(), rows)
		}},
		{label: "Profiles", do: func(a *App) { a.rescan(); a.push(&profileView{}) }, prev: profilePreview},
		{label: "Encryption", do: func(a *App) { a.push(&listView{encryption: true}) }, prev: func(a *App, rows int) []term.Line {
			return encPreview(a, (&listView{encryption: true}).files(a), -1)
		}},
		{label: "Edit config", do: (*App).editConfig, prev: func(a *App, rows int) []term.Line {
			if _, err := os.Stat(a.cfgPath); err != nil {
				return []term.Line{term.Text(" no config yet", sDim)}
			}
			return filePreview(a.cfgPath, rows)
		}},
		{label: mode, do: (*App).enterSystem, prev: func(a *App, rows int) []term.Line { return textLines(modeText) }},
		{label: "Quit", do: func(a *App) { a.quit = true }},
	}...)
}

// textLines turns plain strings into dim lines.
func textLines(ss []string) []term.Line {
	var out []term.Line
	for _, s := range ss {
		out = append(out, term.Text(" "+s, sDim))
	}
	return out
}

// statusPreview is the counts of the status page.
func statusPreview(a *App, rows int) []term.Line {
	rs := (&homeView{}).rowsFor(a)
	if len(rs) == 0 {
		return []term.Line{term.Text(" nothing added yet", sDim)}
	}
	var out []term.Line
	for _, r := range rs {
		out = append(out, term.Text(fmt.Sprintf(" %5d  %s", r.n, r.label), r.st))
	}
	return out
}

// syncPreview lists what a sync would go through.
func syncPreview(a *App, rows int) []term.Line {
	if a.st.ProfileErr != nil {
		return textLines([]string{a.st.ProfileErr.Error()})
	}
	if a.gitFetch != nil {
		return textLines([]string{gitFetchingMessage})
	}
	if a.gitErr != nil {
		return []term.Line{term.Text(" "+a.gitErr.Error(), sRed)}
	}
	var out []term.Line
	if a.gitFetchErr != nil {
		out = append(out, term.Text(" "+a.gitFetchErr.Error(), sDim))
	}
	if notice := a.gitStatus.updateNotice(a.repoShort()); notice != "" {
		out = append(out, term.Text(" "+notice, sRed))
	}
	for _, path := range a.gitStatus.conflicts {
		out = append(out, term.Text(fmt.Sprintf(" waiting for Git  %q", path), sDim))
	}
	if notice := a.gitStatus.pushNotice(); notice != "" {
		out = append(out, term.Text(" "+notice, sGreen))
	}
	for _, e := range a.entries {
		if !e.Vault && a.gitStatus.conflicts.blocks(e.Rel) {
			continue
		}
		switch e.Status {
		case state.LocalNewer, state.RepoNewer, state.Differ, state.Missing,
			state.LocalChanged, state.RepoChanged, state.Merged, state.Conflict:
			label, st := statusLabel(e.Status)
			out = append(out, term.Line{{Text: fmt.Sprintf(" %-12s", label), St: st}, {Text: a.st.M.Short(e.Local), St: term.Plain}})
		}
	}
	if len(out) == 0 {
		return []term.Line{term.Text(" nothing to sync", sDim)}
	}
	return out
}

func (v *menuView) Draw(a *App, w, h int) []term.Line {
	items := v.items(a)
	rows := paneRows(h)
	var lines []term.Line
	for _, it := range items {
		style := term.Plain
		if it.style != nil {
			style = *it.style
		}
		lines = append(lines, term.Text(" "+it.label, style))
	}
	left := v.c.rows(fitAll(lines, leftWidth(w)), rows)
	right := []term.Line{}
	if it := items[v.c.Index]; it.prev != nil {
		right = it.prev(a, rows)
	}
	v.previewLimit = max(0, len(right)-rows)
	v.previewOffset = min(v.previewOffset, v.previewLimit)
	return frame(a, w, h, "yurt", left, right[v.previewOffset:])
}

func (v *menuView) Hints(a *App) []string {
	hints := []string{"j/k: move", "l: open", "s: sync", "q: quit"}
	if v.previewLimit > 0 {
		hints = append(hints, "[/]: scroll preview")
	}
	return hints
}

func (v *menuView) Key(a *App, k string) {
	items := v.items(a)
	if v.c.move(k, len(items), page(a)) {
		v.previewOffset = 0
		return
	}
	switch k {
	case "[":
		v.previewOffset = max(0, v.previewOffset-page(a))
	case "]":
		v.previewOffset = min(v.previewLimit, v.previewOffset+page(a))
	case "s":
		a.sync()
	case "enter", "l", "right":
		if v.c.Index < len(items) {
			items[v.c.Index].do(a)
		}
	}
}

// editConfig opens the config in $EDITOR. make install writes the
// default one.
func (a *App) editConfig() {
	if err := os.MkdirAll(filepath.Dir(a.cfgPath), 0o700); err != nil {
		a.fail(err)
		return
	}
	if err := a.runEditor(append(editorArgs(), a.cfgPath)); err != nil {
		a.fail(err)
		return
	}
	a.rescan()
	if !a.msgErr {
		a.say("config saved")
	}
}

// editorArgs is $EDITOR as a command line, or vi.
func editorArgs() []string {
	if args := strings.Fields(os.Getenv("EDITOR")); len(args) > 0 {
		return args
	}
	return []string{"vi"}
}

// runEditor runs an editor command line on the terminal, as its own job:
// ctrl-c reaches the editor alone.
func (a *App) runEditor(args []string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := a.t.Run(cmd); err != nil {
		return errors.New("editor failed")
	}
	return nil
}

// ignorePattern is the config pattern for one local path. Glob
// characters in names are escaped, so it matches only that path.
func (a *App) ignorePattern(p string, dir bool) string {
	pat := p
	if rel, ok := paths.Under(a.st.M.Home, p); ok {
		pat = "~/" + rel
	}
	var b strings.Builder
	for _, r := range pat {
		if strings.ContainsRune(`*?[\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	if dir {
		b.WriteString("/")
	}
	return b.String()
}

// toggleIgnore ignores each path, or stops ignoring it. Something ignored
// by another line (a glob, a parent folder) gets a ! exception instead.
func (a *App) toggleIgnore(ps []string) {
	for _, p := range ps {
		fi, err := os.Stat(p)
		dir := err == nil && fi.IsDir()
		pat := a.ignorePattern(p, dir)
		c := a.conf()
		switch {
		case c.HasIgnore(pat): // our line: take it out
			err = config.SetIgnore(a.cfgPath, pat, false)
			if err == nil {
				a.conf()
				if a.st.Ignore.Match(a.st.IgnoreRel(p), dir) {
					err = config.SetIgnore(a.cfgPath, "!"+pat, true)
				}
			}
		case c.HasIgnore("!" + pat): // our exception: take it out, ignored again
			err = config.SetIgnore(a.cfgPath, "!"+pat, false)
		case a.st.Ignore.Match(a.st.IgnoreRel(p), dir): // ignored by another line
			err = config.SetIgnore(a.cfgPath, "!"+pat, true)
		default:
			err = config.SetIgnore(a.cfgPath, pat, true)
		}
		if err != nil {
			a.fail(err)
			return
		}
	}
	a.rescan()
	a.say("ignore list updated")
}
