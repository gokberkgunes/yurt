package ui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/fsx"
	"yurt/internal/paths"
	"yurt/internal/state"
)

func TestRepoDir(t *testing.T) {
	const home = "/home/user"
	for _, tc := range []struct{ base, want string }{
		{"", "/home/user/.local/share/yurt"},
		{"relative", "/home/user/.local/share/yurt"},
		{"/mnt/data/", "/mnt/data/yurt"},
		{"/home/user/My Data", "/home/user/My Data/yurt"},
	} {
		t.Setenv("XDG_DATA_HOME", tc.base)
		if got := repoDir(home); got != tc.want {
			t.Errorf("XDG_DATA_HOME=%q: got %q, want %q", tc.base, got, tc.want)
		}
	}
}

func TestPullPathWithSpaces(t *testing.T) {
	if got := shellPath("~/My Data/yurt"); got != "~/'My Data/yurt'" {
		t.Fatalf("quoted path: %s", got)
	}
}

func TestParseGitStatus(t *testing.T) {
	const path = " file with\na newline"
	head := strings.Join([]string{
		"# branch.oid abc123",
		"# branch.head local",
		"# branch.upstream other/main",
	}, "\x00") + "\x00"
	out := head + "# branch.ab +1 -2\x00" + strings.Join([]string{
		"1 .M N... 100644 100644 100644 abc123 abc123 " + path,
		"u UU N... 100644 100644 100644 100644 abc123 abc123 abc123 conflicted file",
		"? new file",
	}, "\x00") + "\x00"
	status, err := parseGitStatus(out)
	if err != nil {
		t.Fatal(err)
	}
	if status.head != "abc123" || status.branch != "local" || status.upstream != "other/main" || !status.ahead || status.behind != 2 || !status.merging {
		t.Fatalf("unexpected branch status: %+v", status)
	}
	if !slices.Equal(status.changes, []string{" M " + path, "UU conflicted file", "?? new file"}) ||
		!slices.Equal(status.conflicts, []string{"conflicted file"}) {
		t.Fatalf("unexpected file status: %+v", status)
	}
	if _, err := parseGitStatus(head); err == nil {
		t.Fatal("expected an error when the configured upstream could not be compared")
	}
}

func TestGitSyncSkipsOnlyPendingPaths(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, k := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(k+"_NAME", "Test")
		t.Setenv(k+"_EMAIL", "test@example.invalid")
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(dir, name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	upstream, home := t.TempDir(), t.TempDir()
	repo := filepath.Join(t.TempDir(), "yurt")
	const pending, independent = "pending file", "independent"
	git(upstream, "init", "-b", "main")
	write(upstream, pending, "original\n")
	write(upstream, independent, "original\n")
	git(upstream, "add", ".")
	git(upstream, "commit", "-m", "original")
	git(upstream, "clone", upstream, repo)
	write(upstream, pending, "upstream edit\n")
	git(upstream, "commit", "-am", "upstream edit")
	write(home, pending, "local edit\n")
	write(home, independent, "independent local edit\n")

	a := &App{
		t:       &term.Term{},
		st:      &state.Store{M: paths.Mapper{Home: home, Repo: repo}, L: &fsx.Local{}},
		cfgPath: filepath.Join(t.TempDir(), "yurt.conf"),
		views:   []View{&menuView{}},
		runJob:  (*exec.Cmd).Run,
	}
	if item := a.top().(*menuView).items(a)[0]; item.label != "Sync" {
		t.Fatalf("initial top menu item = %q", item.label)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	redraw := make(chan struct{})
	a.startGitFetch(ctx, func() { close(redraw) })
	select {
	case <-redraw:
		a.finishGitFetch()
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if a.gitFetchErr != nil || a.gitErr != nil {
		t.Fatalf("startup Git check failed: %v %v", a.gitFetchErr, a.gitErr)
	}
	if conflicts := a.gitStatus.conflicts; !slices.Equal(conflicts, []string{pending}) {
		t.Fatalf("pending paths = %q, want %q", conflicts, pending)
	}
	if item := a.top().(*menuView).items(a)[0]; item.label != "Git & Sync" || item.style != &sRed {
		t.Fatalf("pending sync menu item = %q, style = %v", item.label, item.style)
	}
	data, err := os.ReadFile(filepath.Join(repo, pending))
	if err != nil || string(data) != "original\n" {
		t.Fatalf("checkout file changed during fetch: %q, error = %v", data, err)
	}

	// Sync only reads Git state. The remote can disappear after startup.
	git(repo, "remote", "set-url", "origin", filepath.Join(upstream, "missing"))
	v, ok := syncFirst(a)
	if !ok || v.e.Rel != independent || len(v.sync.items) != 1 {
		t.Fatalf("want only %q queued, got %#v", independent, a.top())
	}
	typeKeys(a, "l", "esc")
	data, err = os.ReadFile(filepath.Join(repo, independent))
	if err != nil || string(data) != "independent local edit\n" {
		t.Fatalf("independent checkout file = %q, error = %v", data, err)
	}
	if label := a.syncItem().label; label != "Git & Sync" || a.msgErr || !strings.Contains(a.msg, "1 file waits for Git. upstream has 1 new commit. pull with: git -C ") {
		t.Fatalf("incoming changes should still take priority after review, got %q and %q", label, a.msg)
	}

	git(repo, "merge", "--ff-only", "@{upstream}")
	a.refreshGit()
	if item := a.top().(*menuView).items(a)[1]; item.label != "Git Push" || item.style != &sGreen {
		t.Fatalf("dirty checkout menu item = %q, style = %v", item.label, item.style)
	}
	v, ok = syncFirst(a)
	if !ok || v.e.Rel != pending {
		t.Fatalf("want %q queued after checkout sync, got %#v", pending, a.top())
	}
	typeKeys(a, "r", "esc")
	if !a.msgErr || !strings.Contains(a.msg, "synced 1, not pushed: git push: ") || len(a.pushItems()) != 1 || a.gitStatus.pushNotice() != "push Git commits" {
		t.Fatalf("want the failed push reported and Git Push offered, got %q", a.msg)
	}
	git(repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	a.refreshGit()
	if item := a.top().(*menuView).items(a)[0]; item.label != "Sync" || item.style != nil || len(a.pushItems()) != 0 {
		t.Fatalf("up-to-date checkout menu item = %q, style = %v", item.label, item.style)
	}

	if err := gitCheckout(repo).fetch(ctx); err == nil {
		t.Fatal("fetch should fail with an unreachable upstream")
	}

	// A failed fetch (offline) must not stop the sync.
	redraw = make(chan struct{})
	a.startGitFetch(ctx, func() { close(redraw) })
	<-redraw
	a.finishGitFetch()
	if a.gitFetchErr == nil {
		t.Fatal("fetch should fail with an unreachable upstream")
	}
	write(home, independent, "offline edit\n")
	if v, ok := syncFirst(a); !ok || v.e.Rel != independent {
		t.Fatalf("want %q queued after a failed fetch, got %#v (%s)", independent, a.top(), a.msg)
	}
}

// RECHECK-3 6: git's first stderr line stays in the error, whether the
// command's error comes back directly or wrapped (Run joins it with any
// trouble taking the terminal back), and the error chain stays intact.
func TestGitDiagnosticSurvivesWrapping(t *testing.T) {
	dir := t.TempDir()
	write := func(script string) {
		if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	direct := (*exec.Cmd).Run
	wrapped := func(c *exec.Cmd) error { return errors.Join(c.Run(), nil) }
	restoreFailed := errors.New("restore failed")
	alsoFailed := func(c *exec.Cmd) error { return errors.Join(c.Run(), restoreFailed) }
	for _, c := range []struct {
		name, script string
		start        func(*exec.Cmd) error
		want         string
	}{
		{"direct", "echo first >&2; echo second >&2; exit 1\n", direct, "git commit: first: exit status 1"},
		{"wrapped", "echo first >&2; exit 1\n", wrapped, "git commit: first: exit status 1"},
		{"with a restore error", "echo first >&2; exit 1\n", alsoFailed, "git commit: first: exit status 1"},
		{"no stderr", "exit 1\n", wrapped, "git commit: exit status 1"},
	} {
		write(c.script)
		_, err := gitCheckout(dir).runWith(context.Background(), c.start, "commit")
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: %v, want it to start %q", c.name, err, c.want)
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Errorf("%s: the exit error is no longer in the chain: %v", c.name, err)
		}
		if c.start != nil && strings.Contains(c.name, "restore") && !errors.Is(err, restoreFailed) {
			t.Errorf("%s: the restore error was dropped: %v", c.name, err)
		}
	}
	// Stderr is kept only up to a bound.
	// Built-ins only: PATH holds just the fake git.
	write("i=0; while [ $i -lt 20000 ]; do printf %050d 0 >&2; i=$((i+1)); done; exit 1\n")
	if _, err := gitCheckout(dir).runWith(context.Background(), direct, "commit"); err == nil || len(err.Error()) > 8<<10 {
		t.Errorf("a megabyte of stderr gave an error of %d bytes", len(err.Error()))
	}
}

// Git dates a pulled file by the pull. The commit time is the true one,
// but not for a file changed since and not committed.
func TestRepoDate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_COMMITTER_DATE", "2020-01-02T03:04:05Z")
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"add", "."}, {"commit", "-m", "x"}} {
		if args[0] == "add" {
			if err := os.WriteFile(filepath.Join(repo, "file"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=T", "-c", "user.email=t@example.invalid"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	a := &App{st: &state.Store{M: paths.Mapper{Repo: repo}}}
	now := time.Now()
	e := state.Entry{Rel: "file", RepoMod: now}
	git := gitStatus{head: "HEAD", upstream: "origin/main"}
	if got, committed := a.repoDate(e, git); !committed || got.UTC().Year() != 2020 {
		t.Errorf("a pulled file is dated %v", got)
	}
	e.Status, e.LocalMod = state.RepoNewer, now.Add(-time.Hour)
	a.entries, a.gitStatus = []state.Entry{e}, git
	if a.labelNewer(); a.entries[0].Status != state.LocalNewer {
		t.Error("the label disagrees with the dates")
	}
	git.changes = []string{" M file"}
	if got, committed := a.repoDate(e, git); committed || !got.Equal(now) {
		t.Errorf("an uncommitted file is dated %v", got)
	}
	git.changes, e.RepoMod = nil, time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)
	if got, _ := a.repoDate(e, git); !got.Equal(e.RepoMod) {
		t.Errorf("a file edited before its commit is dated %v", got)
	}
}

// Finishing a sync commits what changed, new files too, and pushes it.
func TestSyncCommitsAndPushes(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, k := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(k+"_NAME", "Test")
		t.Setenv(k+"_EMAIL", "test@example.invalid")
	}
	remote, home, repo := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "yurt")
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(remote, "init", "--bare", "-b", "main")
	git(remote, "clone", remote, repo)
	git(repo, "commit", "--allow-empty", "-m", "first")
	git(repo, "push", "-u", "origin", "HEAD")
	a := &App{
		t:       &term.Term{},
		st:      &state.Store{M: paths.Mapper{Home: home, Repo: repo}, L: &fsx.Local{}},
		cfgPath: filepath.Join(t.TempDir(), "yurt.conf"),
		views:   []View{&menuView{}},
		runJob:  (*exec.Cmd).Run,
	}
	a.conf()
	pushed := func(msg, subject string) {
		t.Helper()
		if a.msgErr || a.msg != msg || a.gitStatus.needsPush() {
			t.Fatalf("message %q, status %+v", a.msg, a.gitStatus)
		}
		if got := git(remote, "log", "-1", "--format=%s", "main"); got != subject {
			t.Fatalf("the remote's last commit is %q, want %q", got, subject)
		}
	}
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("new\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := a.st.Add(filepath.Join(home, name), false, nil); err != nil {
			t.Fatal(err)
		}
	}
	a.sync() // the added files match already
	pushed("nothing to sync, pushed to Git", "sync 2 files")
	if err := os.WriteFile(filepath.Join(home, "a"), []byte("edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.sync()
	typeKeys(a, "l", "esc")
	pushed("synced 1, pushed to Git", "sync 1 file")
	a.sync()
	pushed("nothing to sync", "sync 1 file")
}

func TestFirstMessageSkipsBox(t *testing.T) {
	for in, want := range map[string]string{
		"@@@@@@@@\n@  WARNING: UNPROTECTED PRIVATE KEY FILE!  @\n@@@@@@@@\nPermissions 0644\n": "WARNING: UNPROTECTED PRIVATE KEY FILE!",
		"fatal: no upstream\nhint: x\n": "fatal: no upstream",
		"@@@\n":                         "no message",
	} {
		if got := firstMessage(in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
