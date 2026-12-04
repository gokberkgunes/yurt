package state

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The vault is one encrypted file holding many files: a tar archive,
// encrypted to the age key. It sits next to the key, never in the repo,
// so the repo shows neither its files nor their names.

type vfile struct {
	data  []byte
	mode  fs.FileMode
	mtime time.Time
}

var errLocked = errors.New("locked")

// VaultLocked reports whether a vault exists but can't be read yet, so
// its files are unknown.
func (s *Store) VaultLocked() bool {
	if s.vault != nil || s.VaultPath == "" {
		return false
	}
	_, err := os.Stat(s.VaultPath)
	return err == nil
}

// loadVault reads the vault, if the key is unlocked. A missing vault is
// empty.
func (s *Store) loadVault() error {
	s.vault = nil
	if s.Key == nil || s.VaultPath == "" {
		return nil
	}
	b, err := os.ReadFile(s.VaultPath)
	if errors.Is(err, fs.ErrNotExist) {
		s.vault = map[string]vfile{}
		return nil
	}
	if err != nil {
		return err
	}
	plain, err := s.Key.Decrypt(b)
	if err != nil {
		return err
	}
	m := map[string]vfile{}
	tr := tar.NewReader(bytes.NewReader(plain))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		m[h.Name] = vfile{data, fs.FileMode(h.Mode).Perm(), h.ModTime}
	}
	s.vault = m
	return nil
}

// saveVault writes the whole vault again, safely: a temp file, then a
// rename.
func (s *Store) saveVault() error {
	if s.vault == nil {
		return errLocked
	}
	var names []string
	for n := range s.vault {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, n := range names {
		f := s.vault[n]
		h := &tar.Header{Name: n, Mode: int64(f.mode), ModTime: f.mtime, Size: int64(len(f.data)),
			Typeflag: tar.TypeReg, Format: tar.FormatPAX} // PAX keeps exact times
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(f.data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	data, err := s.Key.Encrypt(buf.Bytes())
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.VaultPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vault-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.VaultPath)
}

// vaultEntries lists the vault's files for a scan. A locked vault shows
// as one locked entry.
func (s *Store) vaultEntries(full bool) []Entry {
	if s.vault == nil {
		if _, err := os.Stat(s.VaultPath); err != nil || s.VaultPath == "" {
			return nil
		}
		return []Entry{{Local: s.VaultPath, Vault: true, Enc: true, Status: Locked}}
	}
	var out []Entry
	for p := range s.vault {
		e := Entry{Local: p, Vault: true, Enc: true, System: s.M.IsSystem(p)}
		if e.System != s.System {
			continue
		}
		s.check(&e, full)
		out = append(out, e)
	}
	return out
}

// AddVault puts a local file, or every file under a folder, in the vault.
func (s *Store) AddVault(local string, managed map[string]Entry) (int, error) {
	if s.vault == nil {
		return 0, errLocked
	}
	files, err := s.Files(local, managed)
	var added []string
	for _, f := range files {
		info, e := s.L.Stat(f)
		data, e2 := s.L.Read(f)
		if e = errors.Join(e, e2); e != nil {
			if err == nil {
				err = e
			}
			continue
		}
		s.vault[f] = vfile{data, info.Mode, info.MTime}
		added = append(added, f)
	}
	if len(added) > 0 {
		if e := s.saveVault(); e != nil {
			return 0, e
		}
	}
	for _, f := range added { // a file with #yurt lines keeps only this computer's
		v := s.vault[f]
		if e := s.settle(f, v.data, v.data, v.mode, v.mtime); e != nil && err == nil {
			err = e
		}
	}
	return len(added), err
}
