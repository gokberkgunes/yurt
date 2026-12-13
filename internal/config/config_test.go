package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// doc/yurt.conf, which make install writes, must match the defaults.
func TestDocConfig(t *testing.T) {
	if c, err := Load("../../doc/yurt.conf"); err != nil || !reflect.DeepEqual(c, Default()) {
		t.Fatal(c, err)
	}
}

func TestLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte("# hi\nhints = true\n\n[ignore]\n# old\n*.log\n  .cache/  \n"), 0o600)
	c, err := Load(p)
	if err != nil || !c.Hints || len(c.Ignore) != 2 {
		t.Fatal(c, err)
	}
	if !c.HasIgnore(".cache/") {
		t.Fatal(c.Ignore)
	}
	os.WriteFile(p, []byte("search_mode = \"search\"\ntrust_mtime = true\nhints = 'true'\n[ignore]\n\"a #b\"\nc#d\n"), 0o600)
	if c, err := Load(p); err != nil || !c.Hints || c.SearchMode != "search" || !c.TrustMtime || !c.HasIgnore("a #b") || !c.HasIgnore("c#d") || len(c.Ignore) != 2 {
		t.Fatal(c, err)
	}
	for _, bad := range []string{"nope = 1\n", "ignore = *.log\n", "[other]\n", "hints = \"true\n", "hints = \"true\" x\n", "diff_mode = char\n"} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := Load(p); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	os.WriteFile(p, []byte("hints = true\n"), 0o600)
	if c, err := Load(p); err != nil || !c.Hints {
		t.Fatal(c, err)
	}
	os.WriteFile(p, []byte("[browser]\nshow_added = true\nshow_ignored = true\nshow_dotfiles = false\n"), 0o600)
	if c, err := Load(p); err != nil || !c.ShowAdded || !c.ShowIgnored || c.ShowDotfiles {
		t.Fatal(c, err)
	}
	os.WriteFile(p, []byte("passphrase_command = secret-tool lookup service yurt\n"), 0o600)
	if c, err := Load(p); err != nil || c.PassphraseCommand != "secret-tool lookup service yurt" {
		t.Fatal(c, err)
	}
	// A section after [ignore] ends it; a pattern may start with [.
	os.WriteFile(p, []byte("[ignore]\n[Dd]ownloads/\n[sync]\ntrust_mtime = true\n"), 0o600)
	if c, err := Load(p); err != nil || !c.TrustMtime || len(c.Ignore) != 1 || c.Ignore[0] != "[Dd]ownloads/" {
		t.Fatal(c, err)
	}
	os.WriteFile(p, []byte("[sync]\ntrust_mtime_over_mb = 20\ntrust_mtime_for = PDF .exe appimage\n"), 0o600)
	if c, err := Load(p); err != nil || c.TrustMtimeOverMB != 20 || strings.Join(c.TrustMtimeFor, " ") != "pdf exe appimage" {
		t.Fatal(c, err)
	}
	for _, bad := range []string{"trust_mtime_over_mb = -1\n", "trust_mtime_over_mb = big\n"} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := Load(p); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	os.WriteFile(p, []byte("diff_mode = word\n"), 0o600)
	if c, err := Load(p); err != nil || c.DiffMode != "word" {
		t.Fatal(c, err)
	}
	os.WriteFile(p, []byte("[templates]\ntemplate_mode = line\ntemplate_copies = disabled\n"), 0o600)
	if c, err := Load(p); err != nil || c.TemplateMode != "line" || c.TemplateCopies != "disabled" {
		t.Fatal(c, err)
	}
	for _, bad := range []string{"template_mode = blocks\n", "template_copies = repo\n"} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := Load(p); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	os.WriteFile(p, []byte("hints = yes\n"), 0o600)
	if _, err := Load(p); err == nil {
		t.Fatal("bad hints accepted")
	}
	c, err = Load(filepath.Join(t.TempDir(), "none"))
	if err != nil || c.SearchMode != "filter" || !c.TrustMtime || !c.Hints {
		t.Fatal(c, err)
	}
}

func TestSetIgnore(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config")
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte("# hi\nhints = true\n"), 0o600)
	if err := SetIgnore(p, "~/.cache/", true); err != nil {
		t.Fatal(err)
	}
	SetIgnore(p, "~/.cache/", true)
	c, err := Load(p)
	if err != nil || len(c.Ignore) != 1 || !c.Hints || !c.HasIgnore("~/.cache/") {
		t.Fatal(c, err)
	}
	SetIgnore(p, "~/.cache/", false)
	b, _ := os.ReadFile(p)
	if string(b) != "# hi\nhints = true\n\n[ignore]\n" {
		t.Fatalf("%q", b)
	}

	// Quoted patterns are removed too.
	os.WriteFile(p, []byte("[ignore]\n\"x\"\n"), 0o600)
	SetIgnore(p, "x", false)
	if c, _ := Load(p); len(c.Ignore) != 0 {
		t.Fatal(c.Ignore)
	}

	// New patterns go after the last one, before trailing blank lines.
	os.WriteFile(p, []byte("[ignore]\n# c\na\n\n"), 0o600)
	SetIgnore(p, "b", true)
	SetIgnore(p, "a", false)
	b, _ = os.ReadFile(p)
	if string(b) != "[ignore]\n# c\nb\n" {
		t.Fatalf("%q", b)
	}
}

func TestComputer(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte("computer = Work_PC\n"), 0o600)
	if c, err := Load(p); err != nil || c.Computer != "work_pc" {
		t.Fatal(c, err)
	}
	for _, bad := range []string{"../x", ".dell", "-dell", "my pc", "dell.lan"} {
		os.WriteFile(p, []byte("computer = "+bad+"\n"), 0o600)
		if _, err := Load(p); err == nil {
			t.Fatalf("computer %q accepted", bad)
		}
	}
	for in, want := range map[string]string{
		"dell": "dell", "Dell": "dell", "dell.lan": "dell", " pc-2\n": "pc-2",
		"localhost": "", "localhost.localdomain": "", "(none)": "", "my pc": "", "": "",
	} {
		if got := HostName(in); got != want {
			t.Errorf("HostName(%q) = %q, want %q", in, got, want)
		}
	}
}
