package state

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"yurt/internal/fsx"
	"yurt/internal/paths"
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

// Vault names keep literal filenames, including dots. Only home entries
// move with the user. Earlier versions stored absolute paths without scope.
func (s *Store) vaultName(local string) string {
	if s.LegacyVault {
		return local // ordinary writes must not silently upgrade an old archive
	}
	if rel, ok := paths.Under(s.M.Home, local); ok {
		return "home/" + rel
	}
	return "system" + local
}

func (s *Store) vaultLocal(name string) (string, error) {
	if filepath.IsAbs(name) && name != "/" && filepath.Clean(name) == name {
		return name, nil // legacy: never guess another user's home
	}
	scope, rel, ok := strings.Cut(name, "/")
	if ok && filepath.IsLocal(rel) && rel != "." && filepath.Clean(rel) == rel {
		switch scope {
		case "home":
			return filepath.Join(s.M.Home, rel), nil
		case "system":
			if s.M.IsSystem("/" + rel) {
				return "/" + rel, nil
			}
		}
	}
	return "", fmt.Errorf("invalid vault path %q", name)
}

// loadVault reads the vault, if the key is unlocked. A missing vault is
// empty.
func (s *Store) loadVault() error {
	s.vault = nil
	s.LegacyVault = false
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
	legacy := false
	tr := tar.NewReader(bytes.NewReader(plain))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		local, err := s.vaultLocal(h.Name)
		if err != nil {
			return err
		}
		if _, exists := m[local]; exists {
			return fmt.Errorf("duplicate vault path %q", local)
		}
		legacy = legacy || filepath.IsAbs(h.Name)
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		m[local] = vfile{data, fs.FileMode(h.Mode).Perm(), h.ModTime}
	}
	s.vault = m
	s.LegacyVault = legacy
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
		h := &tar.Header{Name: s.vaultName(n), Mode: int64(f.mode), ModTime: f.mtime, Size: int64(len(f.data)),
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
	return fsx.WriteAtomic(s.VaultPath, data, fsx.AtomicWriteOptions{CreateParents: true})
}

// UpgradeVault rereads the archive so a stale screen cannot overwrite newer entries.
func (s *Store) UpgradeVault() error {
	if err := s.loadVault(); err != nil {
		return err
	}
	if !s.LegacyVault {
		return errors.New("no legacy vault to upgrade")
	}
	s.LegacyVault = false
	if err := s.saveVault(); err != nil {
		s.LegacyVault = true
		return err
	}
	return nil
}

// vaultEntries lists the vault's files for a scan. A locked vault shows
// as one locked entry.
func (s *Store) vaultEntries(full bool) []Entry {
	if s.Profiles.Empty() {
		return nil
	}
	if s.vault == nil {
		if _, err := os.Stat(s.VaultPath); err != nil || s.VaultPath == "" {
			return nil
		}
		return []Entry{{Local: s.VaultPath, Vault: true, Enc: true, Status: Locked}}
	}
	var out []Entry
	for p := range s.vault {
		e := Entry{Local: p, Vault: true, Enc: true, System: s.M.IsSystem(p)}
		if e.System != s.System || !s.InScope(p) {
			continue
		}
		s.check(&e, full)
		out = append(out, e)
	}
	return out
}

// AddVault puts a local file, or every file under a folder, in the vault.
func (s *Store) AddVault(local string, managed map[string]Entry) (int, error) {
	return s.ApplyAdd(s.PlanAdd([]string{local}, managed), AddToVault, managed)
}

func (s *Store) finishVaultAdd(added []string, err error) (int, error) {
	if e := s.saveVault(); e != nil {
		for _, f := range added {
			delete(s.vault, f)
		}
		return 0, e
	}
	for _, f := range added { // a file with #yurt lines keeps only this computer's
		v := s.vault[f]
		if e := s.settle(f, v.data, v.data, v.mode, v.mtime); e != nil && err == nil {
			err = e
		} else if e == nil {
			s.synced(Entry{Local: f, Vault: true, Enc: true}, s.render(v.data))
		}
	}
	return len(added), err
}
