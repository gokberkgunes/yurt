package ui

import (
	"testing"

	"yurt/internal/term"
)

func TestCursorHighlightPreservesMark(t *testing.T) {
	marked := term.Line{{Text: " ", St: term.Style{FG: -1, BG: cMark}}, {Text: "file", St: term.Plain}}
	items := []term.Line{marked, term.Text("other", term.Plain)}
	var c cursor
	rows := c.rows(items, 2)
	if rows[0][0].St.BG != cMark || rows[0][1].St.BG != cSel {
		t.Fatalf("marked row under cursor: %+v", rows[0])
	}
	c.move("down", len(items), 2)
	rows = c.rows(items, 2)
	if rows[0][0].St.BG != cMark || rows[0][1].St != term.Plain || rows[1][0].St.BG != cSel {
		t.Fatalf("after moving cursor: %+v", rows)
	}
}
