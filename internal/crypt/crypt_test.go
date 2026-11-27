package crypt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "key.age")
	k, err := Generate(p, "one")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(p, "x"); err == nil {
		t.Fatal("overwrote existing key")
	}
	ct, err := k.Encrypt([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	if err := k.SetPassphrase(p, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p, "one"); err != ErrPassphrase {
		t.Fatal("old passphrase still works")
	}
	k2, err := Load(p, "two")
	if err != nil {
		t.Fatal(err)
	}
	if pt, err := k2.Decrypt(ct); err != nil || string(pt) != "secret" {
		t.Fatal("same key should decrypt", err)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", st.Mode().Perm())
	}
}
