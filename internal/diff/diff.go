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

// Words diffs repo against local. Unchanged lines far from changes are
// replaced by a Gap row.
func Words(repo, local string) []Row {
	a, b := lines(repo), lines(local)
	ops := myers(a, b)
	if ops == nil {
		ops = nil
		for _, l := range a {
			ops = append(ops, op{Repo, l})
		}
		for _, l := range b {
			ops = append(ops, op{Local, l})
		}
	}
	// Which ops to show.
	show := make([]bool, len(ops))
	for i, o := range ops {
		if o.kind != Eq {
			for j := max(0, i-context); j <= min(len(ops)-1, i+context); j++ {
				show[j] = true
			}
		}
	}
	var rows []Row
	for i := 0; i < len(ops); {
		if !show[i] {
			n := 0
			for ; i < len(ops) && !show[i]; i++ {
				n++
			}
			rows = append(rows, Row{{fmt.Sprintf("@@ %d unchanged lines @@", n), Gap}})
			continue
		}
		if ops[i].kind == Eq {
			rows = append(rows, Row{{ops[i].text, Eq}})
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
		rows = append(rows, block(del, ins)...)
	}
	return rows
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
