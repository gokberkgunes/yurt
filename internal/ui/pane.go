package ui

import (
	"fmt"

	"github.com/gokberkgunes/belgi/term"
)

// pane scrolls text that has no cursor: the right side of a list, or a
// whole diff. u and d move it.
type pane struct {
	of         string // what it shows; something else starts at the top
	off, limit int
}

// rows is what fits in h rows: head, which never scrolls away, then the
// part of body scrolled to. It is never nil, as frame would then drop
// the right side.
func (p *pane) rows(of string, head, body []term.Line, h int) []term.Line {
	if p.of != of {
		p.of, p.off = of, 0
	}
	room := max(h-len(head), 0)
	p.limit = max(len(body)-room, 0)
	p.scroll(0)
	return append(append([]term.Line{}, head...), body[p.off:min(len(body), p.off+room)]...)
}

// need is how many rows of a long text to read: what shows now and
// enough below it to scroll on.
func (p *pane) need(h int) int { return p.off + 3*h }

func (p *pane) scroll(n int) { p.off = min(max(p.off+n, 0), p.limit) }

// scrollKey handles u and d: half a page up or down.
func (p *pane) scrollKey(k string, h int) bool {
	switch k {
	case "u":
		p.scroll(-max(h/2, 1))
	case "d":
		p.scroll(max(h/2, 1))
	default:
		return false
	}
	return true
}

// preview is a pane on one file's diff. Reading and diffing on every key
// would be slow, so it is kept until shown changes.
type preview struct {
	pane
	shown      string
	head, body []term.Line
}

// draw shows a file in w by h cells. of tells the files of a list apart.
func (p *preview) draw(a *App, of string, it syncItem, git gitStatus, w, h int) []term.Line {
	if shown := fmt.Sprint(of, it.done, a.gen, w); shown != p.shown {
		p.shown = shown
		p.head, p.body = entryPreview(a, it, git, w)
	}
	return p.rows(of, p.head, p.body, h)
}
