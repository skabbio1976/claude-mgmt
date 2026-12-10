package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDataDir(t *testing.T) {
	dir := t.TempDir()
	def := filepath.Join(dir, ".claude")
	mkdir(t, def)
	other := filepath.Join(dir, "work-claude")
	mkdir(t, other)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(def, link); err != nil {
		t.Fatal(err)
	}
	share := filepath.Join(dir, "share")
	base := filepath.Join(share, "claude-mgmt")

	if got := dataDir(share, def, def); got != base {
		t.Errorf("default root: %q, want %q", got, base)
	}
	if got := dataDir(share, link, def); got != base {
		t.Errorf("symlink to the default root: %q, want %q", got, base)
	}
	got := dataDir(share, other, def)
	if got == base || !within(base, got) {
		t.Errorf("another root must get its own folder under %q, got %q", base, got)
	}
}

func TestReadCleanupDays(t *testing.T) {
	dir := t.TempDir()
	if got := readCleanupDays(dir); got != 30 {
		t.Errorf("no settings: %d, want 30", got)
	}
	writeFile(t, filepath.Join(dir, "settings.json"), `{"cleanupPeriodDays": 90, "model": "x"}`)
	if got := readCleanupDays(dir); got != 90 {
		t.Errorf("cleanupPeriodDays 90: got %d", got)
	}
	writeFile(t, filepath.Join(dir, "settings.json"), `{broken`)
	if got := readCleanupDays(dir); got != 30 {
		t.Errorf("broken settings: %d, want 30", got)
	}
}

func TestTildePath(t *testing.T) {
	p := paths{home: "/home/u"}
	tests := map[string]string{
		"/home/u":       "~",
		"/home/u/a/b":   "~/a/b",
		"/home/user2/x": "/home/user2/x",
		"":              "",
	}
	for in, want := range tests {
		if got := p.tildePath(in); got != want {
			t.Errorf("tildePath(%q) = %q, want %q", in, got, want)
		}
	}
}
