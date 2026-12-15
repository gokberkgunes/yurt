package state

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"yurt/internal/config"
	"yurt/internal/crypt"
)

func chooseProfiles(t *testing.T, s *Store, names ...string) {
	t.Helper()
	s.Profiles, s.ProfileErr = config.ReadProfiles(s.M.Repo, names)
	if s.ProfileErr != nil {
		t.Fatal(s.ProfileErr)
	}
}

func TestProfileScope(t *testing.T) {
	s, h := setup(t)
	now := time.Now().Add(-time.Hour)
	write(t, s.repoPath(".yurt"), "[cli]\n~/app/a\n~/app/new\n[gui]\n~/app/b\n/etc/gui\n", now)
	a, b := filepath.Join(h, "app/a"), filepath.Join(h, "app/b")
	write(t, a, "a", now)
	write(t, b, "b", now)
	chooseProfiles(t, s, "cli")
	if n, err := s.Add(filepath.Dir(a), false, nil); err != nil || n != 1 {
		t.Fatalf("add: %d %v", n, err)
	}
	write(t, s.repoPath("app/b"), "b", now.Add(time.Minute))
	write(t, s.repoPath("root/etc/gui"), "system", now)
	write(t, filepath.Join(h, "app/new"), "new", now)
	write(t, filepath.Join(h, "app/other"), "other", now)
	es := mustScan(t, s)
	if len(es) != 1 || es[0].Local != a || !localTime(t, b).Equal(now) {
		t.Fatalf("inactive file touched: %v", es)
	}
	if got := s.Candidates(es); !slices.Equal(got, []string{filepath.Join(h, "app/new")}) {
		t.Fatal(got)
	}
	if got := s.ProfileFiles("gui"); !slices.Equal(got, []string{"~/app/b"}) {
		t.Fatal(got)
	}
	if err := s.Remove(Entry{Local: b, Rel: "app/b"}); err == nil {
		t.Fatal("inactive removal")
	}
	s.System = true
	if len(mustScan(t, s)) != 0 {
		t.Fatal("inactive system file")
	}
	chooseProfiles(t, s, "gui")
	if got := s.ProfileFiles("gui"); !slices.Equal(got, []string{"/etc/gui"}) {
		t.Fatal(got)
	}
	s.System = false
	chooseProfiles(t, s, "-")
	if len(mustScan(t, s)) != 0 {
		t.Fatal("disabled all")
	}
	chooseProfiles(t, s)
	if len(mustScan(t, s)) != 2 {
		t.Fatal("unrestricted")
	}
}

func TestProfileSwitchSameTimeAndSize(t *testing.T) {
	s, h := setup(t)
	s.SyncedDir = t.TempDir()
	s.CopyDir = t.TempDir()
	s.Template = "both"
	mt := time.Unix(1000000, 0)
	write(t, s.repoPath(".yurt"), "[home]\n~/.rc\n[hpc]\n~/.rc\n", mt)
	local := filepath.Join(h, ".rc")
	write(t, local, "home #yurt @home\nwork #yurt @hpc\n", mt)
	chooseProfiles(t, s, "home")
	if _, err := s.Add(local, false, nil); err != nil {
		t.Fatal(err)
	}
	if read(t, local) != "home\n" {
		t.Fatal("home template")
	}
	for _, profile := range []string{"hpc", "home"} {
		chooseProfiles(t, s, profile)
		e := find(mustScan(t, s), local)
		if e.Status != RepoChanged {
			t.Fatalf("profile %s: %+v", profile, e)
		}
		if err := s.UseRepo(e); err != nil {
			t.Fatal(err)
		}
		if find(mustScan(t, s), local).Status != Same {
			t.Fatal("did not settle")
		}
	}
}

func TestProfileVault(t *testing.T) {
	s, h := setup(t)
	key, err := crypt.Generate(filepath.Join(h, "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	s.Key, s.VaultPath = key, filepath.Join(h, "vault.age")
	write(t, s.repoPath(".yurt"), "[one]\n~/a\n[two]\n~/b\n", time.Now())
	mustScan(t, s)
	for _, name := range []string{"a", "b"} {
		p := filepath.Join(h, name)
		write(t, p, name, time.Now())
		if _, err := s.AddVault(p, nil); err != nil {
			t.Fatal(err)
		}
	}
	chooseProfiles(t, s, "one")
	es := mustScan(t, s)
	if len(es) != 1 || !es[0].Vault || es[0].Local != filepath.Join(h, "a") {
		t.Fatal(es)
	}
	if err := s.Remove(es[0]); err != nil {
		t.Fatal(err)
	}
	chooseProfiles(t, s, "two")
	if es = mustScan(t, s); len(es) != 1 || es[0].Local != filepath.Join(h, "b") {
		t.Fatal(es)
	}
	s.Key = nil
	chooseProfiles(t, s, "-")
	if len(mustScan(t, s)) != 0 {
		t.Fatal("inactive vault prompted")
	}
	if _, err := os.Stat(s.VaultPath); err != nil {
		t.Fatal(err)
	}
}
