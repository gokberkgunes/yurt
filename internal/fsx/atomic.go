package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// AtomicWriteOptions controls the mode, timestamp, and publication of a file.
type AtomicWriteOptions struct {
	Mode          *fs.FileMode // nil keeps CreateTemp's private permissions
	MTime         time.Time    // zero keeps the write time
	NoReplace     bool         // fail if the destination already exists
	CreateParents bool         // make missing directories with mode 0700
}

// WriteAtomic writes into the target directory, then publishes the finished
// file. The caller resolves symlinks as needed.
func WriteAtomic(path string, data []byte, opts AtomicWriteOptions) error {
	dir := filepath.Dir(path)
	if opts.CreateParents {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".yurt-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync() // else a crash after the rename can leave an empty file
	}
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if opts.Mode != nil {
		if err := os.Chmod(name, *opts.Mode); err != nil {
			return err
		}
	}
	if !opts.MTime.IsZero() {
		if err := os.Chtimes(name, opts.MTime, opts.MTime); err != nil {
			return err
		}
	}
	if err := publish(name, path, opts.NoReplace); err != nil {
		return err
	}
	// Keep the rename itself across a crash.
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func publish(name, path string, noReplace bool) error {
	if !noReplace {
		return os.Rename(name, path)
	}
	switch err := unix.Renameat2(unix.AT_FDCWD, name, unix.AT_FDCWD, path, unix.RENAME_NOREPLACE); err {
	case nil:
		return nil
	case unix.ENOSYS, unix.EINVAL, unix.EOPNOTSUPP:
		return os.Link(name, path)
	default:
		return &os.LinkError{Op: "rename", Old: name, New: path, Err: err}
	}
}
