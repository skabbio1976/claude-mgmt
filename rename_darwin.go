package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames from to to and fails if to already exists. macOS
// checks and renames in one step (renamex_np with RENAME_EXCL), so nothing
// can slip in between; a plain rename would silently replace a file.
func renameNoReplace(from, to string) error {
	err := unix.RenamexNp(from, to, unix.RENAME_EXCL)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.ENOTSUP), errors.Is(err, unix.EINVAL):
		// A file system without RENAME_EXCL, such as some network shares.
		return renameChecked(from, to)
	case errors.Is(err, unix.EXDEV):
		return errOtherFS
	default:
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
}
