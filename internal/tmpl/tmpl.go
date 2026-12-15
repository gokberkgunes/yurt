// Package tmpl lets one repo file hold lines for one computer only.
//
// Block: a "#yurt dell" line starts dell's lines, "#yurt desk" desk's in
// the same choice, "#yurt *" those of every computer without its own, and
// "#yurt" ends the choice. Line: a line that ends in " #yurt dell" is only
// dell's; tagged lines one after another make one choice.
//
// Render gives a computer its lines. Fold puts a computer's edited file
// back: changed lines stay where they were, desk's lines stay as they are.
package tmpl

import (
	"bytes"
	"errors"
	"strings"

	"yurt/internal/config"
	"yurt/internal/diff"
)

const mark = "#yurt"

type kind int

const (
	text   kind = iota // everyone's
	marker             // a block's #yurt line
	inside             // a line inside a block
	tagged             // a line with a tag at its end
)

type line struct {
	text  string // as in the file
	body  string // what a computer gets
	tag   string // tagged: the spaces and tag after the body, without \r
	kind  kind
	names []string // marker and tagged: the computers named
	group int      // the choice it belongs to; -1: none
	alt   int      // inside: index of its block's start line
	show  bool     // this computer gets it
}

type file struct {
	lines []line
	last  []int // per choice: its last line (block: the end line; -1 if it runs to the end)
	nl    bool  // ends in a newline
	marks bool  // has a #yurt line or tag
}

var (
	errMarks = errors.New("#yurt lines go in the repo file")
	errFit   = errors.New("change doesn't fit the #yurt lines: edit the repo file")
)

// maybe is a cheap first look: no "#yurt", or binary, is no template.
func maybe(b []byte) bool {
	return bytes.Contains(b, []byte(mark)) && bytes.IndexByte(b, 0) < 0
}

// Has reports whether b holds lines for one computer only.
func Has(b []byte, mode string) bool {
	return maybe(b) && parse(string(b), "", mode).marks
}

// Render is the text computer gets from a repo file. mode is block, line
// or both.
func Render(src []byte, computer, mode string, profiles ...string) []byte {
	if !maybe(src) {
		return src
	}
	f := parse(string(src), computer, mode, profiles...)
	if !f.marks {
		return src
	}
	return []byte(f.render())
}

// Fold puts computer's edited text back into the repo file. A local file
// with #yurt lines becomes the repo file, unless the repo file has some
// already. The result always renders back to local.
func Fold(src, local []byte, computer, mode string, profiles ...string) ([]byte, error) {
	if Has(local, mode) {
		if Has(src, mode) {
			return nil, errMarks
		}
		return local, nil
	}
	if !maybe(src) {
		return local, nil
	}
	f := parse(string(src), computer, mode, profiles...)
	if !f.marks {
		return local, nil
	}
	out := []byte(f.fold(string(local)))
	if !bytes.Equal(Render(out, computer, mode, profiles...), local) {
		return nil, errFit
	}
	return out, nil
}

func split(s string) (ls []string, nl bool) {
	if s == "" {
		return nil, false
	}
	ls = strings.Split(s, "\n")
	if ls[len(ls)-1] == "" {
		return ls[:len(ls)-1], true
	}
	return ls, false
}

func okNames(ns []string) bool {
	for _, n := range ns {
		if n != "*" && !config.ValidName(strings.TrimPrefix(n, "@")) {
			return false
		}
	}
	return true
}

// markerNames reads a block line: "#yurt" and names, alone on the line.
func markerNames(t string) ([]string, bool) {
	f := strings.Fields(t)
	if len(f) == 0 || f[0] != mark || !okNames(f[1:]) {
		return nil, false
	}
	return f[1:], true
}

// tagParts splits "font=14  #yurt dell" into the body "font=14", the
// tag "  #yurt dell" and the names.
func tagParts(t string) (body, tag string, names []string, ok bool) {
	cr := ""
	if strings.HasSuffix(t, "\r") {
		t, cr = t[:len(t)-1], "\r"
	}
	i := strings.LastIndex(t, mark)
	end := i + len(mark)
	if i <= 0 || (t[i-1] != ' ' && t[i-1] != '\t') || end == len(t) || (t[end] != ' ' && t[end] != '\t') {
		return "", "", nil, false
	}
	names = strings.Fields(t[end:])
	if len(names) == 0 || !okNames(names) {
		return "", "", nil, false
	}
	j := len(strings.TrimRight(t[:i], " \t"))
	if j == 0 { // a tag alone is not a tagged line
		return "", "", nil, false
	}
	return t[:j] + cr, t[j:], names, true
}

func has(ns []string, n string) bool {
	for _, x := range ns {
		if x == n {
			return true
		}
	}
	return false
}

func parse(src, computer, mode string, profiles ...string) file {
	var f file
	ls, nl := split(src)
	f.nl = nl
	blocks, tags := mode != "line", mode != "block"
	open, alt := -1, -1 // the open block's choice and start line
	for i, t := range ls {
		l := line{text: t, body: t, group: -1}
		if names, ok := markerNames(t); blocks && ok {
			l.kind, l.names = marker, names
			if open < 0 && len(names) > 0 {
				open = len(f.last)
				f.last = append(f.last, -1)
			}
			l.group = open
			if len(names) == 0 && open >= 0 {
				f.last[open] = i
				open = -1
			}
			alt = i
			f.marks = true
		} else if open >= 0 {
			l.kind, l.group, l.alt = inside, open, alt
		} else if body, tag, names, ok := tagParts(t); tags && ok {
			l.kind, l.body, l.tag, l.names = tagged, body, tag, names
			if i > 0 && f.lines[i-1].kind == tagged {
				l.group = f.lines[i-1].group
			} else {
				l.group = len(f.last)
				f.last = append(f.last, i)
			}
			f.last[l.group] = i
			f.marks = true
		}
		f.lines = append(f.lines, l)
	}
	// Include each matching section once, in file order. The wildcard is
	// a fallback for the whole choice, including consecutive line tags.
	matches := func(names []string) bool {
		if computer != "" && has(names, computer) {
			return true
		}
		for _, profile := range profiles {
			if has(names, "@"+profile) {
				return true
			}
		}
		return false
	}
	named := make([]bool, len(f.last))
	for _, l := range f.lines {
		if l.group >= 0 && len(l.names) > 0 && matches(l.names) {
			named[l.group] = true
		}
	}
	pick := func(names []string, g int) bool {
		if named[g] {
			return matches(names)
		}
		return has(names, "*")
	}
	for i := range f.lines {
		l := &f.lines[i]
		switch l.kind {
		case text:
			l.show = true
		case inside:
			l.show = pick(f.lines[l.alt].names, l.group)
		case tagged:
			l.show = pick(l.names, l.group)
		}
	}
	return f
}

func (f file) render() string {
	var b strings.Builder
	for _, l := range f.lines {
		if l.show {
			b.WriteString(l.body)
			b.WriteByte('\n')
		}
	}
	s := b.String()
	if !f.nl && s != "" {
		s = s[:len(s)-1]
	}
	return s
}

// dress gives new text the place of line i: a tagged line's tag.
func (f file) dress(i int, t string) string {
	l := f.lines[i]
	if l.kind != tagged {
		return t
	}
	if strings.HasSuffix(t, "\r") {
		return t[:len(t)-1] + l.tag + "\r"
	}
	return t + l.tag
}

// fold diffs this computer's lines against local. A changed line keeps
// its place. A new line goes where the line before it is, if the line
// after it is there too; otherwise it is everyone's.
func (f file) fold(local string) string {
	var shown []int // rendered line -> line index
	var rt []string
	for i, l := range f.lines {
		if l.show {
			shown = append(shown, i)
			rt = append(rt, l.body)
		}
	}
	ll, nl := split(local)
	n := len(f.lines)
	set := map[int]string{}
	drop := make([]bool, n)
	after := make([][]string, n)
	var top, end []string
	closeEnd := false

	add := func(r int, ins []string) { // new lines before rendered line r
		if r == 0 {
			top = append(top, ins...)
			return
		}
		p := shown[r-1]
		g := f.lines[p].group
		switch {
		case g < 0:
			after[p] = append(after[p], ins...)
		case r < len(shown) && f.lines[shown[r]].group == g:
			for _, t := range ins {
				after[p] = append(after[p], f.dress(p, t))
			}
		case f.last[g] >= 0:
			after[f.last[g]] = append(after[f.last[g]], ins...)
		default: // a block running to the end
			end, closeEnd = append(end, ins...), true
		}
	}

	ops := diff.Ops(rt, ll)
	r := 0
	for k := 0; k < len(ops); {
		if ops[k].Kind == diff.Eq {
			r, k = r+1, k+1
			continue
		}
		nd := 0
		var ins []string
		for ; k < len(ops) && ops[k].Kind != diff.Eq; k++ {
			if ops[k].Kind == diff.Repo {
				nd++
			} else {
				ins = append(ins, ops[k].Text)
			}
		}
		for j := 0; j < nd; j++ {
			i := shown[r+j]
			if j < len(ins) {
				set[i] = f.dress(i, ins[j])
			} else {
				drop[i] = true
			}
		}
		if len(ins) > nd {
			if nd > 0 {
				p := shown[r+nd-1]
				for _, t := range ins[nd:] {
					after[p] = append(after[p], f.dress(p, t))
				}
			} else {
				add(r, ins)
			}
		}
		r += nd
	}

	out := append([]string{}, top...)
	for i, l := range f.lines {
		if !drop[i] {
			if t, ok := set[i]; ok {
				out = append(out, t)
			} else {
				out = append(out, l.text)
			}
		}
		out = append(out, after[i]...)
	}
	if closeEnd {
		out = append(out, mark)
	}
	out = append(out, end...)
	if len(ll) == 0 {
		nl = f.nl
	}
	s := strings.Join(out, "\n")
	if nl && len(out) > 0 {
		s += "\n"
	}
	return s
}
