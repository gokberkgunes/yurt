package state

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yurt/internal/crypt"
	"yurt/internal/fsx"
	"yurt/internal/paths"
)

func setup(t *testing.T) (*Store, string) {
	home := t.TempDir()
	s := &Store{
		M: paths.Mapper{Home: home, Repo: filepath.Join(home, ".local/share/yurt")},
		L: &fsx.Local{},
	}
	return s, home
}

func write(t *testing.T, p, s string, mt time.Time) {
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o640); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(p, mt, mt)
}

func find(es []Entry, local string) Entry {
	for _, e := range es {
		if e.Local == local {
			return e
		}
	}
	return Entry{Status: -1}
}

func TestFlow(t *testing.T) {
	s, home := setup(t)
	old := time.Now().Add(-time.Hour)
	rc := filepath.Join(home, ".bashrc")
	nv := filepath.Join(home, ".config/nvim/init.lua")
	write(t, rc, "a\n", old)
	write(t, nv, "x\n", old)

	if n, err := s.Add(rc, false, nil); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := s.Add(filepath.Join(home, ".config/nvim"), false, nil); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(filepath.Join(s.M.Repo, "config.dot/nvim/init.lua")); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(filepath.Join(s.M.Repo, "bashrc.dot"))
	if st.Mode().Perm() != 0o640 {
		t.Errorf("mode %o", st.Mode().Perm())
	}

	es, _ := s.Scan(true)
	if find(es, rc).Status != Same || find(es, nv).Status != Same {
		t.Fatalf("want same: %+v", es)
	}

	// Local change, newer.
	write(t, rc, "b\n", time.Now())
	es, _ = s.Scan(true)
	e := find(es, rc)
	if e.Status != LocalNewer {
		t.Fatalf("want local newer, got %d", e.Status)
	}
	if err := s.UseLocal(e); err != nil {
		t.Fatal(err)
	}
	es, _ = s.Scan(true)
	if find(es, rc).Status != Same {
		t.Fatal("want same after sync")
	}

	// Same time and size: a quick scan doesn't read it, a full one does.
	fi, _ := os.Stat(rc)
	write(t, rc, strings.Repeat("x", int(fi.Size())), fi.ModTime())
	if es, _ = s.Scan(false); find(es, rc).Status != Same {
		t.Fatal("quick scan read the file")
	}
	if es, _ = s.Scan(true); find(es, rc).Status != Differ {
		t.Fatal("full scan missed the change")
	}
	s.UseLocal(find(es, rc))

	// Candidate next to nvim/init.lua; subfolders are not looked at.
	write(t, filepath.Join(home, ".config/nvim/p.lua"), "p\n", old)
	write(t, filepath.Join(home, ".config/nvim/skip.log"), "p\n", old)
	write(t, filepath.Join(home, ".config/nvim/lua/sub.lua"), "p\n", old)
	s.Ignore = paths.NewIgnore([]string{"*.log"})
	c := s.Candidates(es)
	if len(c) != 1 || filepath.Base(c[0]) != "p.lua" {
		t.Fatalf("candidates %v", c)
	}

	// Missing locally, restore.
	os.Remove(nv)
	es, _ = s.Scan(true)
	e = find(es, nv)
	if e.Status != Missing {
		t.Fatal("want missing")
	}
	if err := s.UseRepo(e); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(nv); string(b) != "x\n" {
		t.Fatal("restore failed")
	}
	// Remove from repo.
	es, _ = s.Scan(true)
	if err := s.Remove(find(es, nv)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.M.Repo, "config.dot")); err == nil {
		t.Error("empty repo folders should go")
	}
}

func TestEncrypted(t *testing.T) {
	s, home := setup(t)
	k, err := crypt.Generate(filepath.Join(home, "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := crypt.Load(filepath.Join(home, "key.age"), "bad"); err == nil {
		t.Fatal("bad passphrase accepted")
	}
	if k, err = crypt.Load(filepath.Join(home, "key.age"), "pw"); err != nil {
		t.Fatal(err)
	}
	id := filepath.Join(home, ".ssh/id")
	write(t, id, "secret\n", time.Now().Add(-time.Hour))
	os.Chmod(id, 0o600)
	if _, err := s.Add(id, true, nil); err == nil {
		t.Fatal("add without key should fail")
	}
	s.Key = k
	if _, err := s.Add(id, true, nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(s.M.Repo, "ssh.dot/id.age"))
	if len(raw) == 0 || string(raw[:21]) != "age-encryption.org/v1" {
		t.Fatalf("not age: %q", raw[:20])
	}
	es, _ := s.Scan(true)
	if find(es, id).Status != Same {
		t.Fatal("want same")
	}
	s.Key = nil
	es, _ = s.Scan(true)
	if find(es, id).Status != Locked {
		t.Fatal("want locked")
	}
	s.Key = k
	os.Remove(id)
	os.Remove(filepath.Dir(id))
	es, _ = s.Scan(true)
	if err := s.UseRepo(find(es, id)); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(id)
	if b, _ := os.ReadFile(id); string(b) != "secret\n" || st.Mode().Perm() != 0o600 {
		t.Fatalf("restore: %q %o", b, st.Mode().Perm())
	}
}

func TestModesSplit(t *testing.T) {
	s, home := setup(t)
	rc := filepath.Join(home, ".bashrc")
	write(t, rc, "a\n", time.Now())
	if _, err := s.Add(rc, false, nil); err != nil {
		t.Fatal(err)
	}
	// A system file in the repo, made by hand.
	write(t, filepath.Join(s.M.Repo, "root/etc/hostname"), "box\n", time.Now())
	es, _ := s.Scan(true)
	if len(es) != 1 || es[0].Local != rc {
		t.Fatalf("user mode: %+v", es)
	}
	s.System = true
	es, _ = s.Scan(true)
	if len(es) != 1 || es[0].Local != "/etc/hostname" {
		t.Fatalf("system mode: %+v", es)
	}
	if _, err := s.Add(rc, false, nil); err == nil {
		t.Fatal("user file added in system mode")
	}
}

func TestMatchTimes(t *testing.T) {
	s, home := setup(t)
	rc := filepath.Join(home, ".bashrc")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	write(t, rc, "a\n", old)
	s.Add(rc, false, nil)
	repo := filepath.Join(s.M.Repo, "bashrc.dot")
	mtime := func(p string) time.Time { fi, _ := os.Stat(p); return fi.ModTime() }

	// Same content, newer local time: repo time is copied to local.
	os.Chtimes(rc, time.Now(), time.Now())
	if es, _ := s.Scan(true); find(es, rc).Status != Same || !mtime(rc).Equal(old) {
		t.Fatal("local time not set from repo", mtime(rc))
	}
	// mtime_from = none: both times stay.
	s.MtimeFrom = "none"
	later := time.Now().Add(time.Minute).Truncate(time.Second)
	os.Chtimes(rc, later, later)
	if es, _ := s.Scan(true); find(es, rc).Status != Same || !mtime(rc).Equal(later) || mtime(repo).Equal(later) {
		t.Fatal("none changed a time")
	}
	// mtime_from = local: local time is copied to the repo.
	s.MtimeFrom = "local"
	now := time.Now().Truncate(time.Second)
	os.Chtimes(rc, now, now)
	if es, _ := s.Scan(true); find(es, rc).Status != Same || !mtime(repo).Equal(now) {
		t.Fatal("repo time not set from local", mtime(repo))
	}
}

func TestSymlink(t *testing.T) {
	s, home := setup(t)
	target := filepath.Join(home, "dots", "zshrc")
	write(t, target, "a\n", time.Now().Add(-time.Hour))
	link := filepath.Join(home, ".zshrc")
	os.Symlink(target, link)
	if n, err := s.Add(home, false, nil); err != nil || n != 2 { // dots/zshrc and the link
		t.Fatal(n, err)
	}
	es, _ := s.Scan(true)
	write(t, filepath.Join(s.M.Repo, "zshrc.dot"), "b\n", time.Now())
	es, _ = s.Scan(true)
	if err := s.UseRepo(find(es, link)); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("restore replaced the link")
	}
	if b, _ := os.ReadFile(target); string(b) != "b\n" {
		t.Fatalf("target %q", b)
	}
}

func TestLooksSecret(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "deploy")
	write(t, key, "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n", time.Now())
	plain := filepath.Join(dir, "init.lua")
	write(t, plain, "set nu\n", time.Now())
	for p, want := range map[string]bool{
		key: true, plain: false,
		filepath.Join(dir, "id_ed25519"): true, filepath.Join(dir, "id_ed25519.pub"): false,
		filepath.Join(dir, ".netrc"): true, filepath.Join(dir, "api_token"): true,
		filepath.Join(dir, "cert.pem"): true, filepath.Join(dir, "notes.txt"): false,
	} {
		if LooksSecret(p) != want {
			t.Errorf("%s: want %v", filepath.Base(p), want)
		}
	}
}

func TestVault(t *testing.T) {
	s, home := setup(t)
	k, err := crypt.Generate(filepath.Join(home, "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	s.VaultPath = filepath.Join(home, ".config/yurt/vault.age")
	ssh := filepath.Join(home, ".ssh", "id_ed25519")
	other := filepath.Join(home, ".config", "app", "credentials")
	write(t, ssh, "secret\n", time.Now().Add(-time.Hour))
	write(t, other, "another secret\n", time.Now().Add(-time.Hour))

	// Locked: nothing can be added.
	s.Scan(true)
	if _, err := s.AddVault(ssh, nil); err == nil {
		t.Fatal("added while locked")
	}
	s.Key = k
	s.Scan(true)
	plan := s.PlanAdd([]string{filepath.Dir(ssh), other}, nil)
	vaultPath := s.VaultPath
	s.VaultPath = filepath.Join(ssh, "vault.age") // a file cannot be the parent directory
	if n, err := s.ApplyAdd(plan, AddToVault, nil); err == nil || n != 0 || len(s.vault) != 0 {
		t.Fatalf("failed save must leave the vault empty: added %d, error %v, vault has %d files", n, err, len(s.vault))
	}
	s.VaultPath = vaultPath
	if n, err := s.ApplyAdd(plan, AddToVault, nil); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	// The repo holds nothing: no name leaks.
	if ents, _ := os.ReadDir(s.M.Repo); len(ents) != 0 {
		t.Fatal("vault file in the repo")
	}
	es, _ := s.Scan(true)
	if e := find(es, ssh); !e.Vault || e.Status != Same {
		t.Fatalf("%+v", e)
	}

	// Change locally, sync to the vault, read it back fresh.
	write(t, ssh, "new\n", time.Now())
	es, _ = s.Scan(true)
	if e := find(es, ssh); e.Status != LocalNewer {
		t.Fatalf("%+v", e)
	}
	if err := s.UseLocal(find(es, ssh)); err != nil {
		t.Fatal(err)
	}
	fresh := &Store{M: s.M, L: s.L, Key: k, VaultPath: s.VaultPath}
	es, _ = fresh.Scan(true)
	if e := find(es, ssh); e.Status != Same {
		t.Fatalf("after reopen: %+v", e)
	}
	if e := find(es, other); !e.Vault || e.Status != Same {
		t.Fatalf("second target after reopen: %+v", e)
	}

	// Locked again: one locked entry, no names.
	fresh.Key = nil
	if es, _ = fresh.Scan(true); len(es) != 1 || es[0].Status != Locked || es[0].Local != s.VaultPath {
		t.Fatalf("locked: %+v", es)
	}

	// Missing locally, restore; then remove from the vault.
	os.Remove(ssh)
	es, _ = s.Scan(true)
	if err := s.UseRepo(find(es, ssh)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(ssh); string(b) != "new\n" {
		t.Fatalf("restored %q", b)
	}
	es, _ = s.Scan(true)
	for _, file := range []string{ssh, other} {
		if err := s.Remove(find(es, file)); err != nil {
			t.Fatal(err)
		}
	}
	if es, _ = s.Scan(true); len(es) != 0 {
		t.Fatalf("after remove: %+v", es)
	}
}

func TestNoPlainAddWhileVaultLocked(t *testing.T) {
	s, home := setup(t)
	k, _ := crypt.Generate(filepath.Join(home, "key.age"), "pw")
	s.Key, s.VaultPath = k, filepath.Join(home, "vault.age")
	f := filepath.Join(home, ".config", "app", "api.conf")
	write(t, f, "secret\n", time.Now())
	s.Scan(true)
	s.AddVault(filepath.Dir(f), nil)
	s.Key = nil
	s.Scan(true)
	if n, err := s.Add(filepath.Dir(f), false, nil); err == nil || n != 0 {
		t.Fatal("added while the vault is locked", n)
	}
	if ents, _ := os.ReadDir(s.M.Repo); len(ents) != 0 {
		t.Fatal("plain copy in the repo")
	}
}

func TestAddLinkedFolder(t *testing.T) {
	s, home := setup(t)
	write(t, filepath.Join(home, "stow", "nvim", "init.lua"), "x\n", time.Now())
	os.MkdirAll(filepath.Join(home, ".config"), 0o755)
	link := filepath.Join(home, ".config", "nvim")
	os.Symlink(filepath.Join(home, "stow", "nvim"), link)
	files, err := s.Files(link, nil)
	if err != nil || len(files) != 1 || files[0] != filepath.Join(link, "init.lua") {
		t.Fatal(files, err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTemplate(t *testing.T) {
	s, home := setup(t)
	s.Computer, s.Template, s.CopyDir = "dell", "both", filepath.Join(home, "state")
	old := time.Now().Add(-time.Hour)
	foot := filepath.Join(home, ".config/foot/foot.ini")
	repo := filepath.Join(s.M.Repo, "config.dot/foot/foot.ini")
	src := "[main]\n#yurt dell\nfont=14\n#yurt desk\nfont=20\n#yurt\nsize=1\n"

	// Added with #yurt lines: the repo keeps them, the file loses them.
	write(t, foot, src, old)
	if n, err := s.Add(foot, false, nil); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if got := read(t, repo); got != src {
		t.Fatalf("repo: %q", got)
	}
	if got := read(t, foot); got != "[main]\nfont=14\nsize=1\n" {
		t.Fatalf("local: %q", got)
	}
	es, _ := s.Scan(true)
	if e := find(es, foot); e.Status != Same {
		t.Fatalf("want same, got %d %v", e.Status, e.Err)
	}
	cp := filepath.Join(home, "state/dell.both/config.dot/foot/foot.ini")
	if got := read(t, cp); got != "[main]\nfont=14\nsize=1\n" {
		t.Fatalf("copy: %q", got)
	}

	// The quick check trusts the copy: a same-size change with the same
	// time goes unseen, as with any file.
	mt := find(es, foot).LocalMod
	write(t, foot, "[main]\nfont=15\nsize=1\n", mt)
	es, _ = s.Scan(false)
	if find(es, foot).Status != Same {
		t.Fatal("quick check read the file")
	}
	s.CopyDir = "" // no copies: read in full
	es, _ = s.Scan(false)
	if find(es, foot).Status != Differ {
		t.Fatalf("want differ, got %d", find(es, foot).Status)
	}

	// Local change: only dell's line changes in the repo.
	write(t, foot, "[top]\nfont=16\nsize=1\n", time.Now())
	es, _ = s.Scan(true)
	e := find(es, foot)
	if e.Status != LocalNewer {
		t.Fatalf("want local newer, got %d", e.Status)
	}
	if err := s.UseLocal(e); err != nil {
		t.Fatal(err)
	}
	want := "[top]\n#yurt dell\nfont=16\n#yurt desk\nfont=20\n#yurt\nsize=1\n"
	if got := read(t, repo); got != want {
		t.Fatalf("repo: %q", got)
	}

	// desk's version, restored.
	s.Computer = "desk"
	es, _ = s.Scan(true)
	if err := s.UseRepo(find(es, foot)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, foot); got != "[top]\nfont=20\nsize=1\n" {
		t.Fatalf("desk: %q", got)
	}
	es, _ = s.Scan(true)
	if find(es, foot).Status != Same {
		t.Fatal("want same for desk")
	}

	// #yurt lines typed into a template's file are refused.
	write(t, foot, "#yurt desk\nx\n#yurt\n", time.Now())
	es, _ = s.Scan(true)
	if err := s.UseLocal(find(es, foot)); err == nil {
		t.Fatal("want an error")
	}
	if got := read(t, repo); got != want {
		t.Fatalf("repo changed: %q", got)
	}
}

// A full scan reads files with the same time and size, unless they are
// big or have a trusted extension.
func TestTrusted(t *testing.T) {
	s, home := setup(t)
	old := time.Now().Add(-time.Hour)
	for _, f := range []string{"a.txt", "b.PDF", "big.txt"} {
		body := map[bool]string{true: "12345678", false: "1234"}[f == "big.txt"]
		write(t, filepath.Join(home, f), body, old)
		if _, err := s.Add(filepath.Join(home, f), false, nil); err != nil {
			t.Fatal(err)
		}
		// Same time and size, different bytes: only a full read sees it.
		write(t, filepath.Join(home, f), strings.Repeat("x", len(body)), old)
	}
	s.TrustExt, s.TrustOver = []string{"pdf"}, 5
	es, _ := s.Scan(true)
	for f, want := range map[string]Status{"a.txt": Differ, "b.PDF": Same, "big.txt": Same} {
		if got := find(es, filepath.Join(home, f)).Status; got != want {
			t.Errorf("%s: %v, want %v", f, got, want)
		}
	}
}

func TestPortableVault(t *testing.T) {
	s, home := setup(t)
	key, err := crypt.Generate(filepath.Join(home, "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	s.Key = key
	s.VaultPath = filepath.Join(home, "vault.age")
	file := filepath.Join(home, ".config/app/secret")
	system := filepath.Join(t.TempDir(), "system")
	// An old vault had only absolute tar member names.
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	for _, p := range []string{file, system} {
		if err := tw.WriteHeader(&tar.Header{Name: p, Mode: 0600, Size: 4}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("data")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	encrypted, err := key.Encrypt(archive.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.VaultPath, encrypted, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.loadVault(); err != nil || !s.LegacyVault || string(s.vault[file].data) != "data" {
		t.Fatalf("legacy load: %v", err)
	}
	if err := s.saveVault(); err != nil {
		t.Fatal(err)
	}
	if err := s.UpgradeVault(); err != nil {
		t.Fatal(err)
	}
	other, nextHome := setup(t)
	other.Key, other.VaultPath = key, s.VaultPath
	target := filepath.Join(nextHome, ".config/app/secret")
	es, err := other.Scan(true)
	if err != nil || other.LegacyVault || len(es) != 1 || find(es, target).Status != Missing {
		t.Fatalf("new home: %+v, %v", es, err)
	}
	if err := other.UseRepo(find(es, target)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, target); got != "data" {
		t.Fatal(got)
	}
	other.System = true
	es, err = other.Scan(true)
	if err != nil || len(es) != 1 || es[0].Local != system {
		t.Fatalf("system: %+v, %v", es, err)
	}
	for _, invalid := range []string{"home/../bad", "system//bad", "home/.", "other/file", "system" + target} {
		if _, err := other.vaultLocal(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}

func TestDanglingLinkDuringRestore(t *testing.T) {
	s, home := setup(t)
	p := filepath.Join(home, ".rc")
	write(t, p, "text", time.Now())
	if _, err := s.Add(p, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	es, _ := s.Scan(true)
	missing := find(es, p)
	if err := os.Symlink("absent", p); err != nil {
		t.Fatal(err)
	}
	if err := s.UseRepo(missing); err == nil {
		t.Fatal("restore should refuse a newly dangling link")
	}
	es, _ = s.Scan(true)
	if find(es, p).Status != Broken {
		t.Fatal("expected broken link")
	}
	if dst, err := os.Readlink(p); err != nil || dst != "absent" {
		t.Fatalf("link changed: %q %v", dst, err)
	}
}

func TestUnreadableVaultIsBroken(t *testing.T) {
	s, home := setup(t)
	key, err := crypt.Generate(filepath.Join(home, "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	s.Key = key
	s.VaultPath = filepath.Join(home, "vault.age")
	if err := os.WriteFile(s.VaultPath, []byte("bad data"), 0600); err != nil {
		t.Fatal(err)
	}
	es, err := s.Scan(false)
	if err == nil || len(es) != 1 || es[0].Status != Broken {
		t.Fatalf("bad vault should not prompt for unlock again: %v %v", es, err)
	}
}

// AddVault puts a local file, or every file under a folder, in the vault.
func (s *Store) AddVault(local string, managed map[string]Entry) (int, error) {
	return s.ApplyAdd(s.PlanAdd([]string{local}, managed), AddToVault, managed)
}
