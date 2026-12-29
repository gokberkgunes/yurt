package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gokberkgunes/belgi/term"
	"github.com/gokberkgunes/belgi/widget"

	"yurt/internal/paths"
	"yurt/internal/state"
)

// cursor is a selection inside a scrolling list: belgi's, plus n, the
// list length at the last draw, for the counter on the bottom line.
type cursor struct {
	widget.Cursor
	n int
}

// unfocused is set while the terminal has lost focus: no selection bar,
// like lf.
var unfocused bool

// lister is a view with a cursor.
type lister interface{ cur() *cursor }

func (v *menuView) cur() *cursor    { return &v.c }
func (v *homeView) cur() *cursor    { return &v.c }
func (v *listView) cur() *cursor    { return &v.c }
func (v *browserView) cur() *cursor { return &v.c }

// move handles j/k, g/G and the page keys for a list of n items in h rows.
func (c *cursor) move(k string, n, h int) bool { return c.Move(k, n, h) }

// rows highlights the cursor row, preserving the background of marked cells.
func (c *cursor) rows(items []term.Line, h int) []term.Line {
	c.n = len(items)
	start, end := c.Visible(len(items), h)
	var out []term.Line
	for i := start; i < end; i++ {
		l := items[i]
		if i == c.Index && !unfocused {
			l = append(term.Line(nil), l...)
			for j := range l {
				if l[j].St.BG == 0 {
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
	{state.Conflict, "conflict", sRed},
	{state.Merged, "both changed", sYellow},
	{state.LocalChanged, "changed here", sGreen},
	{state.RepoChanged, "repo changed", sRed},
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
func page(a *App) int {
	_, h := a.t.Size()
	return paneRows(h - 1)
}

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
	if v.encryption {
		return a.encryptionHints()
	}
	return []string{"l: diff", "d: remove", "h: back"}
}

func (v *browserView) Hints(a *App) []string {
	if len(v.marks) > 0 {
		return []string{"a: add", "e: encrypt", "E: vault", "d: remove", "p: profile", "i: ignore", "u: unselect", "esc: back"}
	}
	return []string{"space: select", "a: add", "e: encrypt", "E: vault", "d: remove", "p: profile", "i: ignore", "/: find", "z: show/hide", "esc: back"}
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
	if v.skip != nil {
		return []string{"enter: ok", "esc: skip locked files"}
	}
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
	r := rows[v.c.Index]
	if !r.cands && r.status == state.Missing { // no folders left to show
		right := fileRows(a, (&listView{status: r.status}).files(a), true)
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
	root := a.startDir()
	b := &browserView{showAdded: true, only: onlySet(slices.Values(files), root)}
	return frame(a, w, h, "status", left, b.dirPreview(a, root, paneRows(h)))
}

func underAny(path string, roots []string) bool {
	for _, root := range roots {
		if _, in := paths.Under(root, path); in {
			return true
		}
	}
	return false
}

// onlySet is the files and every folder above them, up to root.
func onlySet(files iter.Seq[string], root string) map[string]bool {
	m := map[string]bool{}
	for p := range files {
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
		if v.c.Index >= len(rows) {
			return
		}
		r := rows[v.c.Index]
		switch {
		case r.cands:
			a.push(newBrowser(a, browseCandidates))
		case r.status == state.Locked:
			a.unlock(func() {})
		default:
			a.push(&listView{status: r.status})
		}
	case "s":
		a.sync()
	case "b":
		a.push(newBrowser(a, browseAll))
	case "E":
		a.push(&listView{encryption: true})
	case "R":
		a.enterSystem()
	}
}

// ---- list of files ----

// listView is two screens: the files of one status (from the status page)
// and, with encryption set, the encryption screen. Each method serves both,
// so a change here shows on both screens unless it checks v.encryption.
type listView struct {
	status     state.Status
	encryption bool // the encryption screen; its keys are in enc.go
	c          cursor

	prevKey string      // which file and scan the preview is of
	prev    []term.Line // preview: reading and diffing on every key is slow
}

func (v *listView) files(a *App) []state.Entry {
	var files []state.Entry
	for _, e := range a.entries {
		if v.encryption && e.Enc || !v.encryption && e.Status == v.status {
			files = append(files, e)
		}
	}
	return files
}

func fileRows(a *App, files []state.Entry, showErrors bool) []term.Line {
	lines := make([]term.Line, 0, len(files))
	for _, e := range files {
		l := term.Text(" "+a.st.M.Short(e.Local), term.Plain)
		if showErrors && e.Err != nil {
			l = append(l, term.Seg{Text: "  " + e.Err.Error(), St: sDim})
		}
		lines = append(lines, l)
	}
	return lines
}

func (v *listView) Draw(a *App, w, h int) []term.Line {
	files := v.files(a)
	title, _ := statusLabel(v.status)
	empty, rows := " none", paneRows(h)
	var left []term.Line
	if len(files) > 0 {
		left = v.c.rows(fitAll(fileRows(a, files, !v.encryption), leftWidth(w)), rows)
	}
	right := []term.Line{}
	if v.encryption {
		title, empty = "encryption", " no encrypted files"
		right = encPreview(a, files, v.c.Index)
	} else if len(files) > 0 {
		if key := fmt.Sprint(v.c.Index, a.gen, w, h); key != v.prevKey {
			v.prevKey = key
			v.prev = entryPreview(a, files[v.c.Index], w-3-leftWidth(w), rows)
		}
		right = v.prev
	}
	if len(files) == 0 {
		left = []term.Line{term.Text(empty, sDim)}
	}
	return frame(a, w, h, title, left, right)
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
	files := v.files(a)
	if v.c.move(k, len(files), page(a)) {
		return
	}
	switch k {
	case "h", "esc", "left":
		a.pop()
	case "l", "enter", "right":
		if v.c.Index < len(files) {
			a.openDiff(files[v.c.Index])
		}
	case "d":
		if !v.encryption && v.c.Index < len(files) {
			confirmRemove(a, files[v.c.Index:v.c.Index+1])
		}
	default:
		if v.encryption {
			a.encryptionKey(k)
		}
	}
}

var diffable = map[state.Status]struct{}{
	state.LocalNewer: {}, state.RepoNewer: {}, state.Differ: {},
	state.LocalChanged: {}, state.RepoChanged: {}, state.Merged: {}, state.Conflict: {},
}

func (a *App) openDiff(e state.Entry) {
	if _, ok := diffable[e.Status]; ok {
		a.push(newDiffView(a, e, nil))
	}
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
	before := a.st.Profiles
	a.confirmYes([]string{q}, func() {
		if !a.profilesCurrent(before) {
			return
		}
		n := 0
		var first error
		for _, e := range es {
			if err := a.st.Remove(e); err == nil {
				n++
			} else if first == nil {
				first = err
			}
		}
		a.rescan()
		if first != nil {
			a.fail(first)
			return
		}
		a.say("removed %d", n)
	})
}

// ---- browser ----

type browserKind int

const (
	browseAll browserKind = iota
	browseTracked
	browseCandidates
)

type dirListing struct {
	entries []os.DirEntry
	err     error
}

type browserView struct {
	root      string // where it opened; h here goes back to the menu
	dir       string
	items     []os.DirEntry
	info      []string // size or item count, per item
	listings  map[string]dirListing
	c         cursor
	marks     map[string]bool // selected paths, kept across folders
	showIgn   bool            // show ignored items
	showAdded bool            // show files already in the repo
	hideDot   bool            // hide dotfiles
	z         bool            // z pressed, waiting for a, i or h
	gen       int             // App.gen this listing was made at
	kind      browserKind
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
	start := v.c.Index + n
	if !from0 {
		start += d
	}
	for i := range n {
		j := (start + i*d) % n
		if v.matches(v.items[j].Name()) {
			v.c.Index = j
			return
		}
	}
}

// Paste adds pasted text to the query while typing after /. Otherwise
// it is dropped: pasted text is not a list of commands.
func (v *browserView) Paste(a *App, text string, lossy bool) {
	if !v.typing {
		return
	}
	a.msg, a.msgErr = "", false
	v.query += oneLine(text)
	v.queryChanged(a)
}

// oneLine makes pasted text one line: line breaks and tabs become
// spaces, other control characters go.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, strings.TrimRight(s, "\r\n"))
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
	v.queryChanged(a)
}

// queryChanged shows the query being typed and applies it.
func (v *browserView) queryChanged(a *App) {
	if v.typing {
		a.say("/%s", v.query)
	}
	if v.filter {
		v.refresh(a)
	} else if v.query != "" {
		v.find(1, true)
	}
}

func newBrowser(a *App, kind browserKind) *browserView {
	v := (&browserView{root: a.startDir(), kind: kind}).defaults(a)
	v.open(a, v.root, "")
	return v
}

// defaults sets what the browser shows at start, from the config.
func (v *browserView) defaults(a *App) *browserView {
	c := a.conf()
	v.showAdded, v.showIgn, v.hideDot = c.ShowAdded || v.kind == browseTracked, c.ShowIgnored, !c.ShowDotfiles
	return v
}

// list reads a folder, folders first, leaving out what is hidden:
// ignored items, added files and dotfiles, as set by za, zi and zh.
func (v *browserView) list(a *App, dir string) dirListing {
	if listing, ok := v.listings[dir]; ok {
		return listing
	}
	ents, err := os.ReadDir(dir)
	added := a.managed()
	kept := ents[:0]
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if a.st.System && p == a.st.M.Home {
			continue
		}
		if (v.only != nil && !v.only[p]) || (v.hideDot && strings.HasPrefix(e.Name(), ".")) {
			continue
		}
		if e.Type()&os.ModeSymlink != 0 { // a link shows as what it points to (stow)
			if fi, err := os.Stat(p); err == nil {
				e = fs.FileInfoToDirEntry(fi)
			}
		}
		_, tracked := added[p]
		holds := false
		if e.IsDir() {
			_, holds = dirStyle(added, p)
		}
		if !v.showIgn && !tracked && !holds && a.st.Ignore.Hides(a.st.IgnoreRel(p), e.IsDir()) {
			continue
		}
		if !v.showAdded && !e.IsDir() && tracked {
			continue
		}
		if !v.showAdded && holds {
			if sub := v.list(a, p); sub.err == nil && len(sub.entries) == 0 {
				continue
			}
		}
		kept = append(kept, e)
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].IsDir() && !kept[j].IsDir() })
	listing := dirListing{kept, err}
	if v.listings != nil {
		v.listings[dir] = listing
	}
	return listing
}

// open shows dir with sel selected. In the same folder, the cursor stays
// on its row if sel is gone.
func (v *browserView) open(a *App, dir, sel string) {
	switch v.kind {
	case browseCandidates:
		v.only = onlySet(slices.Values(a.cands), v.root)
	case browseTracked:
		v.only = onlySet(maps.Keys(a.managed()), v.root)
	}
	if dir != v.dir {
		v.query = "" // a filter or search is for one folder
	}
	v.listings = make(map[string]dirListing)
	listing := v.list(a, dir)
	if listing.err != nil {
		a.fail(listing.err)
		if v.dir != "" {
			return
		}
	}
	ents := listing.entries
	if v.filter && v.query != "" {
		ents = slices.DeleteFunc(slices.Clone(ents), func(e os.DirEntry) bool { return !v.matches(e.Name()) })
	}
	if dir != v.dir {
		v.c = cursor{}
	}
	v.dir, v.items, v.gen = dir, ents, a.gen
	v.info = make([]string, len(ents))
	for i, e := range ents {
		if e.Name() == sel {
			v.c.Index = i
		}
		if e.IsDir() {
			if sub := v.list(a, filepath.Join(dir, e.Name())); sub.err == nil {
				v.info[i] = fmt.Sprint(len(sub.entries))
			} else {
				v.info[i] = "?"
			}
		} else if fi, err := e.Info(); err == nil {
			v.info[i] = human(fi.Size())
		}
	}
}

func entryStyle(a *App, p string, e os.DirEntry) term.Style {
	m := a.managed()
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
	style := sBlue
	for p, e := range m {
		if !strings.HasPrefix(p, dir+"/") {
			continue
		}
		switch {
		case e.Status != state.Same && e.Status != state.Locked:
			return sChanged, true
		case !e.Enc:
			style = sGreen
		case style == sBlue:
			style = sEnc
		}
	}
	return style, style != sBlue
}

func (v *browserView) selected() (os.DirEntry, string) {
	if v.c.Index < len(v.items) {
		e := v.items[v.c.Index]
		return e, filepath.Join(v.dir, e.Name())
	}
	return nil, ""
}

func (v *browserView) Draw(a *App, w, h int) []term.Line {
	if v.gen != a.gen {
		v.refresh(a) // files were added, removed or ignored
	}
	lw := leftWidth(w)
	rows := paneRows(h)
	hd := shortDir(a, v.dir)
	if len(v.items) == 0 {
		return frame(a, w, h, hd, []term.Line{term.Text(" empty", sDim)}, []term.Line{})
	}
	lines := make([]term.Line, len(v.items))
	for i, e := range v.items {
		p := filepath.Join(v.dir, e.Name())
		st := entryStyle(a, p, e)
		mark := term.Seg{Text: " ", St: term.Plain}
		if v.marks[p] {
			mark.St = term.Style{BG: cMark}
		}
		lines[i] = spread(term.Line{mark, {Text: e.Name(), St: st}}, term.Text(v.info[i]+" ", st), lw)
	}
	left := v.c.rows(lines, rows)
	cur, p := v.selected()
	if cur.IsDir() {
		return frame(a, w, h, hd, left, v.dirPreview(a, p, rows))
	}
	return frame(a, w, h, hd, left, filePreview(p, rows))
}

// shortDir shows a folder with ~ for home.
func shortDir(a *App, d string) string {
	if d == "" || d == "/" {
		return "/"
	}
	return strings.TrimSuffix(a.st.M.Short(d), "/") + "/"
}

// dirPreview lists a folder, hiding what v hides.
func (v *browserView) dirPreview(a *App, p string, rows int) []term.Line {
	listing := v.list(a, p)
	if listing.err != nil {
		return []term.Line{term.Text(listing.err.Error(), sDim)}
	}
	out := []term.Line{} // never nil: nil would drop the right pane
	for _, e := range listing.entries[:min(rows, len(listing.entries))] {
		out = append(out, term.Text(" "+e.Name(), entryStyle(a, filepath.Join(p, e.Name()), e)))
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
	buf, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	if bytes.IndexByte(buf, 0) >= 0 {
		return []term.Line{term.Text("binary", sDim)}
	}
	lines := strings.Split(string(buf), "\n")
	for _, l := range lines[:min(rows, len(lines))] {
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
	var out []string
	for _, p := range slices.Sorted(maps.Keys(v.marks)) {
		if len(out) > 0 {
			if _, in := paths.Under(out[len(out)-1], p); in {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

func (v *browserView) addSelection(a *App, targets []string, mode state.AddMode) {
	if v.kind == browseCandidates {
		targets = slices.DeleteFunc(slices.Clone(a.cands), func(file string) bool { return !underAny(file, targets) })
	}
	if len(targets) == 0 {
		return
	}
	run := func() {
		before := a.st.Profiles
		if !a.profilesCurrent(before) {
			return
		}
		plan := a.st.PlanAdd(targets, a.managed())
		add := func(mode state.AddMode) {
			if !a.profilesCurrent(before) {
				return
			}
			n, err := a.st.ApplyAdd(plan, mode, a.managed())
			v.marks = nil
			a.rescan()
			switch {
			case err != nil && n == 0:
				a.fail(err)
			case err != nil:
				a.fail(fmt.Errorf("added %d, then: %v", n, err))
			default:
				a.say("added %d", n)
			}
		}
		if mode == state.AddPlain {
			if sensitive := plan.ReviewSecrets(); len(sensitive) > 0 {
				for i, path := range sensitive {
					sensitive[i] = a.st.M.Short(path)
				}
				look := "look"
				if len(sensitive) == 1 {
					look = "looks"
				}
				a.push(&confirmView{
					lines: []string{fmt.Sprintf("%d %s secret: %s", len(sensitive), look, strings.Join(sensitive, ", ")), "Add without encryption? e encrypts instead. [y/e/n]"},
					keys: map[string]func(){
						"y": func() { add(state.AddPlain) },
						"e": func() { a.unlock(func() { add(state.AddEncrypted) }) },
					},
				})
				return
			}
		}
		add(mode)
	}
	if mode != state.AddPlain || a.st.VaultLocked() {
		a.unlock(run)
		return
	}
	run()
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
	cur, p := v.selected()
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
			a.openDiff(e)
		}
	case "~":
		if !a.st.System {
			v.open(a, a.st.M.Home, "")
		}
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
	case "p":
		a.assignProfiles(v.targets(p))
	case "i":
		if ts := v.targets(p); len(ts) > 0 {
			v.marks = nil
			a.toggleIgnore(ts)
		}
	case "a", "e", "E":
		mode := map[string]state.AddMode{"a": state.AddPlain, "e": state.AddEncrypted, "E": state.AddToVault}[k]
		v.addSelection(a, v.targets(p), mode)
	case "d":
		ts := v.targets(p)
		var es []state.Entry
		for _, e := range a.entries {
			if underAny(e.Local, ts) {
				es = append(es, e)
			}
		}
		v.marks = nil
		confirmRemove(a, es)
	case "R":
		old := a.st.System
		a.enterSystem()
		if old != a.st.System {
			*v = *newBrowser(a, v.kind)
		}
	}
}

// ---- confirm and input ----

type confirmView struct {
	lines []string
	keys  map[string]func()
}

func (a *App) confirmYes(lines []string, yes func()) {
	a.push(&confirmView{lines: lines, keys: map[string]func(){"y": yes}})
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
		a.pop()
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
	ed        widget.Editor
	refused   string // why enter is refused until ctrl-u, "" if it isn't
	cursorCol int    // where Draw put the text cursor, -1 for nowhere
	details   []string
	offset    int
	blankHint string // trim input and keep the prompt open on blank submission
	done      func(string)
	alternate func()
	skip      func() // esc runs it; nil only closes the prompt
}

func (v *inputView) Draw(a *App, w, h int) []term.Line {
	label := term.Line{{Text: " " + v.label + ": ", St: sBold}}
	room := w - 2 - width(label) // inside the frame's borders
	var field term.Line
	col := 0
	if !v.hidden { // a hidden prompt never lays out its text, not even its length
		field, col = v.ed.Line(room)
	}
	v.cursorCol = -1
	if room > 0 && h >= 3 && w >= 6 { // frame draws nothing smaller
		v.cursorCol = 1 + width(label) + col
	}
	body := []term.Line{append(label, field...)}
	rows := paneRows(h) - 1
	v.offset = min(v.offset, max(0, len(v.details)-rows))
	return frame(a, w, h, "yurt", append(body, textLines(v.details[v.offset:min(len(v.details), v.offset+rows)])...), nil)
}

// TextCursor is where the terminal's cursor goes: on the first row
// inside the frame, after the text before the cursor.
func (v *inputView) TextCursor() (row, col int, ok bool) {
	return 1, v.cursorCol, v.cursorCol >= 0
}

// Paste types pasted text. A copied line often ends in a line break,
// which would otherwise become a space at the end of a passphrase.
// A paste belgi marks lossy may be incomplete (bytes that were not UTF-8,
// text past 64 KiB, or a handoff in the middle of it): it is refused, and
// so is a hidden paste that had to be changed: tabs, inner line breaks,
// control characters. A passphrase must be exactly what was copied.
func (v *inputView) Paste(a *App, text string, lossy bool) {
	a.msg, a.msgErr = "", false
	exact := v.ed.Paste(strings.TrimRight(text, "\r\n"))
	switch {
	case lossy:
		v.refuse(a, "the paste may be incomplete")
	case !exact && v.hidden:
		v.refuse(a, "the paste has tabs, line breaks or control characters")
	}
}

// Invalid is called when the terminal sends input that isn't text: bytes
// that are not UTF-8, NUL or a C1 control. It is not typed, so the text
// is not what was meant.
func (v *inputView) Invalid(a *App) {
	v.refuse(a, "the terminal sent something that can't be typed here")
}

func (v *inputView) refuse(a *App, why string) {
	v.refused = why
	a.fail(errors.New(why + ". ctrl-u clears the line"))
}

func (v *inputView) Key(a *App, k string) {
	switch {
	case k == "enter" && v.refused != "":
		a.fail(errors.New(v.refused + ". ctrl-u clears the line"))
	case k == "enter":
		text := v.ed.Text()
		if v.blankHint != "" {
			text = strings.TrimSpace(text)
			if text == "" {
				a.say("%s", v.blankHint)
				return
			}
		}
		a.pop()
		v.done(text)
	case k == "esc":
		a.pop()
		if v.skip != nil {
			v.skip()
		}
	case k == "pgup" && len(v.details) > 0:
		v.offset = max(0, v.offset-max(1, page(a)-1))
	case k == "pgdn" && len(v.details) > 0:
		v.offset = min(len(v.details), v.offset+max(1, page(a)-1))
	case k == "ctrl-p" && v.alternate != nil:
		a.pop()
		v.alternate()
	case k == "ctrl-u":
		v.refused = ""
		v.ed.Key(k)
	default:
		// Typing, and left, right, ctrl-u, ctrl-w and the like. A single
		// character the editor won't take is text that would be lost:
		// refuse it. Other keys it doesn't use (up, tab) are ignored.
		if !v.ed.Key(k) && utf8.RuneCountInString(k) == 1 {
			v.refuse(a, "a typed character can't be part of the text")
		}
	}
}
