package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

type gitStatus struct {
	remote, ref, head string
	behind, ahead     bool
	changes           []string
	conflicts         gitConflicts
}

func (s gitStatus) needsUpdate() bool { return s.behind || len(s.conflicts) > 0 }

func (s gitStatus) needsPush() bool { return s.ahead || len(s.changes) > 0 }

func (s gitStatus) updateNotice() string {
	if len(s.conflicts) > 0 {
		return s.conflicts.message()
	}
	if s.behind {
		return "Git checkout is behind upstream"
	}
	return ""
}

func (s gitStatus) pushNotice() string {
	if !s.needsPush() {
		return ""
	}
	if s.needsUpdate() {
		return "update Git checkout before pushing"
	}
	if len(s.changes) > 0 {
		return "commit and push Git changes"
	}
	return "push Git commits"
}

type gitConflicts []string

func (c gitConflicts) blocks(rel string) bool {
	for _, path := range c {
		if path == rel || strings.HasPrefix(path, rel+"/") || strings.HasPrefix(rel, path+"/") {
			return true
		}
	}
	return false
}

func (c gitConflicts) message() string {
	if len(c) == 1 {
		return fmt.Sprintf("sync Git checkout for %q", c[0])
	}
	return fmt.Sprintf("sync Git checkout for %d paths (including %q)", len(c), c[0])
}

type gitCheckout string

const gitFetchingMessage = "fetching Git upstream"

func (repo gitCheckout) exists() (bool, error) {
	// Check this directory specifically so a parent Git repo is ignored.
	_, err := os.Lstat(filepath.Join(string(repo), ".git"))
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

func (repo gitCheckout) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", string(repo)}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1")
	switch args[0] {
	case "add":
		cmd.Env = append(cmd.Env, "GIT_LITERAL_PATHSPECS=1")
	case "commit", "push":
		cmd.Stdin = os.Stdin
	case "fetch":
		// Keep Git and SSH prompts away from the running TUI.
		cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/false", "SSH_ASKPASS_REQUIRE=never")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
	out, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok && len(exit.Stderr) > 0 {
		line, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n")
		err = fmt.Errorf("git %s: %s: %w", args[0], line, err)
	} else if err != nil {
		err = fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), err
}

func (repo gitCheckout) upstream(ctx context.Context) (remote, merge string, err error) {
	branch, err := repo.run(ctx, "symbolic-ref", "--quiet", "HEAD")
	if gitExitOne(err) { // detached HEAD
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	branch = strings.TrimPrefix(strings.TrimSuffix(branch, "\n"), "refs/heads/")
	merge, err = repo.run(ctx, "config", "--get-all", "branch."+branch+".merge")
	if gitExitOne(err) { // local branch with no upstream
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	merge, _, _ = strings.Cut(merge, "\n")
	remote, err = repo.run(ctx, "config", "--get", "branch."+branch+".remote")
	if gitExitOne(err) {
		remote, err = "origin", nil
	}
	return strings.TrimSuffix(remote, "\n"), merge, err
}

func (repo gitCheckout) fetch(ctx context.Context) error {
	remote, merge, err := repo.upstream(ctx)
	if err != nil || merge == "" {
		return err
	}
	_, err = repo.run(ctx, "fetch", "--no-tags", "--no-recurse-submodules", "--", remote, merge)
	return err
}

func (repo gitCheckout) status() (gitStatus, error) {
	var status gitStatus
	ctx := context.Background()
	exists, err := repo.exists()
	if err != nil || !exists {
		return status, err
	}
	changes, err := repo.run(ctx, "status", "--porcelain=v1", "--no-renames", "--untracked-files=all", "-z")
	if err != nil {
		return status, err
	}
	files := gitPaths(changes)
	for _, file := range files {
		switch file[:2] {
		case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
			status.conflicts = append(status.conflicts, file[3:])
		}
	}
	status.remote, status.ref, err = repo.upstream(ctx)
	if err != nil || status.ref == "" {
		return status, err
	}
	status.changes = files
	counts, err := repo.run(ctx, "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	if err != nil {
		return status, err
	}
	ahead, behind, ok := strings.Cut(strings.TrimSpace(counts), "\t")
	if !ok {
		return status, fmt.Errorf("git rev-list returned unexpected counts: %q", counts)
	}
	status.ahead, status.behind = ahead != "0", behind != "0"
	if !status.behind {
		if status.needsPush() {
			status.head, err = repo.run(ctx, "rev-parse", "--verify", "HEAD")
			status.head = strings.TrimSpace(status.head)
		}
		return status, err
	}

	// A file needs attention if upstream changed it since the common
	// commit and HEAD still holds a different version of it.
	diff := []string{"diff", "--name-only", "--no-renames", "-z"}
	incoming, err := repo.run(ctx, append(diff, "--merge-base", "HEAD", "@{upstream}", "--")...)
	if err != nil || incoming == "" {
		return status, err
	}
	different, err := repo.run(ctx, append(diff, "HEAD", "@{upstream}", "--")...)
	if err != nil {
		return status, err
	}
	paths := gitPaths(different)
	slices.Sort(paths)
	for _, path := range gitPaths(incoming) {
		if _, found := slices.BinarySearch(paths, path); found {
			status.conflicts = append(status.conflicts, path)
		}
	}
	slices.Sort(status.conflicts)
	status.conflicts = slices.Compact(status.conflicts)
	return status, nil
}

func (a *App) startGitFetch(ctx context.Context, wake func()) {
	repo := gitCheckout(a.st.M.Repo)
	exists, err := repo.exists()
	a.gitFetchErr = err
	if err != nil || !exists {
		return
	}
	done := make(chan error, 1)
	a.gitFetch = done
	go func() {
		done <- repo.fetch(ctx)
		wake()
	}()
}

func (a *App) finishGitFetch() {
	select {
	case a.gitFetchErr = <-a.gitFetch:
		a.gitFetch = nil
		a.refreshGit()
		if a.msg == gitFetchingMessage {
			a.msg = ""
			if err := errors.Join(a.gitFetchErr, a.gitErr); err != nil {
				a.fail(err)
			}
		}
	default:
	}
}

func (a *App) refreshGit() {
	if a.gitFetch == nil && a.gitFetchErr == nil {
		a.gitStatus, a.gitErr = gitCheckout(a.st.M.Repo).status()
	}
}

func gitPaths(out string) []string {
	if out == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
}

func gitExitOne(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}
