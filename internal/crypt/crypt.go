// Package crypt handles the age key and file encryption.
//
// The key is a post-quantum hybrid age identity (ML-KEM-768 + X25519),
// kept in a file that is itself encrypted with a passphrase.
package crypt

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"
)

// Key is an unlocked identity.
type Key struct {
	id *age.HybridIdentity
}

// Exists reports whether the key file exists.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ErrPassphrase means the passphrase was wrong.
var ErrPassphrase = errors.New("wrong passphrase")

// Load unlocks the key file.
func Load(path, pass string) (*Key, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sid, err := age.NewScryptIdentity(pass)
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(bytes.NewReader(data), sid)
	if err != nil {
		return nil, ErrPassphrase
	}
	plain, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	id, err := age.ParseHybridIdentity(strings.TrimSpace(string(plain)))
	if err != nil {
		return nil, errors.New("bad key file")
	}
	return &Key{id}, nil
}

// Generate makes a new key and saves it, locked with pass.
func Generate(path, pass string) (*Key, error) {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, err
	}
	k := &Key{id}
	if err := k.save(path, pass, true); err != nil {
		return nil, err
	}
	return k, nil
}

// SetPassphrase saves the key again, locked with a new passphrase.
func (k *Key) SetPassphrase(path, pass string) error {
	return k.save(path, pass, false)
}

// save writes the key file atomically. With fresh, it refuses to replace
// an existing file.
func (k *Key) save(path, pass string, fresh bool) error {
	rcp, err := age.NewScryptRecipient(pass)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, rcp)
	if err != nil {
		return err
	}
	io.WriteString(w, k.id.String()+"\n")
	if err := w.Close(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if fresh {
		if _, err := os.Stat(path); err == nil {
			return errors.New("key file exists")
		}
	}
	tmp, err := os.CreateTemp(dir, ".key-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Encrypt encrypts data to the key.
func (k *Key) Encrypt(plain []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, k.id.Recipient())
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(plain); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decrypt decrypts data with the key.
func (k *Key) Decrypt(data []byte) ([]byte, error) {
	r, err := age.Decrypt(bytes.NewReader(data), k.id)
	if err != nil {
		return nil, errors.New("can't decrypt")
	}
	return io.ReadAll(r)
}
