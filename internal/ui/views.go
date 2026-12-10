package ui

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
	"yurt/internal/paths"

	"yurt/internal/state"
	"yurt/internal/term"
)

// cursor is a selection inside a scrolling list. n is the list length
// at the last draw, for the counter on the bottom line.
type cursor struct{ sel, top, n int }

// unfocused is set while the terminal has lost focus: no selection bar,
// like lf.
var unfocused bool

// lister is a view with a cursor.
type lister interface{ cur() *cursor }

func (v *menuView) cur() *cursor    { return &v.c }
func (v *homeView) cur() *cursor    { return &v.c }
func (v *listView) cur() *cursor    { return &v.c }
func (v *browserView) cur() *cursor { return &v.c }
func (v *encView) cur() *cursor     { return &v.c }

func (c *cursor) move(k string, n, h int) bool {
	switch k {
	case "j", "down":
		c.sel++
	case "k", "up":
		c.sel--
	case "g", "home":
		c.sel = 0
	case "G", "end":
		c.sel = n - 1
	case "ctrl-d", "pgdn":
		c.sel += h / 2
	case "ctrl-u", "pgup":
		c.sel -= h / 2
	default:
		return false
	}
	c.fix(n, h)
	return true
}

func (c *cursor) fix(n, h int) {
	if c.sel >= n {
		c.sel = n - 1
	}
	if c.sel < 0 {
		c.sel = 0
	}
	if h < 1 {
		h = 1
	}
	if c.sel < c.top {
		c.top = c.sel
	}
	if c.sel >= c.top+h {
		c.top = c.sel - h + 1
	}
}

// rows highlights the cursor row, preserving the background of marked cells.
func (c *cursor) rows(items []term.Line, h int) []term.Line {
	c.n = len(items)
	c.fix(len(items), h)
	var out []term.Line
	for i := c.top; i < len(items) && i < c.top+h; i++ {
		l := items[i]
		if i == c.sel && !unfocused {
			l = append(term.Line(nil), l...)
			for j := range l {
				if l[j].St.BG < 0 {
					l[j].St.BG = cSel
				}
			}
		}
		out = append(out, l)
	}
	return out
}

// ---- home ----

type homeRow struct {
	label  string
	st     term.Style
	n      int
	status state.Status
	cands  bool
}

type homeView struct{ c cursor }

// statuses in the order the status page shows them.
var statuses = []struct {
	s     state.Status
	label string
	st    term.Style
}{
	{state.Missing, "missing", sRed},
	{state.LocalNewer, "local newer", sGreen},
	{state.RepoNewer, "repo newer", sRed},
	{state.Differ, "differ", sYellow},
	{state.Locked, "locked", sMagenta},
	{state.Broken, "broken", sRed},
	{state.Same, "same", sDim},
}

// statusLabel is the name and color of a state.
func statusLabel(s state.Status) (string, term.Style) {
	for _, x := range statuses {
		if x.s == s {
			return x.label, x.st
		}
	}
	return "", term.Plain
}

func (v *homeView) rowsFor(a *App) []homeRow {
	count := map[state.Status]int{}
	for _, e := range a.entries {
		count[e.Status]++
	}
	var out []homeRow
	for _, x := range statuses {
		if n := count[x.s]; n > 0 {
			out = append(out, homeRow{x.label, x.st, n, x.s, false})
		}
	}
	if len(a.cands) > 0 {
		out = append(out, homeRow{"could be added", sBlue, len(a.cands), 0, true})
	}
	return out
}

// page is the number of list rows on screen.
func page(a *App) int { return paneRows(a.t.H - 1) }

// modeHint is the R key hint: where R takes you.
func modeHint(a *App) string {
	if a.st.System {
		return "R: user"
	}
	return "R: system"
}

// startDir is where the browser opens: / in system mode, home otherwise.
func (a *App) startDir() string {
	if a.st.System {
		return "/"
	}
	return a.st.M.Home
}

func (v *homeView) Hints(a *App) []string {
	return []string{"l: open", "s: sync", "b: browse", "E: encryption", modeHint(a), "h: back"}
}

func (v *listView) Hints(a *App) []string {
	return []string{"l: diff", "d: remove", "h: back"}
}

func (v *browserView) Hints(a *App) []string {
	if len(v.marks) > 0 {
		return []string{"a: add", "e: encrypt", "E: vault", "d: remove", "i: ignore", "u: unselect", "esc: back"}
	}
	return []string{"space: select", "a: add", "e: encrypt", "E: vault", "d: remove", "i: ignore", "/: find", "z: show/hide", "esc: back"}
}

// KeyMenu lists what can follow z.
func (v *browserView) KeyMenu() (string, [][2]string) {
	if !v.z {
		return "", nil
	}
	word := func(show bool) string {
		if show {
			return "hide"
		}
		return "show"
	}
	return "z", [][2]string{
		{"a", word(v.showAdded) + " added"},
		{"h", word(!v.hideDot) + " dotfiles"},
		{"i", word(v.showIgn) + " ignored"},
	}
}

// toggle handles za, zi and zh.
func (v *browserView) toggle(a *App, k string) {
	state := func(show bool, what string) {
		if show {
			a.say("showing %s", what)
		} else {
			a.say("hiding %s", what)
		}
	}
	switch k {
	case "a":
		v.showAdded = !v.showAdded
		state(v.showAdded, "added")
	case "i":
		v.showIgn = !v.showIgn
		state(v.showIgn, "ignored")
	case "h":
		v.hideDot = !v.hideDot
		state(!v.hideDot, "dotfiles")
	default:
		return
	}
	v.refresh(a)
}

// refresh lists the folder again, keeping the cursor in place.
func (v *browserView) refresh(a *App) {
	name := ""
	if cur, _ := v.selected(); cur != nil {
		name = cur.Name()
	}
	v.open(a, v.dir, name)
}

func (v *inputView) Hints(a *App) []string {
	hints := []string{"enter: ok", "esc: cancel"}
	if len(v.details) > 0 {
		hints = append(hints, "pgup/pgdn: files")
	}
	if v.alternate != nil {
		hints = append(hints, "ctrl-p: push existing commits")
	}
	return hints
}

func (v *homeView) Draw(a *App, w, h int) []term.Line {
	rows := v.rowsFor(a)
	if len(rows) == 0 {
		return frame(a, w, h, "status", []term.Line{term.Text(" nothing added yet", sDim)}, []term.Line{})
	}
	var items []term.Line
	for _, r := range rows {
		items = append(items, term.Text(fmt.Sprintf(" %5d  %s", r.n, r.label), r.st))
	}
	left := v.c.rows(fitAll(items, leftWidth(w)), paneRows(h))
	r := rows[v.c.sel]
	if !r.cands && r.status == state.Missing { // no folders left to show
		right, _ := (&listView{status: r.status}).items(a)
		return frame(a, w, h, "status", left, right)
	}
	files := a.cands
	if !r.cands {
		files = nil
		for _, e := range a.entries {
			if e.Status == r.status {
				files = append(files, e.Local)
			}
		}
	}
	b := &browserView{showAdded: true, only: onlySet(files, a.startDir())}
	return frame(a, w, h, "status", left, b.dirPreview(a, a.managed(), a.startDir(), paneRows(h)))
}

// trackedView is the browser showing only tracked files.
func trackedView(a *App) *browserView {
	v := (&browserView{root: a.startDir(), tracked: true}).defaults(a)
	v.showAdded = true
	v.open(a, v.root, "")
	return v
}

// trackedPaths is every tracked file's local path.
func (a *App) trackedPaths() []string {
	var out []string
	for _, e := range a.entries {
		out = append(out, e.Local)
	}
	return out
}

// secrets is the short names of files under ts that look secret.
func secrets(a *App, ts []string) []string {
	var out []string
	for _, t := range ts {
		fs, _ := a.st.Files(t, a.managed())
		for _, f := range fs {
			if state.LooksSecret(f) {
				out = append(out, a.st.M.Short(f))
			}
		}
	}
	return out
}

// candsUnder is the candidates that are one of ts or inside one.
func candsUnder(cands, ts []string) []string {
	var out []string
	for _, c := range cands {
		for _, t := range ts {
			if _, in := paths.Under(t, c); in {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

// onlySet is the files and every folder above them, up to root.
func onlySet(files []string, root string) map[string]bool {
	m := map[string]bool{}
	for _, p := range files {
		for ; p != root && p != "/" && !m[p]; p = filepath.Dir(p) {
			m[p] = true
		}
	}
	return m
}

func (v *homeView) Key(a *App, k string) {
	rows := v.rowsFor(a)
	if v.c.move(k, len(rows), page(a)) {
		return
	}
	switch k {
	case "h", "esc", "left":
		a.pop()
	case "l", "enter", "right":
		if v.c.sel >= len(rows) {
			return
		}
		r := rows[v.c.sel]
		switch {
		case r.cands:
			b := (&browserView{root: a.startDir(), cands: true}).defaults(a)
			b.open(a, b.root, "")
			a.push(b)
		case r.status == state.Locked:
			a.unlock(func() {})
		default:
			a.push(&listView{label: r.label, status: r.status})
		}
	case "s":
		a.sync()
	case "b":
		a.push(newBrowser(a, a.startDir()))
	case "E":
		a.push(&encView{})
	case "R":
		a.enterSystem()
	}
}

// ---- list of files ----

type listView struct {
	label  string
	status state.Status
	c      cursor

	prevKey string      // which file and scan the preview is of
	prev    []term.Line // preview: reading and diffing on every key is slow
}

func (v *listView) items(a *App) (lines []term.Line, entries []state.Entry) {
	for _, e := range a.entries {
		if e.Status != v.status {
			continue
		}
		l := term.Text(" "+a.st.M.Short(e.Local), term.Plain)
		if e.Err != nil {
			l = append(l, term.Seg{Text: "  " + e.Err.Error(), St: sDim})
		}
		lines = append(lines, l)
		entries = append(entries, e)
	}
	return lines, entries
}

func (v *listView) Draw(a *App, w, h int) []term.Line {
	lines, entries := v.items(a)
	if len(lines) == 0 {
		return frame(a, w, h, v.label, []term.Line{term.Text(" none", sDim)}, []term.Line{})
	}
	rows := paneRows(h)
	left := v.c.rows(fitAll(lines, leftWidth(w)), rows)
	if key := fmt.Sprint(v.c.sel, a.gen, w, h); key != v.prevKey {
		v.prevKey = key
		v.prev = entryPreview(a, entries[v.c.sel], w-3-leftWidth(w), rows)
	}
	return frame(a, w, h, v.label, left, v.prev)
}

// entryPreview is the diff of a changed file, or the file itself.
func entryPreview(a *App, e state.Entry, w, rows int) []term.Line {
	switch {
	case e.Status == state.Missing:
		return []term.Line{term.Text(" missing locally", sRed)}
	case e.Status == state.Locked:
		return []term.Line{term.Text(" locked", sMagenta)}
	}
	if _, ok := diffable[e.Status]; !ok {
		return filePreview(e.Local, rows)
	}
	body := newDiffView(a, e, nil).body(w - 1)
	out := []term.Line{}
	for i := 0; i < len(body) && i < rows; i++ {
		out = append(out, append(term.Line{{Text: " ", St: term.Plain}}, body[i]...))
	}
	return out
}

func (v *listView) Key(a *App, k string) {
	lines, entries := v.items(a)
	if v.c.move(k, len(lines), page(a)) {
		return
	}
	switch k {
	case "h", "esc", "left":
		a.pop()
	case "l", "enter", "right":
		if v.c.sel < len(entries) {
			e := entries[v.c.sel]
			if _, ok := diffable[e.Status]; ok {
				a.push(newDiffView(a, e, nil))
			}
		}
	case "d":
		if v.c.sel < len(entries) {
			confirmRemove(a, entries[v.c.sel:v.c.sel+1])
		}
	}
}

var diffable = map[state.Status]struct{}{
	state.LocalNewer: {}, state.RepoNewer: {}, state.Differ: {},
}

func confirmRemove(a *App, es []state.Entry) {
	if len(es) == 0 {
		a.say("nothing added here")
		return
	}
	q := fmt.Sprintf("Remove %d files from repo? [y/n]", len(es))
	if len(es) == 1 {
		q = fmt.Sprintf("Remove %s from repo? [y/n]", a.st.M.Short(es[0].Local))
	}
	a.push(&confirmView{lines: []string{q}, keys: map[string]func(){
		"y": func() {
			a.pop()
			n := 0
			var first error
			for _, e := range es {
				if err := a.st.Remove(e); err != nil {
					if first == nil {
						first = err
					}
					continue
				}
				n++
			}
			a.rescan()
			if first != nil {
				a.fail(first)
				return
			}
			a.say("removed %d", n)
		},
	}})
}

// ---- browser ----

type browserView struct {
	root      string // where it opened; h here goes back to the menu
	dir       string
	items     []os.DirEntry
	info      []string // size or item count, per item
	c         cursor
	marks     map[string]bool // selected paths, kept across folders
	showIgn   bool            // show ignored items
	showAdded bool            // show files already in the repo
	hideDot   bool            // hide dotfiles
	z         bool            // z pressed, waiting for a, i or h
	gen       int             // App.gen this listing was made at
	cands     bool            // show only files that could be added
	tracked   bool            // show only tracked files
	only      map[string]bool // with cands or tracked: those files and their folders
	query     string          // after /: filter or search text
	typing    bool            // typing the query
	filter    bool            // / filters the list (else it searches)
}

func (v *browserView) Typing() bool { return v.typing }

// matches reports whether a name has the query in it, any case.
func (v *browserView) matches(name string) bool {
	return strings.Contains(strings.ToLower(name), strings.ToLower(v.query))
}

// find moves the cursor to the next match in direction d (1 or -1),
// starting at the cursor itself when from0 is true.
func (v *browserView) find(d int, from0 bool) {
	n := len(v.items)
	start := v.c.sel + d
	if from0 {
		start = v.c.sel
	}
	for i := 0; i < n; i++ {
		j := ((start+i*d)%n + n) % n
		if v.matches(v.items[j].Name()) {
			v.c.sel = j
			return
		}
	}
}

// typeQuery handles keys while typing after /.
func (v *browserView) typeQuery(a *App, k string) {
	switch {
	case k == "enter":
		v.typing = false
		return
	case k == "esc":
		v.typing, v.query = false, ""
	case k == "backspace":
		if r := []rune(v.query); len(r) > 0 {
			v.query = string(r[:len(r)-1])
		}
	case utf8.RuneCountInString(k) == 1:
		v.query += k
	default:
		return
	}
	if v.typing {
		a.say("/%s", v.query)
	}
	if v.filter {
		v.refresh(a)
	} else if v.query != "" {
		v.find(1, true)
	}
}

func newBrowser(a *App, dir string) *browserView {
	v := (&browserView{root: dir}).defaults(a)
	v.open(a, dir, "")
	return v
}

// defaults sets what the browser shows at start, from the config.
func (v *browserView) defaults(a *App) *browserView {
	c := a.conf()
	v.showAdded, v.showIgn, v.hideDot = c.ShowAdded, c.ShowIgnored, !c.ShowDotfiles
	return v
}

// list reads a folder, folders first, leaving out what is hidden:
// ignored items, added files and dotfiles, as set by za, zi and zh.
func (v *browserView) list(a *App, dir string) ([]os.DirEntry, error) {
	ents, err := os.ReadDir(dir)
	added := a.managed()
	isAdded := func(p string) bool { _, ok := added[p]; return ok }
	holds := func(p string, e os.DirEntry) bool {
		if !e.IsDir() {
			return false
		}
		_, h := dirStyle(added, p)
		return h
	}
	kept := ents[:0]
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if e.Type()&os.ModeSymlink != 0 { // a link shows as what it points to (stow)
			if fi, err := os.Stat(p); err == nil {
				e = fs.FileInfoToDirEntry(fi)
			}
		}
		switch {
		case !v.showIgn && !isAdded(p) && !holds(p, e) && a.st.Ignore.Hides(a.st.IgnoreRel(p), e.IsDir()):
			// ignored, and neither tracked nor holding tracked files
		case !v.showAdded && !e.IsDir() && isAdded(p):
		case !v.showAdded && holds(p, e) && v.nothingIn(a, p):
			// a folder whose files are all added: nothing left to add
		case v.hideDot && strings.HasPrefix(e.Name(), "."):
		case v.only != nil && !v.only[p]:
		default:
			kept = append(kept, e)
		}
	}
	ents = kept
	sort.SliceStable(ents, func(i, j int) bool {
		if ents[i].IsDir() != ents[j].IsDir() {
			return ents[i].IsDir()
		}
		return ents[i].Name() < ents[j].Name()
	})
	return ents, err
}

// nothingIn reports whether dir would list nothing. list only looks into
// folders that hold tracked files, so this stays cheap.
func (v *browserView) nothingIn(a *App, dir string) bool {
	sub, err := v.list(a, dir)
	return err == nil && len(sub) == 0
}

// open shows dir with sel selected. In the same folder, the cursor stays
// on its row if sel is gone.
func (v *browserView) open(a *App, dir, sel string) {
	if v.cands {
		v.only = onlySet(a.cands, v.root)
	}
	if v.tracked {
		v.only = onlySet(a.trackedPaths(), v.root)
	}
	if dir != v.dir {
		v.query = "" // a filter or search is for one folder
	}
	ents, err := v.list(a, dir)
	if err != nil {
		a.fail(err)
		if v.dir != "" {
			return
		}
	}
	if v.filter && v.query != "" {
		kept := ents[:0]
		for _, e := range ents {
			if v.matches(e.Name()) {
				kept = append(kept, e)
			}
		}
		ents = kept
	}
	if dir != v.dir {
		v.c = cursor{}
	}
	v.dir, v.items, v.gen = dir, ents, a.gen
	v.info = make([]string, len(ents))
	for i, e := range ents {
		if e.IsDir() {
			if sub, err := v.list(a, filepath.Join(dir, e.Name())); err == nil {
				v.info[i] = fmt.Sprint(len(sub))
			} else {
				v.info[i] = "?"
			}
		} else if fi, err := e.Info(); err == nil {
			v.info[i] = human(fi.Size())
		}
	}
	for i, e := range ents {
		if e.Name() == sel {
			v.c.sel = i
		}
	}
}

func (v *browserView) style(a *App, m map[string]state.Entry, e os.DirEntry) term.Style {
	p := filepath.Join(v.dir, e.Name())
	ignored := a.st.Ignore.Hides(a.st.IgnoreRel(p), e.IsDir())
	if e.IsDir() {
		st, holds := dirStyle(m, p)
		if ignored && !holds { // grey unless it holds tracked files
			return sDim
		}
		return st
	}
	me, ok := m[p]
	var st term.Style
	switch {
	case !ok && ignored:
		return sDim
	case !ok:
		return term.Plain
	case me.Enc:
		st = sEnc
	case me.Status == state.Same:
		st = sGreen
	default:
		st = sChanged
	}
	st.Bold = false // only folders are bold
	return st
}

// dirStyle colors a folder by the tracked files in it: yellow if one
// changed, magenta if all are encrypted, green if all match, blue if
// none. holds is false for none.
func dirStyle(m map[string]state.Entry, dir string) (st term.Style, holds bool) {
	n, enc, changed := 0, 0, false
	for p, e := range m {
		if !strings.HasPrefix(p, dir+"/") {
			continue
		}
		n++
		if e.Enc {
			enc++
		}
		if e.Status != state.Same && e.Status != state.Locked {
			changed = true
		}
	}
	switch {
	case n == 0:
		return sBlue, false
	case changed:
		return sChanged, true
	case enc == n:
		return sEnc, true
	}
	return sGreen, true
}

func (v *browserView) selected() (os.DirEntry, string) {
	if v.c.sel < len(v.items) {
		e := v.items[v.c.sel]
		return e, filepath.Join(v.dir, e.Name())
	}
	return nil, ""
}

func (v *browserView) dirPath() string {
	if v.dir == "/" {
		return "/"
	}
	return v.dir + "/"
}

func (v *browserView) Draw(a *App, w, h int) []term.Line {
	if v.gen != a.gen {
		v.refresh(a) // files were added, removed or ignored
	}
	lw := leftWidth(w)
	rows := paneRows(h)
	hd := shortDir(a, v.dirPath())
	if len(v.items) == 0 {
		return frame(a, w, h, hd, []term.Line{term.Text(" empty", sDim)}, []term.Line{})
	}
	m := a.managed()
	lines := make([]term.Line, len(v.items))
	for i, e := range v.items {
		st := v.style(a, m, e)
		mark := term.Seg{Text: " ", St: term.Plain}
		if v.marks[filepath.Join(v.dir, e.Name())] {
			mark.St = term.Style{FG: -1, BG: cMark}
		}
		lines[i] = spread(term.Line{mark, {Text: e.Name(), St: st}}, term.Text(v.info[i]+" ", st), lw)
	}
	left := v.c.rows(lines, rows)
	cur, p := v.selected()
	return frame(a, w, h, hd, left, v.preview(a, m, cur, p, rows))
}

// shortDir shows a folder with ~ for home.
func shortDir(a *App, d string) string {
	d = strings.TrimSuffix(d, "/")
	if d == "" {
		return "/"
	}
	return a.st.M.Short(d) + "/"
}

// preview shows a folder listing or the start of a file.
func (v *browserView) preview(a *App, m map[string]state.Entry, cur os.DirEntry, p string, rows int) []term.Line {
	if cur.IsDir() {
		return v.dirPreview(a, m, p, rows)
	}
	return filePreview(p, rows)
}

// dirPreview lists a folder, hiding what v hides.
func (v *browserView) dirPreview(a *App, m map[string]state.Entry, p string, rows int) []term.Line {
	ents, err := v.list(a, p)
	if err != nil {
		return []term.Line{term.Text(err.Error(), sDim)}
	}
	sub := &browserView{dir: p}
	out := []term.Line{} // never nil: nil would drop the right pane
	for i, e := range ents {
		if i >= rows {
			break
		}
		out = append(out, term.Text(" "+e.Name(), sub.style(a, m, e)))
	}
	return out
}

// filePreview shows the start of a file.
func filePreview(p string, rows int) []term.Line {
	out := []term.Line{}
	f, err := os.Open(p)
	if err != nil {
		return []term.Line{term.Text(err.Error(), sDim)}
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]
	if bytes.IndexByte(buf, 0) >= 0 {
		return []term.Line{term.Text("binary", sDim)}
	}
	for i, l := range strings.Split(string(buf), "\n") {
		if i >= rows {
			break
		}
		out = append(out, term.Text(l, term.Plain))
	}
	return out
}

// targets are the selected paths, or the current one. Paths inside
// another target are dropped.
func (v *browserView) targets(cur string) []string {
	if len(v.marks) == 0 {
		if cur == "" {
			return nil
		}
		return []string{cur}
	}
	var all []string
	for p := range v.marks {
		all = append(all, p)
	}
	sort.Strings(all)
	var out []string
	for _, p := range all {
		if len(out) > 0 {
			if _, in := paths.Under(out[len(out)-1], p); in {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

func (v *browserView) Key(a *App, k string) {
	if v.typing {
		v.typeQuery(a, k)
		return
	}
	if v.z {
		v.z = false
		v.toggle(a, k)
		return
	}
	if k == "z" {
		v.z = true
		return
	}
	if v.c.move(k, len(v.items), page(a)) {
		return
	}
	var cur os.DirEntry
	var p string
	if v.c.sel < len(v.items) {
		cur = v.items[v.c.sel]
		p = filepath.Join(v.dir, cur.Name())
	}
	switch k {
	case "/":
		v.typing, v.query = true, ""
		v.filter = a.conf().SearchMode != "search"
		a.say("/")
		v.refresh(a)
	case "n", "N":
		if v.query != "" && !v.filter {
			v.find(map[string]int{"n": 1, "N": -1}[k], false)
		}
	case "esc":
		if v.query != "" { // esc first clears the filter or search
			v.query = ""
			v.refresh(a)
			return
		}
		a.pop()
	case "h", "left", "backspace":
		if v.dir == v.root || v.dir == "/" {
			a.pop()
			return
		}
		v.open(a, filepath.Dir(v.dir), filepath.Base(v.dir))
	case "l", "right", "enter":
		if cur == nil {
			return
		}
		if cur.IsDir() {
			v.open(a, p, "")
		} else if e, ok := a.managed()[p]; ok {
			if _, d := diffable[e.Status]; d {
				a.push(newDiffView(a, e, nil))
			}
		}
	case "~":
		v.open(a, a.st.M.Home, "")
	case " ":
		if cur == nil {
			return
		}
		if v.marks == nil {
			v.marks = map[string]bool{}
		}
		if v.marks[p] {
			delete(v.marks, p)
		} else {
			v.marks[p] = true
		}
		v.c.move("j", len(v.items), page(a))
	case "u":
		v.marks = nil
	case "i":
		if ts := v.targets(p); len(ts) > 0 {
			v.marks = nil
			a.toggleIgnore(ts)
		}
	case "a", "e", "E": // E: into the vault
		ts := v.targets(p)
		if v.cands {
			ts = candsUnder(a.cands, ts) // only the files this view lists
		}
		if len(ts) == 0 {
			return
		}
		add := func(how string) {
			n := 0
			var first error
			for _, t := range ts {
				var c int
				var err error
				if how == "E" {
					c, err = a.st.AddVault(t, a.managed())
				} else {
					c, err = a.st.Add(t, how == "e", a.managed())
				}
				n += c
				if err != nil && first == nil {
					first = err
				}
			}
			v.marks = nil
			a.rescan()
			if first != nil && n == 0 {
				a.fail(first)
				return
			}
			if first != nil {
				a.fail(fmt.Errorf("added %d, then: %v", n, first))
				return
			}
			a.say("added %d", n)
		}
		addEnc := func() { a.unlock(func() { add("e") }) }
		switch k {
		case "e":
			addEnc()
			return
		case "E":
			a.unlock(func() { add("E") })
			return
		}
		plain := func() {
			if s := secrets(a, ts); len(s) > 0 {
				look := "look"
				if len(s) == 1 {
					look = "looks"
				}
				a.push(&confirmView{
					lines: []string{fmt.Sprintf("%d %s secret: %s", len(s), look, strings.Join(s, ", ")), "Add without encryption? e encrypts instead. [y/e/n]"},
					keys: map[string]func(){
						"y": func() { a.pop(); add("a") },
						"e": func() { a.pop(); addEnc() },
					},
				})
				return
			}
			add("a")
		}
		if a.st.VaultLocked() { // know what's in the vault before adding
			a.unlock(plain)
			return
		}
		plain()
	case "d":
		ts := v.targets(p)
		var es []state.Entry
		for _, e := range a.entries {
			for _, t := range ts {
				if e.Local == t || strings.HasPrefix(e.Local, t+"/") {
					es = append(es, e)
					break
				}
			}
		}
		v.marks = nil
		confirmRemove(a, es)
	case "R":
		a.enterSystem()
	}
}

// ---- confirm and input ----

type confirmView struct {
	lines []string
	keys  map[string]func()
}

func (v *confirmView) Draw(a *App, w, h int) []term.Line {
	var body []term.Line
	for i, l := range v.lines {
		st := term.Plain
		if i == 0 {
			st = sBold
		}
		body = append(body, term.Text(" "+l, st))
	}
	return frame(a, w, h, "yurt", body, nil)
}

func (v *confirmView) Key(a *App, k string) {
	if f, ok := v.keys[k]; ok {
		f()
		return
	}
	if k == "n" || k == "h" || k == "esc" {
		a.pop()
	}
}

type inputView struct {
	label     string
	hidden    bool
	text      []rune
	details   []string
	offset    int
	done      func(string)
	alternate func()
}

func (v *inputView) Draw(a *App, w, h int) []term.Line {
	shown := string(v.text)
	if v.hidden {
		shown = ""
	}
	body := []term.Line{{
		{Text: " " + v.label + ": ", St: sBold}, {Text: shown, St: term.Plain}, {Text: "_", St: sDim},
	}}
	rows := paneRows(h) - 1
	v.offset = min(v.offset, max(0, len(v.details)-rows))
	return frame(a, w, h, "yurt", append(body, textLines(v.details[v.offset:min(len(v.details), v.offset+rows)])...), nil)
}

func (v *inputView) Key(a *App, k string) {
	switch {
	case k == "enter":
		v.done(string(v.text))
	case k == "esc":
		a.pop()
	case k == "backspace":
		if len(v.text) > 0 {
			v.text = v.text[:len(v.text)-1]
		}
	case k == "ctrl-u":
		v.text = nil
	case k == "pgup" && len(v.details) > 0:
		v.offset = max(0, v.offset-max(1, page(a)-1))
	case k == "pgdn" && len(v.details) > 0:
		v.offset = min(len(v.details), v.offset+max(1, page(a)-1))
	case k == "ctrl-p" && v.alternate != nil:
		v.alternate()
	case utf8.RuneCountInString(k) == 1:
		v.text = append(v.text, []rune(k)...)
	}
}
