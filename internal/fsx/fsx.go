// Package fsx reads and writes local files. In system mode it falls back
// to sudo when a file can't be touched as the user.
package fsx

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Local accesses local files.
type Local struct {
	System bool         // sudo allowed
	Auth   func() error // runs `sudo -v` with the terminal; set by the UI
}

// Info about a file.
type Info struct {
	Exists bool
	Dir    bool
	Mode   fs.FileMode // permission bits
	MTime  time.Time
	Size   int64
}

func (l *Local) useSudo(err error) bool {
	return l.System && errors.Is(err, fs.ErrPermission)
}

// sudo runs a command as root, asking for the password once if needed.
func (l *Local) sudo(stdin []byte, args ...string) ([]byte, error) {
	run := func() ([]byte, string, error) {
		cmd := exec.Command("sudo", append([]string{"-n", "--"}, args...)...)
		// The messages below are matched as text: keep them in English.
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		if stdin != nil {
			cmd.Stdin = bytes.NewReader(stdin)
		}
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		return out.Bytes(), errb.String(), err
	}
	out, msg, err := run()
	if err != nil && strings.Contains(msg, "password is required") && l.Auth != nil {
		if aerr := l.Auth(); aerr != nil {
			return nil, errors.New("sudo failed")
		}
		out, msg, err = run()
	}
	if err != nil {
		msg = strings.TrimSpace(msg)
		if i := strings.LastIndex(msg, ": "); i >= 0 {
			msg = msg[i+2:]
		}
		if msg == "" {
			msg = "sudo failed"
		}
		return nil, errors.New(msg)
	}
	return out, nil
}

// Stat a local file.
func (l *Local) Stat(p string) (Info, error) {
	st, err := os.Stat(p)
	if err == nil {
		return Info{true, st.IsDir(), st.Mode().Perm(), st.ModTime(), st.Size()}, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		if st, e := os.Lstat(p); e == nil && st.Mode()&fs.ModeSymlink != 0 {
			return Info{}, fmt.Errorf("%s: broken symlink, restore its target first", p)
		}
		return Info{}, nil
	}
	if !l.useSudo(err) {
		return Info{}, err
	}
	out, err := l.sudo(nil, "stat", "-c", "%a|%F|%.9Y|%s", "--", p)
	if err != nil {
		if strings.Contains(err.Error(), "No such file") {
			return Info{}, nil
		}
		return Info{}, err
	}
	f := strings.Split(strings.TrimSpace(string(out)), "|")
	if len(f) != 4 {
		return Info{}, errors.New("bad stat output")
	}
	mode, _ := strconv.ParseUint(f[0], 8, 32)
	sec, nsec, _ := strings.Cut(f[2], ".")
	s, _ := strconv.ParseInt(sec, 10, 64)
	ns, _ := strconv.ParseInt(nsec, 10, 64)
	size, _ := strconv.ParseInt(f[3], 10, 64)
	return Info{true, f[1] == "directory", fs.FileMode(mode).Perm(), time.Unix(s, ns), size}, nil
}

// Read a local file.
func (l *Local) Read(p string) ([]byte, error) {
	b, err := os.ReadFile(p)
	if err == nil || !l.useSudo(err) {
		return b, err
	}
	return l.sudo(nil, "cat", "--", p)
}

// through follows a symlink to its target, so writing keeps the link
// (stow and the like).
func through(p string) string {
	if t, err := filepath.EvalSymlinks(p); err == nil {
		return t
	}
	return p
}

// Write a local file. An existing file keeps its mode; a new one
// gets mode. Missing folders are made with dirMode(dir).
func (l *Local) Write(p string, data []byte, mode fs.FileMode, mtime time.Time, dirMode func(string) fs.FileMode) error {
	p = through(p)
	// A link may have become dangling since the scan. Never rename over it.
	if st, err := os.Lstat(p); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s: cannot resolve symlink, check its target", p)
	}
	err := l.writeDirect(p, data, mode, mtime, dirMode)
	if err == nil || !l.useSudo(err) {
		return err
	}
	return l.writeSudo(p, data, mode, mtime, dirMode)
}

func missingDirs(dir string, exists func(string) bool) []string {
	var miss []string
	for d := dir; d != "/" && d != "." && !exists(d); d = filepath.Dir(d) {
		miss = append([]string{d}, miss...)
	}
	return miss
}

func (l *Local) writeDirect(p string, data []byte, mode fs.FileMode, mtime time.Time, dirMode func(string) fs.FileMode) error {
	dir := filepath.Dir(p)
	for _, d := range missingDirs(dir, func(d string) bool { _, err := os.Stat(d); return err == nil }) {
		if err := os.Mkdir(d, dirMode(d)); err != nil {
			return err
		}
		os.Chmod(d, dirMode(d)) // undo umask
	}
	if st, err := os.Stat(p); err == nil {
		mode = st.Mode().Perm()
	}
	return WriteAtomic(p, data, AtomicWriteOptions{Mode: &mode, MTime: mtime})
}

func (l *Local) writeSudo(p string, data []byte, mode fs.FileMode, mtime time.Time, dirMode func(string) fs.FileMode) error {
	exists := func(d string) bool { i, err := l.Stat(d); return err == nil && i.Exists }
	for _, d := range missingDirs(filepath.Dir(p), exists) {
		if _, err := l.sudo(nil, "mkdir", "-m", fmt.Sprintf("%o", dirMode(d)), "--", d); err != nil {
			return err
		}
	}
	info, err := l.Stat(p)
	if err != nil {
		return err
	}
	if _, err := l.sudo(data, "tee", "--", p); err != nil {
		return err
	}
	if !info.Exists {
		if _, err := l.sudo(nil, "chmod", fmt.Sprintf("%o", mode), "--", p); err != nil {
			return err
		}
	}
	return l.touchSudo(p, mtime)
}

// Touch sets a local file's modified time.
func (l *Local) Touch(p string, mtime time.Time) error {
	p = through(p)
	err := os.Chtimes(p, mtime, mtime)
	if err == nil || !l.useSudo(err) {
		return err
	}
	return l.touchSudo(p, mtime)
}

func (l *Local) touchSudo(p string, mtime time.Time) error {
	ts := fmt.Sprintf("@%d.%09d", mtime.Unix(), mtime.Nanosecond())
	_, err := l.sudo(nil, "touch", "-h", "-d", ts, "--", p)
	return err
}

// Remove deletes a local file or an empty folder.
func (l *Local) Remove(p string) error {
	err := os.Remove(p)
	if err == nil || !l.useSudo(err) {
		return err
	}
	_, err = l.sudo(nil, "rm", "-d", "--", p)
	return err
}
