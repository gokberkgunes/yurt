package ui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gokberkgunes/belgi/term"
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
	if b, ok := v.(*browserView); ok && len(b.marks) > 0 {
		add(term.Seg{Text: fmt.Sprintf(" %d ", len(b.marks)), St: term.Style{BG: cMark}})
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
		add(term.Seg{Text: fmt.Sprintf("%d/%d", c.cur().sel+1, c.cur().n), St: term.Plain})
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
func width(l term.Line) int {
	n := 0
	for _, s := range l {
		n += utf8.RuneCountInString(term.Clean(s.Text))
	}
	return n
}

// fit cuts or pads a line to exactly w cells.
func fit(l term.Line, w int) term.Line {
	var out term.Line
	n := 0
	for _, s := range l {
		txt := term.Clean(s.Text)
		if c := utf8.RuneCountInString(txt); n+c > w {
			txt = string([]rune(txt)[:w-n])
		}
		if txt != "" {
			out = append(out, term.Seg{Text: txt, St: s.St})
			n += utf8.RuneCountInString(txt)
		}
		if n >= w {
			return out
		}
	}
	if n < w {
		out = append(out, term.Seg{Text: strings.Repeat(" ", w-n), St: term.Plain})
	}
	return out
}

// spread puts left and right on one line of w cells.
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
	inner := h - 2
	if inner < 1 || w < 6 {
		return nil
	}
	if a.st.System {
		title += " [system]"
	}
	bar := func(n int) string { return strings.Repeat("─", max(n, 0)) }
	top := func(n int) term.Line {
		t := []rune(" " + title + " ")
		if len(t) > n-1 {
			t = t[:max(n-1, 0)]
		}
		return term.Line{{Text: "─", St: sBorder}, {Text: string(t), St: sBold}, {Text: bar(n - 1 - len(t)), St: sBorder}}
	}
	row := func(parts ...term.Line) term.Line {
		l := term.Line{{Text: "│", St: sBorder}}
		for _, p := range parts {
			l = append(l, p...)
			l = append(l, term.Seg{Text: "│", St: sBorder})
		}
		return l
	}
	get := func(ls []term.Line, i int) term.Line {
		if i < len(ls) {
			return ls[i]
		}
		return nil
	}
	var out []term.Line
	if right == nil {
		lw := w - 2
		t := append(term.Line{{Text: "┌", St: sBorder}}, top(lw)...)
		out = append(out, append(t, term.Seg{Text: "┐", St: sBorder}))
		for i := 0; i < inner; i++ {
			out = append(out, row(fit(get(left, i), lw)))
		}
		return append(out, term.Text("└"+bar(lw)+"┘", sBorder))
	}
	lw := leftWidth(w)
	rw := w - 3 - lw
	t := append(term.Line{{Text: "┌", St: sBorder}}, top(lw)...)
	t = append(t, term.Seg{Text: "┬" + bar(rw) + "┐", St: sBorder})
	out = append(out, t)
	for i := 0; i < inner; i++ {
		out = append(out, row(fit(get(left, i), lw), fit(get(right, i), rw)))
	}
	return append(out, term.Text("└"+bar(lw)+"┴"+bar(rw)+"┘", sBorder))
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
