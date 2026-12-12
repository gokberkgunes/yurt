package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gokberkgunes/belgi"
	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/diff"
	"yurt/internal/paths"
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

// M5: a diff in a short terminal must not panic, however small, with any
// saved scroll position, and must show the body again at a normal size.
func TestDiffViewAnySize(t *testing.T) {
	a := &App{st: &state.Store{M: paths.Mapper{Home: "/home/u"}}}
	var lines []diff.Line
	for i := range 30 {
		lines = append(lines, diff.Line{Kind: diff.Local, Row: diff.Row{{Text: fmt.Sprintf("line %d", i), Kind: diff.Local}}})
	}
	for _, missing := range []bool{false, true} {
		v := &diffView{e: state.Entry{Local: "/home/u/f"}, lines: lines}
		if missing {
			v.e.Status, v.note, v.lines = state.Missing, "missing locally", nil
		}
		for _, w := range []int{1, 3, 6, 20, 80} {
			for h := 1; h <= 10; h++ {
				v.scroll = 1000
				v.Draw(a, w, h) // must not panic
			}
		}
		out := v.Draw(a, 80, 24)
		if !missing && !strings.Contains(fmt.Sprint(out), "line 29") {
			t.Errorf("back at 80x24, the end of the diff is not shown: %v", out)
		}
	}
}

// L1: at width 3 a wide character doesn't fit after the two-cell mark.
// It goes to the next row, whose indent shrinks to fit it; no row is too
// wide, and no text is lost.
func TestWrapNarrowKeepsWideText(t *testing.T) {
	cases := []term.Line{
		{{Text: "+ "}, {Text: "界"}},
		{{Text: "+ "}, {Text: "a界b"}, {Text: "", St: sBold}, {Text: "é界️", St: sBold}},
		{{Text: "- "}, {Text: "日本語"}},
	}
	for _, line := range cases {
		var want strings.Builder
		for _, s := range line[1:] {
			want.WriteString(s.Text)
		}
		for w := 3; w <= 8; w++ {
			var got strings.Builder
			for i, row := range wrap([]term.Line{line}, w) {
				if belgi.Width(row) > w {
					t.Errorf("width %d: row %d is %d cells: %v", w, i, belgi.Width(row), row)
				}
				for j, s := range row {
					if j == 0 && i == 0 {
						continue // the mark
					}
					if i > 0 && j == 0 && strings.TrimSpace(s.Text) == "" {
						continue // the indent
					}
					got.WriteString(s.Text)
				}
			}
			if got.String() != want.String() {
				t.Errorf("width %d: text %q, want %q", w, got.String(), want.String())
			}
		}
	}
}

// BenchmarkWrapLong is R5: one unbroken segment of 32 to 128 KiB.
func BenchmarkWrapLong(b *testing.B) {
	for _, kib := range []int{32, 64, 128} {
		line := term.Line{{Text: "+ "}, {Text: strings.Repeat("x", kib<<10)}}
		b.Run(fmt.Sprintf("%dKiB", kib), func(b *testing.B) {
			for b.Loop() {
				wrap([]term.Line{line}, 77)
			}
		})
	}
}
