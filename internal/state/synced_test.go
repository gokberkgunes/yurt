package state

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yurt/internal/crypt"
)

const five = "a\nb\nc\nd\ne\n"

// gitRepo makes the repo a Git checkout, with Git's settings kept to
// the test.
func gitRepo(t *testing.T, s *Store) {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull,
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t",
	} {
		t.Setenv(k, v)
	}
	os.MkdirAll(s.M.Repo, 0o700)
	if _, err := s.git("init", "-q"); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.git("add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.git("commit", "-q", "-m", "sync"); err != nil {
		t.Fatal(err)
	}
}

// syncedSetup is a store that keeps a record, with one plain file
// added: the state after its first sync.
func syncedSetup(t *testing.T, withGit bool) (s *Store, local, repo string) {
	s, home := setup(t)
	s.SyncedDir = filepath.Join(home, ".local/state/yurt/records")
	if withGit {
		gitRepo(t, s)
	}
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
	s, local, repo := syncedSetup(t, true)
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

// The record holds no file's text: only fingerprints and Git objects.
func TestSyncedKeepsNoCopy(t *testing.T) {
	s, _, _ := syncedSetup(t, true)
	data, err := os.ReadFile(s.syncedPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "a\nb") || len(data) > 200 {
		t.Fatalf("record holds more than fingerprints: %q", data)
	}
	if files, _ := os.ReadDir(s.SyncedDir); len(files) != 1 {
		t.Fatalf("want one record file, got %d", len(files))
	}
}

// Taking one side settles the file: the next change is told apart again.
func TestSyncedFollowsEveryChoice(t *testing.T) {
	s, local, repo := syncedSetup(t, true)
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
	s.loadSynced()
	if s.recorded(Entry{Local: local}) {
		t.Fatal("a removed file keeps its record")
	}
}

// Files from before records get one on the first scan, also without
// being read in full. Their old text then comes from Git history: the
// version that matches the record, not the newest, which here is the
// other computer's.
func TestFirstScanRecordsAndMergesFromHistory(t *testing.T) {
	s, local, repo := syncedSetup(t, true)
	commit(t, s)
	os.RemoveAll(s.SyncedDir)
	if _, err := s.Scan(false); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "a\nb\nc\nd\nE\n", time.Now())
	commit(t, s)
	if e := status(t, s, local); e.Status != RepoChanged {
		t.Fatalf("want repo changed, got %v", e.Status)
	}
	write(t, local, "A\nb\nc\nd\ne\n", time.Now().Add(-time.Minute))
	e := status(t, s, local)
	if out, n, err := s.Merge(e); e.Status != Merged || err != nil || n != 0 || string(out) != "A\nb\nc\nd\nE\n" {
		t.Fatalf("%v %q %d %v", e.Status, out, n, err)
	}
}

// Without Git there is no old text: which side changed is still known,
// but both changed is a conflict to settle by hand.
func TestSyncedWithoutGit(t *testing.T) {
	s, local, repo := syncedSetup(t, false)
	write(t, repo, "a\nb\nc\nd\nE\n", time.Now())
	if e := status(t, s, local); e.Status != RepoChanged {
		t.Fatalf("want repo changed, got %v", e.Status)
	}
	write(t, local, "A\nb\nc\nd\ne\n", time.Now().Add(-time.Minute))
	e := status(t, s, local)
	if _, _, err := s.Merge(e); e.Status != Conflict || err == nil {
		t.Fatalf("want a conflict that can't merge: %v %v", e.Status, err)
	}
}

// Without a record, sync falls back to the times.
func TestNoRecordUsesTimes(t *testing.T) {
	s, local, repo := syncedSetup(t, false)
	os.RemoveAll(s.SyncedDir)
	s.SyncedDir = ""
	write(t, repo, "a\nb\nc\nd\nE\n", time.Now())
	if e := status(t, s, local); e.Status != RepoNewer {
		t.Fatalf("want repo newer, got %v", e.Status)
	}
}

// An encrypted file's fingerprint is keyed, so the record can't be used
// to guess the text, and its changes merge like any other's.
func TestSyncedEncrypted(t *testing.T) {
	s, home := setup(t)
	s.SyncedDir = filepath.Join(home, ".local/state/yurt/records")
	gitRepo(t, s)
	k, err := crypt.Generate(filepath.Join(home, "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	s.Key = k
	local := filepath.Join(home, ".netrc")
	const secret = "secret one\nb\nc\nd\nsecret two\n"
	write(t, local, secret, time.Now().Add(-time.Hour))
	if _, err := s.Add(local, true, nil); err != nil {
		t.Fatal(err)
	}
	record, err := os.ReadFile(s.syncedPath())
	plain := sha256.Sum256([]byte(secret))
	if err != nil || strings.Contains(string(record), "secret") || strings.Contains(string(record), hex.EncodeToString(plain[:])) {
		t.Fatalf("record of an encrypted file shows its text or a plain hash of it (%v)", err)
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

// A file in the vault has no Git history: which side changed is known,
// but both changed is settled by hand.
func TestSyncedVault(t *testing.T) {
	s, home := setup(t)
	s.SyncedDir = filepath.Join(home, ".local/state/yurt/records")
	s.VaultPath = filepath.Join(home, "vault.age")
	k, err := crypt.Generate(filepath.Join(home, "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	s.Key = k
	if err := s.loadVault(); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(home, ".pgpass")
	write(t, local, five, time.Now().Add(-time.Hour))
	if _, err := s.AddVault(local, nil); err != nil {
		t.Fatal(err)
	}
	write(t, local, "A\nb\nc\nd\ne\n", time.Now())
	if e := status(t, s, local); e.Status != LocalChanged {
		t.Fatalf("want changed here, got %v", e.Status)
	}
}

// A full check of unchanged files leaves the record alone: no file's
// fingerprint is taken again, and nothing is written.
func TestFullScanKeepsRecord(t *testing.T) {
	s, local, _ := syncedSetup(t, true)
	status(t, s, local)
	st, err := os.Stat(s.syncedPath())
	if err != nil {
		t.Fatal(err)
	}
	before := st.ModTime()
	time.Sleep(10 * time.Millisecond)
	status(t, s, local)
	if st, _ := os.Stat(s.syncedPath()); !st.ModTime().Equal(before) {
		t.Fatal("a full check of unchanged files wrote the record again")
	}
	if !s.fresh(find(mustScan(t, s), local), int64(len(five)), localTime(t, local)) {
		t.Fatal("record lost the file's size and time")
	}
}

// An old record line, without size and time, still counts.
func TestOldRecordLines(t *testing.T) {
	s, local, repo := syncedSetup(t, true)
	data, _ := os.ReadFile(s.syncedPath())
	f := strings.Fields(string(data))
	os.WriteFile(s.syncedPath(), []byte(strings.Join(f[:3], " ")+"\n"), 0o600)
	write(t, repo, "a\nb\nc\nd\nE\n", time.Now())
	if e := status(t, s, local); e.Status != RepoChanged {
		t.Fatalf("want repo changed, got %v", e.Status)
	}
}

func mustScan(t *testing.T, s *Store) []Entry {
	t.Helper()
	es, err := s.Scan(false)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func localTime(t *testing.T, p string) time.Time {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.ModTime()
}
