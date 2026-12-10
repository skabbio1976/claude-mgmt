package main

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// renameChecked refuses if to exists and otherwise renames. It is the
// fallback where the kernel or file system cannot refuse atomically; the
// gap between the check and the rename is the only difference.
func renameChecked(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: fs.ErrExist}
	}
	err := os.Rename(from, to)
	if errors.Is(err, syscall.EXDEV) {
		return errOtherFS
	}
	return err
}
