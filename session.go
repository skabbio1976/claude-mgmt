package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Session is one Claude Code conversation in one of the three locations.
type Session struct {
	ID          string
	Loc         location
	Enc         string // project folder name under projects/
	Path        string // full path of the transcript (.jsonl)
	CWD         string // directory the session was started in
	Title       string
	FirstPrompt string
	LastPrompt  string
	LastReply   string
	Branch      string
	Created     time.Time
	LastActive  time.Time // last record timestamp, or mtime if there is none
	ModTime     time.Time // transcript mtime; for archive and trash, when it was moved there
	Size        int64     // transcript plus side parts
	HasPrompt   bool      // at least one prompt typed by a human
	Live        *liveInfo // set when a running Claude Code has the session open
	ReadErr     error

	haystack string // lower-cased search text, built on first use
}

// key identifies a session within its location. The id alone is not
// enough: the same id could in principle sit in two project folders.
func (s *Session) key() string { return s.Enc + "/" + s.ID }

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isUUID(s string) bool { return uuidRe.MatchString(s) }

const (
	tailWindow   = 256 << 10 // bytes first read from the end of a transcript
	tailMax      = 16 << 20  // the tail window grows up to this size
	headMaxBytes = 32 << 20  // the head pass gives up after this many bytes
	maxTextRunes = 4000      // longest prompt or reply text kept per session
)

// wrapperRe matches text that Claude Code wraps in a tag instead of
// storing a typed prompt: <command-name>, <local-command-stdout>,
// <task-notification>, and the <ide_opened_file> or <ide_selection>
// blocks the VS Code extension puts before the real prompt.
var wrapperRe = regexp.MustCompile(`^<[a-zA-Z][a-zA-Z0-9_-]*[\s>/]`)

// scanLocation lists and parses every session stored under loc. Only
// projects/<enc>/<uuid>.jsonl files count; subagent transcripts, memory/
// and anything else in the project folders are ignored.
func scanLocation(p paths, loc location) ([]*Session, error) {
	projects := filepath.Join(p.root(loc), "projects")
	dirs, err := os.ReadDir(projects)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var list []*Session
	for _, d := range dirs {
		if !d.IsDir() || !validEnc(d.Name()) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(projects, d.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			id, ok := strings.CutSuffix(f.Name(), ".jsonl")
			if !ok || !isUUID(id) || !f.Type().IsRegular() {
				continue
			}
			list = append(list, &Session{
				ID:   id,
				Loc:  loc,
				Enc:  d.Name(),
				Path: filepath.Join(projects, d.Name(), f.Name()),
			})
		}
	}

	jobs := make(chan *Session)
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), 8) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for s := range jobs {
				loadSession(p, s)
			}
		}()
	}
	for _, s := range list {
		jobs <- s
	}
	close(jobs)
	wg.Wait()
	return list, nil
}

// loadSession fills in s from its transcript without reading the whole
// file: a head pass finds the directory and the first prompt, and a tail
// pass over the last tailWindow bytes finds the latest titles, prompt,
// reply, branch and timestamp. Claude Code appends title records again and
// again, so the latest ones sit near the end. If the window holds no
// complete record (a huge last line), it grows.
func loadSession(p paths, s *Session) {
	f, err := os.Open(s.Path)
	if err != nil {
		s.ReadErr = err
		s.Title = "(could not be read)"
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		s.ReadErr = err
		s.Title = "(could not be read)"
		return
	}
	s.ModTime = info.ModTime()

	var ps parseState
	size := info.Size()
	r := bufio.NewReaderSize(f, 64<<10)
	if size <= tailWindow {
		ps.scan(r, false)
	} else {
		ps.scan(r, true)
		for w := int64(tailWindow); ; w *= 4 {
			start := max(size-w, 0)
			if _, err := f.Seek(start, io.SeekStart); err != nil {
				break
			}
			r.Reset(f)
			ps.passTS = false
			// The window almost always starts inside a line; drop that part.
			if start == 0 || skipPartialLine(r) {
				ps.scan(r, false)
			}
			if ps.passTS || start == 0 || w >= tailMax {
				break
			}
		}
	}

	s.CWD = pickCWD(ps.cwds, s.Enc)
	s.FirstPrompt = ps.firstPrompt
	s.LastPrompt = ps.lastPrompt
	if s.LastPrompt == "" {
		s.LastPrompt = ps.lastHuman
	}
	s.LastReply = ps.lastReply
	s.Branch = ps.branch
	s.Created = ps.created
	s.LastActive = ps.lastTS
	if s.LastActive.IsZero() {
		s.LastActive = s.ModTime
	}
	s.HasPrompt = ps.hasPrompt

	root := p.root(s.Loc)
	if ps.customTitle == "" {
		// Claude Code also keeps the /rename title in a side file.
		ps.customTitle = readCustomTitleFile(filepath.Join(root, "projects", s.Enc, s.ID, "custom-title.json"))
	}
	switch {
	case ps.customTitle != "":
		s.Title = ps.customTitle
	case ps.aiTitle != "":
		s.Title = ps.aiTitle
	case ps.summary != "":
		s.Title = ps.summary
	case s.FirstPrompt != "":
		s.Title = s.FirstPrompt
	case s.LastPrompt != "" && !strings.HasPrefix(s.LastPrompt, "/"):
		s.Title = s.LastPrompt
	default:
		s.Title = "(empty session)"
	}
	s.Title = oneLine(s.Title)

	s.Size = size
	if parts, err := sessionParts(s.Enc, s.ID); err == nil {
		for _, rel := range parts[1:] {
			s.Size += treeSize(filepath.Join(root, rel))
		}
	}
}

// skipPartialLine discards the rest of the line the reader starts in and
// reports whether there was an end to it.
func skipPartialLine(r *bufio.Reader) bool {
	for {
		_, err := r.ReadSlice('\n')
		switch {
		case err == nil:
			return true
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			return false
		}
	}
}

// record holds the fields claude-mgmt needs from one transcript line.
type record struct {
	Type             string  `json:"type"`
	CWD              string  `json:"cwd"`
	GitBranch        string  `json:"gitBranch"`
	Timestamp        string  `json:"timestamp"`
	IsMeta           bool    `json:"isMeta"`
	IsSidechain      bool    `json:"isSidechain"`
	IsCompactSummary bool    `json:"isCompactSummary"`
	ToolUseResult    present `json:"toolUseResult"`
	SourceToolUseID  string  `json:"sourceToolUseID"`
	PromptSource     string  `json:"promptSource"`
	Origin           *struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message *struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	CustomTitle string `json:"customTitle"`
	AITitle     string `json:"aiTitle"`
	Summary     string `json:"summary"` // older Claude Code versions
	LastPrompt  string `json:"lastPrompt"`
}

// present records whether a JSON field holds something other than null,
// without keeping a copy of the value (tool results can be megabytes).
type present bool

func (p *present) UnmarshalJSON(b []byte) error {
	*p = present(!bytes.Equal(bytes.TrimSpace(b), []byte("null")))
	return nil
}

// parseState accumulates what the passes over a transcript find.
type parseState struct {
	cwds        []string // distinct directories, in order of appearance
	firstPrompt string
	lastHuman   string
	lastPrompt  string // from last-prompt records
	lastReply   string
	hasPrompt   bool
	created     time.Time
	lastTS      time.Time
	branch      string
	customTitle string
	aiTitle     string
	summary     string
	passTS      bool // the current pass found a timestamped record
}

// scan feeds every line of r to the state. With head set it stops as soon
// as the directory and the first prompt are known, or after headMaxBytes.
func (ps *parseState) scan(r *bufio.Reader, head bool) {
	var buf []byte
	read := 0
	for {
		line, err := readLine(r, buf[:0])
		buf = line
		read += len(line)
		if len(bytes.TrimSpace(line)) > 0 {
			ps.line(line)
		}
		if err != nil {
			return
		}
		if head && (read > headMaxBytes || (ps.firstPrompt != "" && len(ps.cwds) > 0)) {
			return
		}
	}
}

// readLine returns the next line of r, however long, reusing buf.
func readLine(r *bufio.Reader, buf []byte) ([]byte, error) {
	for {
		chunk, err := r.ReadSlice('\n')
		buf = append(buf, chunk...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return buf, err
	}
}

func (ps *parseState) line(b []byte) {
	var r record
	if json.Unmarshal(b, &r) != nil {
		return // a damaged line, or the last line while Claude Code writes it
	}
	if r.CWD != "" && len(ps.cwds) < 8 && !contains(ps.cwds, r.CWD) {
		ps.cwds = append(ps.cwds, r.CWD)
	}
	if r.Timestamp != "" {
		if t, err := time.Parse(time.RFC3339Nano, r.Timestamp); err == nil {
			ps.passTS = true
			if ps.created.IsZero() || t.Before(ps.created) {
				ps.created = t
			}
			if t.After(ps.lastTS) {
				ps.lastTS = t
			}
		}
	}
	if r.GitBranch != "" && !r.IsSidechain {
		ps.branch = r.GitBranch
	}
	switch r.Type {
	case "custom-title":
		if r.CustomTitle != "" {
			ps.customTitle = r.CustomTitle
		}
	case "ai-title":
		if r.AITitle != "" {
			ps.aiTitle = r.AITitle
		}
	case "summary":
		if r.Summary != "" {
			ps.summary = r.Summary
		}
	case "last-prompt":
		if r.LastPrompt != "" {
			ps.lastPrompt = clip(oneLine(r.LastPrompt))
		}
	case "user":
		if text, ok := humanPrompt(&r); ok {
			ps.hasPrompt = true
			if ps.firstPrompt == "" {
				ps.firstPrompt = text
			}
			ps.lastHuman = text
		}
	case "assistant":
		if !r.IsSidechain && r.Message != nil {
			if text := strings.TrimSpace(contentText(r.Message.Content)); text != "" {
				ps.lastReply = clip(oneLine(text))
			}
		}
	}
}

// humanPrompt returns the text of a prompt a person typed, and false for
// everything else Claude Code stores as a user record: tool results, meta
// and compaction messages, slash-command wrappers and notifications. The
// text is that of the content blocks that are not wrappers.
func humanPrompt(r *record) (string, bool) {
	if r.Message == nil || r.IsMeta || r.IsSidechain || r.IsCompactSummary ||
		bool(r.ToolUseResult) || r.SourceToolUseID != "" || r.PromptSource == "system" {
		return "", false
	}
	if r.Origin != nil && r.Origin.Kind != "" && r.Origin.Kind != "human" {
		return "", false
	}
	var texts []string
	for _, text := range contentTexts(r.Message.Content) {
		text = strings.TrimSpace(text)
		if text == "" || wrapperRe.MatchString(text) || strings.HasPrefix(text, "[Request interrupted") {
			continue
		}
		texts = append(texts, text)
	}
	if len(texts) == 0 {
		return "", false
	}
	return clip(oneLine(strings.Join(texts, " "))), true
}

// contentTexts returns the texts of a message content field, which is
// either a plain string or a list of blocks of which only text blocks count.
func contentTexts(raw json.RawMessage) []string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	switch raw[0] {
	case '"':
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return []string{s}
		}
	case '[':
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &blocks) == nil {
			var texts []string
			for _, b := range blocks {
				if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
					texts = append(texts, b.Text)
				}
			}
			return texts
		}
	}
	return nil
}

// contentText joins the texts of a message content field.
func contentText(raw json.RawMessage) string {
	return strings.Join(contentTexts(raw), "\n")
}

// pickCWD returns the directory whose encoding matches the project folder
// name, which is the one Claude Code resumes from; else the first one seen.
func pickCWD(cwds []string, enc string) string {
	for _, c := range cwds {
		if encodeProjectDir(c) == enc {
			return c
		}
	}
	if len(cwds) > 0 {
		return cwds[0]
	}
	return ""
}

// encodeProjectDir mirrors how Claude Code names project folders: every
// character that is not an ASCII letter or digit becomes '-'.
func encodeProjectDir(path string) string {
	var b strings.Builder
	for _, r := range path {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

func readCustomTitleFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var v struct {
		CustomTitle string `json:"customTitle"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	return v.CustomTitle
}

// treeSize returns the total size of the regular files under path.
func treeSize(path string) int64 {
	var n int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// oneLine collapses all whitespace runs, newlines included, to one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// clip shortens s to maxTextRunes runes.
func clip(s string) string {
	if len(s) <= maxTextRunes {
		return s
	}
	r := []rune(s)
	if len(r) <= maxTextRunes {
		return s
	}
	return string(r[:maxTextRunes]) + "…"
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// matches reports whether every term occurs in the session's title,
// directory, branch, prompts or id.
func (s *Session) matches(terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	if s.haystack == "" {
		s.haystack = strings.ToLower(strings.Join([]string{
			s.Title, s.CWD, s.Branch, s.FirstPrompt, s.LastPrompt, s.ID,
		}, "\n"))
	}
	for _, t := range terms {
		if !strings.Contains(s.haystack, t) {
			return false
		}
	}
	return true
}
