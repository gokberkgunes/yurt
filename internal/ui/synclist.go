package ui

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/config"
	"yurt/internal/state"
)

// syncItem is one file to review. done says how it was settled, "" while
// it waits. A settled file stays listed, so its change can be undone.
type syncItem struct {
	e    state.Entry
	done string
}

// skipped is the done of a file passed over in the diff. It can still be
// settled from the list.
const skipped = "skipped"

func (it syncItem) open() bool { return it.done == "" || it.done == skipped }

// undoStep is what one key press changed: one file, or a selection.
type undoStep struct {
	items []int
	undos []*state.Undo
}

// syncRun is a sync under review, and its list of files by folder. enter
// opens a file's diff over the list; the cursor stays on the file shown.
// While t hides the list, the diffs are shown without it.
type syncRun struct {
	profiles config.Profiles
	items    []syncItem
	locked   int // locked files left out
	groups   []syncGroup
	rows     []syncRow
	c        cursor       // on rows
	marks    map[int]bool // selected items
	undo     []undoStep   // the last change is at the end

	prevKey string // which file the preview is of
	prev    []term.Line
}

func (r *syncRun) cur() *cursor { return &r.c }
func (r *syncRun) marked() int  { return len(r.marks) }

// start opens the list, or finishes if there is nothing to review.
func (r *syncRun) start(a *App) {
	if len(r.items) == 0 {
		r.finish(a)
		return
	}
	r.group(a.st.M.Home)
	if !a.hideList {
		r.goNear(0)
		a.push(r)
	} else {
		r.goTo(0)
		a.push(newDiffView(a, r.items[0].e, r))
	}
}

func (r *syncRun) Hints(a *App) []string {
	if len(r.marks) > 0 {
		return []string{"l: keep local", "r: keep repo", "d: delete missing from repo", "u: unselect"}
	}
	row := r.row()
	var hints []string
	if row.item < 0 {
		fold := "enter: fold"
		if r.groups[row.group].folded {
			fold = "enter: unfold"
		}
		hints = []string{fold}
		if n := len(r.waiting(row.group)); n > 0 {
			hints = append(hints, "space: select all", fmt.Sprintf("l: keep local (%d)", n), fmt.Sprintf("r: keep repo (%d)", n))
		}
	} else if it := r.items[row.item]; !it.open() {
		hints = []string{"h: folder"}
	} else {
		switch it.e.Status {
		case state.Missing:
			hints = []string{"space: select", "r: restore", "R: restore all missing", "d: delete from repo"}
		case state.Merged, state.Conflict:
			hints = []string{"space: select", "enter: diff", "l: keep local", "r: keep repo", "m: merge", "e: edit"}
		default:
			hints = []string{"space: select", "enter: diff", "l: keep local", "r: keep repo", "e: edit"}
		}
	}
	if len(r.undo) > 0 {
		hints = append(hints, "u: undo")
	}
	return append(hints, "t: hide list", "esc: finish")
}

// hide leaves the list for the diff of the file at the cursor, or else of
// the next one that waits.
func (r *syncRun) hide(a *App) {
	row := r.row()
	from := row.item
	if from < 0 {
		from = r.groups[row.group].start
	}
	if row.item < 0 || !r.items[from].open() {
		if !r.toNext(from) && !r.toNext(0) {
			a.say("no file is waiting")
			return
		}
	}
	a.hideList = true
	a.pop()
	a.push(newDiffView(a, r.items[r.row().item].e, r))
}

// show goes from a diff back to the list, hidden or not.
func (r *syncRun) show(a *App) {
	a.pop()
	if a.hideList {
		a.hideList = false
		a.push(r)
	}
}

// itemLine is a file's row: its path under dir, and its state or how it
// was settled.
func (r *syncRun) itemLine(i int, dir string, w int) term.Line {
	it := r.items[i]
	label, st := statusLabel(it.e.Status)
	name := term.Plain
	if it.done != "" {
		label, st = it.done, sDim
	}
	if !it.open() {
		name = sDim
	}
	mark := term.Seg{Text: " ", St: term.Plain}
	if r.marks[i] {
		mark.St = term.Style{BG: cMark}
	}
	rel, _ := filepath.Rel(dir, it.e.Local)
	return labeled(term.Line{mark, {Text: "  ", St: name}}, term.Seg{Text: rel, St: name}, label, st, w)
}

// labeled is a row with a name on the left and a label on the right. A
// long name is cut, so that the label always shows: a folder at the start,
// as its end tells it apart, and a file at the end.
func labeled(l term.Line, name term.Seg, label string, st term.Style, w int) term.Line {
	right := term.Text(" "+label+" ", st)
	if room := w - width(l) - width(right) - 1; term.Width(name.Text) > room {
		room = max(room-1, 0)
		if strings.HasSuffix(name.Text, "/") {
			for term.Width(name.Text) > room {
				_, size := utf8.DecodeRuneInString(name.Text)
				name.Text = name.Text[size:]
			}
			name.Text = "…" + name.Text
		} else {
			name.Text = term.Cut(name.Text, room) + "…"
		}
	}
	return spread(append(l, name), right, w)
}

// folderLine is a folder's row, with how many of its files wait, and
// their state if they share one.
func (r *syncRun) folderLine(a *App, g, w int) term.Line {
	x := r.groups[g]
	waiting := r.waiting(g)
	st, count := sBlue, fmt.Sprint(len(waiting))
	if len(waiting) == 0 {
		st, count = sDim, "done"
	}
	cst := sDim
	if len(waiting) > 0 {
		s := r.items[waiting[0]].e.Status
		if !slices.ContainsFunc(waiting, func(i int) bool { return r.items[i].e.Status != s }) {
			var label string
			label, cst = statusLabel(s)
			count += " " + label
		}
	}
	sign := "- "
	if x.folded {
		sign = "+ "
	}
	mark := term.Seg{Text: " ", St: term.Plain}
	if len(waiting) > 0 && r.allMarked(waiting) {
		mark.St = term.Style{BG: cMark}
	}
	return labeled(term.Line{mark, {Text: sign, St: sDim}}, term.Seg{Text: shortDir(a, x.dir), St: st}, count, cst, w)
}

func (r *syncRun) allMarked(items []int) bool {
	return !slices.ContainsFunc(items, func(i int) bool { return !r.marks[i] })
}

func (r *syncRun) Draw(a *App, w, h int) []term.Line {
	lw, rows := leftWidth(w), paneRows(h)
	lines := make([]term.Line, len(r.rows))
	for i, row := range r.rows {
		if row.item < 0 {
			lines[i] = r.folderLine(a, row.group, lw)
		} else {
			lines[i] = r.itemLine(row.item, r.groups[row.group].dir, lw)
		}
	}
	left := r.c.rows(lines, rows)
	row, right := r.row(), []term.Line{}
	switch {
	case row.item < 0: // the names, also of a folded folder
		x := r.groups[row.group]
		for i := x.start; i < x.end && len(right) < rows; i++ {
			right = append(right, r.itemLine(i, x.dir, w-3-lw))
		}
	case !r.items[row.item].open():
		right = append(right, term.Text(" "+r.items[row.item].done, sDim))
	default:
		if key := fmt.Sprint(row.item, a.gen, w, h); key != r.prevKey {
			r.prevKey = key
			r.prev = entryPreview(a, r.items[row.item].e, w-3-lw, rows)
		}
		right = r.prev
	}
	return frame(a, w, h, "sync", left, right)
}

func (r *syncRun) Key(a *App, k string) {
	if r.c.move(k, len(r.rows), page(a)) {
		return
	}
	row := r.row()
	switch k {
	case "esc":
		if len(r.marks) > 0 {
			r.marks = nil
			return
		}
		a.pop()
		r.finish(a)
	case "h", "left":
		if row.item >= 0 {
			r.goToFolder(row.group)
			return
		}
		a.pop()
		r.finish(a)
	case "enter", "right":
		if row.item < 0 {
			x := &r.groups[row.group]
			x.folded = !x.folded
			r.layout()
			return
		}
		if it := r.items[row.item]; it.open() {
			a.push(newDiffView(a, it.e, r))
		} else {
			a.say("%s. u undoes the last change", it.done)
		}
	case "t":
		r.hide(a)
	case " ":
		r.toggle(row)
		if row.item >= 0 {
			r.c.move("j", len(r.rows), page(a))
		} else if row.group+1 < len(r.groups) {
			r.goToFolder(row.group + 1)
		}
	case "u":
		if len(r.marks) > 0 {
			r.marks = nil
			return
		}
		if !r.stale(a) {
			r.undoLast(a)
		}
	case "l", "r", "d", "R", "m", "e":
		r.settleKey(a, k, row)
	}
}

// toggle selects a file, or every waiting file of a folder.
func (r *syncRun) toggle(row syncRow) {
	items := []int{row.item}
	if row.item < 0 {
		items = r.waiting(row.group)
	} else if !r.items[row.item].open() {
		return
	}
	if r.marks == nil {
		r.marks = map[int]bool{}
	}
	all := r.allMarked(items)
	for _, i := range items {
		if all {
			delete(r.marks, i)
		} else {
			r.marks[i] = true
		}
	}
}

// settleKey settles the selection, else the file or folder at the cursor.
func (r *syncRun) settleKey(a *App, k string, row syncRow) {
	var targets []int
	switch {
	case len(r.marks) > 0:
		targets = slices.Sorted(maps.Keys(r.marks))
	case row.item < 0:
		targets = r.waiting(row.group)
	case r.items[row.item].open():
		targets = []int{row.item}
	}
	if (k == "m" || k == "e") && (len(r.marks) > 0 || row.item < 0) {
		a.fail(errors.New("m and e work on one file"))
		return
	}
	if len(targets) == 0 && k != "R" {
		a.say("already settled. u undoes the last change")
		return
	}
	selected := len(r.marks) > 0
	if r.stale(a) || !r.settle(a, k, targets) || selected {
		return
	}
	if row.item >= 0 {
		if i := r.next(row.item); i >= 0 {
			r.goNear(i)
		}
	} else if row.group+1 < len(r.groups) {
		r.goToFolder(row.group + 1)
	}
}

// diffKey handles a key on the diff of the file under the cursor.
func (r *syncRun) diffKey(a *App, k string) {
	i := r.row().item
	switch k {
	case "h", "esc", "left":
		a.pop()
		if a.hideList {
			r.finish(a)
		}
	case "t":
		r.show(a)
	case "n":
		r.items[i].done = skipped
		r.nextDiff(a, i)
	case "u":
		if r.stale(a) {
			return
		}
		if n := r.undoLast(a); n > 0 {
			a.pop() // the cursor moved to the undone file
			if n == 1 || a.hideList {
				a.push(newDiffView(a, r.items[r.row().item].e, r))
			}
		}
	case "l", "r", "d", "R", "m", "e":
		if !r.stale(a) && r.settle(a, k, []int{i}) {
			r.nextDiff(a, i)
		}
	}
}

// next is the next waiting item from i on, -1 if there is none.
func (r *syncRun) next(i int) int {
	for ; i < len(r.items); i++ {
		if r.items[i].done == "" {
			return i
		}
	}
	return -1
}

// toNext moves the cursor to the next waiting file from item i on, if any.
func (r *syncRun) toNext(i int) bool {
	if i = r.next(i); i < 0 {
		return false
	}
	r.goTo(i)
	return true
}

// nextDiff shows the next waiting file. After the last one it goes back
// to the list or, without one, ends the review.
func (r *syncRun) nextDiff(a *App, i int) {
	a.pop()
	switch {
	case r.toNext(i):
		a.push(newDiffView(a, r.items[r.row().item].e, r))
	case a.hideList:
		r.askFinish(a)
	}
}

// askFinish ends a review without a list, but first offers to undo, or
// the last choice could never be undone.
func (r *syncRun) askFinish(a *App) {
	if len(r.undo) == 0 {
		r.finish(a)
		return
	}
	done := func() { r.finish(a) }
	a.push(&confirmView{
		lines: []string{"All files reviewed.", "enter: finish  u: undo the last change  t: show list"},
		keys: map[string]func(){"enter": done, "esc": done, "h": done, "n": done, "t": func() {
			a.hideList = false
			a.push(r)
		}, "u": func() {
			if r.stale(a) {
				return
			}
			if r.undoLast(a) > 0 {
				a.push(newDiffView(a, r.items[r.row().item].e, r))
			} else {
				r.askFinish(a)
			}
		}},
	})
}

// stale reports that the profiles changed since the scan, and then closes
// the review: its files may no longer belong to this computer.
func (r *syncRun) stale(a *App) bool {
	if a.profilesCurrent(r.profiles) {
		return false
	}
	if v, ok := a.top().(*diffView); ok && v.sync == r {
		a.pop()
	}
	if a.top() == View(r) {
		a.pop()
	}
	return true
}

// choice is what key k does to a file, and the word for it. do is nil if
// the key doesn't apply to it.
func (r *syncRun) choice(a *App, k string, e state.Entry) (word string, do func() error) {
	missing := e.Status == state.Missing
	switch {
	case k == "l" && !missing:
		return "kept local", func() error { return a.st.UseLocal(e) }
	case k == "r" && missing, k == "R" && missing:
		return "restored", func() error { return a.st.UseRepo(e) }
	case k == "r":
		return "kept repo", func() error { return a.st.UseRepo(e) }
	case k == "d" && missing:
		return "deleted from repo", func() error { return a.st.Remove(e) }
	}
	return "", nil
}

// settle does what key k says to the files, as one step to undo. It
// reports false if nothing was settled or something failed.
func (r *syncRun) settle(a *App, k string, targets []int) bool {
	if k == "m" || k == "e" {
		return r.write(a, k, targets[0])
	}
	if k == "R" { // this and every other waiting missing file (a new machine)
		cur := r.row().item // -1 on a folder
		if cur >= 0 && r.items[cur].e.Status != state.Missing {
			return false
		}
		targets = nil
		for i, it := range r.items {
			if it.e.Status == state.Missing && (it.done == "" || i == cur && it.open()) {
				targets = append(targets, i)
			}
		}
	}
	var step undoStep
	var first error
	word, n, failed, left := "", 0, 0, 0
	for _, i := range targets {
		it := &r.items[i]
		w, do := r.choice(a, k, it.e)
		if do == nil {
			left++
			continue
		}
		u, err := a.st.Undoable(it.e, do)
		if u != nil {
			step.items, step.undos = append(step.items, i), append(step.undos, u)
		}
		if err != nil {
			failed++
			if first == nil {
				first = fmt.Errorf("%s: %w", a.st.M.Short(it.e.Local), err)
			}
			continue
		}
		it.done = w
		delete(r.marks, i) // what is left stays selected
		n++
		if word == "" {
			word = w
		} else if word != w {
			word = "synced"
		}
	}
	if len(step.items) > 0 {
		r.undo = append(r.undo, step)
	}
	switch {
	case failed > 0 && n > 0:
		a.fail(fmt.Errorf("%s %d, failed %d: %w", word, n, failed, first))
	case failed > 0:
		a.fail(first)
	case n == 0 && len(targets) > 0 && k == "l":
		a.say("missing locally: r restores, d deletes from repo")
	case n == 0 && k == "d":
		a.say("d is only for files missing locally")
	case left > 0 && k == "l":
		a.say("%s %d, left %d missing locally", word, n, left)
	case left > 0:
		a.say("%s %d, left %d not missing locally", word, n, left)
	case n > 1:
		a.say("%s %d", word, n)
	}
	return n > 0 && failed == 0
}

// write merges or edits one file and writes the result to both sides.
func (r *syncRun) write(a *App, k string, i int) bool {
	e := r.items[i].e
	var data []byte
	var ok bool
	var err error
	word := "edited"
	switch {
	case k == "e" && e.Status != state.Missing:
		data, ok, err = a.edit(e)
	case k == "m" && (e.Status == state.Merged || e.Status == state.Conflict):
		word = "merged"
		data, ok, err = a.merge(e)
	}
	if err != nil {
		a.fail(err)
		return false
	}
	// The profiles may have changed while the editor was open.
	if !ok || r.stale(a) {
		return false
	}
	u, err := a.st.Undoable(e, func() error { return a.st.UseBoth(e, data) })
	if u != nil {
		r.undo = append(r.undo, undoStep{[]int{i}, []*state.Undo{u}})
	}
	if err != nil {
		a.fail(err)
		return false
	}
	r.items[i].done = word
	return true
}

// undoLast undoes the last step, moves to its first file and returns how
// many files it undid. What can't
// be written back stays to be tried again; a file edited since does not,
// as undoing it would lose the edit.
func (r *syncRun) undoLast(a *App) (n int) {
	if len(r.undo) == 0 {
		a.say("nothing to undo")
		return 0
	}
	step := r.undo[len(r.undo)-1]
	r.undo = r.undo[:len(r.undo)-1]
	var retry undoStep
	var undone []int
	var first error
	for j, u := range step.undos {
		err := a.st.Undo(u)
		if err == nil {
			r.items[step.items[j]].done = ""
			undone = append(undone, step.items[j])
			continue
		}
		if first == nil {
			first = fmt.Errorf("%s: %w", a.st.M.Short(u.Entry.Local), err)
		}
		if !errors.Is(err, state.ErrChangedSince) {
			retry.items, retry.undos = append(retry.items, step.items[j]), append(retry.undos, u)
		}
	}
	if len(retry.items) > 0 {
		r.undo = append(r.undo, retry)
	}
	r.prevKey = "" // the preview may be from before the change
	if len(undone) > 0 {
		if top := slices.Min(undone); len(undone) > 1 && !a.hideList {
			r.goNear(top) // don't unfold hundreds of files
		} else {
			r.goTo(top)
		}
	}
	switch {
	case first != nil && len(undone) > 0:
		a.fail(fmt.Errorf("undid %d, then %w", len(undone), first))
	case first != nil:
		a.fail(first)
	case len(undone) == 1:
		a.say("undid %s", a.st.M.Short(r.items[undone[0]].e.Local))
	default:
		a.say("undid %d", len(undone))
	}
	return len(undone)
}

// finish scans again and sums up the review.
func (r *syncRun) finish(a *App) {
	a.finishGitFetch()
	a.rescan()
	a.refreshGit()
	n := 0
	for _, it := range r.items {
		if !it.open() {
			n++
		}
	}
	summary := fmt.Sprintf("synced %d", n)
	held := len(a.gitStatus.conflicts)
	if len(r.items) == 0 {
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
	if r.locked > 0 {
		summary += fmt.Sprintf(", skipped %d locked", r.locked)
	}
	if a.gitFetch != nil {
		summary += ", upstream not checked yet"
	}
	a.reportSync(summary)
}
