package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// execFn and lookPath are replaced in tests.
var (
	execFn   = syscall.Exec
	lookPath = exec.LookPath
)

// checkResumable returns why s cannot be resumed, or forked when fork is
// set, or nil. A fork may start from a session that is open elsewhere: it
// gets a new id and never writes to the original. Resuming the same
// session twice would have two processes appending to one transcript.
func checkResumable(s *Session, fork bool) error {
	if s.Live != nil && !fork {
		return fmt.Errorf("the session is already open in Claude Code (pid %d); press f to fork it instead", s.Live.PID)
	}
	if s.CWD == "" {
		return errors.New("the session has no recorded folder")
	}
	info, err := os.Stat(s.CWD)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("the folder no longer exists: %s", s.CWD)
	}
	return nil
}

// resumeArgs is the claude command line that resumes id, or with fork
// starts a new session from a copy of its history.
func resumeArgs(id string, fork bool) []string {
	args := []string{"claude", "--resume", id}
	if fork {
		args = append(args, "--fork-session")
	}
	return args
}

// resumeSession replaces this process with claude resuming (or forking) s,
// started in the session's directory: Claude Code only finds a session
// from the directory it was started in.
func resumeSession(s *Session, fork bool) error {
	bin, err := lookPath("claude")
	if err != nil {
		return errors.New("claude not found in PATH")
	}
	if err := os.Chdir(s.CWD); err != nil {
		return fmt.Errorf("cannot change to %s: %w", s.CWD, err)
	}
	return execFn(bin, resumeArgs(s.ID, fork), withPWD(os.Environ(), s.CWD))
}

// withPWD returns env with PWD set to dir. syscall.Exec passes the list as
// is, so an old PWD entry must go rather than be shadowed.
func withPWD(env []string, dir string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "PWD=") {
			out = append(out, kv)
		}
	}
	return append(out, "PWD="+dir)
}
