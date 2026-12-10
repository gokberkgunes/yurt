package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

func (a *App) openGitPush() {
	if !a.gitPushReady(gitStatus{}) {
		return
	}
	state := a.gitStatus
	if len(state.changes) == 0 {
		a.confirmGitPush()
		return
	}
	view := &inputView{label: "Commit message", details: state.changes, blankHint: "enter a commit message"}
	view.done = func(message string) {
		if !a.gitPushReady(state) {
			return
		}
		if !slices.Equal(a.gitStatus.changes, state.changes) {
			a.fail(errors.New("Git files changed. Review them again."))
			return
		}
		args := []string{"add", "--all", "--"}
		for _, change := range state.changes {
			args = append(args, change[3:]) // path after the porcelain status columns
		}
		if _, err := gitCheckout(a.st.M.Repo).run(context.Background(), args...); err != nil {
			a.fail(err)
			return
		}
		if a.runGitInTerminal("commit", "-m", message) {
			a.say("committed Git changes")
			a.confirmGitPush()
		}
	}
	if state.ahead {
		view.alternate = a.confirmGitPush
	}
	a.push(view)
}

func (a *App) confirmGitPush() {
	if !a.gitPushReady(gitStatus{}) || !a.gitStatus.ahead {
		return
	}
	state := a.gitStatus
	repo, ctx := gitCheckout(a.st.M.Repo), context.Background()
	remote, ref, err := repo.upstream(ctx)
	if err != nil {
		a.fail(err)
		return
	}
	if ref == "" {
		a.fail(errors.New("Git branch has no upstream"))
		return
	}
	destination := remote + "/" + strings.TrimPrefix(ref, "refs/heads/")
	a.confirmYes([]string{fmt.Sprintf("Push commits to %s? [y/n]", destination)}, func() {
		if !a.gitPushReady(state) {
			return
		}
		currentRemote, currentRef, err := repo.upstream(ctx)
		if err != nil {
			a.fail(err)
			return
		}
		if currentRemote != remote || currentRef != ref {
			a.fail(errors.New("Git push destination changed. Review it again."))
			return
		}
		if a.runGitInTerminal("push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", "--", remote, state.head+":"+ref) {
			a.rescan()
			a.say("pushed to %s", destination)
		}
	})
}

func (a *App) gitPushReady(previous gitStatus) bool {
	a.refreshGit()
	if err := errors.Join(a.gitFetchErr, a.gitErr); err != nil {
		a.fail(err)
		return false
	}
	if notice := a.gitStatus.updateNotice(); notice != "" {
		a.fail(errors.New(notice))
		return false
	}
	current := a.gitStatus
	if !current.needsPush() {
		a.say("nothing to push")
		return false
	}
	if previous.head != "" && (current.head != previous.head || current.branch != previous.branch || current.upstream != previous.upstream) {
		a.fail(errors.New("Git checkout changed. Review it again."))
		return false
	}
	return true
}

func (a *App) runGitInTerminal(args ...string) bool {
	err := a.t.Suspend(func() error {
		_, err := gitCheckout(a.st.M.Repo).run(context.Background(), args...)
		return err
	})
	a.refreshGit()
	if err != nil {
		a.fail(err)
	}
	return err == nil
}
