package ui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/config"
	"yurt/internal/diff"
	"yurt/internal/merge"
	"yurt/internal/state"
)

// ---- diff view ----

type diffView struct {
	e      state.Entry
	rows   []diff.Row  // diff_mode = word
	lines  []diff.Line // diff_mode = line
	note   string      // shown instead of a diff
	scroll int
	sync   *syncRun // nil when only viewing
}

func newDiffView(a *App, e state.Entry, run *syncRun) *diffView {
	v := &diffView{e: e, sync: run}
	if e.Status == state.Missing {
		v.note = "missing locally"
		return v
	}
	local, repo, err := a.st.Pair(e)
	switch {
	case err != nil:
		v.note = err.Error()
	case diff.Binary(local) || diff.Binary(repo):
		v.note = "binary"
	case a.cfg.DiffMode == "word":
		v.rows = diff.Words(string(repo), string(local))
	default:
		v.lines = diff.Lines(string(repo), string(local))
	}
	return v
}

const timeFmt = "2006-01-02 15:04"

func (v *diffView) header() []term.Line {
	if v.e.Status == state.Missing {
		return []term.Line{term.Text(" "+v.note, sRed)}
	}
	return []term.Line{
		{{Text: " --- repo  ", St: sDel}, {Text: v.e.RepoMod.Format(timeFmt), St: term.Plain}},
		{{Text: " +++ local ", St: sAdd}, {Text: v.e.LocalMod.Format(timeFmt), St: term.Plain}},
		nil,
	}
}

func pieceStyle(k diff.Kind, text string) term.Style {
	switch k {
	case diff.Local:
		if strings.TrimFunc(text, unicode.IsSpace) == "" {
			return term.Style{BG: cGreen}
		}
		return sAdd
	case diff.Repo:
		if strings.TrimFunc(text, unicode.IsSpace) == "" {
			return term.Style{BG: cRed}
		}
		return sDel
	case diff.Gap:
		return sDim
	}
	return term.Plain
}

// mark is a row's git-like prefix: + only local, - only repo, ~ changed
// in place, blank for the same on both sides.
func mark(r diff.Row) term.Seg {
	local, repo, same := false, false, false
	for _, p := range r {
		local = local || p.Kind == diff.Local
		repo = repo || p.Kind == diff.Repo
		same = same || (p.Kind == diff.Eq && strings.TrimSpace(p.Text) != "")
		if p.Kind == diff.Gap {
			return term.Seg{}
		}
	}
	switch {
	case (local || repo) && (same || local && repo): // part kept, part changed
		return term.Seg{Text: "~ ", St: term.Plain}
	case local:
		return term.Seg{Text: "+ ", St: sAdd}
	case repo:
		return term.Seg{Text: "- ", St: sDel}
	}
	return term.Seg{Text: "  ", St: term.Plain}
}

// split turns a changed row that keeps nothing in common into a - row and
// a + row, like git, instead of one mixed row.
func split(rows []diff.Row) []diff.Row {
	var out []diff.Row
	for _, r := range rows {
		var repo, local diff.Row
		mixed := true
		for _, p := range r {
			switch p.Kind {
			case diff.Repo:
				repo = append(repo, p)
			case diff.Local:
				local = append(local, p)
			case diff.Eq:
				if strings.TrimSpace(p.Text) != "" {
					mixed = false
				}
				repo, local = append(repo, p), append(local, p)
			default:
				mixed = false
			}
		}
		if mixed && len(repo) > 0 && len(local) > 0 {
			out = append(out, repo, local)
		} else {
			out = append(out, r)
		}
	}
	return out
}

// wordLines shows each changed line once: removed words red, added green.
func wordLines(rows []diff.Row) []term.Line {
	var out []term.Line
	for _, r := range split(rows) {
		l := term.Line{mark(r)}
		for _, p := range r {
			l = append(l, term.Seg{Text: p.Text, St: pieceStyle(p.Kind, p.Text)})
		}
		out = append(out, l)
	}
	return out
}

// lineLines shows changed lines like diff-so-fancy: the old lines in red,
// then the new ones in green, with the changed words marked.
func lineLines(lines []diff.Line) []term.Line {
	var out []term.Line
	for _, l := range lines {
		switch l.Kind {
		case diff.Repo:
			out = append(out, side(l.Row, term.Seg{Text: "- ", St: sDel}, sDel, cRed))
		case diff.Local:
			out = append(out, side(l.Row, term.Seg{Text: "+ ", St: sAdd}, sAdd, cGreen))
		default:
			out = append(out, wordLines([]diff.Row{l.Row})...)
		}
	}
	return out
}

// side is one version of a changed line. Its changed words get a colored
// background, unless the whole line is new or gone.
func side(r diff.Row, m term.Seg, st term.Style, bg term.Color) term.Line {
	whole := true
	for _, p := range r {
		if p.Kind == diff.Eq && strings.TrimSpace(p.Text) != "" {
			whole = false
		}
	}
	l := term.Line{m}
	for _, p := range r {
		s := st
		if p.Kind != diff.Eq && (!whole || strings.TrimSpace(p.Text) == "") {
			s = term.Style{BG: bg}
		}
		l = append(l, term.Seg{Text: p.Text, St: s})
	}
	return l
}

// wrap cuts lines, each starting with its mark, to no wider than w;
// wrapped parts are indented under the mark. A character that doesn't
// fit after the mark goes to the next row, whose indent shrinks if the
// character needs the room, so no row is wider than w and no text is
// lost. Each glyph is measured once.
func wrap(lines []term.Line, w int) []term.Line {
	w = max(w, 3) // a two-cell character always fits beside some indent
	var out []term.Line
	for _, l := range lines {
		cur := term.Line{l[0]}
		n := term.Width(l[0].Text)
		for _, p := range l[1:] {
			txt := term.Clean(p.Text)
			start := 0 // where the part of txt not yet in cur begins
			for i := 0; i < len(txt); {
				size, gw := term.NextGlyph(txt[i:])
				if n+gw > w {
					if i > start {
						cur = append(cur, term.Seg{Text: txt[start:i], St: p.St})
					}
					start = i
					out = append(out, cur)
					indent := min(2, w-gw)
					cur, n = term.Line{{Text: strings.Repeat(" ", indent), St: term.Plain}}, indent
				}
				n += gw
				i += size
			}
			if start < len(txt) {
				cur = append(cur, term.Seg{Text: txt[start:], St: p.St})
			}
		}
		out = append(out, cur)
	}
	return out
}

func (v *diffView) body(w int) []term.Line {
	if v.note != "" && v.e.Status != state.Missing {
		return []term.Line{term.Text(v.note, sDim)}
	}
	if v.lines != nil {
		return wrap(lineLines(v.lines), w)
	}
	return wrap(wordLines(v.rows), w)
}

func (v *diffView) Draw(a *App, w, h int) []term.Line {
	top := v.header()
	body := v.body(w - 3)
	for i, l := range body {
		body[i] = append(term.Line{{Text: " ", St: term.Plain}}, l...)
	}
	// The header can fill the pane, or more: then no body rows show.
	bh := max(paneRows(h)-len(top), 0)
	v.scroll = min(max(v.scroll, 0), max(len(body)-bh, 0))
	end := min(len(body), v.scroll+bh)
	d, f := filepath.Split(v.e.Local)
	return frame(a, w, h, shortDir(a, d)+f, append(top, body[v.scroll:end]...), nil)
}

func (v *diffView) Hints(a *App) []string {
	if v.sync == nil {
		return []string{"j/k: scroll", "h: back"}
	}
	if v.e.Status == state.Missing {
		return []string{"r: restore", "R: restore all missing", "d: delete from repo", "n: skip", "esc: stop"}
	}
	switch v.e.Status {
	case state.Merged:
		return []string{"m: merge both", "l: keep local", "r: keep repo", "e: edit", "n: skip", "esc: stop"}
	case state.Conflict:
		return []string{"m: merge, then fix the marked lines", "l: keep local", "r: keep repo", "e: edit", "n: skip", "esc: stop"}
	}
	return []string{"l: keep local", "r: keep repo", "e: edit", "n: skip", "esc: stop"}
}

func (v *diffView) Key(a *App, k string) {
	_, h := a.t.Size()
	page := (h - 5) / 2
	switch k {
	case "j", "down":
		v.scroll++
		return
	case "k", "up":
		v.scroll--
		return
	case "ctrl-d", "pgdn":
		v.scroll += page
		return
	case "ctrl-u", "pgup":
		v.scroll -= page
		return
	case "g", "home":
		v.scroll = 0
		return
	case "G", "end":
		v.scroll = 1 << 30
		return
	}
	if v.sync == nil {
		if k == "h" || k == "esc" || k == "left" {
			a.pop()
		}
		return
	}
	v.sync.key(a, v.e, k)
}

// ---- sync ----

type syncRun struct {
	profiles config.Profiles
	queue    []state.Entry
	i        int
	ok       int
	fail     int
	first    error
	skipped  int // locked files left out
}

func (a *App) sync() {
	a.finishGitFetch()
	if a.gitFetch != nil {
		// Offline the fetch can hang. Sync against the checkout as it is.
		a.gitStatus, a.gitErr = gitCheckout(a.st.M.Repo).status()
	} else {
		a.refreshGit()
	}
	if a.gitErr != nil {
		a.fail(a.gitErr)
		return
	}
	a.reviewSync()
}

func (a *App) reviewSync() {
	a.scan(!a.conf().TrustMtime)
	if a.st.ProfileErr != nil {
		return
	}
	var queue []state.Entry
	var locked []string
	for _, e := range a.entries {
		if !e.Vault && a.gitStatus.conflicts.blocks(e.Rel) {
			continue
		}
		switch e.Status {
		case state.Locked:
			locked = append(locked, a.st.M.Short(e.Local))
		case state.LocalNewer, state.RepoNewer, state.Differ, state.Missing,
			state.LocalChanged, state.RepoChanged, state.Merged, state.Conflict:
			queue = append(queue, e)
		}
	}
	run := &syncRun{profiles: a.st.Profiles, queue: queue, skipped: len(locked)}
	if len(locked) == 0 {
		run.show(a)
		return
	}
	// Ask once. Saying no syncs the plain files and leaves the locked ones.
	unlock := func() {
		if _, err := os.Stat(a.keyPath); errors.Is(err, os.ErrNotExist) {
			a.fail(fmt.Errorf("restore the original key to %s before unlocking", a.keyPath))
			return
		}
		a.unlock(a.reviewSync)
	}
	skip := func() { run.show(a) }
	a.push(&confirmView{
		lines: []string{"Locked: " + strings.Join(locked, ", "), "Unlock? [Y/n]"},
		keys:  map[string]func(){"y": unlock, "enter": unlock, "n": skip, "esc": skip},
	})
}

func (r *syncRun) do(err error) {
	if err != nil {
		r.fail++
		if r.first == nil {
			r.first = err
		}
		return
	}
	r.ok++
}

// show the next item, or finish.
func (r *syncRun) show(a *App) {
	if r.i >= len(r.queue) {
		r.finish(a)
		return
	}
	a.push(newDiffView(a, r.queue[r.i], r))
}

func (r *syncRun) finish(a *App) {
	a.rescan()
	a.refreshGit()
	summary := fmt.Sprintf("synced %d", r.ok)
	held := len(a.gitStatus.conflicts)
	if len(r.queue) == 0 {
		summary = "nothing to sync"
		if held > 0 {
			summary = "nothing else to sync"
		}
	}
	if held == 1 {
		summary += ", 1 file waits for Git"
	} else if held > 1 {
		summary += fmt.Sprintf(", %d files wait for Git", held)
	}
	if r.skipped > 0 {
		summary += fmt.Sprintf(", skipped %d locked", r.skipped)
	}
	if a.gitFetch != nil {
		summary += ", upstream not checked yet"
	}
	if r.fail > 0 {
		a.reportSync(fmt.Sprintf("%s, failed %d: %v", summary, r.fail, r.first))
		a.msgErr = true
		return
	}
	a.reportSync(summary)
}

// reportSync tells how the sync went, with what Git needs next. That is
// the usual next step, not an error.
func (a *App) reportSync(summary string) {
	if a.gitErr != nil {
		a.fail(fmt.Errorf("%s, %w", summary, a.gitErr))
	} else if notice := a.gitStatus.updateNotice(a.repoShort()); notice != "" {
		a.say("%s. %s", summary, notice)
	} else if notice := a.gitStatus.pushNotice(); notice != "" {
		a.say("%s, %s", summary, notice)
	} else {
		a.say("%s", summary)
	}
}

func (r *syncRun) next(a *App) {
	a.pop()
	r.i++
	r.show(a)
}

func (r *syncRun) key(a *App, e state.Entry, k string) {
	if k != "h" && k != "esc" && !a.profilesCurrent(r.profiles) {
		a.pop()
		return
	}
	missing := e.Status == state.Missing
	switch k {
	case "l":
		if missing {
			return
		}
		r.do(a.st.UseLocal(e))
	case "r":
		r.do(a.st.UseRepo(e))
	case "d":
		if !missing {
			return
		}
		r.do(a.st.Remove(e))
	case "R":
		if !missing {
			return
		}
		// Restore this and every later missing file (a new machine).
		rest := append([]state.Entry{}, r.queue[:r.i+1]...)
		for _, q := range r.queue[r.i:] {
			if q.Status == state.Missing {
				r.do(a.st.UseRepo(q))
			} else {
				rest = append(rest, q)
			}
		}
		r.queue = rest
	case "e":
		if missing {
			return
		}
		data, changed, err := a.edit(e)
		if err != nil {
			a.fail(err)
			return
		}
		if !changed {
			return
		}
		if !a.profilesCurrent(r.profiles) {
			a.pop()
			return
		}
		r.do(a.st.UseBoth(e, data))
	case "m":
		if e.Status != state.Merged && e.Status != state.Conflict {
			return
		}
		data, done, err := a.merge(e)
		if err != nil {
			a.fail(err)
			return
		}
		if !done {
			return
		}
		if !a.profilesCurrent(r.profiles) {
			a.pop()
			return
		}
		r.do(a.st.UseBoth(e, data))
	case "n":
	case "h", "esc":
		a.pop()
		r.finish(a)
		return
	default:
		return
	}
	r.next(a)
}

// merge joins both sides with the synced copy. Where both changed the
// same lines, the merged text opens in $EDITOR with both versions marked;
// done is false while a marker is left, so nothing is written.
func (a *App) merge(e state.Entry) (data []byte, done bool, err error) {
	data, conflicts, err := a.st.Merge(e)
	if err != nil || conflicts == 0 {
		return data, err == nil, err
	}
	dir, err := editDir()
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(dir)
	p := filepath.Join(dir, "merged-"+filepath.Base(e.Local))
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return nil, false, err
	}
	if err := a.runEditor(append(editorArgs(), p)); err != nil {
		return nil, false, err
	}
	if data, err = os.ReadFile(p); err != nil {
		return nil, false, err
	}
	if merge.HasMarkers(data) {
		a.fail(errors.New("conflict markers left, nothing written. m merges again"))
		return nil, false, nil
	}
	return data, true, nil
}

// editDir makes a private folder for text to edit, in memory if the
// system has a runtime folder. The caller removes it.
func editDir() (string, error) {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = os.TempDir()
	}
	return os.MkdirTemp(base, "yurt-")
}

// edit opens both sides in $EDITOR. The edited local copy becomes the
// result for both sides. changed is false if it was left as it was.
func (a *App) edit(e state.Entry) ([]byte, bool, error) {
	local, repo, err := a.st.Pair(e)
	if err != nil {
		return nil, false, err
	}
	dir, err := editDir()
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(dir)
	name := filepath.Base(e.Local)
	lp := filepath.Join(dir, "local-"+name)
	rp := filepath.Join(dir, "repo-"+name)
	if err := os.WriteFile(lp, local, 0o600); err != nil {
		return nil, false, err
	}
	if err := os.WriteFile(rp, repo, 0o600); err != nil {
		return nil, false, err
	}
	args := editorArgs()
	switch filepath.Base(args[0]) {
	case "vim", "nvim":
		args = append(args, "-d")
	}
	if err := a.runEditor(append(args, lp, rp)); err != nil {
		return nil, false, err
	}
	out, err := os.ReadFile(lp)
	if err != nil {
		return nil, false, err
	}
	return out, !bytes.Equal(out, local), nil
}
