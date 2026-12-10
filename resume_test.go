package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCheckResumable(t *testing.T) {
	dir := t.TempDir()
	open := &Session{ID: idA, CWD: dir, Live: &liveInfo{PID: 7}}
	closed := &Session{ID: idB, CWD: dir}
	gone := &Session{ID: idC, CWD: filepath.Join(dir, "borta")}
	nowhere := &Session{ID: idC}
	tests := []struct {
		name string
		s    *Session
		fork bool
		ok   bool
	}{
		{"closed, resume", closed, false, true},
		{"closed, fork", closed, true, true},
		{"open, resume", open, false, false},
		{"open, fork", open, true, true},
		{"folder gone, fork", gone, true, false},
		{"no folder, fork", nowhere, true, false},
	}
	for _, tc := range tests {
		if err := checkResumable(tc.s, tc.fork); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok = %v", tc.name, err, tc.ok)
		}
	}
}

// TestResumeSession runs resumeSession with a fake exec and checks the
// directory, the command line and PWD that claude would get.
func TestResumeSession(t *testing.T) {
	t.Chdir(t.TempDir()) // restores the working directory afterwards
	dir := t.TempDir()
	type call struct {
		bin  string
		argv []string
		env  []string
		wd   string
	}
	var got []call
	oldExec, oldLook := execFn, lookPath
	t.Cleanup(func() { execFn, lookPath = oldExec, oldLook })
	lookPath = func(string) (string, error) { return "/usr/bin/claude", nil }
	execFn = func(bin string, argv, env []string) error {
		wd, _ := os.Getwd()
		got = append(got, call{bin, argv, env, wd})
		return nil
	}
	t.Setenv("PWD", "/somewhere/else")

	s := &Session{ID: idA, CWD: dir}
	for _, fork := range []bool{false, true} {
		if err := resumeSession(s, fork); err != nil {
			t.Fatal(err)
		}
	}
	want := [][]string{
		{"claude", "--resume", idA},
		{"claude", "--resume", idA, "--fork-session"},
	}
	for i, c := range got {
		if !slices.Equal(c.argv, want[i]) {
			t.Errorf("call %d: argv = %q, want %q", i, c.argv, want[i])
		}
		if c.bin != "/usr/bin/claude" {
			t.Errorf("call %d: bin = %q", i, c.bin)
		}
		real, _ := filepath.EvalSymlinks(dir)
		if wd, _ := filepath.EvalSymlinks(c.wd); wd != real {
			t.Errorf("call %d: started in %q, want %q", i, c.wd, dir)
		}
		var pwds []string
		for _, kv := range c.env {
			if v, ok := strings.CutPrefix(kv, "PWD="); ok {
				pwds = append(pwds, v)
			}
		}
		if len(pwds) != 1 || pwds[0] != dir {
			t.Errorf("call %d: PWD entries = %q, want just %q", i, pwds, dir)
		}
	}
	if len(got) != 2 {
		t.Fatalf("exec called %d times, want 2", len(got))
	}

	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	if err := resumeSession(s, true); err == nil {
		t.Error("no error when claude is missing from PATH")
	}
}
