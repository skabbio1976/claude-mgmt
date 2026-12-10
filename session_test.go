package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func loadOne(t *testing.T, p paths, enc, id string) *Session {
	t.Helper()
	s := &Session{ID: id, Loc: locActive, Enc: enc, Path: filepath.Join(p.claude, "projects", enc, id+".jsonl")}
	loadSession(p, s)
	if s.ReadErr != nil {
		t.Fatal(s.ReadErr)
	}
	return s
}

func TestLoadSession(t *testing.T) {
	p := testPaths(t)
	cwd := "/home/u/proj"
	enc := encodeProjectDir(cwd)
	makeSession(t, p.claude, enc, idA,
		map[string]any{"type": "permission-mode", "permissionMode": "default"},
		map[string]any{"type": "user", "cwd": cwd, "isMeta": true, "timestamp": "2026-12-01T10:00:00.000Z",
			"message": map[string]any{"content": "<local-command-caveat>Caveat</local-command-caveat>"}},
		map[string]any{"type": "user", "cwd": cwd, "timestamp": "2026-12-01T10:00:01.000Z",
			"message": map[string]any{"content": "<command-name>/clear</command-name>"}},
		userRec(cwd, "2026-12-01T10:00:02.000Z", "Fixa\n  inloggningen"),
		map[string]any{"type": "user", "cwd": cwd, "timestamp": "2026-12-01T10:00:03.000Z",
			"toolUseResult": map[string]any{"stdout": "ok"},
			"message":       map[string]any{"content": []any{map[string]any{"type": "tool_result", "content": "ok"}}}},
		assistantRec(cwd, "2026-12-01T10:05:00.000Z", "Klart, inloggningen fungerar."),
		`{"type":"broken`,
		map[string]any{"type": "ai-title", "aiTitle": "Inloggningsfix"},
		map[string]any{"type": "last-prompt", "lastPrompt": "Kör testerna"},
	)

	s := loadOne(t, p, enc, idA)
	checks := []struct{ name, got, want string }{
		{"Title", s.Title, "Inloggningsfix"},
		{"FirstPrompt", s.FirstPrompt, "Fixa inloggningen"},
		{"LastPrompt", s.LastPrompt, "Kör testerna"},
		{"LastReply", s.LastReply, "Klart, inloggningen fungerar."},
		{"CWD", s.CWD, cwd},
		{"Branch", s.Branch, "main"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
	if !s.HasPrompt {
		t.Error("HasPrompt = false")
	}
	if want := mustTime(t, "2026-12-01T10:00:00.000Z"); !s.Created.Equal(want) {
		t.Errorf("Created = %v, want %v", s.Created, want)
	}
	if want := mustTime(t, "2026-12-01T10:05:00.000Z"); !s.LastActive.Equal(want) {
		t.Errorf("LastActive = %v, want %v", s.LastActive, want)
	}
	info, _ := os.Stat(s.Path)
	if s.Size <= info.Size() {
		t.Errorf("Size = %d, want transcript (%d) plus side parts", s.Size, info.Size())
	}
}

func TestTitlePrecedence(t *testing.T) {
	cwd := "/w"
	prompt := userRec(cwd, "2026-12-01T10:00:00Z", "första prompten")
	tests := []struct {
		name      string
		recs      []any
		titleFile string
		want      string
	}{
		{"custom wins, last one", []any{prompt,
			map[string]any{"type": "custom-title", "customTitle": "gammal"},
			map[string]any{"type": "ai-title", "aiTitle": "ai"},
			map[string]any{"type": "custom-title", "customTitle": "ny"}}, "", "ny"},
		{"ai, last one", []any{prompt,
			map[string]any{"type": "ai-title", "aiTitle": "ai 1"},
			map[string]any{"type": "ai-title", "aiTitle": "ai 2"}}, "", "ai 2"},
		{"side file before ai", []any{prompt,
			map[string]any{"type": "ai-title", "aiTitle": "ai"}}, `{"customTitle":"från fil","by":"user"}`, "från fil"},
		{"first prompt", []any{prompt}, "", "första prompten"},
		{"empty", []any{map[string]any{"type": "permission-mode"}}, "", "(tom session)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := testPaths(t)
			writeJSONL(t, filepath.Join(p.claude, "projects", "-w", idA+".jsonl"), tc.recs...)
			if tc.titleFile != "" {
				writeFile(t, filepath.Join(p.claude, "projects", "-w", idA, "custom-title.json"), tc.titleFile)
			}
			if got := loadOne(t, p, "-w", idA).Title; got != tc.want {
				t.Errorf("Title = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHumanPrompt(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
		ok   bool
	}{
		{"typed", `{"type":"user","origin":{"kind":"human"},"message":{"content":"hej"}}`, "hej", true},
		{"no origin", `{"type":"user","message":{"content":"hej"}}`, "hej", true},
		{"text blocks", `{"type":"user","message":{"content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}}`, "a b", true},
		{"whitespace", `{"type":"user","message":{"content":"  rad 1\n\n\trad 2 "}}`, "rad 1 rad 2", true},
		{"null tool result", `{"type":"user","toolUseResult":null,"message":{"content":"hej"}}`, "hej", true},
		{"task notification", `{"type":"user","origin":{"kind":"task-notification"},"message":{"content":"klar"}}`, "", false},
		{"meta", `{"type":"user","isMeta":true,"message":{"content":"x"}}`, "", false},
		{"compact summary", `{"type":"user","isCompactSummary":true,"message":{"content":"x"}}`, "", false},
		{"sidechain", `{"type":"user","isSidechain":true,"message":{"content":"x"}}`, "", false},
		{"tool result", `{"type":"user","toolUseResult":{"a":1},"message":{"content":"x"}}`, "", false},
		{"tool result blocks", `{"type":"user","message":{"content":[{"type":"tool_result","content":"x"}]}}`, "", false},
		{"source tool use", `{"type":"user","sourceToolUseID":"t1","message":{"content":"x"}}`, "", false},
		{"slash command", `{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}`, "", false},
		{"no message", `{"type":"user"}`, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var r record
			if err := json.Unmarshal([]byte(tc.json), &r); err != nil {
				t.Fatal(err)
			}
			got, ok := humanPrompt(&r)
			if got != tc.want || ok != tc.ok {
				t.Errorf("humanPrompt = %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// TestLargeTranscript checks the head and tail passes on a file much
// larger than the tail window: lines longer than the read buffer, a tail
// window that starts inside such a line, and titles found only at the end.
func TestLargeTranscript(t *testing.T) {
	p := testPaths(t)
	cwd := "/home/u/big"
	enc := encodeProjectDir(cwd)
	filler := strings.Repeat("f", 1000)
	recs := []any{
		map[string]any{"type": "file-history-snapshot", "snapshot": strings.Repeat("a", 5<<20)},
		userRec(cwd, "2026-11-01T08:00:00Z", "början"),
	}
	for range 100 {
		recs = append(recs, assistantRec(cwd, "2026-11-01T08:01:00Z", filler))
	}
	recs = append(recs, assistantRec(cwd, "2026-11-01T09:00:00Z", strings.Repeat("h", 400<<10)))
	recs = append(recs,
		map[string]any{"type": "custom-title", "customTitle": "slutet"},
		map[string]any{"type": "last-prompt", "lastPrompt": "sista frågan"},
	)
	for range 90 {
		recs = append(recs, map[string]any{"type": "file-history-snapshot", "snapshot": filler})
	}
	recs = append(recs, assistantRec(cwd, "2026-11-02T12:00:00Z", "svar"))
	makeSession(t, p.claude, enc, idA, recs...)

	info, err := os.Stat(filepath.Join(p.claude, "projects", enc, idA+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() < 5<<20 {
		t.Fatalf("fixture too small: %d bytes", info.Size())
	}

	s := loadOne(t, p, enc, idA)
	if s.FirstPrompt != "början" || s.Title != "slutet" || s.LastPrompt != "sista frågan" || s.LastReply != "svar" {
		t.Errorf("got first=%q title=%q last=%q reply=%q", s.FirstPrompt, s.Title, s.LastPrompt, clipWidth(s.LastReply, 20))
	}
	if want := mustTime(t, "2026-11-02T12:00:00Z"); !s.LastActive.Equal(want) {
		t.Errorf("LastActive = %v, want %v", s.LastActive, want)
	}
	if want := mustTime(t, "2026-11-01T08:00:00Z"); !s.Created.Equal(want) {
		t.Errorf("Created = %v, want %v", s.Created, want)
	}
	if s.CWD != cwd {
		t.Errorf("CWD = %q, want %q", s.CWD, cwd)
	}
}

func TestStubSession(t *testing.T) {
	p := testPaths(t)
	writeJSONL(t, filepath.Join(p.claude, "projects", "-w", idA+".jsonl"),
		map[string]any{"type": "user", "cwd": "/w", "message": map[string]any{"content": "<command-name>/rename</command-name>"}},
		map[string]any{"type": "custom-title", "customTitle": "test2"},
	)
	s := loadOne(t, p, "-w", idA)
	if s.HasPrompt || s.Title != "test2" || s.CWD != "/w" {
		t.Errorf("got HasPrompt=%v Title=%q CWD=%q", s.HasPrompt, s.Title, s.CWD)
	}
	if !s.LastActive.Equal(s.ModTime) {
		t.Errorf("LastActive = %v, want mtime %v when there are no timestamps", s.LastActive, s.ModTime)
	}
}

func TestPickCWD(t *testing.T) {
	cwds := []string{"/home/u/proj/sub", "/home/u/proj"}
	if got := pickCWD(cwds, encodeProjectDir("/home/u/proj")); got != "/home/u/proj" {
		t.Errorf("pickCWD = %q", got)
	}
	if got := pickCWD(cwds, "-elsewhere"); got != cwds[0] {
		t.Errorf("pickCWD without match = %q", got)
	}
	if got := pickCWD(nil, "-x"); got != "" {
		t.Errorf("pickCWD(nil) = %q", got)
	}
}

func TestEncodeProjectDir(t *testing.T) {
	tests := map[string]string{
		"/home/abc":                        "-home-abc",
		"/home/abc/.config/profiles/demo1": "-home-abc--config-profiles-demo1",
		"/media/win/usb/subtitle-tool":     "-media-win-usb-subtitle-tool",
		"/home/u/Mapp med å":               "-home-u-Mapp-med--",
	}
	for in, want := range tests {
		if got := encodeProjectDir(in); got != want {
			t.Errorf("encodeProjectDir(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScanLocationIgnoresOtherFiles(t *testing.T) {
	p := testPaths(t)
	proj := filepath.Join(p.claude, "projects", "-w")
	makeSession(t, p.claude, "-w", idA, userRec("/w", "2026-12-01T10:00:00Z", "riktig"))
	writeFile(t, filepath.Join(proj, "memory", "MEMORY.md"), "# minne")
	writeFile(t, filepath.Join(proj, "agent-1234.jsonl"), "{}\n")
	writeFile(t, filepath.Join(proj, "notes.jsonl"), "{}\n")
	if err := os.Symlink(filepath.Join(proj, idA+".jsonl"), filepath.Join(proj, idB+".jsonl")); err != nil {
		t.Fatal(err)
	}
	list, err := scanLocation(p, locActive)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != idA || list[0].Title != "riktig" {
		t.Fatalf("scanLocation = %+v, want only %s", list, idA)
	}
	if got, _ := scanLocation(p, locArchive); len(got) != 0 {
		t.Errorf("missing archive should give no sessions, got %d", len(got))
	}
}

func TestMatches(t *testing.T) {
	s := &Session{ID: idA, Title: "Fixa Inloggningen", CWD: "/home/u/webapp", Branch: "feature/login"}
	for _, q := range []string{"", "inlogg", "webapp fixa", "LOGIN", "1111"} {
		if !s.matches(strings.Fields(strings.ToLower(q))) {
			t.Errorf("matches(%q) = false", q)
		}
	}
	if s.matches([]string{"webapp", "saknas"}) {
		t.Error("all terms must match")
	}
}

func TestPromptBlocks(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
		ok   bool
	}{
		{"vs code file block first", `{"type":"user","origin":{"kind":"human"},"promptSource":"sdk","message":{"content":[` +
			`{"type":"text","text":"<ide_opened_file>The user opened main.go</ide_opened_file>"},` +
			`{"type":"text","text":"varför kraschar den?"}]}}`, "varför kraschar den?", true},
		{"vs code selection only", `{"type":"user","message":{"content":[{"type":"text","text":"<ide_selection>x</ide_selection>"}]}}`, "", false},
		{"interrupted", `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`, "", false},
		{"command message", `{"type":"user","origin":{"kind":"human"},"message":{"content":"<command-message>init is analyzing</command-message>"}}`, "", false},
		{"system source", `{"type":"user","promptSource":"system","message":{"content":"x"}}`, "", false},
		{"angle bracket prompt", `{"type":"user","message":{"content":"<3 tack för hjälpen"}}`, "<3 tack för hjälpen", true},
		{"less than", `{"type":"user","message":{"content":"< 5 ms räcker?"}}`, "< 5 ms räcker?", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var r record
			if err := json.Unmarshal([]byte(tc.json), &r); err != nil {
				t.Fatal(err)
			}
			got, ok := humanPrompt(&r)
			if got != tc.want || ok != tc.ok {
				t.Errorf("humanPrompt = %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestOlderTitles(t *testing.T) {
	p := testPaths(t)
	writeJSONL(t, filepath.Join(p.claude, "projects", "-w", idA+".jsonl"),
		map[string]any{"type": "summary", "summary": "Gammal sammanfattning", "leafUuid": "x"},
		userRec("/w", "2026-01-01T10:00:00Z", "första"),
	)
	if got := loadOne(t, p, "-w", idA).Title; got != "Gammal sammanfattning" {
		t.Errorf("summary title = %q", got)
	}
	// A slash command as the only prompt is no title.
	writeJSONL(t, filepath.Join(p.claude, "projects", "-w", idB+".jsonl"),
		map[string]any{"type": "last-prompt", "lastPrompt": "/compact"},
	)
	if got := loadOne(t, p, "-w", idB).Title; got != "(tom session)" {
		t.Errorf("slash command became the title: %q", got)
	}
}

// TestTailGrows covers a transcript whose last line is larger than the
// first tail window: the window must grow to reach a complete record.
func TestTailGrows(t *testing.T) {
	p := testPaths(t)
	cwd := "/w"
	recs := []any{userRec(cwd, "2026-11-01T08:00:00Z", "början")}
	for range 300 {
		recs = append(recs, map[string]any{"type": "file-history-snapshot", "snapshot": strings.Repeat("s", 1000)})
	}
	recs = append(recs,
		map[string]any{"type": "custom-title", "customTitle": "före den stora raden"},
		assistantRec(cwd, "2026-11-03T09:00:00Z", "näst sista"),
		assistantRec(cwd, "2026-11-03T10:00:00Z", strings.Repeat("x", 600<<10)),
	)
	writeJSONL(t, filepath.Join(p.claude, "projects", "-w", idA+".jsonl"), recs...)
	s := loadOne(t, p, "-w", idA)
	if want := mustTime(t, "2026-11-03T10:00:00Z"); !s.LastActive.Equal(want) {
		t.Errorf("LastActive = %v, want %v", s.LastActive, want)
	}
	if s.Title != "före den stora raden" {
		t.Errorf("Title = %q", s.Title)
	}
}
