// Package diff makes a colored word diff between the repo and local side.
package diff

import (
	"bytes"
	"fmt"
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

type op struct {
	kind Kind
	text string
}

const maxD = 3000

// myers diffs a (repo) against b (local). It returns nil if too different.
func myers(a, b []string) []op {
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

func back(trace [][]int, a, b []string) []op {
	x, y := len(a), len(b)
	var ops []op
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
			ops = append(ops, op{Eq, a[x-1]})
			x--
			y--
		}
		if d > 0 {
			if x == px {
				ops = append(ops, op{Local, b[y-1]})
				y--
			} else {
				ops = append(ops, op{Repo, a[x-1]})
				x--
			}
		}
	}
	for i, j := 0, len(ops)-1; i < j; i, j = i+1, j-1 {
		ops[i], ops[j] = ops[j], ops[i]
	}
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
	for _, l := range walk(repo, local, func(del, ins []string) []Line {
		var out []Line
		for _, r := range block(del, ins) {
			out = append(out, Line{Eq, r})
		}
		return out
	}) {
		rows = append(rows, l.Row)
	}
	return rows
}

// Lines diffs repo against local like Words, but a changed line shows as
// its old version and its new version, with the changed words in each.
func Lines(repo, local string) []Line {
	return walk(repo, local, sides)
}

// lineOps diffs a (repo) against b (local). Too different: all of a
// goes, all of b comes.
func lineOps(a, b []string) []op {
	ops := myers(a, b)
	if ops == nil {
		for _, l := range a {
			ops = append(ops, op{Repo, l})
		}
		for _, l := range b {
			ops = append(ops, op{Local, l})
		}
	}
	return ops
}

// Ops diffs lines a (repo) against b (local): each line is Eq, Repo
// (only in a) or Local (only in b).
func Ops(a, b []string) []Piece {
	ops := lineOps(a, b)
	out := make([]Piece, len(ops))
	for i, o := range ops {
		out[i] = Piece{o.text, o.kind}
	}
	return out
}

// walk diffs lines and hands each block of changed lines to blk.
func walk(repo, local string, blk func(del, ins []string) []Line) []Line {
	ops := lineOps(lines(repo), lines(local))
	// Which ops to show.
	show := make([]bool, len(ops))
	for i, o := range ops {
		if o.kind != Eq {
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
		if ops[i].kind == Eq {
			rows = append(rows, Line{Eq, Row{{ops[i].text, Eq}}})
			i++
			continue
		}
		// A block of changed lines.
		var del, ins []string
		for i < len(ops) && ops[i].kind != Eq {
			if ops[i].kind == Repo {
				del = append(del, ops[i].text)
			} else {
				ins = append(ins, ops[i].text)
			}
			i++
		}
		rows = append(rows, blk(del, ins)...)
	}
	return rows
}

// sides makes the old lines, then the new ones, each with its changed
// words marked.
func sides(del, ins []string) []Line {
	var ops []op
	if len(del) > 0 && len(ins) > 0 {
		ops = myers(words(strings.Join(del, "\n")), words(strings.Join(ins, "\n")))
	}
	if ops == nil { // all new, all gone, or too different
		var out []Line
		for _, l := range del {
			out = append(out, Line{Repo, Row{{l, Repo}}})
		}
		for _, l := range ins {
			out = append(out, Line{Local, Row{{l, Local}}})
		}
		return out
	}
	ops = compact(ops)
	side := func(k Kind) []Line {
		out := []Line{{k, nil}}
		for _, o := range ops {
			if o.kind != Eq && o.kind != k {
				continue
			}
			cur := &out[len(out)-1].Row
			if o.text == "\n" {
				out = append(out, Line{k, nil})
			} else if n := len(*cur); n > 0 && (*cur)[n-1].Kind == o.kind {
				(*cur)[n-1].Text += o.text
			} else {
				*cur = append(*cur, Piece{o.text, o.kind})
			}
		}
		return out
	}
	return append(side(Repo), side(Local)...)
}

func block(del, ins []string) []Row {
	if len(del) == 0 || len(ins) == 0 {
		var rows []Row
		for _, l := range del {
			rows = append(rows, Row{{l, Repo}})
		}
		for _, l := range ins {
			rows = append(rows, Row{{l, Local}})
		}
		return rows
	}
	ops := myers(words(strings.Join(del, "\n")), words(strings.Join(ins, "\n")))
	if ops == nil {
		return append(block(del, nil), block(nil, ins)...)
	}
	ops = compact(ops)
	var rows []Row
	var cur Row
	for _, o := range ops {
		if o.text == "\n" {
			if o.kind == Eq || len(cur) > 0 {
				rows = append(rows, cur)
				cur = nil
			}
			continue
		}
		if n := len(cur); n > 0 && cur[n-1].Kind == o.kind {
			cur[n-1].Text += o.text
		} else {
			cur = append(cur, Piece{o.text, o.kind})
		}
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	return rows
}

// compact joins changes split by equal text that could sit on either side
// of them, as git does: in ".local/etc/ssh" against ".config/ssh", the "/"
// kept may be either one, so "local/etc" goes as one piece. Each stretch
// of changes then shows removed text before added text.
func compact(ops []op) []op {
	var a, b []string
	var da, db []bool
	for _, o := range ops {
		if o.kind != Local {
			a, da = append(a, o.text), append(da, o.kind == Repo)
		}
		if o.kind != Repo {
			b, db = append(b, o.text), append(db, o.kind == Local)
		}
	}
	slide(a, da)
	slide(b, db)
	var out []op
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		for ; i < len(a) && da[i]; i++ {
			out = append(out, op{Repo, a[i]})
		}
		for ; j < len(b) && db[j]; j++ {
			out = append(out, op{Local, b[j]})
		}
		if i < len(a) && j < len(b) {
			out = append(out, op{Eq, a[i]})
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
