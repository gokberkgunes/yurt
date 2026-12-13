package state

import (
	"bytes"
	"io"
	"os"
	"unicode/utf8"
)

// sniffSize is how much of a file binary reads to tell what it is.
const sniffSize = 8 << 10

// binaryMagic are the first bytes of common binary files that may hold
// no NUL in their first bytes: programs, documents, archives, images.
var binaryMagic = [][]byte{
	[]byte("\x7fELF"),          // Linux programs and libraries
	[]byte("MZ"),               // Windows programs
	[]byte("%PDF-"),            // PDF
	[]byte("PK\x03\x04"),       // zip, jar, docx, odt, epub
	[]byte("\x1f\x8b"),         // gzip
	[]byte("\x28\xb5\x2f\xfd"), // zstd
	[]byte("\xfd7zXZ\x00"),     // xz
	[]byte("BZh"),              // bzip2
	[]byte("7z\xbc\xaf\x27\x1c"),
	[]byte("\x89PNG"),
	[]byte("\xff\xd8\xff"), // JPEG
	[]byte("GIF8"),
	[]byte("RIFF"), // webp, wav, avi
	[]byte("OggS"),
	[]byte("fLaC"),
	[]byte("ID3"), // mp3
	[]byte("SQLite format 3\x00"),
}

// isBinary reports whether the start of a file says it isn't text: a
// known binary format, a NUL byte, or bytes that are not UTF-8. A
// script, executable or not, is text. cut means the file goes on after
// head, so its last character may be cut.
func isBinary(head []byte, cut bool) bool {
	for _, m := range binaryMagic {
		if bytes.HasPrefix(head, m) {
			return true
		}
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return true
	}
	// Where the read cut the last character, only what comes before
	// must be UTF-8.
	for i := 0; cut && i < utf8.UTFMax-1 && len(head) > 0 && !utf8.Valid(head); i++ {
		head = head[:len(head)-1]
	}
	return !utf8.Valid(head)
}

// binary reports whether a file's repo copy is binary, reading only its
// start. Encrypted files are not looked at: their repo copy is always
// binary, and they are kept small. Vault files have no repo copy.
func (s *Store) binary(e Entry) bool {
	if e.Enc || e.Vault || e.Rel == "" {
		return false
	}
	f, err := os.Open(s.repoPath(e.Rel))
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, sniffSize)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return false
	}
	return isBinary(head[:n], n == sniffSize)
}
