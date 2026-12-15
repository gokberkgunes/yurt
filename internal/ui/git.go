package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

type gitStatus struct {
	branch, head, upstream string
	ahead                  bool
	behind                 int  // upstream commits not in HEAD
	merging                bool // Git reports unmerged files
	changes                []string
	// conflicts are the files sync leaves alone until Git is done: the
	// unmerged ones, or the ones upstream changed.
	conflicts gitConflicts
}

func (s gitStatus) needsUpdate() bool { return s.behind > 0 || len(s.conflicts) > 0 }

func (s gitStatus) needsPush() bool { return s.ahead || len(s.changes) > 0 }

// updateNotice says what to do in Git, with the command to run.
func (s gitStatus) updateNotice(repo string) string {
	if s.merging {
		return fmt.Sprintf("a Git merge is unfinished. finish it in %s, then sync", shellPath(repo))
	}
	if s.behind > 0 {
		return fmt.Sprintf("upstream has %s. pull with: git -C %s pull", plural(s.behind, "new commit"), shellPath(repo))
	}
	return ""
}

// waitNotice says which files sync leaves for later, and why.
func (s gitStatus) waitNotice() string {
	if len(s.conflicts) == 0 {
		return ""
	}
	after := "the pull"
	if s.merging {
		after = "the merge"
	}
	if len(s.conflicts) == 1 {
		return fmt.Sprintf("%q waits for %s", s.conflicts[0], after)
	}
	return fmt.Sprintf("%d files wait for %s, like %q. the rest sync now", len(s.conflicts), after, s.conflicts[0])
}

func (s gitStatus) pushNotice() string {
	if !s.needsPush() {
		return ""
	}
	if s.merging {
		return "your changes can go up after the merge"
	}
	if s.needsUpdate() {
		return "your changes can go up after the pull"
	}
	if len(s.changes) > 0 {
		return "commit and push Git changes"
	}
	return "push Git commits"
}

func plural(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}

// shellPath quotes a path only when a shell would need it.
func shellPath(p string) string {
	if strings.ContainsAny(p, " \t\n'\"\\$`;&|<>()*?[]#") {
		// A quoted tilde would be taken literally by the shell.
		if rel, ok := strings.CutPrefix(p, "~/"); ok {
			return "~/" + shellPath(rel)
		}
		return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return p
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
	return repo.runWith(ctx, (*exec.Cmd).Run, args...)
}

// runWith is run, with start running the command: a.t.Run, to run it on
// the terminal as a job of its own.
func (repo gitCheckout) runWith(ctx context.Context, start func(*exec.Cmd) error, args ...string) (string, error) {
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
	var out bytes.Buffer
	stderr := &headWriter{max: 4 << 10}
	cmd.Stdout, cmd.Stderr = &out, stderr
	err := start(cmd)
	// errors.As: Run returns the exit error joined with any trouble
	// taking the terminal back. Wrapping keeps all of it in the chain.
	var exit *exec.ExitError
	if errors.As(err, &exit) && stderr.buf.Len() > 0 {
		line, _, _ := strings.Cut(strings.TrimSpace(stderr.buf.String()), "\n")
		err = fmt.Errorf("git %s: %s: %w", args[0], line, err)
	} else if err != nil {
		err = fmt.Errorf("git %s: %w", args[0], err)
	}
	return out.String(), err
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
	ctx := context.Background()
	exists, err := repo.exists()
	if err != nil || !exists {
		return gitStatus{}, err
	}
	out, err := repo.run(ctx, "status", "--porcelain=v2", "--branch", "--ahead-behind", "--no-renames", "--untracked-files=all", "-z")
	if err != nil {
		return gitStatus{}, err
	}
	status, err := parseGitStatus(out)
	if err != nil {
		return status, err
	}
	if status.upstream == "" && status.branch != "(detached)" {
		// Git omits the upstream header when the configured branch has no
		// tracking mapping. Keep that distinct from a local-only branch.
		_, err := repo.run(ctx, "config", "--get", "branch."+status.branch+".merge")
		if err == nil {
			return status, fmt.Errorf("Git branch %q has no upstream tracking ref", status.branch)
		}
		if !gitExitOne(err) {
			return status, err
		}
	}
	if status.behind == 0 {
		return status, nil
	}

	// A file needs attention if upstream changed it since the common
	// commit and HEAD still holds a different version of it.
	diff := []string{"diff", "--name-only", "--no-renames", "-z"}
	incoming, err := repo.run(ctx, append(diff, "--merge-base", status.head, "@{upstream}", "--")...)
	if err != nil || incoming == "" {
		return status, err
	}
	different, err := repo.run(ctx, append(diff, status.head, "@{upstream}", "--")...)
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

func parseGitStatus(out string) (gitStatus, error) {
	var status gitStatus
	counts := false
	for _, record := range gitPaths(out) {
		kind, body, _ := strings.Cut(record, " ")
		switch kind {
		case "#":
			key, value, _ := strings.Cut(body, " ")
			switch key {
			case "branch.oid":
				status.head = value
			case "branch.head":
				status.branch = value
			case "branch.upstream":
				status.upstream = value
			case "branch.ab":
				ahead, behind, _ := strings.Cut(value, " ")
				a, err := strconv.Atoi(ahead)
				b, err2 := strconv.Atoi(behind)
				if err != nil || err2 != nil || a < 0 || b > 0 {
					return gitStatus{}, fmt.Errorf("unexpected Git ahead and behind counts %q", value)
				}
				status.ahead, status.behind, counts = a > 0, -b, true
			}
		case "1", "u":
			// Split only the metadata fields so spaces and newlines in
			// paths survive. Renames are disabled for this status call.
			n := 8
			if kind == "u" {
				n = 10
			}
			fields := strings.SplitN(body, " ", n)
			if len(fields) != n || len(fields[0]) != 2 || fields[n-1] == "" {
				return gitStatus{}, fmt.Errorf("unexpected Git file status %q", record)
			}
			path := fields[n-1]
			status.changes = append(status.changes, strings.ReplaceAll(fields[0], ".", " ")+" "+path)
			if kind == "u" {
				status.merging = true
				status.conflicts = append(status.conflicts, path)
			}
		case "?":
			status.changes = append(status.changes, "?? "+body)
		default:
			return gitStatus{}, fmt.Errorf("unexpected Git status record %q", record)
		}
	}
	if status.head == "" || status.branch == "" {
		return gitStatus{}, errors.New("Git status did not report the checkout branch")
	}
	if status.upstream != "" && !counts {
		return gitStatus{}, fmt.Errorf("cannot compare Git checkout with upstream %q", status.upstream)
	}
	if status.upstream == "" {
		status.changes = nil
	}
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

// refreshGit reads the checkout again. A failed fetch only means upstream
// may be old: status still runs, so offline work goes on.
func (a *App) refreshGit() {
	if a.gitFetch == nil {
		a.gitStatus, a.gitErr = gitCheckout(a.st.M.Repo).status()
	}
}

// repoShort is the repo path as the user would type it.
func (a *App) repoShort() string { return a.st.M.Short(a.st.M.Repo) }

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

// headWriter keeps the first max bytes written to it and drops the rest,
// so a command's stderr can't grow without bound.
type headWriter struct {
	buf bytes.Buffer
	max int
}

func (w *headWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); room > 0 {
		w.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
