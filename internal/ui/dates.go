package ui

import (
	"context"
	"slices"
	"strconv"
	"strings"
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

// committed is when ref's version of a file was committed, zero if unknown.
func (repo gitCheckout) committed(ref, path string) time.Time {
	out, err := repo.run(context.Background(), "log", "-1", "--format=%ct", ref, "--", ":(literal)"+path)
	sec, err2 := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || err2 != nil {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

// repoDate is when the repo's copy last changed. Git gives the files it
// pulls the time of the pull, which would make an old version look new,
// so an earlier commit time wins. git is the checkout as it was when the
// files were scanned: an uncommitted change is newer than its commit.
func (a *App) repoDate(e state.Entry, git gitStatus) (t time.Time, committed bool) {
	dirty := func(change string) bool { return change[3:] == e.Rel }
	// Without an upstream, status doesn't list the uncommitted files.
	if e.Vault || git.upstream == "" || slices.ContainsFunc(git.changes, dirty) {
		return e.RepoMod, false
	}
	t = gitCheckout(a.st.M.Repo).committed(git.head, e.Rel)
	if t.IsZero() || !t.Before(e.RepoMod) {
		return e.RepoMod, false
	}
	return t, true
}

// labelNewer names the newer side by the dates shown, so that a pull
// doesn't make every file it brings "repo newer".
func (a *App) labelNewer() {
	for i := range a.entries {
		e := &a.entries[i]
		switch e.Status {
		case state.LocalNewer, state.RepoNewer, state.Differ:
		default:
			continue
		}
		t, _ := a.repoDate(*e, a.gitStatus)
		switch t.Compare(e.LocalMod) {
		case -1:
			e.Status = state.LocalNewer
		case 1:
			e.Status = state.RepoNewer
		default:
			e.Status = state.Differ
		}
	}
}

// dates says when each side last changed. It stays on top of a diff.
func (a *App) dates(e state.Entry, git gitStatus) []term.Line {
	t, committed := a.repoDate(e, git)
	repo := term.Line{{Text: " --- repo  ", St: sDel}, {Text: dateText(t), St: term.Plain}}
	if committed {
		repo = append(repo, term.Seg{Text: "  committed", St: sDim})
	}
	local := term.Line{{Text: " +++ local ", St: sAdd}, {Text: dateText(e.LocalMod), St: term.Plain}}
	if e.Status == state.Missing {
		local[1] = term.Seg{Text: "missing locally", St: sRed}
	}
	return []term.Line{repo, local, nil}
}
