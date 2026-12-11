package ui

import (
	"strings"
	"testing"

	"github.com/gokberkgunes/belgi"
	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/state"
)

// Wide characters take two cells. Every line must still be exactly as
// wide as the screen, or the right border and status move.
func TestLayoutWithWideCharacters(t *testing.T) {
	a := &App{st: &state.Store{}}
	left := []term.Line{term.Text("日本語のファイル名.txt", term.Plain)}
	right := []term.Line{term.Text("内容 🎉 emoji", term.Plain)}
	for w := 6; w <= 40; w++ {
		for _, r := range [][]term.Line{nil, right} {
			lines := frame(a, w, 4, "ヤート", left, r)
			if len(lines) != 4 {
				t.Fatalf("width %d: %d lines", w, len(lines))
			}
			for i, l := range lines {
				if got := belgi.Width(l); got != w {
					t.Errorf("width %d, two panes %v, line %d is %d cells: %v", w, r != nil, i, got, l)
				}
			}
		}
		if got := belgi.Width(spread(term.Text("日本 a", term.Plain), term.Text("1/2", term.Plain), w)); got > w {
			t.Errorf("spread at width %d took %d cells", w, got)
		}
	}
}

// spread keeps the left side when both sides don't fit: in the browser
// that is the file name, which matters more than its size.
func TestSpreadKeepsLeft(t *testing.T) {
	l := spread(term.Text("name.txt", term.Plain), term.Text("1.1K", term.Plain), 10)
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.Text)
	}
	if b.String() != "name.txt  " {
		t.Errorf("got %q", b.String())
	}
}

// Diff rows wrap by cells, not runes, so wide text stays inside w.
func TestWrapWideCharacters(t *testing.T) {
	mark := term.Seg{Text: "+ "}
	line := term.Line{mark, {Text: "日本語の文章がとても長い行です"}}
	// From 4: at 3, a two-cell character can't fit next to the indent.
	for w := 4; w <= 12; w++ {
		for i, l := range wrap([]term.Line{line}, w) {
			if got := belgi.Width(l); got > w {
				t.Errorf("width %d: row %d is %d cells: %v", w, i, got, l)
			}
		}
	}
	var all strings.Builder
	for _, l := range wrap([]term.Line{line}, 7) {
		for _, s := range l[1:] {
			all.WriteString(s.Text)
		}
	}
	if all.String() != line[1].Text {
		t.Errorf("wrapping lost text: %q", all.String())
	}
}
