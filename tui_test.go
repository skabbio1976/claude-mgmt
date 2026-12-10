package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var testNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func testSession(id, title, cwd string, ago time.Duration) *Session {
	return &Session{
		ID: id, Loc: locActive, Enc: encodeProjectDir(cwd), CWD: cwd, Title: title,
		LastActive: testNow.Add(-ago), ModTime: testNow.Add(-ago), HasPrompt: true, Size: 2048,
	}
}

// newTestModel returns a model with the given active sessions loaded and
// the archive and trash empty.
func newTestModel(t *testing.T, p paths, sessions ...*Session) *model {
	t.Helper()
	m := newModel(p, "/", false, false)
	m.now = func() time.Time { return testNow }
	m.width, m.height = 120, 40
	m.sessions[locActive] = sessions
	for i := range m.loaded {
		m.loaded[i] = true
	}
	m.refresh()
	return m
}

func press(t *testing.T, m *model, keys ...string) tea.Cmd {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "space":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func threeSessions() []*Session {
	return []*Session{
		testSession(idA, "Inloggning", "/home/u/web", time.Hour),
		testSession(idB, "Rapport", "/home/u/docs", 2*time.Hour),
		testSession(idC, "Skript", "/home/u/web/tools", 3*time.Hour),
	}
}

func TestMarkAndConfirm(t *testing.T) {
	m := newTestModel(t, testPaths(t), threeSessions()...)
	press(t, m, "space", "space")
	if len(m.marks[locActive]) != 2 || m.cursor != 2 {
		t.Fatalf("marks = %v, cursor = %d", m.marks[locActive], m.cursor)
	}
	press(t, m, "d")
	if m.confirm == nil || m.confirm.act != actTrash || len(m.confirm.targets) != 2 {
		t.Fatalf("confirm = %+v", m.confirm)
	}
	if got := m.confirm.targets[0].ID + m.confirm.targets[1].ID; got != idA+idB {
		t.Errorf("targets in wrong order or wrong sessions: %s", got)
	}
	press(t, m, "n")
	if m.confirm != nil || len(m.marks[locActive]) != 2 {
		t.Errorf("after n: confirm = %+v, marks = %v", m.confirm, m.marks[locActive])
	}
	press(t, m, "esc")
	if len(m.marks[locActive]) != 0 {
		t.Errorf("esc did not clear marks: %v", m.marks[locActive])
	}
}

func TestActionUsesCursorWithoutMarks(t *testing.T) {
	m := newTestModel(t, testPaths(t), threeSessions()...)
	press(t, m, "j", "a")
	if m.confirm == nil || m.confirm.act != actArchive || len(m.confirm.targets) != 1 || m.confirm.targets[0].ID != idB {
		t.Fatalf("confirm = %+v", m.confirm)
	}
}

func TestLiveSessionIsProtected(t *testing.T) {
	list := threeSessions()
	list[0].Live = &liveInfo{PID: 99}
	m := newTestModel(t, testPaths(t), list...)
	press(t, m, "space")
	if len(m.marks[locActive]) != 0 || !m.isErr {
		t.Errorf("open session marked: marks = %v, isErr = %v", m.marks[locActive], m.isErr)
	}
	press(t, m, "d")
	if m.confirm != nil {
		t.Error("trash offered for an open session")
	}
	if cmd := press(t, m, "enter"); isQuit(cmd) || m.resume != nil {
		t.Error("resume allowed for a session that is already open")
	}
	press(t, m, "*")
	if len(m.marks[locActive]) != 2 || m.marks[locActive][list[0].key()] {
		t.Errorf("* should mark the two closed sessions, got %v", m.marks[locActive])
	}
	press(t, m, "*")
	if len(m.marks[locActive]) != 0 {
		t.Errorf("second * should unmark all, got %v", m.marks[locActive])
	}
}

func TestSearchAndHiddenMarks(t *testing.T) {
	m := newTestModel(t, testPaths(t), threeSessions()...)
	press(t, m, "space") // mark Inloggning
	press(t, m, "/", "r", "a", "p")
	if !m.searching || len(m.visible) != 1 || m.visible[0].ID != idB {
		t.Fatalf("search: searching=%v visible=%d", m.searching, len(m.visible))
	}
	press(t, m, "enter")
	if m.searching || m.query != "rap" {
		t.Errorf("enter should keep the filter: searching=%v query=%q", m.searching, m.query)
	}
	if !strings.Contains(m.statusLine(), "1 dolda av filtret") {
		t.Errorf("status line should mention the hidden mark: %q", m.statusLine())
	}
	list, _ := m.targets()
	if len(list) != 1 || list[0].ID != idA {
		t.Errorf("hidden marked session should still be a target, got %v", list)
	}
	press(t, m, "esc")
	if m.query != "" || len(m.visible) != 3 {
		t.Errorf("esc should clear the filter: query=%q visible=%d", m.query, len(m.visible))
	}
	press(t, m, "/", "x", "backspace", "esc")
	if m.searching || m.query != "" {
		t.Errorf("esc in search should leave it empty: searching=%v query=%q", m.searching, m.query)
	}
}

func TestLocalScope(t *testing.T) {
	m := newTestModel(t, testPaths(t), threeSessions()...)
	m.startDir = "/home/u/web"
	press(t, m, "l")
	if len(m.visible) != 2 {
		t.Errorf("local scope shows %d sessions, want 2 (web and web/tools)", len(m.visible))
	}
	press(t, m, "l")
	if len(m.visible) != 3 {
		t.Errorf("all projects shows %d sessions, want 3", len(m.visible))
	}
}

func TestSortBySize(t *testing.T) {
	list := threeSessions()
	list[2].Size = 1 << 30
	m := newTestModel(t, testPaths(t), list...)
	press(t, m, "s")
	if m.visible[0].ID != idC {
		t.Errorf("largest session first, got %s", m.visible[0].Title)
	}
}

func TestEnterResumes(t *testing.T) {
	list := threeSessions()
	list[0].CWD = t.TempDir()
	m := newTestModel(t, testPaths(t), list...)
	if cmd := press(t, m, "enter"); !isQuit(cmd) || m.resume == nil || m.resume.ID != idA {
		t.Fatalf("enter: quit=%v resume=%v", isQuit(cmd), m.resume)
	}
}

func TestEnterMissingDirectory(t *testing.T) {
	list := threeSessions()
	list[0].CWD = filepath.Join(t.TempDir(), "borta")
	m := newTestModel(t, testPaths(t), list...)
	if cmd := press(t, m, "enter"); isQuit(cmd) || m.resume != nil || !m.isErr {
		t.Errorf("enter on a missing folder: quit=%v resume=%v isErr=%v", isQuit(cmd), m.resume, m.isErr)
	}
	if !strings.Contains(m.status, "finns inte längre") {
		t.Errorf("status = %q", m.status)
	}
}

// TestTrashFlow runs a multi-select trash through the real move code.
func TestTrashFlow(t *testing.T) {
	p := testPaths(t)
	for _, id := range []string{idA, idB, idC} {
		makeSession(t, p.claude, "-w", id, userRec("/w", "2026-12-01T10:00:00Z", "prompt "+id[:1]))
	}
	list, err := scanLocation(p, locActive)
	if err != nil {
		t.Fatal(err)
	}
	m := newTestModel(t, p, list...)
	press(t, m, "space", "space", "d")
	if cmd := press(t, m, "j"); cmd == nil {
		t.Fatal("confirm did not reload the lists")
	}
	if m.isErr || !strings.Contains(m.status, "2 sessioner flyttade till papperskorgen") {
		t.Errorf("after move: isErr=%v status=%q", m.isErr, m.status)
	}
	if len(m.sessions[locActive]) != 1 || len(m.marks[locActive]) != 0 {
		t.Errorf("active list = %d sessions, marks = %v", len(m.sessions[locActive]), m.marks[locActive])
	}
	trashed, _ := scanLocation(p, locTrash)
	if len(trashed) != 2 {
		t.Errorf("trash holds %d sessions, want 2", len(trashed))
	}
}

// TestResumeFromArchive restores an archived session and then resumes it.
func TestResumeFromArchive(t *testing.T) {
	p := testPaths(t)
	cwd := t.TempDir()
	enc := encodeProjectDir(cwd)
	makeSession(t, p.root(locArchive), enc, idA, userRec(cwd, "2026-12-01T10:00:00Z", "arkiverad"))
	archived, err := scanLocation(p, locArchive)
	if err != nil || len(archived) != 1 {
		t.Fatalf("archive scan: %v, %d sessions", err, len(archived))
	}
	m := newTestModel(t, p)
	m.sessions[locArchive] = archived
	press(t, m, "tab")
	if m.view != locArchive || len(m.visible) != 1 {
		t.Fatalf("view = %d, visible = %d", m.view, len(m.visible))
	}
	if cmd := press(t, m, "enter"); !isQuit(cmd) || m.resume == nil || m.resume.Loc != locActive {
		t.Fatalf("restore and resume: quit=%v resume=%+v status=%q", isQuit(cmd), m.resume, m.status)
	}
	if !exists(filepath.Join(p.claude, "projects", enc, idA+".jsonl")) {
		t.Error("transcript was not restored before resuming")
	}
}

func TestWrongViewActions(t *testing.T) {
	m := newTestModel(t, testPaths(t), threeSessions()...)
	press(t, m, "r")
	if m.confirm != nil || m.isErr {
		t.Error("restore started in the sessions view")
	}
	m.sessions[locTrash] = []*Session{testSession(idA, "x", "/w", time.Hour)}
	m.sessions[locTrash][0].Loc = locTrash
	press(t, m, "tab", "tab", "d")
	if m.view != locTrash || m.confirm != nil {
		t.Errorf("trash offered inside the trash: view=%d confirm=%+v", m.view, m.confirm)
	}
}

// TestViewFits renders every state at several sizes and checks that no
// line is wider than the terminal and that the screen is not overfull.
func TestViewFits(t *testing.T) {
	sizes := [][2]int{{40, 10}, {80, 24}, {100, 30}, {160, 50}}
	for _, sz := range sizes {
		list := threeSessions()
		list[0].Live = &liveInfo{PID: 1}
		list[1].Title = strings.Repeat("Väldigt lång titel med å ä ö ", 10) + "\x1b[31mröd\x1b[0m"
		list[1].FirstPrompt = strings.Repeat("prompt ", 200)
		m := newTestModel(t, testPaths(t), list...)
		m.width, m.height = sz[0], sz[1]
		m.marks[locActive][list[1].key()] = true
		states := map[string]func(){
			"list":    func() {},
			"search":  func() { m.searching, m.query = true, "a" },
			"confirm": func() { m.searching, m.query = false, ""; press(t, m, "d") },
		}
		for _, name := range []string{"list", "search", "confirm"} {
			states[name]()
			m.scroll()
			view := m.View()
			lines := strings.Split(view, "\n")
			if len(lines) > m.height {
				t.Errorf("%dx%d %s: %d lines, height %d", sz[0], sz[1], name, len(lines), m.height)
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w > m.width {
					t.Errorf("%dx%d %s: line %d is %d wide: %q", sz[0], sz[1], name, i, w, l)
				}
			}
			if strings.Contains(view, "\x1b[31m") {
				t.Errorf("%dx%d %s: escape sequence from a title reached the screen", sz[0], sz[1], name)
			}
		}
	}
}

func TestHumanSizeAndRelTime(t *testing.T) {
	sizes := map[int64]string{0: "0 B", 1023: "1023 B", 1536: "1,5 KB", 5 << 20: "5,0 MB", 3 << 30: "3,0 GB"}
	for n, want := range sizes {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
	times := map[time.Duration]string{
		10 * time.Second: "nyss", 5 * time.Minute: "5 min", 3 * time.Hour: "3 tim", 50 * time.Hour: "2 d",
	}
	for ago, want := range times {
		if got := relTime(testNow.Add(-ago), testNow); got != want {
			t.Errorf("relTime(-%v) = %q, want %q", ago, got, want)
		}
	}
	if got := relTime(testNow.AddDate(0, -2, 0), testNow); got != "2026-10-10" {
		t.Errorf("relTime two months ago = %q", got)
	}
}

// TestGroupedKeys covers several characters arriving in one key event, as
// fast typing and key repeat do.
func TestGroupedKeys(t *testing.T) {
	m := newTestModel(t, testPaths(t), threeSessions()...)
	press(t, m, "jj")
	if m.cursor != 2 {
		t.Errorf("jj moved the cursor to %d, want 2", m.cursor)
	}
	press(t, m, "gdj")
	if m.confirm == nil {
		t.Fatal("d inside a group did not ask")
	}
	if len(m.confirm.targets) != 1 || m.confirm.targets[0].ID != idA {
		t.Errorf("g before d should put the cursor on the first row: %+v", m.confirm.targets)
	}
	press(t, m, "n")
	press(t, m, "/rap")
	if !m.searching || m.query != "rap" || len(m.visible) != 1 {
		t.Errorf("/ inside a group: searching=%v query=%q visible=%d", m.searching, m.query, len(m.visible))
	}
	press(t, m, "esc")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("dddd"), Paste: true})
	if m.confirm != nil {
		t.Error("pasted text acted as keys")
	}
}

func TestForkKey(t *testing.T) {
	list := threeSessions()
	list[0].CWD = t.TempDir()
	m := newTestModel(t, testPaths(t), list...)
	if cmd := press(t, m, "f"); !isQuit(cmd) || m.resume == nil || m.resume.ID != idA || !m.fork {
		t.Fatalf("f: quit=%v resume=%v fork=%v", isQuit(cmd), m.resume, m.fork)
	}
}

func TestEnterResumesWithoutFork(t *testing.T) {
	list := threeSessions()
	list[0].CWD = t.TempDir()
	m := newTestModel(t, testPaths(t), list...)
	if cmd := press(t, m, "enter"); !isQuit(cmd) || m.fork {
		t.Fatalf("enter: quit=%v fork=%v", isQuit(cmd), m.fork)
	}
}

// TestForkOpenSession checks that a session open in another Claude Code
// can be forked, though not resumed.
func TestForkOpenSession(t *testing.T) {
	list := threeSessions()
	list[0].CWD = t.TempDir()
	list[0].Live = &liveInfo{PID: 99}
	m := newTestModel(t, testPaths(t), list...)
	if cmd := press(t, m, "enter"); isQuit(cmd) || m.resume != nil {
		t.Fatal("enter resumed a session that is already open")
	}
	if !strings.Contains(m.status, "f forkar") {
		t.Errorf("the refusal should point to f: %q", m.status)
	}
	if cmd := press(t, m, "f"); !isQuit(cmd) || m.resume == nil || !m.fork {
		t.Fatalf("f on an open session: quit=%v resume=%v fork=%v", isQuit(cmd), m.resume, m.fork)
	}
}

func TestForkFlag(t *testing.T) {
	list := threeSessions()
	list[0].CWD = t.TempDir()
	m := newTestModel(t, testPaths(t), list...)
	m.forkDefault = true
	if !strings.Contains(m.headerLine(), "enter forkar") || !strings.Contains(m.helpLine(), "enter/f forka") {
		t.Errorf("fork mode not shown: header %q, help %q", m.headerLine(), m.helpLine())
	}
	if cmd := press(t, m, "enter"); !isQuit(cmd) || !m.fork {
		t.Fatalf("enter with --fork: quit=%v fork=%v", isQuit(cmd), m.fork)
	}
}

func TestForkMissingDirectory(t *testing.T) {
	list := threeSessions()
	list[0].CWD = filepath.Join(t.TempDir(), "borta")
	m := newTestModel(t, testPaths(t), list...)
	if cmd := press(t, m, "f"); isQuit(cmd) || m.resume != nil || !m.isErr {
		t.Errorf("f on a missing folder: quit=%v resume=%v isErr=%v", isQuit(cmd), m.resume, m.isErr)
	}
}

// TestForkFromArchive restores an archived session and then forks it.
func TestForkFromArchive(t *testing.T) {
	p := testPaths(t)
	cwd := t.TempDir()
	enc := encodeProjectDir(cwd)
	makeSession(t, p.root(locArchive), enc, idA, userRec(cwd, "2026-12-01T10:00:00Z", "arkiverad"))
	archived, err := scanLocation(p, locArchive)
	if err != nil || len(archived) != 1 {
		t.Fatalf("archive scan: %v, %d sessions", err, len(archived))
	}
	m := newTestModel(t, p)
	m.sessions[locArchive] = archived
	press(t, m, "tab")
	if cmd := press(t, m, "f"); !isQuit(cmd) || m.resume == nil || !m.fork || m.resume.Loc != locActive {
		t.Fatalf("restore and fork: quit=%v resume=%+v fork=%v status=%q", isQuit(cmd), m.resume, m.fork, m.status)
	}
	if !exists(filepath.Join(p.claude, "projects", enc, idA+".jsonl")) {
		t.Error("transcript was not restored before forking")
	}
}

// TestEmptyTrash empties the trash through the TUI, with real files.
func TestEmptyTrash(t *testing.T) {
	p := testPaths(t)
	for _, id := range []string{idA, idB} {
		makeSession(t, p.root(locTrash), "-w", id, userRec("/w", "2026-12-01T10:00:00Z", "slängd "+id[:1]))
	}
	makeSession(t, p.claude, "-w", idC, userRec("/w", "2026-12-01T10:00:00Z", "aktiv"))
	trashed, err := scanLocation(p, locTrash)
	if err != nil || len(trashed) != 2 {
		t.Fatalf("trash scan: %v, %d sessions", err, len(trashed))
	}
	active, _ := scanLocation(p, locActive)
	m := newTestModel(t, p, active...)
	m.sessions[locTrash] = trashed

	press(t, m, "T")
	if m.confirm != nil {
		t.Fatal("T outside the trash view asked to empty it")
	}
	press(t, m, "tab", "tab", "/", "a", "enter") // a filter that hides one of them
	press(t, m, "T")
	if m.confirm == nil || m.confirm.act != actEmpty || len(m.confirm.targets) != 2 {
		t.Fatalf("confirm = %+v, want both trashed sessions", m.confirm)
	}
	if !strings.Contains(strings.Join(m.confirmLines(), "\n"), "går inte att ångra") {
		t.Error("the question does not say it cannot be undone")
	}
	press(t, m, "enter")
	if m.confirm == nil {
		t.Fatal("enter emptied the trash; only j may")
	}
	press(t, m, "n")
	if len(m.sessions[locTrash]) != 2 {
		t.Fatal("n deleted something")
	}
	press(t, m, "T", "j")
	if m.isErr || !strings.Contains(m.status, "2 sessioner raderade för gott") {
		t.Errorf("after j: isErr=%v status=%q", m.isErr, m.status)
	}
	if left, _ := scanLocation(p, locTrash); len(left) != 0 {
		t.Errorf("%d sessions left in the trash", len(left))
	}
	if still, _ := scanLocation(p, locActive); len(still) != 1 {
		t.Errorf("active sessions = %d, want 1", len(still))
	}
	press(t, m, "T")
	if m.confirm != nil || m.status != "Papperskorgen är redan tom" {
		t.Errorf("T on an empty trash: confirm=%+v status=%q", m.confirm, m.status)
	}
}
