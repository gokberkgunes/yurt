package state

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"yurt/internal/diff"
	"yurt/internal/fsx"
	"yurt/internal/merge"
)

// Each computer records, for every file, how the last sync left it: a
// fingerprint of this computer's text, and the Git object that held the
// repo file then. No copy of any file is kept. The fingerprint tells
// which side changed since. The Git object, or failing that the file's
// Git history, gives the old text to merge changes from both sides.
// Errors are ignored: without a record, sync goes by the times.

// synced is one file's record.
type synced struct {
	fp   string // fingerprint of this computer's text
	blob string // Git object of the repo file, "" if unknown
	// The local file's size and time when fp was taken. While they
	// stay the same, a scan needn't take the fingerprint again.
	size, mtime int64
	profiles    string // active names when the local copy was last synchronized
}

// syncedPath is the record file. Like template copies, it names the
// computer and template mode, since both change this computer's text.
func (s *Store) syncedPath() string {
	if s.SyncedDir == "" {
		return ""
	}
	name := s.Computer
	if name == "" {
		name = "_"
	}
	return filepath.Join(s.SyncedDir, name+"."+s.Template)
}

// syncedKey names a file in the record without its path in clear.
func syncedKey(e Entry) string {
	sum := sha256.Sum256([]byte(e.Local))
	return hex.EncodeToString(sum[:])
}

// loadSynced reads the record, once per scan.
func (s *Store) loadSynced() {
	s.records, s.recordsChanged = map[string]synced{}, false
	p := s.syncedPath()
	if p == "" {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 6 && len(f) != 5 && len(f) != 3 { // 3: from before sizes and times
			continue
		}
		r := synced{fp: f[1]}
		if f[2] != "-" {
			r.blob = f[2]
		}
		if len(f) == 6 {
			r.profiles = f[5]
		}
		if len(f) >= 5 {
			r.size, _ = strconv.ParseInt(f[3], 10, 64)
			r.mtime, _ = strconv.ParseInt(f[4], 10, 64)
		}
		s.records[f[0]] = r
	}
}

// saveSynced writes the record if it changed: one write for a whole scan.
func (s *Store) saveSynced() {
	p := s.syncedPath()
	if p == "" || !s.recordsChanged {
		return
	}
	var b bytes.Buffer
	for k, r := range s.records {
		blob := r.blob
		if blob == "" {
			blob = "-"
		}
		fmt.Fprintf(&b, "%s %s %s %d %d", k, r.fp, blob, r.size, r.mtime)
		if r.profiles != "" {
			fmt.Fprintf(&b, " %s", r.profiles)
		}
		b.WriteByte('\n')
	}
	mode := fs.FileMode(0o600)
	if fsx.WriteAtomic(p, b.Bytes(), fsx.AtomicWriteOptions{Mode: &mode, CreateParents: true}) == nil {
		s.recordsChanged = false
	}
}

// fingerprint of a file's text. An encrypted file's is keyed, so the
// record can't be used to guess its text. "" while locked.
func (s *Store) fingerprint(e Entry, text []byte) string {
	if e.Enc {
		if s.Key == nil {
			return ""
		}
		fp := s.Key.Fingerprint(text)
		return hex.EncodeToString(fp[:])
	}
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}

// record notes how a file stands after a sync: text is this computer's
// text, mtime the local file's time. blob is the Git object of its repo
// file, "" if unknown.
func (s *Store) record(e Entry, text []byte, blob string, mtime time.Time) {
	if s.syncedPath() == "" {
		return
	}
	if s.records == nil {
		s.loadSynced()
	}
	fp := s.fingerprint(e, text)
	if fp == "" {
		s.forget(e)
		return
	}
	old, ok := s.records[syncedKey(e)]
	if ok && old.fp == fp && blob == "" {
		blob = old.blob
	}
	r := synced{fp, blob, int64(len(text)), mtime.UnixNano(), s.profileNames()}
	if ok && old == r {
		return
	}
	s.records[syncedKey(e)] = r
	s.recordsChanged = true
}

func (s *Store) profileNames() string { return strings.Join(s.Profiles.Active, ",") }

// A change of profiles can change a template without changing either
// timestamp or size. Compare once before trusting metadata again.
func (s *Store) sameProfiles(e Entry) bool {
	return s.records[syncedKey(e)].profiles == s.profileNames()
}

// fresh reports whether a file's record was taken at this size and time,
// so its fingerprint needn't be taken again.
func (s *Store) fresh(e Entry, size int64, mtime time.Time) bool {
	r, ok := s.records[syncedKey(e)]
	return ok && r.profiles == s.profileNames() && r.size == size && r.mtime == mtime.UnixNano()
}

// synced records a file as the sync just left it, keeping its repo file
// in Git's store so the old text can be found again, and saves.
func (s *Store) synced(e Entry, text []byte) {
	var mtime time.Time
	if info, err := s.L.Stat(e.Local); err == nil {
		mtime = info.MTime
	}
	s.record(e, text, s.storeBlob(e), mtime)
	s.saveSynced()
}

func (s *Store) forget(e Entry) {
	if s.records == nil {
		s.loadSynced()
	}
	if _, ok := s.records[syncedKey(e)]; ok {
		delete(s.records, syncedKey(e))
		s.recordsChanged = true
	}
}

func (s *Store) recorded(e Entry) bool {
	_, ok := s.records[syncedKey(e)]
	return ok
}

// changedSince sets the status of a file whose sides differ from how the
// last sync left them: which side changed, or, if both did, whether
// they merge. It reports false if the file has no record to tell by.
func (s *Store) changedSince(e *Entry, local, repo []byte) bool {
	r, ok := s.records[syncedKey(*e)]
	if !ok {
		return false
	}
	switch r.fp {
	case s.fingerprint(*e, local):
		e.Status = RepoChanged
		return true
	case s.fingerprint(*e, repo):
		e.Status = LocalChanged
		return true
	}
	e.Status = Conflict
	if diff.Binary(local) || diff.Binary(repo) {
		return true
	}
	if base, ok := s.base(*e, r); ok {
		if _, n := merge.Merge(base, local, repo); n == 0 {
			e.Status = Merged
		}
	}
	return true
}

// Merge joins both sides of a file with its text from the last sync.
// conflicts counts the places both changed differently, marked in out.
func (s *Store) Merge(e Entry) (out []byte, conflicts int, err error) {
	r, ok := s.records[syncedKey(e)]
	if !ok {
		return nil, 0, errors.New("no record of the last sync to merge with")
	}
	base, ok := s.base(e, r)
	if !ok {
		return nil, 0, errors.New("the last synced version is not in Git: keep one side or edit")
	}
	local, repo, err := s.Pair(e)
	if err != nil {
		return nil, 0, err
	}
	out, conflicts = merge.Merge(base, local, repo)
	return out, conflicts, nil
}

// base finds this computer's text as the last sync left it: from the
// recorded Git object, else from the repo file's recent history. Only a
// text that matches the fingerprint counts.
func (s *Store) base(e Entry, r synced) ([]byte, bool) {
	if e.Vault || !s.isGit() {
		return nil, false
	}
	blobs := s.history(e.Rel)
	if r.blob != "" {
		blobs = append([]string{r.blob}, blobs...)
	}
	for _, id := range blobs {
		raw, err := s.git("cat-file", "blob", id)
		if err != nil {
			continue
		}
		if e.Enc {
			if s.Key == nil {
				return nil, false
			}
			if raw, err = s.Key.Decrypt(raw); err != nil {
				continue
			}
		}
		if text := s.render(raw); s.fingerprint(e, text) == r.fp {
			return text, true
		}
	}
	return nil, false
}

// history lists the Git objects a repo file had in its last 30
// commits, newest first.
func (s *Store) history(rel string) []string {
	out, err := s.git("log", "-n", "30", "--format=", "--raw", "--no-abbrev", "--no-renames", "--", rel)
	if err != nil {
		return nil
	}
	var ids []string
	for _, line := range strings.Split(string(out), "\n") {
		// :100644 100644 <old> <new> M\tpath
		if f := strings.Fields(line); len(f) >= 5 && strings.HasPrefix(f[0], ":") && strings.Trim(f[3], "0") != "" {
			ids = append(ids, f[3])
		}
	}
	return ids
}

// storeBlob puts a repo file in Git's store, as git add would, and
// returns its object. "" for the vault, or without Git.
func (s *Store) storeBlob(e Entry) string {
	if e.Vault || e.Rel == "" || !s.isGit() {
		return ""
	}
	out, err := s.git("hash-object", "-w", "--", e.Rel)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// isGit reports whether the repo is a Git checkout of its own.
func (s *Store) isGit() bool {
	_, err := os.Lstat(filepath.Join(s.M.Repo, ".git"))
	return err == nil
}

func (s *Store) git(args ...string) ([]byte, error) {
	cmd := exec.CommandContext(context.Background(), "git", append([]string{"-C", s.M.Repo}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_LITERAL_PATHSPECS=1")
	return cmd.Output()
}
