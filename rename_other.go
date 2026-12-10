//go:build !linux && !darwin

package main

// renameNoReplace renames from to to and fails if to already exists.
// Without an atomic kernel call it checks first.
func renameNoReplace(from, to string) error { return renameChecked(from, to) }
