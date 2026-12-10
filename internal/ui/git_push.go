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
	view := &inputView{label: "Commit message", details: state.changes}
	view.done = func(message string) {
		message = strings.TrimSpace(message)
		if message == "" {
			a.say("enter a commit message")
			return
		}
		a.pop()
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
		view.alternate = func() {
			a.pop()
			a.confirmGitPush()
		}
	}
	a.push(view)
}

func (a *App) confirmGitPush() {
	if !a.gitPushReady(gitStatus{}) || !a.gitStatus.ahead {
		return
	}
	state := a.gitStatus
	destination := state.remote + "/" + strings.TrimPrefix(state.ref, "refs/heads/")
	a.push(&confirmView{
		lines: []string{fmt.Sprintf("Push commits to %s? [y/n]", destination)},
		keys: map[string]func(){"y": func() {
			a.pop()
			if a.gitPushReady(state) && a.runGitInTerminal("push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", "--", state.remote, state.head+":"+state.ref) {
				a.rescan()
				a.say("pushed to %s", destination)
			}
		}},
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
	if previous.head != "" && (current.head != previous.head || current.remote != previous.remote || current.ref != previous.ref) {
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
