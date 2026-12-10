package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// checkResumable returns why s cannot be resumed, or nil.
func checkResumable(s *Session) error {
	if s.Live != nil {
		return fmt.Errorf("sessionen är redan öppen i Claude Code (pid %d)", s.Live.PID)
	}
	if s.CWD == "" {
		return errors.New("sessionen saknar uppgift om mapp")
	}
	info, err := os.Stat(s.CWD)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("mappen finns inte längre: %s", s.CWD)
	}
	return nil
}

// resumeSession replaces this process with `claude --resume <id>`, started
// in the session's directory: Claude Code only finds a session from the
// directory it was started in.
func resumeSession(s *Session) error {
	bin, err := exec.LookPath("claude")
	if err != nil {
		return errors.New("hittar inte claude i PATH")
	}
	if err := os.Chdir(s.CWD); err != nil {
		return fmt.Errorf("kan inte gå till %s: %w", s.CWD, err)
	}
	return syscall.Exec(bin, []string{"claude", "--resume", s.ID}, withPWD(os.Environ(), s.CWD))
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
