// Package state scans the repo, compares it with local files and applies
// changes.
package state

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"yurt/internal/config"
	"yurt/internal/crypt"
	"yurt/internal/fsx"
	"yurt/internal/paths"
	"yurt/internal/tmpl"
)

// Status of a managed file.
type Status int

const (
	Same       Status = iota
	LocalNewer        // differ, local is newer
	RepoNewer         // differ, repo is newer
	Differ            // differ, same mtime
	Missing           // gone locally
	Locked            // encrypted, key not loaded
	Broken            // can't read or bad name
	// With a synced copy, which side changed since the last sync:
	LocalChanged // only local
	RepoChanged  // only the repo
	Merged       // both, on different lines
	Conflict     // both, on the same lines
)

// Entry is one managed file.
type Entry struct {
	Rel      string // repo-relative
	Local    string // absolute local path
	Enc      bool
	Vault    bool // in the vault, not the repo
	System   bool
	Status   Status
	LocalMod time.Time
	RepoMod  time.Time
	Err      error
}

// Store ties everything together.
type Store struct {
	M          paths.Mapper
	L          *fsx.Local
	Key        *crypt.Key
	Ignore     paths.Ignore
	Profiles   config.Profiles
	ProfileErr error
	System     bool // system mode
	// Computer is this computer's name, "" while unknown.
	Computer string
	// MtimeFrom is the side whose time is copied when both sides match
	// but their times differ: "repo", "local" or "none" (leave both).
	MtimeFrom string
	// Template is how repo files hold one computer's lines: "block",
	// "line" or "both".
	Template string
	// CopyDir keeps this computer's version of each template, so the
	// quick check needn't read it. "": none kept.
	CopyDir string
	// TrustOver and TrustExt: files bigger than TrustOver bytes (0: none)
	// or with one of the extensions get only the quick check.
	TrustOver int64
	TrustExt  []string
	// TrustBinaries gives files that are not text, such as programs,
	// PDFs and images, only the quick check too.
	TrustBinaries bool
	// SyncedDir holds each computer's record of how the last sync left
	// every file. "": none kept.
	SyncedDir      string
	records        map[string]synced // the record, read by each scan
	recordsChanged bool
	VaultPath      string           // the vault file, next to the key
	vault          map[string]vfile // nil while locked
	LegacyVault    bool             // unlocked archive still contains absolute paths
}

func (s *Store) repoPath(rel string) string { return filepath.Join(s.M.Repo, rel) }

// IgnoreRel is the path used for ignore matching.
func (s *Store) IgnoreRel(local string) string {
	if rel, ok := paths.Under(s.M.Home, local); ok {
		return rel
	}
	return local
}

// InScope only examines the path. Inactive files must never be read or
// have their timestamps updated during a scan.
func (s *Store) InScope(local string) bool {
	return s.ProfileErr == nil && s.Profiles.Includes(s.IgnoreRel(local))
}

func (s *Store) checkScope(local string) error {
	if s.ProfileErr != nil {
		return s.ProfileErr
	}
	if !s.InScope(local) {
		return fmt.Errorf("%s is outside active profiles. Press p to assign it", s.M.Short(local))
	}
	return nil
}

// walkRepository maps stored names without reading file contents.
func (s *Store) walkRepository(yield func(Entry)) error {
	return filepath.WalkDir(s.M.Repo, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == s.M.Repo {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(s.M.Repo, p)
		local, enc, system, err := s.M.ToLocal(rel)
		if err != nil {
			yield(Entry{Rel: rel, Local: rel, Status: Broken, Err: err})
		} else if system == s.System {
			yield(Entry{Rel: rel, Local: local, Enc: enc, System: system})
		}
		return nil
	})
}

// Scan reads the repo and compares every file. With full false, a file
// whose two sides have the same time (and size, if not encrypted) counts
// as same without being read.
func (s *Store) Scan(full bool) ([]Entry, error) {
	if s.ProfileErr != nil {
		return nil, s.ProfileErr
	}
	if err := os.MkdirAll(s.M.Repo, 0o700); err != nil {
		return nil, err
	}
	verr := s.loadVault()
	s.loadSynced()
	defer s.saveSynced()
	var out []Entry
	err := s.walkRepository(func(e Entry) {
		if e.Status != Broken {
			if !s.InScope(e.Local) {
				return
			}
			s.check(&e, full)
		}
		out = append(out, e)
	})
	if verr != nil {
		// Unlocking again cannot repair an unreadable archive.
		out = append(out, Entry{Local: s.VaultPath, Vault: true, Enc: true, Status: Broken, Err: verr})
	} else {
		out = append(out, s.vaultEntries(full)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Local < out[j].Local })
	return out, errors.Join(err, verr)
}

// repoStat is the repo side's mode, time and size: the repo file, or the
// vault's copy.
func (s *Store) repoStat(e Entry) (fs.FileMode, time.Time, int64, error) {
	if e.Vault {
		f, ok := s.vault[e.Local]
		if !ok {
			return 0, time.Time{}, 0, errLocked
		}
		return f.mode, f.mtime, int64(len(f.data)), nil
	}
	st, err := os.Stat(s.repoPath(e.Rel))
	if err != nil {
		return 0, time.Time{}, 0, err
	}
	return st.Mode().Perm(), st.ModTime(), st.Size(), nil
}

// putRepo writes the repo side: the repo file, or the vault's copy.
func (s *Store) putRepo(e Entry, data []byte, mode fs.FileMode, mtime time.Time) error {
	if e.Vault {
		if s.vault == nil {
			return errLocked
		}
		s.vault[e.Local] = vfile{data, mode, mtime}
		return s.saveVault()
	}
	return s.writeRepo(e.Rel, data, e.Enc, mode, mtime)
}

func (s *Store) check(e *Entry, full bool) {
	_, rmod, rsize, err := s.repoStat(*e)
	if err != nil {
		e.Status, e.Err = Broken, err
		return
	}
	e.RepoMod = rmod
	info, err := s.L.Stat(e.Local)
	if err != nil {
		e.Status, e.Err = Broken, err
		return
	}
	if !info.Exists {
		e.Status = Missing
		if e.Enc && s.Key == nil {
			e.Status = Locked // unlock before offering restore or restore all
		}
		return
	}
	if info.Dir {
		e.Status, e.Err = Broken, errors.New("is a folder locally")
		return
	}
	e.LocalMod = info.MTime
	if s.sameProfiles(*e) && (!full || s.trusted(*e, info.Size)) && info.MTime.Equal(e.RepoMod) && (e.Enc || info.Size == rsize || info.Size == s.copySize(*e)) {
		e.Status = Same
		// A first scan records each file that matches, but doesn't read
		// big trusted files for it.
		if !s.recorded(*e) && (!e.Enc || s.Key != nil) && !s.trusted(*e, info.Size) {
			if local, err := s.L.Read(e.Local); err == nil {
				s.record(*e, local, "", info.MTime)
			}
		}
		return
	}
	if e.Enc && s.Key == nil {
		e.Status = Locked
		return
	}
	local, err := s.L.Read(e.Local)
	raw, err2 := s.rawRepo(*e)
	if err = errors.Join(err, err2); err != nil {
		e.Status, e.Err = Broken, err
		return
	}
	repo := s.render(raw)
	defer func() { s.keepCopy(*e, raw, repo) }() // after the times match
	switch {
	case bytes.Equal(local, repo):
		e.Status = Same
		s.matchTimes(e) // so the next quick check skips it
		if !s.fresh(*e, int64(len(local)), e.LocalMod) {
			s.record(*e, local, "", e.LocalMod)
		}
	case s.changedSince(e, local, repo): // sets the status
	case e.LocalMod.After(e.RepoMod):
		e.Status = LocalNewer
	case e.RepoMod.After(e.LocalMod):
		e.Status = RepoNewer
	default:
		e.Status = Differ
	}
}

// trusted reports whether a file gets only the quick check, even in a
// full scan: a big file, one with a trusted extension or, with
// TrustBinaries, one that is not text.
func (s *Store) trusted(e Entry, size int64) bool {
	if s.TrustOver > 0 && size > s.TrustOver {
		return true
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(e.Local), "."))
	if ext != "" && slices.Contains(s.TrustExt, ext) {
		return true
	}
	return s.TrustBinaries && s.binary(e)
}

// matchTimes gives both sides of a same file the same time, taken from
// the side MtimeFrom names. Errors are ignored: it is only a speedup.
func (s *Store) matchTimes(e *Entry) {
	if s.MtimeFrom == "none" || e.LocalMod.Equal(e.RepoMod) {
		return
	}
	if s.MtimeFrom == "local" {
		if e.Vault {
			f := s.vault[e.Local]
			f.mtime = e.LocalMod
			s.vault[e.Local] = f
			if s.saveVault() == nil {
				e.RepoMod = e.LocalMod
			}
		} else if os.Chtimes(s.repoPath(e.Rel), e.LocalMod, e.LocalMod) == nil {
			e.RepoMod = e.LocalMod
		}
	} else if s.L.Touch(e.Local, e.RepoMod) == nil {
		e.LocalMod = e.RepoMod
	}
}

// copyPath is where this computer's version of a template is kept. The
// folder names the computer and template mode, so a change of either
// never uses an old copy.
func (s *Store) copyPath(rel string) string {
	name := s.Computer
	if name == "" {
		name = "_"
	}
	return filepath.Join(s.CopyDir, name+"."+s.Template, rel)
}

// copySize is the size of this computer's version of a template, if a
// copy of it is kept and is as new as the repo file. -1 if not.
func (s *Store) copySize(e Entry) int64 {
	if s.CopyDir == "" || e.Enc || e.Vault {
		return -1
	}
	st, err := os.Stat(s.copyPath(e.Rel))
	if err != nil || !st.ModTime().Equal(e.RepoMod) {
		return -1
	}
	return st.Size()
}

// keepCopy saves this computer's version of a template, with the repo
// file's time, or removes the copy of a file that is no template.
// Encrypted files never get one: it would be plain text on disk. Errors
// are ignored: it is only a speedup.
func (s *Store) keepCopy(e Entry, raw, repo []byte) {
	if s.CopyDir == "" || e.Enc || e.Vault {
		return
	}
	p := s.copyPath(e.Rel)
	if bytes.Equal(raw, repo) {
		os.Remove(p)
		return
	}
	if st, err := os.Stat(p); err == nil && st.ModTime().Equal(e.RepoMod) && st.Size() == int64(len(repo)) {
		return
	}
	_ = fsx.WriteAtomic(p, repo, fsx.AtomicWriteOptions{MTime: e.RepoMod, CreateParents: true})
}

// Repo reads the plain repo content, as this computer gets it.
func (s *Store) Repo(e Entry) ([]byte, error) {
	raw, err := s.rawRepo(e)
	if err != nil {
		return nil, err
	}
	return s.render(raw), nil
}

func (s *Store) render(raw []byte) []byte {
	return tmpl.Render(raw, s.Computer, s.Template, s.Profiles.Active...)
}

// rawRepo reads the plain repo content, with every computer's lines.
func (s *Store) rawRepo(e Entry) ([]byte, error) {
	if e.Vault {
		f, ok := s.vault[e.Local]
		if !ok {
			return nil, errLocked
		}
		return f.data, nil
	}
	b, err := os.ReadFile(s.repoPath(e.Rel))
	if err != nil || !e.Enc {
		return b, err
	}
	if s.Key == nil {
		return nil, errors.New("locked")
	}
	return s.Key.Decrypt(b)
}

// Pair reads both sides as plain text.
func (s *Store) Pair(e Entry) (local, repo []byte, err error) {
	if local, err = s.L.Read(e.Local); err != nil {
		return nil, nil, err
	}
	repo, err = s.Repo(e)
	return local, repo, err
}

func (s *Store) writeRepo(rel string, plain []byte, enc bool, mode fs.FileMode, mtime time.Time) error {
	data := plain
	if enc {
		if s.Key == nil {
			return errors.New("locked")
		}
		var err error
		if data, err = s.Key.Encrypt(plain); err != nil {
			return err
		}
	}
	mode |= 0o600
	return fsx.WriteAtomic(s.repoPath(rel), data, fsx.AtomicWriteOptions{Mode: &mode, MTime: mtime, CreateParents: true})
}

// dirMode is the mode for a local folder made by a restore.
func (s *Store) dirMode(localDir string) fs.FileMode {
	if s.M.IsSystem(localDir) {
		return 0o755
	}
	return 0o700
}

// UseLocal copies local to repo. In a template, only this computer's
// lines change.
func (s *Store) UseLocal(e Entry) error {
	if err := s.checkScope(e.Local); err != nil {
		return err
	}
	info, err := s.L.Stat(e.Local)
	if err != nil {
		return err
	}
	data, err := s.L.Read(e.Local)
	if err != nil {
		return err
	}
	raw, err := s.fold(e, data)
	if err != nil {
		return err
	}
	if err := s.putRepo(e, raw, info.Mode, info.MTime); err != nil {
		return err
	}
	if err := s.settle(e.Local, raw, data, info.Mode, info.MTime); err != nil {
		return err
	}
	s.synced(e, s.render(raw))
	return nil
}

// fold puts this computer's text into the repo content.
func (s *Store) fold(e Entry, data []byte) ([]byte, error) {
	raw, err := s.rawRepo(e)
	if err != nil {
		return nil, err
	}
	out, err := tmpl.Fold(raw, data, s.Computer, s.Template, s.Profiles.Active...)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", filepath.Base(e.Local), err)
	}
	return out, nil
}

// settle writes the local file again if it had #yurt lines: it gets only
// this computer's lines.
func (s *Store) settle(local string, raw, data []byte, mode fs.FileMode, mtime time.Time) error {
	if out := s.render(raw); !bytes.Equal(out, data) {
		return s.L.Write(local, out, mode, mtime, s.dirMode)
	}
	return nil
}

// UseRepo copies repo to local.
func (s *Store) UseRepo(e Entry) error {
	if err := s.checkScope(e.Local); err != nil {
		return err
	}
	mode, mtime, _, err := s.repoStat(e)
	if err != nil {
		return err
	}
	data, err := s.Repo(e)
	if err != nil {
		return err
	}
	if e.Enc && !e.Vault {
		// Git doesn't keep private modes: a pulled file is 0644. ssh, for
		// one, refuses such a key. The vault does keep them.
		mode &= 0o700
	}
	if err := s.L.Write(e.Local, data, mode, mtime, s.dirMode); err != nil {
		return err
	}
	s.synced(e, data)
	return nil
}

// UseBoth writes the same content to both sides. In a template, only
// this computer's lines change.
func (s *Store) UseBoth(e Entry, data []byte) error {
	if err := s.checkScope(e.Local); err != nil {
		return err
	}
	now := time.Now()
	mode := fs.FileMode(0o600)
	if m, _, _, err := s.repoStat(e); err == nil {
		mode = m
	}
	raw, err := s.fold(e, data)
	if err != nil {
		return err
	}
	if err := s.L.Write(e.Local, s.render(raw), mode, now, s.dirMode); err != nil {
		return err
	}
	info, err := s.L.Stat(e.Local)
	if err != nil {
		return err
	}
	if err := s.putRepo(e, raw, info.Mode, now); err != nil {
		return err
	}
	s.synced(e, s.render(raw))
	return nil
}

// Remove deletes a file from the repo (never the local file).
func (s *Store) Remove(e Entry) error {
	if err := s.checkScope(e.Local); err != nil {
		return err
	}
	s.forget(e)
	s.saveSynced()
	if e.Vault {
		if _, ok := s.vault[e.Local]; !ok {
			return errLocked
		}
		delete(s.vault, e.Local)
		return s.saveVault()
	}
	p := s.repoPath(e.Rel)
	if err := os.Remove(p); err != nil {
		return err
	}
	for d := filepath.Dir(p); d != s.M.Repo && len(d) > len(s.M.Repo); d = filepath.Dir(d) {
		if os.Remove(d) != nil {
			break
		}
	}
	return nil
}

// Add puts a local file, or every file under a folder, in the repo.
func (s *Store) Add(local string, enc bool, managed map[string]Entry) (int, error) {
	mode := AddPlain
	if enc {
		mode = AddEncrypted
	}
	return s.ApplyAdd(s.PlanAdd([]string{local}, managed), mode, managed)
}

// AddMode selects where and how the planned files are stored.
type AddMode int

const (
	AddPlain AddMode = iota
	AddEncrypted
	AddToVault
)

// AddPlan holds the exact files found for a selection and its first lookup error.
type AddPlan struct {
	files           []string
	err             error
	reviewedSecrets map[string]bool
}

// PlanAdd expands a selection into a deduplicated list of files.
func (s *Store) PlanAdd(targets []string, managed map[string]Entry) AddPlan {
	var plan AddPlan
	for _, target := range targets {
		files, err := s.Files(target, managed)
		if plan.err == nil {
			plan.err = err
		}
		plan.files = append(plan.files, files...)
	}
	slices.Sort(plan.files)
	plan.files = slices.Compact(plan.files)
	return plan
}

// ReviewSecrets records the files named in the plain Add warning.
func (p *AddPlan) ReviewSecrets() []string {
	p.reviewedSecrets = make(map[string]bool)
	var out []string
	for _, file := range p.files {
		if LooksSecret(file) {
			p.reviewedSecrets[file] = true
			out = append(out, file)
		}
	}
	return out
}

var errUnreviewedSecret = errors.New("unreviewed secret")

// ApplyAdd adds the planned files and reports any new secret warnings or the first failure.
func (s *Store) ApplyAdd(plan AddPlan, mode AddMode, managed map[string]Entry) (int, error) {
	if (mode == AddEncrypted && s.Key == nil) || (mode == AddToVault && s.vault == nil) {
		return 0, errLocked
	}
	if mode != AddToVault && s.VaultLocked() {
		return 0, errors.New("vault locked: unlock first")
	}
	var added, skippedSecrets []string
	err := plan.err
	for _, file := range plan.files {
		e := s.addFile(file, mode, managed, plan.reviewedSecrets[file])
		switch {
		case e == nil:
			added = append(added, file)
		case e == errUnreviewedSecret:
			skippedSecrets = append(skippedSecrets, s.M.Short(file))
		case err == nil:
			err = e
		}
	}
	if len(skippedSecrets) > 0 {
		warning := fmt.Errorf("new secret content in %s. Add with encryption", strings.Join(skippedSecrets, ", "))
		if err != nil {
			warning = fmt.Errorf("%s. %w", warning, err)
		}
		return len(added), warning
	}
	if mode == AddToVault && len(added) > 0 {
		return s.finishVaultAdd(added, err)
	}
	return len(added), err
}

// Files is what Add would add: the file, or every file under a folder
// that isn't ignored or added already.
func (s *Store) Files(local string, managed map[string]Entry) ([]string, error) {
	if s.ProfileErr != nil {
		return nil, s.ProfileErr
	}
	local = filepath.Clean(local)
	if sys := s.M.IsSystem(local); sys != s.System {
		if sys {
			return nil, errors.New("system file: press R")
		}
		return nil, errors.New("user file: press R")
	}
	info, err := s.L.Stat(local)
	if err != nil {
		return nil, err
	}
	if !info.Exists {
		return nil, errors.New("not found")
	}
	if !info.Dir {
		if err := s.checkScope(local); err != nil {
			return nil, err
		}
		if _, ok := managed[local]; ok {
			return nil, errors.New("already added")
		}
		return []string{local}, nil
	}
	// Walk the real folder if local is a link to one, but name the files
	// by the path the user sees.
	root, err := filepath.EvalSymlinks(local)
	if err != nil {
		root = local
	}
	var out []string
	filepath.WalkDir(root, func(rp string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, rp)
		p := filepath.Join(local, rel)
		if s.System && p == s.M.Home {
			return filepath.SkipDir
		}
		if _, in := paths.Under(s.M.Repo, p); in {
			return filepath.SkipDir
		}
		if s.Ignore.Hides(s.IgnoreRel(p), d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if _, ok := managed[p]; !ok && !d.IsDir() && s.InScope(p) && isFile(rp, d) {
			out = append(out, p)
		}
		return nil
	})
	return out, nil
}

// LooksSecret guesses, from the name or the first bytes, whether a file
// holds a secret that should not go in the repo unencrypted.
func LooksSecret(p string) bool {
	if secretName(p) {
		return true
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [secretProbeSize]byte
	n, _ := f.Read(buf[:])
	return secretContents(buf[:n])
}

const secretProbeSize = 4096

func secretContents(data []byte) bool {
	return bytes.Contains(data[:min(len(data), secretProbeSize)], []byte("PRIVATE KEY"))
}

func secretName(p string) bool {
	name := strings.ToLower(filepath.Base(p))
	if strings.HasPrefix(name, "id_") && !strings.HasSuffix(name, ".pub") {
		return true
	}
	switch filepath.Ext(name) {
	case ".pem", ".key", ".p12", ".pfx", ".kdbx", ".gpg", ".asc":
		return true
	}
	switch name {
	case ".netrc", ".pgpass", "credentials", ".git-credentials", "secrets", ".env":
		return true
	}
	for _, w := range []string{"token", "secret", "password", "passwd"} {
		if strings.Contains(name, w) {
			return true
		}
	}
	return false
}

func (s *Store) addFile(local string, mode AddMode, managed map[string]Entry, reviewedSecret bool) error {
	if err := s.checkScope(local); err != nil {
		return err
	}
	_, tracked := managed[local]
	_, vaulted := s.vault[local]
	if tracked || vaulted {
		return fmt.Errorf("%s: already added", filepath.Base(local))
	}
	if mode == AddToVault {
		f, err := s.readAddFile(local)
		if err == nil {
			s.vault[local] = f
		}
		return err
	}
	rel, err := s.M.ToRepo(local, false)
	if err != nil {
		return err
	}
	for _, path := range []string{rel, rel + paths.Age} {
		if _, err := os.Stat(s.repoPath(path)); err == nil {
			return fmt.Errorf("%s: already added", filepath.Base(local))
		}
	}
	enc := mode == AddEncrypted
	if enc {
		rel += paths.Age
	}
	f, err := s.readAddFile(local)
	if err != nil {
		return err
	}
	if !enc && !reviewedSecret && (secretName(local) || secretContents(f.data)) {
		return errUnreviewedSecret
	}
	if err := s.writeRepo(rel, f.data, enc, f.mode, f.mtime); err != nil {
		return err
	}
	if err := s.settle(local, f.data, f.data, f.mode, f.mtime); err != nil {
		return err
	}
	s.synced(Entry{Rel: rel, Local: local, Enc: enc}, s.render(f.data))
	return nil
}

func (s *Store) readAddFile(local string) (vfile, error) {
	info, err := s.L.Stat(local)
	if err != nil {
		return vfile{}, err
	}
	data, err := s.L.Read(local)
	return vfile{data, info.Mode, info.MTime}, err
}

// isFile reports whether a folder entry is a file, or a symlink to one.
func isFile(p string, d fs.DirEntry) bool {
	if d.Type()&fs.ModeSymlink != 0 {
		st, err := os.Stat(p)
		return err == nil && st.Mode().IsRegular()
	}
	return d.Type().IsRegular()
}

// Candidates finds files that could be added: unmanaged files directly
// in a folder that holds a managed file, not in its subfolders. Home and
// / are not looked at.
func (s *Store) Candidates(entries []Entry) []string {
	managed := map[string]bool{}
	dirs := map[string]bool{}
	for _, e := range entries {
		if e.Status == Broken || (e.Vault && e.Status == Locked) { // a locked vault is not a file to look around
			continue
		}
		managed[e.Local] = true
		d := filepath.Dir(e.Local)
		if d != s.M.Home && d != "/" && e.System == s.System {
			dirs[d] = true
		}
	}
	var out []string
	for d := range dirs {
		ents, _ := os.ReadDir(d)
		for _, de := range ents {
			p := filepath.Join(d, de.Name())
			if !s.InScope(p) || !isFile(p, de) || managed[p] || s.Ignore.Match(s.IgnoreRel(p), false) {
				continue
			}
			if _, err := s.M.ToRepo(p, false); err == nil {
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}
