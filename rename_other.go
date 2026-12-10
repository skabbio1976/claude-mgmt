//go:build !linux

package main

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// renameNoReplace renames from to to and fails if to already exists. Only
// Linux can do this atomically; elsewhere it checks first.
func renameNoReplace(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: fs.ErrExist}
	}
	err := os.Rename(from, to)
	if errors.Is(err, syscall.EXDEV) {
		return errOtherFS
	}
	return err
}
