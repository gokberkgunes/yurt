package state

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"yurt/internal/crypt"
	"yurt/internal/fsx"
	"yurt/internal/paths"
)

// Every choice on every kind of storage is undone to the same bytes,
// modes, times and record.
func TestUndo(t *testing.T) {
	key, err := crypt.Generate(filepath.Join(t.TempDir(), "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	choices := map[string]func(*Store, Entry) error{
		"local":  (*Store).UseLocal,
		"repo":   (*Store).UseRepo,
		"both":   func(s *Store, e Entry) error { return s.UseBoth(e, []byte("merged\n")) },
		"remove": (*Store).Remove,
	}
	for modeName, mode := range map[string]AddMode{"plain": AddPlain, "encrypted": AddEncrypted, "vault": AddToVault} {
		for name, choose := range choices {
			for _, missing := range []bool{false, true} {
				if missing && (name == "local" || name == "both") || !missing && name == "remove" {
					continue
				}
				t.Run(modeName+"/"+name+map[bool]string{true: "/missing"}[missing], func(t *testing.T) {
					home := t.TempDir()
					s := &Store{
						M: paths.Mapper{Home: home, Repo: filepath.Join(home, "repo")}, L: &fsx.Local{}, Key: key,
						VaultPath: filepath.Join(home, "vault.age"), SyncedDir: filepath.Join(home, "records"),
					}
					if _, err := s.Scan(false); err != nil {
						t.Fatal(err)
					}
					local := filepath.Join(home, "x", "y", "file")
					os.MkdirAll(filepath.Dir(local), 0o700)
					os.WriteFile(local, []byte("old\n"), 0o640)
					if n, err := s.ApplyAdd(s.PlanAdd([]string{local}, nil), mode, nil); n != 1 || err != nil {
						t.Fatal(n, err)
					}
					if missing {
						os.RemoveAll(filepath.Join(home, "x"))
					} else {
						os.WriteFile(local, []byte("new\n"), 0o640)
						then := time.Now().Add(-time.Hour)
						os.Chtimes(local, then, then)
					}
					es, err := s.Scan(true)
					if err != nil || len(es) != 1 {
						t.Fatal(es, err)
					}
					e := es[0]
					l0, _ := s.localSide(e)
					r0, _ := s.repoSide(e)
					rec := s.records[syncedKey(e)]

					u, err := s.Undoable(e, func() error { return choose(s, e) })
					if err != nil || u == nil {
						t.Fatal(u, err)
					}
					if _, err := s.Scan(false); err != nil { // as when the window regains focus
						t.Fatal(err)
					}
					if err := s.Undo(u); err != nil {
						t.Fatal(err)
					}
					if _, err := s.Scan(false); err != nil {
						t.Fatal(err)
					}
					l1, _ := s.localSide(e)
					r1, _ := s.repoSide(e)
					if !l1.same(l0) || !r1.same(r0) {
						t.Fatalf("local %v -> %v, repo %v -> %v", l0, l1, r0, r1)
					}
					if s.records[syncedKey(e)] != rec {
						t.Fatal("the record of the last sync was not put back")
					}
					if _, err := os.Stat(filepath.Join(home, "x")); missing != os.IsNotExist(err) {
						t.Fatalf("folder made by the restore: %v", err)
					}
				})
			}
		}
	}
}

// Git leaves a pulled file at 0644. A restored secret must still be private.
func TestRestoredSecretIsPrivate(t *testing.T) {
	key, err := crypt.Generate(filepath.Join(t.TempDir(), "key.age"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	s := &Store{M: paths.Mapper{Home: home, Repo: filepath.Join(home, "repo")}, L: &fsx.Local{}, Key: key}
	for name, want := range map[string]os.FileMode{"id_rsa": 0o600, "plain": 0o644} {
		p := filepath.Join(home, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		enc := name == "id_rsa"
		if _, err := s.Add(p, enc, nil); err != nil {
			t.Fatal(err)
		}
		e := Entry{Rel: name, Local: p, Enc: enc}
		if enc {
			e.Rel += paths.Age
		}
		os.Chmod(s.repoPath(e.Rel), 0o644)
		os.Remove(p)
		if err := s.UseRepo(e); err != nil {
			t.Fatal(err)
		}
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s restored as %v, want %v (%v)", name, st.Mode(), want, err)
		}
	}
}
