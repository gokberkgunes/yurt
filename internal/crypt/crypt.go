// Package crypt handles the age key and file encryption.
//
// The key is a post-quantum hybrid age identity (ML-KEM-768 + X25519),
// kept in a file that is itself encrypted with a passphrase.
package crypt

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"

	"filippo.io/age"

	"yurt/internal/fsx"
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
	mode := fs.FileMode(0o600)
	err = fsx.WriteAtomic(path, buf.Bytes(), fsx.AtomicWriteOptions{Mode: &mode, NoReplace: fresh, CreateParents: true})
	if fresh && errors.Is(err, fs.ErrExist) {
		return errors.New("key file exists")
	}
	return err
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

// Fingerprint is a keyed hash of data: it tells whether data changed,
// but without the key it can't be used to guess what data is.
func (k *Key) Fingerprint(data []byte) [32]byte {
	secret := sha256.Sum256([]byte("yurt fingerprint\x00" + k.id.String()))
	mac := hmac.New(sha256.New, secret[:])
	mac.Write(data)
	var out [32]byte
	copy(out[:], mac.Sum(nil))
	return out
}
