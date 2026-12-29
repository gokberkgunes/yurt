package ui

import (
	"time"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/state"
)

const timeFmt = "2006-01-02 15:04"

func dateText(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	return t.Format(timeFmt)
}

// dates says when each side last changed. It stays on top of a diff.
func (a *App) dates(e state.Entry) []term.Line {
	repo := term.Line{{Text: " --- repo  ", St: sDel}, {Text: dateText(e.RepoMod), St: term.Plain}}
	local := term.Line{{Text: " +++ local ", St: sAdd}, {Text: dateText(e.LocalMod), St: term.Plain}}
	if e.Status == state.Missing {
		local[1] = term.Seg{Text: "missing locally", St: sRed}
	}
	return []term.Line{repo, local, nil}
}
