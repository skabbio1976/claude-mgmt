package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// liveInfo describes a running Claude Code that has a session open.
type liveInfo struct {
	PID    int
	Status string
}

var registryName = regexp.MustCompile(`^[0-9]+\.json$`)

// liveSessions returns the sessions that a running Claude Code has open,
// keyed by session id. Claude Code registers each process in
// sessions/<pid>.json; a file whose process is gone is stale. When
// claude-mgmt itself runs inside Claude Code, that session counts as open
// too.
func liveSessions(claudeDir string) map[string]liveInfo {
	files, _ := filepath.Glob(filepath.Join(claudeDir, "sessions", "*.json"))
	live := make(map[string]liveInfo)
	if id := os.Getenv("CLAUDE_CODE_SESSION_ID"); id != "" {
		pid, _ := strconv.Atoi(os.Getenv("CLAUDE_PID"))
		live[id] = liveInfo{PID: pid, Status: "den här terminalen"}
	}
	for _, f := range files {
		if !registryName.MatchString(filepath.Base(f)) {
			continue // e.g. <pid>.<hash>.key files
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var reg struct {
			PID       int             `json:"pid"`
			SessionID string          `json:"sessionId"`
			ProcStart json.RawMessage `json:"procStart"`
			Status    string          `json:"status"`
		}
		if json.Unmarshal(b, &reg) != nil || reg.SessionID == "" {
			continue
		}
		if _, known := live[reg.SessionID]; !known && processAlive(reg.PID, rawScalar(reg.ProcStart)) {
			live[reg.SessionID] = liveInfo{PID: reg.PID, Status: reg.Status}
		}
	}
	return live
}

// processAlive reports whether pid is still the process that registered.
// procStart, when known, is the start time from /proc/<pid>/stat (field 22),
// which rules out a new process that happens to reuse the pid.
func processAlive(pid int, procStart string) bool {
	if pid <= 0 {
		return false
	}
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err == nil {
		if procStart != "" {
			return statStartTime(stat) == procStart
		}
		cmdline, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
		return bytes.Contains(cmdline, []byte("claude"))
	}
	if errors.Is(err, fs.ErrNotExist) {
		if _, perr := os.Stat("/proc/self/stat"); perr == nil {
			return false // /proc works, so the process is gone
		}
	}
	// No usable /proc: fall back to asking the kernel whether pid exists.
	err = syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// statStartTime returns field 22 (starttime) of a /proc/<pid>/stat line.
// Field 2 is the command name in parentheses and may contain spaces, so
// counting starts after the last ')'.
func statStartTime(stat []byte) string {
	i := bytes.LastIndexByte(stat, ')')
	if i < 0 {
		return ""
	}
	fields := strings.Fields(string(stat[i+1:]))
	const idx = 22 - 3 // fields after ')' start at field 3
	if len(fields) <= idx {
		return ""
	}
	return fields[idx]
}

// rawScalar returns a JSON string or number as plain text.
func rawScalar(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}
