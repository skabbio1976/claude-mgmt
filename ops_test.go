package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// partsUnder lists which of the session's four parts exist under root.
func partsUnder(t *testing.T, root, enc, id string) []bool {
	t.Helper()
	parts, err := sessionParts(enc, id)
	if err != nil {
		t.Fatal(err)
	}
	have := make([]bool, len(parts))
	for i, rel := range parts {
		have[i] = exists(filepath.Join(root, rel))
	}
	return have
}

func allTrue(b []bool) bool {
	for _, v := range b {
		if !v {
			return false
		}
	}
	return true
}

func noneTrue(b []bool) bool {
	for _, v := range b {
		if v {
			return false
		}
	}
	return true
}

func TestMoveRoundTrip(t *testing.T) {
	p := testPaths(t)
	enc := "-home-u-proj"
	makeSession(t, p.claude, enc, idA, userRec("/home/u/proj", "2026-10-01T10:00:00Z", "a"))
	makeSession(t, p.claude, enc, idB, userRec("/home/u/proj", "2026-10-01T10:00:00Z", "b"))
	memory := filepath.Join(p.claude, "projects", enc, "memory", "MEMORY.md")
	writeFile(t, memory, "# minne")

	now := time.Now().Add(-time.Hour).Truncate(time.Second)
	s := &Session{ID: idA, Enc: enc, Loc: locActive}
	steps := []location{locArchive, locTrash, locActive}
	for _, dst := range steps {
		src := s.Loc
		if err := moveSession(p, s, dst, now); err != nil {
			t.Fatalf("move %d -> %d: %v", src, dst, err)
		}
		if got := partsUnder(t, p.root(dst), enc, idA); !allTrue(got) {
			t.Errorf("after move to %d, parts at destination = %v", dst, got)
		}
		if got := partsUnder(t, p.root(src), enc, idA); !noneTrue(got) {
			t.Errorf("after move to %d, parts left at source = %v", dst, got)
		}
		info, err := os.Stat(filepath.Join(p.root(dst), "projects", enc, idA+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(now) {
			t.Errorf("transcript mtime = %v, want %v", info.ModTime(), now)
		}
		if src != locActive && exists(filepath.Join(p.root(src), "projects", enc)) {
			t.Errorf("empty project folder left in %d", src)
		}
		s.Loc = dst
	}
	if !exists(memory) {
		t.Error("memory/ was touched")
	}
	if got := partsUnder(t, p.claude, enc, idB); !allTrue(got) {
		t.Errorf("other session lost parts: %v", got)
	}
}

func TestMoveOptionalParts(t *testing.T) {
	p := testPaths(t)
	writeJSONL(t, filepath.Join(p.claude, "projects", "-w", idA+".jsonl"), userRec("/w", "2026-12-01T10:00:00Z", "a"))
	s := &Session{ID: idA, Enc: "-w", Loc: locActive}
	if err := moveSession(p, s, locTrash, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(p.root(locTrash), "projects", "-w", idA+".jsonl")) {
		t.Error("transcript not in trash")
	}
}

func TestMoveRefusesOverwrite(t *testing.T) {
	p := testPaths(t)
	makeSession(t, p.claude, "-w", idA, userRec("/w", "2026-12-01T10:00:00Z", "a"))
	existing := filepath.Join(p.root(locArchive), "projects", "-w", idA+".jsonl")
	writeFile(t, existing, "annan")

	s := &Session{ID: idA, Enc: "-w", Loc: locActive}
	if err := moveSession(p, s, locArchive, time.Now()); err == nil {
		t.Fatal("move over an existing transcript succeeded")
	}
	if got := partsUnder(t, p.claude, "-w", idA); !allTrue(got) {
		t.Errorf("source parts after refused move = %v", got)
	}
	if b, _ := os.ReadFile(existing); string(b) != "annan" {
		t.Error("existing file was changed")
	}
}

func TestMoveSideDirAtDestination(t *testing.T) {
	p := testPaths(t)
	makeSession(t, p.claude, "-w", idA, userRec("/w", "2026-12-01T10:00:00Z", "a"))
	s := &Session{ID: idA, Enc: "-w", Loc: locActive}

	// A non-empty side folder at the destination blocks the move.
	busy := filepath.Join(p.root(locArchive), "file-history", idA, "x@v1")
	writeFile(t, busy, "x")
	if err := moveSession(p, s, locArchive, time.Now()); err == nil {
		t.Fatal("move onto a non-empty side folder succeeded")
	}
	if got := partsUnder(t, p.claude, "-w", idA); !allTrue(got) {
		t.Errorf("source parts after refused move = %v", got)
	}

	// An empty one, as Claude Code leaves in session-env, is replaced.
	if err := os.RemoveAll(filepath.Dir(busy)); err != nil {
		t.Fatal(err)
	}
	mkdir(t, filepath.Join(p.root(locArchive), "session-env", idA))
	if err := moveSession(p, s, locArchive, time.Now()); err != nil {
		t.Fatalf("move onto an empty side folder: %v", err)
	}
}

func TestMoveRollsBack(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	p := testPaths(t)
	makeSession(t, p.claude, "-w", idA, userRec("/w", "2026-12-01T10:00:00Z", "a"))
	locked := filepath.Join(p.root(locArchive), "file-history")
	mkdir(t, locked)
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	s := &Session{ID: idA, Enc: "-w", Loc: locActive}
	if err := moveSession(p, s, locArchive, time.Now()); err == nil {
		t.Fatal("move into a read-only folder succeeded")
	}
	if got := partsUnder(t, p.claude, "-w", idA); !allTrue(got) {
		t.Errorf("source parts after failed move = %v", got)
	}
	_ = os.Chmod(locked, 0o700)
	if got := partsUnder(t, p.root(locArchive), "-w", idA); !noneTrue(got) {
		t.Errorf("parts left in archive after rollback = %v", got)
	}
}

func TestSessionPartsRejectsBadInput(t *testing.T) {
	bad := []struct{ enc, id string }{
		{"-w", "../../etc"},
		{"-w", "not-a-uuid"},
		{"-w", ""},
		{"..", idA},
		{".", idA},
		{"a/b", idA},
		{"", idA},
	}
	for _, b := range bad {
		if _, err := sessionParts(b.enc, b.id); err == nil {
			t.Errorf("sessionParts(%q, %q) accepted", b.enc, b.id)
		}
	}
	if _, err := sessionParts("-home-u", idA); err != nil {
		t.Errorf("valid input rejected: %v", err)
	}
}

func TestPurgeTrash(t *testing.T) {
	p := testPaths(t)
	trash := p.root(locTrash)
	makeSession(t, trash, "-w", idA, userRec("/w", "2026-10-01T10:00:00Z", "gammal"))
	makeSession(t, trash, "-w", idB, userRec("/w", "2026-10-01T10:00:00Z", "ny"))
	makeSession(t, p.claude, "-w", idC, userRec("/w", "2026-10-01T10:00:00Z", "aktiv"))
	stray := filepath.Join(trash, "projects", "-w", "notes.jsonl")
	writeFile(t, stray, "{}")

	now := time.Now()
	old := now.Add(-31 * 24 * time.Hour)
	recent := now.Add(-29 * 24 * time.Hour)
	for _, f := range []string{stray, filepath.Join(trash, "projects", "-w", idA+".jsonl")} {
		if err := os.Chtimes(f, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(filepath.Join(trash, "projects", "-w", idB+".jsonl"), recent, recent); err != nil {
		t.Fatal(err)
	}
	// Claude Code's own old sessions are never the trash's business.
	if err := os.Chtimes(filepath.Join(p.claude, "projects", "-w", idC+".jsonl"), old, old); err != nil {
		t.Fatal(err)
	}

	n, err := purgeTrash(p, trashDays*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("purged %d sessions, want 1", n)
	}
	if got := partsUnder(t, trash, "-w", idA); !noneTrue(got) {
		t.Errorf("old trashed session still has parts %v", got)
	}
	if got := partsUnder(t, trash, "-w", idB); !allTrue(got) {
		t.Errorf("recent trashed session lost parts %v", got)
	}
	if got := partsUnder(t, p.claude, "-w", idC); !allTrue(got) {
		t.Errorf("active session lost parts %v", got)
	}
	if !exists(stray) {
		t.Error("a file that is not a session was deleted")
	}
}

func TestWithin(t *testing.T) {
	tests := []struct {
		root, path string
		want       bool
	}{
		{"/a/b", "/a/b/c", true},
		{"/a/b", "/a/b/c/d", true},
		{"/a/b", "/a/b", false},
		{"/a/b", "/a/bc", false},
		{"/a/b", "/a/b/../c", false},
		{"/a/b", "/a", false},
	}
	for _, tc := range tests {
		if got := within(tc.root, tc.path); got != tc.want {
			t.Errorf("within(%q, %q) = %v, want %v", tc.root, tc.path, got, tc.want)
		}
	}
}

func TestMoveRefusesDuplicateID(t *testing.T) {
	p := testPaths(t)
	makeSession(t, p.claude, "-a", idA, userRec("/a", "2026-12-01T10:00:00Z", "a"))
	writeJSONL(t, filepath.Join(p.claude, "projects", "-b", idA+".jsonl"), userRec("/b", "2026-12-01T10:00:00Z", "b"))
	s := &Session{ID: idA, Enc: "-a", Loc: locActive}
	if err := moveSession(p, s, locTrash, time.Now()); err == nil {
		t.Fatal("moved a session whose id is in two project folders")
	}
	if got := partsUnder(t, p.claude, "-a", idA); !allTrue(got) {
		t.Errorf("parts after refused move = %v", got)
	}
}

func TestRenameNoReplace(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	writeFile(t, from, "ny")
	writeFile(t, to, "gammal")
	if err := renameNoReplace(from, to); err == nil {
		t.Fatal("rename replaced an existing file")
	}
	if b, _ := os.ReadFile(to); string(b) != "gammal" {
		t.Errorf("existing file now holds %q", b)
	}
	mkdir(t, filepath.Join(dir, "emptydir"))
	if err := renameNoReplace(from, filepath.Join(dir, "emptydir")); err == nil {
		t.Fatal("rename replaced an existing directory")
	}
	if err := renameNoReplace(from, filepath.Join(dir, "c")); err != nil {
		t.Fatalf("plain rename: %v", err)
	}
}

func TestDeleteTrashed(t *testing.T) {
	p := testPaths(t)
	trash := p.root(locTrash)
	makeSession(t, trash, "-w", idA, userRec("/w", "2026-12-01T10:00:00Z", "a"))
	makeSession(t, trash, "-v", idB, userRec("/v", "2026-12-01T10:00:00Z", "b"))
	makeSession(t, p.claude, "-w", idC, userRec("/w", "2026-12-01T10:00:00Z", "c"))
	memory := filepath.Join(p.claude, "projects", "-w", "memory", "MEMORY.md")
	writeFile(t, memory, "# minne")

	if err := deleteTrashed(p, &Session{ID: idC, Enc: "-w", Loc: locActive}); err == nil {
		t.Fatal("deleted a session that is not in the trash")
	}
	if err := deleteTrashed(p, &Session{ID: idA, Enc: "-w", Loc: locTrash}); err != nil {
		t.Fatal(err)
	}
	if got := partsUnder(t, trash, "-w", idA); !noneTrue(got) {
		t.Errorf("deleted session still has parts %v", got)
	}
	if exists(filepath.Join(trash, "projects", "-w")) {
		t.Error("empty project folder left in the trash")
	}
	if got := partsUnder(t, trash, "-v", idB); !allTrue(got) {
		t.Errorf("other trashed session lost parts %v", got)
	}
	if got := partsUnder(t, p.claude, "-w", idC); !allTrue(got) || !exists(memory) {
		t.Errorf("Claude Code's tree was touched: parts %v, memory %v", got, exists(memory))
	}
}
