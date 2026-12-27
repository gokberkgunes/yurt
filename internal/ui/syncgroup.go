package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"yurt/internal/paths"
)

// syncGroup is a folder in the sync list and the items under it.
type syncGroup struct {
	dir        string // absolute
	start, end int    // its part of syncRun.items
	folded     bool
}

// syncRow is one row of the list: a file, or a folder when item is -1.
type syncRow struct{ group, item int }

// groupDirs gives each file a broad folder to be listed under: one per
// program, such as ~/.config/nvim or ~/.local/share/raf, however deep the
// file is. A folder with a single file isn't worth a row, so the file goes
// to the folder above.
func groupDirs(files []string, home string) []string {
	dirs := make([][]string, len(files)) // folder names below the root
	roots := make([]string, len(files))
	at := func(i int) string { return filepath.Join(append([]string{roots[i]}, dirs[i]...)...) }
	for i, f := range files {
		roots[i] = "/"
		rel, ok := paths.Under(home, f)
		if ok {
			roots[i] = home
		} else {
			rel = strings.TrimPrefix(f, "/")
		}
		parts := strings.Split(rel, "/")
		parts = parts[:len(parts)-1]
		depth := 1
		if len(parts) > 0 {
			switch {
			case ok && parts[0] == ".local":
				depth = 3
			case !ok || parts[0] == ".config" || parts[0] == ".cache":
				depth = 2
			}
		}
		dirs[i] = parts[:min(depth, len(parts))]
	}
	for depth := 3; depth > 0; depth-- {
		count := map[string]int{}
		for i := range files {
			count[at(i)]++
		}
		for i := range files {
			if len(dirs[i]) == depth && count[at(i)] == 1 {
				dirs[i] = dirs[i][:depth-1]
			}
		}
	}
	out := make([]string, len(files))
	for i := range files {
		out[i] = at(i)
	}
	splitDirs(files, out)
	return out
}

// bigFolder is how many files a folder of the sync list may have before
// it is split by subfolder, and starts folded.
const bigFolder = 10

// splitDirs moves files to the subfolders of their folder where that says
// more: when the folder is big, or when all its files are in one subfolder.
// A subfolder needs two files to get a row.
func splitDirs(files, dirs []string) {
	for moved := true; moved; {
		moved = false
		size, subSize := map[string]int{}, map[string]int{}
		subs := make([]string, len(files))
		for i, f := range files {
			size[dirs[i]]++
			rel, _ := filepath.Rel(dirs[i], f)
			if name, _, ok := strings.Cut(rel, "/"); ok {
				subs[i] = filepath.Join(dirs[i], name)
				subSize[subs[i]]++
			}
		}
		for i := range files {
			n := subSize[subs[i]] // 0 for a file directly in its folder
			if n >= 2 && (size[dirs[i]] > bigFolder || n == size[dirs[i]]) {
				dirs[i], moved = subs[i], true
			}
		}
	}
}

// group sorts the items under their folders. The biggest folders come
// last, so hundreds of files in one don't hide a change elsewhere.
func (r *syncRun) group(home string) {
	files := make([]string, len(r.items))
	for i, it := range r.items {
		files[i] = it.e.Local
	}
	dir, size := map[string]string{}, map[string]int{}
	for i, d := range groupDirs(files, home) {
		dir[files[i]] = d
		size[d]++
	}
	slices.SortStableFunc(r.items, func(x, y syncItem) int {
		dx, dy := dir[x.e.Local], dir[y.e.Local]
		return cmp.Or(cmp.Compare(size[dx], size[dy]), cmp.Compare(dx, dy), cmp.Compare(x.e.Local, y.e.Local))
	})
	r.groups = nil
	for i, it := range r.items {
		d := dir[it.e.Local]
		if n := len(r.groups); n == 0 || r.groups[n-1].dir != d {
			r.groups = append(r.groups, syncGroup{dir: d, start: i})
		}
		r.groups[len(r.groups)-1].end = i + 1
	}
	for g := range r.groups {
		x := &r.groups[g]
		x.folded = x.end-x.start > bigFolder
	}
	r.layout()
}

// layout lists the rows to show: each folder, then its files unless folded.
func (r *syncRun) layout() {
	r.rows = nil
	for g, x := range r.groups {
		r.rows = append(r.rows, syncRow{g, -1})
		for i := x.start; i < x.end && !x.folded; i++ {
			r.rows = append(r.rows, syncRow{g, i})
		}
	}
}

// row is the row under the cursor.
func (r *syncRun) row() syncRow { return r.rows[r.c.Index] }

// goTo moves the cursor to an item, unfolding its folder.
func (r *syncRun) goTo(item int) {
	for g := range r.groups {
		if x := &r.groups[g]; x.folded && x.start <= item && item < x.end {
			x.folded = false
			r.layout()
		}
	}
	r.c.Index = slices.IndexFunc(r.rows, func(w syncRow) bool { return w.item == item })
}

// goNear moves the cursor to an item, or to its folder if that is folded.
func (r *syncRun) goNear(item int) {
	g := slices.IndexFunc(r.groups, func(x syncGroup) bool { return item < x.end })
	if r.groups[g].folded {
		r.goToFolder(g)
	} else {
		r.goTo(item)
	}
}

// goToFolder moves the cursor to a folder's row.
func (r *syncRun) goToFolder(g int) {
	r.c.Index = slices.Index(r.rows, syncRow{g, -1})
}

// waiting lists the items of a folder that can still be settled.
func (r *syncRun) waiting(g int) (out []int) {
	for i := r.groups[g].start; i < r.groups[g].end; i++ {
		if r.items[i].open() {
			out = append(out, i)
		}
	}
	return out
}
