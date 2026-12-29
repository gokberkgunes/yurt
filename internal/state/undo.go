package state

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"yurt/internal/fsx"
)

// ErrChangedSince means a file was edited after the choice being undone.
// Undoing would lose that edit, so nothing is written.
var ErrChangedSince = errors.New("changed since, not undone")

// side is one copy of a file: the local file, or the repo's as stored.
type side struct {
	exists bool
	data   []byte
	mode   fs.FileMode
	mtime  time.Time
}

func (a side) same(b side) bool {
	return a.exists == b.exists && a.mode == b.mode && a.mtime.Equal(b.mtime) && bytes.Equal(a.data, b.data)
}

// content tells contents apart. Times and modes don't count: a scan may
// match the times.
type content struct {
	exists bool
	sum    [sha256.Size]byte
}

func (a side) content() content { return content{a.exists, sha256.Sum256(a.data)} }

// change is a side as it was, and what the choice made of it.
type change struct {
	before side
	after  content
}

// Undo puts one file back as it was before a sync choice. It is kept in
// memory only, so no plain text of an encrypted file reaches the disk.
type Undo struct {
	Entry       Entry
	local, repo *change  // nil for a side the choice left alone
	dirs        []string // local folders that didn't exist, deepest first
	record      synced
	recorded    bool
}

// Undoable runs a change to e and returns how to undo it: nil if nothing
// changed. A change that failed halfway can be undone too.
func (s *Store) Undoable(e Entry, do func() error) (*Undo, error) {
	local, err := s.localSide(e)
	if err != nil {
		return nil, err
	}
	repo, err := s.repoSide(e)
	if err != nil {
		return nil, err
	}
	u := &Undo{Entry: e}
	if !local.exists {
		for d := filepath.Dir(e.Local); d != "/" && d != "."; d = filepath.Dir(d) {
			if info, err := s.L.Stat(d); err != nil || info.Exists {
				break
			}
			u.dirs = append(u.dirs, d)
		}
	}
	if s.records == nil {
		s.loadSynced()
	}
	u.record, u.recorded = s.records[syncedKey(e)]

	err = do()

	// A side that can't be read now is taken as changed.
	if now, rerr := s.localSide(e); rerr != nil || !now.same(local) {
		u.local = &change{local, now.content()}
	}
	if now, rerr := s.repoSide(e); rerr != nil || !now.same(repo) {
		u.repo = &change{repo, now.content()}
	}
	if u.local == nil && u.repo == nil {
		return nil, err
	}
	return u, err
}

// PairBefore reads both sides as they were before the choice, as plain
// text: what the choice was about.
func (s *Store) PairBefore(u *Undo) (local, repo []byte, err error) {
	if u.local != nil {
		local = u.local.before.data
	} else if local, err = s.L.Read(u.Entry.Local); err != nil {
		return nil, nil, err
	}
	if u.repo == nil {
		repo, err = s.Repo(u.Entry)
		return local, repo, err
	}
	raw := u.repo.before.data
	if u.Entry.Enc && !u.Entry.Vault {
		if s.Key == nil {
			return nil, nil, errLocked
		}
		if raw, err = s.Key.Decrypt(raw); err != nil {
			return nil, nil, err
		}
	}
	return local, s.render(raw), nil
}

// Undo puts back both sides and the record of the last sync. It writes
// nothing if a side it would replace was edited meanwhile. After another
// error it can be tried again.
func (s *Store) Undo(u *Undo) error {
	e := u.Entry
	if err := s.checkScope(e.Local); err != nil {
		return err
	}
	check := func(c *change, read func(Entry) (side, error)) error {
		if c == nil {
			return nil
		}
		now, err := read(e)
		if err != nil {
			return err
		}
		if p := now.content(); p != c.after && p != c.before.content() {
			return ErrChangedSince
		}
		return nil
	}
	if err := check(u.local, s.localSide); err != nil {
		return err
	}
	if err := check(u.repo, s.repoSide); err != nil {
		return err
	}
	if u.repo != nil {
		if err := s.restoreRepo(e, u.repo.before); err != nil {
			return err
		}
	}
	if u.local != nil {
		if err := s.restoreLocal(e, u.local.before, u.dirs); err != nil {
			return err
		}
	}
	if s.records == nil {
		s.loadSynced()
	}
	if u.recorded {
		s.records[syncedKey(e)] = u.record
		s.recordsChanged = true
	} else {
		s.forget(e)
	}
	s.saveSynced()
	return nil
}

func (s *Store) localSide(e Entry) (side, error) {
	info, err := s.L.Stat(e.Local)
	if err != nil || !info.Exists {
		return side{}, err
	}
	data, err := s.L.Read(e.Local)
	return side{true, data, info.Mode, info.MTime}, err
}

// repoSide reads the repo file as stored: an encrypted one stays encrypted.
func (s *Store) repoSide(e Entry) (side, error) {
	if e.Vault {
		if s.vault == nil {
			return side{}, errLocked
		}
		f, ok := s.vault[e.Local]
		return side{ok, f.data, f.mode, f.mtime}, nil
	}
	p := s.repoPath(e.Rel)
	st, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return side{}, nil
	}
	if err != nil {
		return side{}, err
	}
	data, err := os.ReadFile(p)
	return side{true, data, st.Mode().Perm(), st.ModTime()}, err
}

// restoreRepo writes the repo's copy back. No sync choice makes a repo
// file that wasn't there, so there is never one to remove.
func (s *Store) restoreRepo(e Entry, old side) error {
	if !old.exists {
		return nil
	}
	if e.Vault {
		now, had := s.vault[e.Local]
		s.vault[e.Local] = vfile{old.data, old.mode, old.mtime}
		err := s.saveVault()
		if err != nil { // memory must match the archive
			if had {
				s.vault[e.Local] = now
			} else {
				delete(s.vault, e.Local)
			}
		}
		return err
	}
	return fsx.WriteAtomic(s.repoPath(e.Rel), old.data,
		fsx.AtomicWriteOptions{Mode: &old.mode, MTime: old.mtime, CreateParents: true})
}

// restoreLocal writes the local file back, or removes it if the choice
// made it, with the folders made for it that are empty again.
func (s *Store) restoreLocal(e Entry, old side, dirs []string) error {
	if old.exists {
		return s.L.Write(e.Local, old.data, old.mode, old.mtime, s.dirMode)
	}
	if err := s.L.Remove(e.Local); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, d := range dirs {
		if s.L.Remove(d) != nil {
			break // something else is in it
		}
	}
	return nil
}
