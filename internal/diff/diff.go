// Package diff makes a colored word diff between the repo and local side.
package diff

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Kind of a piece of text.
type Kind int

const (
	Eq    Kind = iota // on both sides
	Local             // only local
	Repo              // only repo
	Gap               // skipped unchanged lines
)

// Piece of a row.
type Piece struct {
	Text string
	Kind Kind
}

// Row is one output line.
type Row []Piece

const maxD = 3000

// myers diffs a (repo) against b (local). It returns nil if too different.
func myers(a, b []string) []Piece {
	n, m := len(a), len(b)
	max := n + m
	off := max + 1
	v := make([]int, 2*max+3)
	var trace [][]int
	for d := 0; d <= max; d++ {
		if d > maxD {
			return nil
		}
		trace = append(trace, append([]int(nil), v[off-d-1:off+d+2]...))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				return back(trace, a, b)
			}
		}
	}
	return nil
}

func back(trace [][]int, a, b []string) []Piece {
	x, y := len(a), len(b)
	var ops []Piece
	for d := len(trace) - 1; d >= 0; d-- {
		v := trace[d]
		at := func(k int) int { return v[k+d+1] }
		k := x - y
		var pk int
		if k == -d || (k != d && at(k-1) < at(k+1)) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		px := at(pk)
		py := px - pk
		for x > px && y > py {
			ops = append(ops, Piece{a[x-1], Eq})
			x--
			y--
		}
		if d > 0 {
			if x == px {
				ops = append(ops, Piece{b[y-1], Local})
				y--
			} else {
				ops = append(ops, Piece{a[x-1], Repo})
				x--
			}
		}
	}
	slices.Reverse(ops)
	return ops
}

func lines(s string) []string {
	if s == "" {
		return nil
	}
	l := strings.Split(s, "\n")
	if l[len(l)-1] == "" {
		l = l[:len(l)-1]
	}
	return l
}

func words(s string) []string {
	var out []string
	rs := []rune(s)
	cls := func(r rune) int {
		switch {
		case r == '\n':
			return 0
		case unicode.IsSpace(r):
			return 1
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			return 2
		}
		return 3
	}
	for i := 0; i < len(rs); {
		c := cls(rs[i])
		j := i + 1
		if c == 1 || c == 2 {
			for j < len(rs) && cls(rs[j]) == c {
				j++
			}
		}
		out = append(out, string(rs[i:j]))
		i = j
	}
	return out
}

// Binary reports whether data looks binary.
func Binary(b []byte) bool { return bytes.IndexByte(b, 0) >= 0 }

const context = 3

// Line is one row of a line diff, with its side: Repo (old), Local (new),
// Eq (both) or Gap.
type Line struct {
	Kind Kind
	Row  Row
}

// Words diffs repo against local, one row per line with changed words
// colored in place. Unchanged lines far from changes are replaced by a Gap
// row.
func Words(repo, local string) []Row {
	var rows []Row
	for _, l := range walk(repo, local, mixed) {
		rows = append(rows, l.Row)
	}
	return rows
}

// Lines diffs repo against local like Words, but a changed line shows as
// its old version and its new version, with the changed words in each.
func Lines(repo, local string) []Line {
	return walk(repo, local, sides)
}

// Ops diffs lines a (repo) against b (local): each line is Eq, Repo
// (only in a) or Local (only in b). Too different: all of a goes, all of
// b comes.
func Ops(a, b []string) []Piece {
	ops := myers(a, b)
	if ops == nil {
		for _, l := range a {
			ops = append(ops, Piece{l, Repo})
		}
		for _, l := range b {
			ops = append(ops, Piece{l, Local})
		}
	}
	return ops
}

// walk diffs lines, then renders the word changes in each changed block.
func walk(repo, local string, render func([]Piece) []Line) []Line {
	ops := Ops(lines(repo), lines(local))
	// Which ops to show.
	show := make([]bool, len(ops))
	for i, o := range ops {
		if o.Kind != Eq {
			for j := max(0, i-context); j <= min(len(ops)-1, i+context); j++ {
				show[j] = true
			}
		}
	}
	var rows []Line
	for i := 0; i < len(ops); {
		if !show[i] {
			n := 0
			for ; i < len(ops) && !show[i]; i++ {
				n++
			}
			rows = append(rows, Line{Gap, Row{{fmt.Sprintf("@@ %d unchanged lines @@", n), Gap}}})
			continue
		}
		if ops[i].Kind == Eq {
			rows = append(rows, Line{Eq, Row{{ops[i].Text, Eq}}})
			i++
			continue
		}
		// A block of changed lines.
		var del, ins []string
		for i < len(ops) && ops[i].Kind != Eq {
			if ops[i].Kind == Repo {
				del = append(del, ops[i].Text)
			} else {
				ins = append(ins, ops[i].Text)
			}
			i++
		}
		rows = append(rows, changedLines(del, ins, render)...)
	}
	return rows
}

// changedLines aligns words in a changed block and falls back to whole lines.
func changedLines(del, ins []string, render func([]Piece) []Line) []Line {
	if len(del) > 0 && len(ins) > 0 {
		ops := myers(words(strings.Join(del, "\n")), words(strings.Join(ins, "\n")))
		if ops != nil {
			return render(compact(ops))
		}
	}
	var out []Line
	for _, l := range del {
		out = append(out, Line{Repo, Row{{l, Repo}}})
	}
	for _, l := range ins {
		out = append(out, Line{Local, Row{{l, Local}}})
	}
	return out
}

// sides makes the old lines, then the new ones, each with its changed
// words marked.
func sides(ops []Piece) []Line {
	side := func(k Kind) []Line {
		out := []Line{{k, nil}}
		for _, o := range ops {
			if o.Kind != Eq && o.Kind != k {
				continue
			}
			if o.Text == "\n" {
				out = append(out, Line{k, nil})
			} else {
				cur := &out[len(out)-1].Row
				*cur = appendPiece(*cur, o)
			}
		}
		return out
	}
	return append(side(Repo), side(Local)...)
}

// mixed puts removed and added words on the same lines.
func mixed(ops []Piece) []Line {
	var rows []Line
	var cur Row
	for _, o := range ops {
		if o.Text == "\n" {
			if o.Kind == Eq || len(cur) > 0 {
				rows = append(rows, Line{Eq, cur})
				cur = nil
			}
			continue
		}
		cur = appendPiece(cur, o)
	}
	if len(cur) > 0 {
		rows = append(rows, Line{Eq, cur})
	}
	return rows
}

func appendPiece(row Row, o Piece) Row {
	if n := len(row); n > 0 && row[n-1].Kind == o.Kind {
		row[n-1].Text += o.Text
		return row
	}
	return append(row, o)
}

// compact joins changes split by equal text that could sit on either side
// of them, as git does: in ".local/etc/ssh" against ".config/ssh", the "/"
// kept may be either one, so "local/etc" goes as one piece. Each stretch
// of changes then shows removed text before added text.
func compact(ops []Piece) []Piece {
	var a, b []string
	var da, db []bool
	for _, o := range ops {
		if o.Kind != Local {
			a, da = append(a, o.Text), append(da, o.Kind == Repo)
		}
		if o.Kind != Repo {
			b, db = append(b, o.Text), append(db, o.Kind == Local)
		}
	}
	slide(a, da)
	slide(b, db)
	var out []Piece
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		for ; i < len(a) && da[i]; i++ {
			out = append(out, Piece{a[i], Repo})
		}
		for ; j < len(b) && db[j]; j++ {
			out = append(out, Piece{b[j], Local})
		}
		if i < len(a) && j < len(b) {
			out = append(out, Piece{a[i], Eq})
			i++
			j++
		}
	}
	return out
}

// slide moves each run of changed tokens over equal tokens when that makes
// it touch the run before or after it. The tokens it moves over are the
// same text, so the other side still lines up.
func slide(t []string, ch []bool) {
	n := len(t)
	// Moving runs up, onto the run before.
	prev := -1 // last changed token
	for s := 0; s < n; {
		if !ch[s] {
			s++
			continue
		}
		e := s
		for e < n && ch[e] {
			e++
		}
		k := 0
		for s-k-1 > prev && t[s-k-1] == t[e-k-1] && t[s-k-1] != "\n" {
			k++
		}
		if prev >= 0 && s-k-1 == prev {
			move(ch, s, e, -k)
			prev = e - k - 1
		} else {
			prev = e - 1
		}
		s = e
	}
	// Moving runs down, onto the run after.
	next := n
	for e := n; e > 0; {
		if !ch[e-1] {
			e--
			continue
		}
		s := e
		for s > 0 && ch[s-1] {
			s--
		}
		k := 0
		for e+k < next && t[e+k] == t[s+k] && t[e+k] != "\n" {
			k++
		}
		if next < n && e+k == next {
			move(ch, s, e, k)
			next = s + k
		} else {
			next = s
		}
		e = s
	}
}

// move shifts the changed run ch[s:e] by k tokens.
func move(ch []bool, s, e, k int) {
	for i := s; i < e; i++ {
		ch[i] = false
	}
	for i := s + k; i < e+k; i++ {
		ch[i] = true
	}
}
