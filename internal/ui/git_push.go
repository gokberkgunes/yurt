package ui

import (
	"context"
	"errors"
	"os/exec"
)

// gitPush commits every change in the repository and pushes. Git gets the
// terminal, as it may ask for a password.
func (a *App) gitPush() error {
	if a.refreshGit(); a.gitErr != nil {
		return a.gitErr
	}
	if notice := a.gitStatus.updateNotice(a.repoShort()); notice != "" {
		return errors.New(notice)
	}
	if err := a.gitCommit(); err != nil {
		return err
	}
	repo, ctx := gitCheckout(a.st.M.Repo), context.Background()
	remote, branch, err := repo.upstream(ctx)
	if err != nil {
		return err
	}
	_, err = repo.runWith(ctx, a.runInTerminal, "push", "--no-follow-tags", "--recurse-submodules=no", "--", remote, "HEAD:"+branch)
	a.refreshGit()
	return err
}

// gitCommit commits every change in the repository, if there are any.
func (a *App) gitCommit() error {
	files := a.gitStatus.changes
	if len(files) == 0 {
		return nil
	}
	repo, ctx := gitCheckout(a.st.M.Repo), context.Background()
	if _, err := repo.run(ctx, "add", "--all"); err != nil {
		return err
	}
	_, err := repo.runWith(ctx, a.runInTerminal, "commit", "-m", "sync "+plural(len(files), "file"))
	a.refreshGit()
	return err
}

// runInTerminal hands the terminal to cmd, as a job of its own.
func (a *App) runInTerminal(cmd *exec.Cmd) error {
	if a.runJob != nil {
		return a.runJob(cmd)
	}
	return a.t.Run(cmd)
}
