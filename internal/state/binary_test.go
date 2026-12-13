package state

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIsBinary(t *testing.T) {
	long := strings.Repeat("ab", sniffSize/2-1) + "日" // 日 is 3 bytes: cut after 1
	for _, c := range []struct {
		name   string
		head   string
		cut    bool
		binary bool
	}{
		{"program", "\x7fELF\x02\x01\x01", false, true},
		{"windows program", "MZ\x90\x00", false, true},
		{"pdf", "%PDF-1.7\n%\xe2\xe3\xcf\xd3\n", false, true},
		{"png", "\x89PNG\r\n\x1a\n", false, true},
		{"zip", "PK\x03\x04", false, true},
		{"nul byte", "abc\x00def", false, true},
		{"latin-1, not UTF-8", "caf\xe9\n", false, true},
		{"shell script", "#!/bin/sh\necho hi\n", false, false},
		{"utf-8 text", "# ayarlar: ğüşiöç 日本語\nx = 1\n", false, false},
		{"empty", "", false, false},
		{"text cut in a character", long[:sniffSize], true, false},
		{"broken last character at the end", long[:sniffSize], false, true},
	} {
		if got := isBinary([]byte(c.head), c.cut); got != c.binary {
			t.Errorf("%s: binary %v, want %v", c.name, got, c.binary)
		}
	}
}

// With trust_mtime_for_binaries, a full check gives a binary file only
// the quick check, but still reads text files.
func TestTrustBinaries(t *testing.T) {
	s, home := setup(t)
	old := time.Now().Add(-time.Hour)
	bin := filepath.Join(home, ".local/bin/tool")
	txt := filepath.Join(home, ".local/bin/script")
	elf := append([]byte("\x7fELF"), bytes.Repeat([]byte{1}, 100)...)
	write(t, bin, string(elf), old)
	write(t, txt, "#!/bin/sh\necho a\n", old)
	for _, p := range []string{bin, txt} {
		os.Chmod(p, 0o755)
		if _, err := s.Add(p, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	// Change both repo copies, keeping their size and time.
	es, _ := s.Scan(true)
	for _, p := range []string{bin, txt} {
		e := find(es, p)
		data, _ := os.ReadFile(s.repoPath(e.Rel))
		data[len(data)-2] ^= 1
		os.WriteFile(s.repoPath(e.Rel), data, 0o755)
		os.Chtimes(s.repoPath(e.Rel), e.RepoMod, e.RepoMod)
	}

	s.TrustBinaries = true
	es, _ = s.Scan(true)
	if find(es, bin).Status != Same || find(es, txt).Status == Same {
		t.Fatalf("binary %v (want same: only the quick check), script %v (want read)", find(es, bin).Status, find(es, txt).Status)
	}
	s.TrustBinaries = false
	es, _ = s.Scan(true)
	if find(es, bin).Status == Same {
		t.Fatal("without trust_mtime_for_binaries a binary is read")
	}
}
