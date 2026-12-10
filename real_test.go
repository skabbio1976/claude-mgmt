package main

import (
	"os"
	"testing"
	"time"
)

// TestScanRealRoot reads a real Claude Code root, without changing
// anything, and reports what it finds and how long it takes:
//
//	CLAUDE_MGMT_TEST_ROOT=~/.claude go test -run TestScanRealRoot -v
func TestScanRealRoot(t *testing.T) {
	root := os.Getenv("CLAUDE_MGMT_TEST_ROOT")
	if root == "" {
		t.Skip("set CLAUDE_MGMT_TEST_ROOT to a Claude Code root")
	}
	p := paths{claude: root, home: os.Getenv("HOME")}
	start := time.Now()
	list, err := scanLocation(p, locActive)
	if err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	live := liveSessions(root)
	var total int64
	for _, s := range list {
		total += s.Size
		mark := " "
		if _, ok := live[s.ID]; ok {
			mark = "●"
		}
		if s.ReadErr != nil {
			t.Errorf("%s: %v", s.Path, s.ReadErr)
		}
		if s.CWD == "" {
			t.Errorf("%s: no directory found", s.Path)
		}
		t.Logf("%s %-10s %9s %-40s %s", mark, relTime(s.LastActive, time.Now()), humanSize(s.Size),
			clipWidth(s.Title, 40), p.tildePath(s.CWD))
	}
	t.Logf("%d sessions, %s in total, read in %v", len(list), humanSize(total), elapsed)
}
