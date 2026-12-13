package state

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"yurt/internal/diff"
	"yurt/internal/fsx"
	"yurt/internal/merge"
)

// The synced copy of a file is this computer's text of it as the last
// sync left it, on both sides. With it, a difference tells which side
// changed since, and changes on both sides can be merged. Each computer
// keeps its own; an encrypted file's copy is encrypted too. Errors are
// ignored: without a copy, sync asks as it did before.

// syncedPath is where a file's synced copy is kept. Like template
// copies, the folder names the computer and template mode, since both
// change this computer's text.
func (s *Store) syncedPath(e Entry) string {
	if s.SyncedDir == "" {
		return ""
	}
	name := s.Computer
	if name == "" {
		name = "_"
	}
	sum := sha256.Sum256([]byte(e.Local))
	return filepath.Join(s.SyncedDir, name+"."+s.Template, hex.EncodeToString(sum[:]))
}

// synced reads a file's synced copy.
func (s *Store) synced(e Entry) ([]byte, bool) {
	p := s.syncedPath(e)
	if p == "" {
		return nil, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	if !e.Enc {
		return data, true
	}
	if s.Key == nil {
		return nil, false
	}
	if data, err = s.Key.Decrypt(data); err != nil {
		return nil, false
	}
	return data, true
}

// hasSynced reports whether a file has a synced copy, without reading it.
func (s *Store) hasSynced(e Entry) bool {
	p := s.syncedPath(e)
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// keepSynced saves text as a file's synced copy. Big trusted files get
// none: copying those would cost too much.
func (s *Store) keepSynced(e Entry, text []byte) {
	p := s.syncedPath(e)
	if p == "" {
		return
	}
	if s.trusted(e.Local, int64(len(text))) {
		os.Remove(p)
		return
	}
	if e.Enc {
		if s.Key == nil {
			os.Remove(p) // an old copy would no longer be right
			return
		}
		var err error
		if text, err = s.Key.Encrypt(text); err != nil {
			os.Remove(p)
			return
		}
	}
	mode := fs.FileMode(0o600)
	if fsx.WriteAtomic(p, text, fsx.AtomicWriteOptions{Mode: &mode, CreateParents: true}) != nil {
		os.Remove(p)
	}
}

func (s *Store) dropSynced(e Entry) {
	if p := s.syncedPath(e); p != "" {
		os.Remove(p)
	}
}

// changedSince sets the status of a file whose sides differ from its
// synced copy: which side changed, or, if both did, whether they merge.
// It reports false if there is no synced copy to tell by.
func (s *Store) changedSince(e *Entry, local, repo []byte) bool {
	base, ok := s.synced(*e)
	if !ok {
		return false
	}
	switch {
	case bytes.Equal(local, base):
		e.Status = RepoChanged
	case bytes.Equal(repo, base):
		e.Status = LocalChanged
	case diff.Binary(base) || diff.Binary(local) || diff.Binary(repo):
		e.Status = Conflict
	default:
		if _, n := merge.Merge(base, local, repo); n == 0 {
			e.Status = Merged
		} else {
			e.Status = Conflict
		}
	}
	return true
}

// Merge joins both sides of a file with its synced copy. conflicts
// counts the places both changed differently, marked in out.
func (s *Store) Merge(e Entry) (out []byte, conflicts int, err error) {
	base, ok := s.synced(e)
	if !ok {
		return nil, 0, errors.New("no synced copy to merge with")
	}
	local, repo, err := s.Pair(e)
	if err != nil {
		return nil, 0, err
	}
	out, conflicts = merge.Merge(base, local, repo)
	return out, conflicts, nil
}
