package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"path"
	"slices"
	"strings"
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
	message := commitMessage(files)
	if a.st.Computer != "" {
		message = a.st.Computer + ": " + message
	}
	_, err := repo.runWith(ctx, a.runInTerminal, "commit", "-m", message)
	a.refreshGit()
	return err
}

// commitMessage says what changed, the folder with the most files first:
// "updated 4 bin, 3 raf files, git/config and 2 more".
func commitMessage(changes []string) string {
	groups := map[string][]string{} // "updated bin" to its file names
	for _, change := range changes {
		verb := "updated "
		if strings.ContainsAny(change[:2], "?A") {
			verb = "added "
		} else if strings.Contains(change[:2], "D") {
			verb = "removed "
		}
		file := strings.TrimSuffix("home/"+change[3:], ".age")
		folder := strings.TrimSuffix(path.Base(path.Dir(file)), ".dot")
		name := strings.TrimSuffix(path.Base(file), ".dot")
		groups[verb+folder] = append(groups[verb+folder], name)
	}
	keys := slices.SortedFunc(maps.Keys(groups), func(a, b string) int {
		return cmp.Or(len(groups[b])-len(groups[a]), strings.Compare(a, b))
	})
	message, last, left := "", "", len(changes)
	for _, key := range keys[:min(3, len(keys))] {
		names := groups[key]
		left -= len(names)
		verb, what, _ := strings.Cut(key, " ")
		if len(names) == 1 {
			what += "/" + names[0]
		} else {
			what = fmt.Sprintf("%d %s files", len(names), what)
		}
		if verb != last {
			what = verb + " " + what
		} else if len(names) > 1 { // "4 bin, 3 raf files"
			message = strings.TrimSuffix(message, " files")
		}
		message += ", " + what
		last = verb
	}
	if left > 0 {
		message += fmt.Sprintf(" and %d more", left)
	}
	return strings.TrimPrefix(message, ", ")
}

// runInTerminal hands the terminal to cmd, as a job of its own.
func (a *App) runInTerminal(cmd *exec.Cmd) error {
	if a.runJob != nil {
		return a.runJob(cmd)
	}
	return a.t.Run(cmd)
}
