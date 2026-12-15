package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProfileRules(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, ".yurt")
	if p, err := ReadProfiles(repo, nil); err != nil || !p.Includes("anything") {
		t.Fatalf("default: %v", err)
	}
	if _, err := ReadProfiles(repo, []string{"absent"}); err == nil {
		t.Fatal("accepted missing profile")
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("# shared\n[terminal]\n~/.bashrc\n~/.config/nvim/\n[science]\n~/projects/**/run*.sh\n/etc/tool\n[desktop]\n~/.config/waybar/\n")
	p, err := ReadProfiles(repo, []string{"terminal", "science", "terminal"})
	if err != nil || !slices.Equal(p.Active, []string{"science", "terminal"}) {
		t.Fatalf("composition: %+v %v", p, err)
	}
	for name, want := range map[string]bool{".bashrc": true, "sub/.bashrc": false, ".config/nvim/init.lua": true, ".config/nvim": false, "projects/a/b/run.sh": true, "projects/run1.sh": true, ".config/waybar/config": false, "/etc/tool": true, "etc/tool": false} {
		if p.Includes(name) != want {
			t.Errorf("%q: want %v", name, want)
		}
	}
	if err := p.AddRules(repo, "terminal", []string{"~/.tmux.conf", "~/.bashrc"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(got), "# shared\n[terminal]\n~/.tmux.conf\n") || strings.Count(string(got), ".bashrc") != 1 {
		t.Fatal(string(got))
	}
	if err := p.AddRules(repo, "terminal", []string{"~/stale"}); err == nil {
		t.Fatal("stale write")
	}
	for _, bad := range []string{"~/file", "[a]\n[a]", "[bad name]", "[a]\n~/../file", "[a]\n~/a[", "[a]\nfile"} {
		write(bad)
		if _, err := ReadProfiles(repo, nil); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestLocalProfileSetting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "yurt.conf")
	const original = "# keep\ncomputer = office\n[ignore]\nprofiles = literal\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	for _, names := range [][]string{{"office", "hpc"}, {"-"}, nil} {
		if err := SetProfiles(path, names); err != nil {
			t.Fatal(err)
		}
		c, err := Load(path)
		if err != nil || !slices.Equal(c.Profiles, names) || !c.HasIgnore("profiles = literal") || c.Computer != "office" {
			t.Fatalf("config: %+v %v", c, err)
		}
		data, _ := os.ReadFile(path)
		if !strings.HasSuffix(string(data), original) {
			t.Fatalf("altered other settings: %s", data)
		}
	}
}
