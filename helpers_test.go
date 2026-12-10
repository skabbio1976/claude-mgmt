package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	idA = "11111111-1111-4111-8111-111111111111"
	idB = "22222222-2222-4222-8222-222222222222"
	idC = "33333333-3333-4333-8333-333333333333"
)

// testPaths returns paths whose Claude Code root and data folder live in a
// fresh temporary directory.
func testPaths(t *testing.T) paths {
	t.Helper()
	dir := t.TempDir()
	p := paths{
		claude:      filepath.Join(dir, "claude"),
		data:        filepath.Join(dir, "data"),
		home:        dir,
		cleanupDays: 30,
	}
	mkdir(t, p.claude)
	return p
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeJSONL writes one record per line. A string is written as is, so
// tests can add damaged lines.
func writeJSONL(t *testing.T, path string, recs ...any) {
	t.Helper()
	var b bytes.Buffer
	for _, r := range recs {
		if s, ok := r.(string); ok {
			b.WriteString(s)
		} else {
			j, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			b.Write(j)
		}
		b.WriteByte('\n')
	}
	writeFile(t, path, b.String())
}

func userRec(cwd, ts, text string) map[string]any {
	return map[string]any{
		"type": "user", "cwd": cwd, "timestamp": ts, "gitBranch": "main",
		"origin":  map[string]any{"kind": "human"},
		"message": map[string]any{"role": "user", "content": text},
	}
}

func assistantRec(cwd, ts, text string) map[string]any {
	return map[string]any{
		"type": "assistant", "cwd": cwd, "timestamp": ts, "gitBranch": "main",
		"message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": text},
		}},
	}
}

// makeSession creates a session with all four parts under root.
func makeSession(t *testing.T, root, enc, id string, recs ...any) {
	t.Helper()
	writeJSONL(t, filepath.Join(root, "projects", enc, id+".jsonl"), recs...)
	writeFile(t, filepath.Join(root, "projects", enc, id, "subagents", "agent-a1.jsonl"), "{}\n")
	writeFile(t, filepath.Join(root, "file-history", id, "0123456789abcdef@v1"), "backup")
	mkdir(t, filepath.Join(root, "session-env", id))
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
