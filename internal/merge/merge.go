// Package merge joins two edited copies of a text with the copy both
// started from, line by line, as Git does.
package merge

import (
	"bytes"
	"slices"
	"strings"

	"yurt/internal/diff"
)

// Conflict markers. Each starts a line of its own.
const (
	MarkLocal = "<<<<<<< local\n"
	MarkSplit = "=======\n"
	MarkRepo  = ">>>>>>> repo\n"
)

// Merge takes every change local and repo made to base. Where both
// changed the same lines differently, out holds both versions between
// conflict markers, local first, and conflicts counts those places. A
// change on lines next to the other side's change also conflicts.
func Merge(base, local, repo []byte) (out []byte, conflicts int) {
	b, l, r := split(base), split(local), split(repo)
	inL, inR := matches(b, l), matches(b, r)
	var w bytes.Buffer
	bi, li, ri := 0, 0, 0
	for {
		// The next base line that both sides kept ends a chunk.
		next := bi
		for next < len(b) && (inL[next] < 0 || inR[next] < 0) {
			next++
		}
		le, re := len(l), len(r)
		if next < len(b) {
			le, re = inL[next], inR[next]
		}
		conflicts += chunk(&w, b[bi:next], l[li:le], r[ri:re])
		if next == len(b) {
			return w.Bytes(), conflicts
		}
		w.WriteString(b[next])
		bi, li, ri = next+1, le+1, re+1
	}
}

// chunk writes one stretch between lines all three share: the side that
// changed it, or both in markers when both changed it differently.
func chunk(w *bytes.Buffer, b, l, r []string) int {
	switch {
	case slices.Equal(l, b):
		write(w, r)
	case slices.Equal(r, b), slices.Equal(l, r):
		write(w, l)
	default:
		w.WriteString(MarkLocal)
		write(w, l)
		end(w)
		w.WriteString(MarkSplit)
		write(w, r)
		end(w)
		w.WriteString(MarkRepo)
		return 1
	}
	return 0
}

func write(w *bytes.Buffer, lines []string) {
	for _, s := range lines {
		w.WriteString(s)
	}
}

// end ends the last line, so a marker after it starts a line of its own.
func end(w *bytes.Buffer) {
	if w.Len() > 0 && w.Bytes()[w.Len()-1] != '\n' {
		w.WriteByte('\n')
	}
}

// split cuts text into lines that keep their "\n", so a missing final
// line break is a change like any other.
func split(t []byte) []string {
	if len(t) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(t), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// matches gives, for each base line, its index in x, or -1 if x dropped
// or changed it.
func matches(base, x []string) []int {
	at := make([]int, len(base))
	bi, xi := 0, 0
	for _, p := range diff.Ops(base, x) {
		switch p.Kind {
		case diff.Eq:
			at[bi] = xi
			bi++
			xi++
		case diff.Repo: // only in base
			at[bi] = -1
			bi++
		case diff.Local: // only in x
			xi++
		}
	}
	return at
}

// HasMarkers reports whether text still holds a conflict's first or
// last marker line. The middle one alone is common text, a heading rule.
func HasMarkers(text []byte) bool {
	for _, s := range split(text) {
		if s == MarkLocal || s == MarkRepo {
			return true
		}
	}
	return false
}
