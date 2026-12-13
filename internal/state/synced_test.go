package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yurt/internal/crypt"
)

const five = "a\nb\nc\nd\ne\n"

// syncedSetup is a store that keeps synced copies, with one plain file
// added: the state after its first sync.
func syncedSetup(t *testing.T) (s *Store, local, repo string) {
	s, home := setup(t)
	s.SyncedDir = filepath.Join(home, ".local/state/yurt/synced")
	local = filepath.Join(home, ".zshrc")
	write(t, local, five, time.Now().Add(-time.Hour))
	if _, err := s.Add(local, false, nil); err != nil {
		t.Fatal(err)
	}
	return s, local, filepath.Join(s.M.Repo, "zshrc.dot")
}

func status(t *testing.T, s *Store, local string) Entry {
	t.Helper()
	es, err := s.Scan(true)
	if err != nil {
		t.Fatal(err)
	}
	return find(es, local)
}

// The other computer's change arrives with a newer time, as git pull
// gives it. Edited here earlier, the old way called it "repo newer" and
// r threw the local edit away; now both edits merge.
func TestSyncedTellsWhichSideChanged(t *testing.T) {
	s, local, repo := syncedSetup(t)
	earlier, now := time.Now().Add(-time.Minute), time.Now()

	write(t, repo, "a\nb\nc\nd\nE\n", now)
	if e := status(t, s, local); e.Status != RepoChanged {
		t.Fatalf("only the repo changed: %v", e.Status)
	}

	write(t, local, "A\nb\nc\nd\ne\n", earlier)
	e := status(t, s, local)
	if e.Status != Merged {
		t.Fatalf("both changed, far apart: %v", e.Status)
	}
	out, n, err := s.Merge(e)
	if err != nil || n != 0 || string(out) != "A\nb\nc\nd\nE\n" {
		t.Fatalf("merge: %q %d %v", out, n, err)
	}
	if err := s.UseBoth(e, out); err != nil {
		t.Fatal(err)
	}
	if e := status(t, s, local); e.Status != Same || read(t, local) != "A\nb\nc\nd\nE\n" || read(t, repo) != "A\nb\nc\nd\nE\n" {
		t.Fatalf("after merging: %v %q %q", e.Status, read(t, local), read(t, repo))
	}

	write(t, local, "A\nb\nc\nd\nE\nf\n", now)
	if e := status(t, s, local); e.Status != LocalChanged {
		t.Fatalf("only local changed: %v", e.Status)
	}
	if err := s.UseLocal(status(t, s, local)); err != nil {
		t.Fatal(err)
	}

	write(t, local, "A\nb\nX\nd\nE\nf\n", earlier)
	write(t, repo, "A\nb\nY\nd\nE\nf\n", now)
	e = status(t, s, local)
	if e.Status != Conflict {
		t.Fatalf("both changed the same line: %v", e.Status)
	}
	if out, n, _ := s.Merge(e); n != 1 || !strings.Contains(string(out), "X\n=======\nY\n") {
		t.Fatalf("conflict: %d %q", n, out)
	}
}

// Taking one side settles the file: the next change is told apart again.
func TestSyncedFollowsEveryChoice(t *testing.T) {
	s, local, repo := syncedSetup(t)
	write(t, local, "local\n", time.Now())
	write(t, repo, "repo\n", time.Now())
	if err := s.UseRepo(status(t, s, local)); err != nil {
		t.Fatal(err)
	}
	write(t, local, "repo\nmore\n", time.Now())
	if e := status(t, s, local); e.Status != LocalChanged {
		t.Fatalf("after taking the repo side: %v", e.Status)
	}
	if err := s.Remove(status(t, s, local)); err != nil {
		t.Fatal(err)
	}
	if s.hasSynced(Entry{Local: local}) {
		t.Fatal("a removed file keeps its synced copy")
	}
}

// Files that match get a synced copy on the first scan, also without
// being read in full, so files from before synced copies work too.
func TestFirstScanKeepsSynced(t *testing.T) {
	s, local, repo := syncedSetup(t)
	os.RemoveAll(s.SyncedDir)
	if _, err := s.Scan(false); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "a\nb\nc\nd\nE\n", time.Now())
	if e := status(t, s, local); e.Status != RepoChanged {
		t.Fatalf("want repo changed, got %v", e.Status)
	}
}

// Without a synced copy, sync falls back to the times.
func TestNoSyncedUsesTimes(t *testing.T) {
	s, local, repo := syncedSetup(t)
	os.RemoveAll(s.SyncedDir)
	s.SyncedDir = ""
	write(t, repo, "a\nb\nc\nd\nE\n", time.Now())
	if e := status(t, s, local); e.Status != RepoNewer {
		t.Fatalf("want repo newer, got %v", e.Status)
	}
}

// An encrypted file's synced copy is encrypted, and its changes merge
// like any other.
func TestSyncedEncrypted(t *testing.T) {
	s, home := setup(t)
	s.SyncedDir = filepath.Join(home, ".local/state/yurt/synced")
	k, err := crypt.Generate(filepath.Join(home, "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	s.Key = k
	local := filepath.Join(home, ".netrc")
	write(t, local, "secret one\nb\nc\nd\nsecret two\n", time.Now().Add(-time.Hour))
	if _, err := s.Add(local, true, nil); err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(s.syncedPath(Entry{Local: local}))
	if err != nil || strings.Contains(string(stored), "secret") {
		t.Fatalf("synced copy of an encrypted file is plain text or missing: %v", err)
	}
	e := status(t, s, local)
	if err := s.writeRepo(e.Rel, []byte("secret one\nb\nc\nd\nsecret 2\n"), true, 0o600, time.Now()); err != nil {
		t.Fatal(err)
	}
	write(t, local, "secret 1\nb\nc\nd\nsecret two\n", time.Now().Add(-time.Minute))
	e = status(t, s, local)
	out, n, err := s.Merge(e)
	if e.Status != Merged || err != nil || n != 0 || string(out) != "secret 1\nb\nc\nd\nsecret 2\n" {
		t.Fatalf("%v %q %d %v", e.Status, out, n, err)
	}
	s.Key = nil
	if e := status(t, s, local); e.Status != Locked {
		t.Fatalf("locked key: %v", e.Status)
	}
}
