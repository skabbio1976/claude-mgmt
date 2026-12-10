package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestLiveSessions(t *testing.T) {
	stat, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		t.Skip("needs /proc")
	}
	start := statStartTime(stat)
	if start == "" {
		t.Fatal("could not read start time from /proc/self/stat")
	}
	pid := os.Getpid()
	gone := 1 << 22 // above the default pid_max, so no such process
	for exists("/proc/" + strconv.Itoa(gone)) {
		gone++
	}

	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	p := testPaths(t)
	reg := func(name, body string) {
		writeFile(t, filepath.Join(p.claude, "sessions", name+".json"), body)
	}
	reg("101", fmt.Sprintf(`{"pid":%d,"sessionId":%q,"procStart":%q,"status":"busy"}`, pid, idA, start))
	reg("102", fmt.Sprintf(`{"pid":%d,"sessionId":%q,"procStart":%s}`, pid, idB, start))
	reg("103", fmt.Sprintf(`{"pid":%d,"sessionId":%q,"procStart":"1"}`, pid, idC))
	reg("104", fmt.Sprintf(`{"pid":%d,"sessionId":"44444444-4444-4444-8444-444444444444","procStart":"5"}`, gone))
	reg("105", `not json`)
	reg(strconv.Itoa(pid)+".abc.key", `{"pid":1,"sessionId":"x"}`)

	live := liveSessions(p.claude)
	if info, ok := live[idA]; !ok || info.PID != pid || info.Status != "busy" {
		t.Errorf("procStart as string: got %+v, %v", info, ok)
	}
	if _, ok := live[idB]; !ok {
		t.Error("procStart as number: not live")
	}
	if _, ok := live[idC]; ok {
		t.Error("a reused pid (other start time) counted as live")
	}
	if len(live) != 2 {
		t.Errorf("live = %v, want 2 entries", live)
	}
}

func TestStatStartTime(t *testing.T) {
	line := "4242 (my (odd) proc) S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 987654 20 21\n"
	if got := statStartTime([]byte(line)); got != "987654" {
		t.Errorf("statStartTime = %q, want 987654", got)
	}
	if got := statStartTime([]byte("garbage")); got != "" {
		t.Errorf("statStartTime(garbage) = %q", got)
	}
}

// TestLiveSessionsOwnSession checks that the session claude-mgmt itself
// runs inside, as Claude Code tells child processes, counts as open.
func TestLiveSessionsOwnSession(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", idA)
	t.Setenv("CLAUDE_PID", "4242")
	live := liveSessions(testPaths(t).claude)
	if info, ok := live[idA]; !ok || info.PID != 4242 {
		t.Errorf("own session: got %+v, %v", info, ok)
	}
}
