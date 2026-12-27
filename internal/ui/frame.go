package ui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/gokberkgunes/belgi/term"
	"github.com/gokberkgunes/belgi/widget"
)

// keyMenu is a view waiting for the second key of a pair, like z.
type keyMenu interface {
	KeyMenu() (prefix string, pairs [][2]string)
}

// overlayKeys draws the key menu over the bottom of the screen, like lf.
func overlayKeys(lines []term.Line, pairs [][2]string, w int) {
	rows := append([][2]string{{"key", "command"}}, pairs...)
	start := len(lines) - len(rows)
	for i, r := range rows {
		if start+i < 0 {
			continue
		}
		st := term.Plain
		if i == 0 {
			st = sBold
		}
		lines[start+i] = fit(term.Text(fmt.Sprintf("%-6s%s", r[0], r[1]), st), w)
	}
}

// hinter is a view that shows key hints on the bottom line.
type hinter interface {
	Hints(a *App) []string // "key: what" pairs
}

var (
	sBorder = term.Style{}
	cSel    = term.Idx(238) // selection bar background
	cMark   = term.Idx(97)  // marked (space) item
)

// marker is a list whose items can be selected with space.
type marker interface{ marked() int }

func (v *browserView) marked() int { return len(v.marks) }

// showInvisible puts a ? in place of invisible format characters, such as
// the invisible times sign in copied formulas. belgi gives them a cell but
// terminals don't, so the rest of the row would shift and leave stray
// letters on the next screen. In a diff they should be seen anyway.
func showInvisible(lines []term.Line) {
	hidden := func(r rune) bool {
		return r >= 0x300 && unicode.Is(unicode.Cf, r) && term.RuneWidth(r) == 1
	}
	for i, l := range lines {
		copied := false
		for j, s := range l {
			if !strings.ContainsFunc(s.Text, hidden) {
				continue
			}
			if !copied { // views keep their lines between draws
				l, copied = append(term.Line(nil), l...), true
				lines[i] = l
			}
			l[j].Text = strings.Map(func(r rune) rune {
				if hidden(r) {
					return '?'
				}
				return r
			}, s.Text)
		}
	}
}

// status is the right side of the bottom line, like lf: how many are
// selected, the / text, a key waiting for its pair, then the position.
func status(v View) term.Line {
	var l term.Line
	add := func(s term.Seg) {
		if len(l) > 0 {
			l = append(l, term.Seg{Text: "  ", St: term.Plain})
		}
		l = append(l, s)
	}
	if m, ok := v.(marker); ok && m.marked() > 0 {
		add(term.Seg{Text: fmt.Sprintf(" %d ", m.marked()), St: term.Style{BG: cMark}})
	}
	if b, ok := v.(*browserView); ok && b.query != "" && !b.typing {
		add(term.Seg{Text: "/" + b.query, St: sYellow})
	}
	if km, ok := v.(keyMenu); ok {
		if p, _ := km.KeyMenu(); p != "" {
			add(term.Seg{Text: p, St: term.Plain})
		}
	}
	if c, ok := v.(lister); ok && c.cur().n > 0 {
		add(term.Seg{Text: fmt.Sprintf("%d/%d", c.cur().Index+1, c.cur().n), St: term.Plain})
	}
	if l != nil {
		l = append(l, term.Seg{Text: " ", St: term.Plain}) // keep off the last cell, like lf
	}
	return l
}

// hintLine draws hints like "a: add  e: encrypt".
func hintLine(hs []string) term.Line {
	var l term.Line
	for i, h := range hs {
		if i > 0 {
			l = append(l, term.Seg{Text: "  ", St: term.Plain})
		}
		k, what, _ := strings.Cut(h, ":")
		l = append(l, term.Seg{Text: k, St: sBold}, term.Seg{Text: ":" + what, St: sDim})
	}
	return l
}

// width of a line in cells.
func width(l term.Line) int { return widget.Width(l) }

// fit cuts or pads a line to exactly w cells.
func fit(l term.Line, w int) term.Line { return widget.Fit(l, w) }

// spread puts left and right on one line of w cells. If both don't fit,
// left wins: it is the file name or the key hints.
func spread(left, right term.Line, w int) term.Line {
	gap := w - width(left) - width(right)
	if gap < 1 {
		return fit(left, w)
	}
	l := append(append(term.Line(nil), left...), term.Seg{Text: strings.Repeat(" ", gap), St: term.Plain})
	return append(l, right...)
}

// fitAll pads every line to w so the selection bar spans the pane.
func fitAll(ls []term.Line, w int) []term.Line {
	out := make([]term.Line, len(ls))
	for i, l := range ls {
		out[i] = fit(l, w)
	}
	return out
}

// frame draws a box with one or two panes and the title in the top
// border. right == nil means one pane. It returns exactly h lines.
func frame(a *App, w, h int, title string, left, right []term.Line) []term.Line {
	if h < 3 || w < 6 {
		return nil
	}
	if a.st.System {
		title += " [system]"
	}
	return widget.Frame(w, h, leftWidth(w), term.Text(title, sBold), left, right, sBorder)
}

// paneRows is how many content rows a frame of height h has.
func paneRows(h int) int { return max(h-2, 1) }

// leftWidth is the width of the left pane in a two-pane frame.
func leftWidth(w int) int { return (w - 3) * 2 / 5 }

// human formats a size: 47B, 1.1K, 3.0M.
func human(n int64) string {
	if n < 1000 {
		return strconv.FormatInt(n, 10) + "B"
	}
	f := float64(n)
	for _, u := range []string{"K", "M", "G", "T"} {
		f /= 1024
		if f < 1000 {
			if f < 10 {
				return fmt.Sprintf("%.1f%s", f, u)
			}
			return fmt.Sprintf("%.0f%s", f, u)
		}
	}
	return fmt.Sprintf("%.0fP", f/1024)
}
