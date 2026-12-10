package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames from to to and fails if to already exists. The
// kernel checks and renames in one step (RENAME_NOREPLACE), so nothing can
// slip in between; a plain rename would silently replace a file.
func renameNoReplace(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS):
		// A file system without RENAME_NOREPLACE.
		return renameChecked(from, to)
	case errors.Is(err, unix.EXDEV):
		return errOtherFS
	default:
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
}
