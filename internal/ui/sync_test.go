package ui

import (
	"strings"
	"testing"

	"yurt/internal/diff"
	"yurt/internal/term"
)

// show writes lines as text: a colored background is [..], plain red or
// green is left as is.
func show(lines []term.Line) string {
	var b strings.Builder
	for _, l := range lines {
		for _, s := range l {
			if s.St.BG >= 0 {
				b.WriteString("[" + s.Text + "]")
			} else {
				b.WriteString(s.Text)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestLineLines(t *testing.T) {
	rows := diff.Lines("a\nx = /.local/etc/ssh\ny = 1\nold\nb\n", "a\nx = /.config/ssh\ny = 2\nb\nnew\n")
	got := show(lineLines(rows))
	want := "  a\n" +
		"- x = /.[local/etc]/ssh\n" +
		"- y = [1]\n" +
		"- old\n" +
		"+ x = /.[config]/ssh\n" +
		"+ y = [2]\n" +
		"  b\n" +
		"+ new\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
