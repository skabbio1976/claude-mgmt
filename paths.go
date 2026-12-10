package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// location is where a session's files currently live.
type location int

const (
	locActive  location = iota // Claude Code's own tree, where sessions can be resumed
	locArchive                 // claude-mgmt's archive, out of reach of Claude Code's cleanup
	locTrash                   // claude-mgmt's trash, emptied after trashDays
)

const numLocations = 3

// trashDays is how long a session stays in the trash before it is deleted
// for good, counted from the moment it was trashed.
const trashDays = 30

// paths holds the directories claude-mgmt reads and writes.
type paths struct {
	claude      string // Claude Code's root: $CLAUDE_CONFIG_DIR or ~/.claude
	data        string // claude-mgmt's own data: $XDG_DATA_HOME/claude-mgmt
	home        string // the user's home directory, for ~ in displayed paths
	cleanupDays int    // Claude Code's cleanupPeriodDays; 0 if unknown or disabled
}

// root returns the directory that mirrors Claude Code's layout for loc.
// The archive and the trash use the same relative paths as Claude Code
// (projects/<enc>/<id>.jsonl, file-history/<id>, ...), so a move between
// locations never renames anything.
func (p paths) root(loc location) string {
	switch loc {
	case locArchive:
		return filepath.Join(p.data, "archive")
	case locTrash:
		return filepath.Join(p.data, "trash")
	default:
		return p.claude
	}
}

func resolvePaths() (paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return paths{}, err
	}
	claude := os.Getenv("CLAUDE_CONFIG_DIR")
	if claude == "" {
		claude = filepath.Join(home, ".claude")
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" || !filepath.IsAbs(dataHome) {
		dataHome = filepath.Join(home, ".local", "share")
	}
	if _, err := os.Stat(claude); err != nil {
		return paths{}, errors.New("hittar inte Claude Code-katalogen " + claude)
	}
	claude = filepath.Clean(claude)
	return paths{
		claude:      claude,
		data:        dataDir(dataHome, claude, filepath.Join(home, ".claude")),
		home:        home,
		cleanupDays: readCleanupDays(claude),
	}, nil
}

// dataDir returns claude-mgmt's data folder for a Claude Code root. A
// root other than the default (another CLAUDE_CONFIG_DIR profile, or a
// test sandbox) gets a trash and archive of its own, so a session can
// never be restored into the wrong tree.
func dataDir(dataHome, claude, defaultClaude string) string {
	base := filepath.Join(dataHome, "claude-mgmt")
	if sameDir(claude, defaultClaude) {
		return base
	}
	return filepath.Join(base, "profiles", encodeProjectDir(resolved(claude)))
}

func sameDir(a, b string) bool { return resolved(a) == resolved(b) }

// resolved returns path with symlinks resolved, or cleaned if that fails.
func resolved(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return filepath.Clean(path)
}

// readCleanupDays returns Claude Code's cleanupPeriodDays from settings.json.
// Claude Code deletes transcripts whose mtime is older than this, at startup.
func readCleanupDays(claudeDir string) int {
	const defaultDays = 30
	b, err := os.ReadFile(filepath.Join(claudeDir, "settings.json"))
	if err != nil {
		return defaultDays
	}
	var s struct {
		CleanupPeriodDays *int `json:"cleanupPeriodDays"`
	}
	if json.Unmarshal(b, &s) != nil || s.CleanupPeriodDays == nil {
		return defaultDays
	}
	if *s.CleanupPeriodDays < 0 {
		return 0
	}
	return *s.CleanupPeriodDays
}

// tildePath shortens a path under the home directory to ~/...
func (p paths) tildePath(path string) string {
	if p.home == "" || path == "" {
		return path
	}
	if path == p.home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, p.home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return path
}

// within reports whether path lies strictly inside root.
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
