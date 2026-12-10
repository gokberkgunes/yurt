package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteAtomicNoReplace(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config")
	path := filepath.Join(dir, "key.age")
	mode := fs.FileMode(0o600)
	mtime := time.Unix(1234567890, 123456789)
	opts := AtomicWriteOptions{Mode: &mode, MTime: mtime, NoReplace: true, CreateParents: true}
	type result struct {
		data string
		err  error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, data := range []string{"first", "second"} {
		go func() {
			<-start
			results <- result{data, WriteAtomic(path, []byte(data), opts)}
		}()
	}
	close(start)
	winner, other := <-results, <-results
	if winner.err != nil {
		winner, other = other, winner
	}
	if winner.err != nil || !errors.Is(other.err, fs.ErrExist) {
		t.Fatalf("want one success and one existing-file error, got %v and %v", winner.err, other.err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != winner.data {
		t.Fatalf("file content = %q, want %q, error = %v", data, winner.data, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != mode || !info.ModTime().Equal(mtime) {
		t.Fatalf("mode = %o, mtime = %v", info.Mode().Perm(), info.ModTime())
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("want only the published file, got %v, error = %v", entries, err)
	}
}
