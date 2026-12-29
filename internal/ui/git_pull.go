package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// pullSync brings the fetched upstream commits into the checkout, then
// starts the review. Nothing outside the repository changes before that.
func (a *App) pullSync() {
	state := a.gitStatus
	// A merge can be unfinished with every conflict already resolved.
	// Leave it alone: undoing a failed pull would throw that work away.
	begun, err := gitCheckout(a.st.M.Repo).mergeBegun()
	if begun {
		state.merging = true
		err = errors.New(state.updateNotice(a.repoShort()))
	}
	if err != nil {
		a.pullFailed(err)
		return
	}
	if !state.commitBeforePull() {
		a.pull("")
		return
	}
	commit := func() {
		if err := a.gitCommit(); err != nil {
			a.fail(err)
			return
		}
		a.pull("")
	}
	a.push(&confirmView{
		lines:   []string{"Uncommitted changes are in the way of the pull.", "c: commit them", "s: skip the pull, sync the other files", "esc: cancel", ""},
		details: state.changes,
		keys:    map[string]func(){"c": commit, "s": a.reviewSync},
	})
}

// mergeBegun reports whether a merge is under way, resolved or not.
func (repo gitCheckout) mergeBegun() (bool, error) {
	_, err := repo.run(context.Background(), "rev-parse", "--quiet", "--verify", "MERGE_HEAD")
	if gitExitOne(err) {
		return false, nil
	}
	return err == nil, err
}

// commitBeforePull reports whether Git would refuse to merge over the
// uncommitted changes: they touch incoming files, or are staged when a
// merge commit is needed.
func (s gitStatus) commitBeforePull() bool {
	for _, change := range s.changes {
		if s.conflicts.blocks(change[3:]) || s.ahead && change[0] != ' ' && change[0] != '?' {
			return true
		}
	}
	return false
}

// pull merges the upstream branch and goes on to the review. favor
// settles clashes: "ours" for the repository's side, "theirs" for
// upstream's, "" to ask.
func (a *App) pull(favor string) {
	repo, ctx := gitCheckout(a.st.M.Repo), context.Background()
	state := a.gitStatus
	if state.behind > 0 && !state.ahead {
		if _, err := repo.run(ctx, "merge", "--ff-only", "--no-autostash", "@{upstream}"); err != nil {
			a.pullFailed(err)
			return
		}
	} else if state.behind > 0 {
		args := []string{"merge", "--ff", "--no-edit", "--no-autostash"}
		if favor != "" {
			args = append(args, "-X", favor)
		}
		// On the terminal, since the merge commit may ask to be signed.
		if _, err := repo.runWith(ctx, a.runInTerminal, append(args, "@{upstream}")...); err != nil {
			a.undoMerge(err, favor)
			return
		}
	}
	a.refreshGit()
	a.pulled = state.behind
	a.syncCheckout()
}

// undoMerge puts the checkout back as it was before a merge that failed,
// then asks which side to keep if that would settle it.
func (a *App) undoMerge(failed error, favor string) {
	repo, ctx := gitCheckout(a.st.M.Repo), context.Background()
	clashes, err := repo.run(ctx, "diff", "--name-only", "--diff-filter=U", "-z")
	begun, err2 := repo.mergeBegun()
	if begun {
		_, err2 = repo.run(ctx, "merge", "--abort")
	}
	a.refreshGit()
	files := gitPaths(clashes)
	if err = errors.Join(err, err2); err != nil || len(files) == 0 {
		a.pullFailed(errors.Join(failed, err))
		return
	}
	if favor != "" {
		a.pullFailed(fmt.Errorf("one side deleted or replaced %q. merge by hand in %s", files, a.repoShort()))
		return
	}
	lines := []string{"Both computers committed changes to:"}
	for _, f := range files {
		lines = append(lines, fmt.Sprintf("  %q", f),
			"    ours    "+dateText(repo.committed("HEAD", f)), "    theirs  "+dateText(repo.committed("@{upstream}", f)))
	}
	a.push(&confirmView{
		lines: append(lines, "Where they clash, keep:",
			"  o: ours, from this computer", "  t: theirs, from upstream", "  n: decide later, sync the other files"),
		keys: map[string]func(){
			"t": func() { a.pullAgain("theirs") },
			"o": func() { a.pullAgain("ours") },
			"n": a.reviewSync,
		},
	})
}

// pullAgain retries with a side chosen. The checkout may have changed
// while the question was open.
func (a *App) pullAgain(favor string) {
	if a.refreshGit(); a.gitErr != nil {
		a.fail(a.gitErr)
		return
	}
	if a.gitStatus.merging || a.gitStatus.commitBeforePull() {
		a.fail(errors.New("Git checkout changed. Sync again."))
		return
	}
	a.pull(favor)
}

// pullFailed shows why, and offers to sync the files Git isn't holding.
func (a *App) pullFailed(err error) {
	lines := append([]string{"Could not pull"}, strings.Split(err.Error(), "\n")...)
	a.confirmYes(append(lines, "Sync the other files? [y/n]"), a.reviewSync)
}
