package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

// action is something done to a set of sessions.
type action int

const (
	actTrash action = iota
	actArchive
	actRestore
	actEmpty // delete every trashed session for good
)

func (a action) dest() location {
	switch a {
	case actTrash, actEmpty:
		return locTrash
	case actArchive:
		return locArchive
	default:
		return locActive
	}
}

// doneText describes n sessions that the action has moved or deleted.
func (a action) doneText(n int) string {
	one := n == 1
	switch a {
	case actTrash:
		if one {
			return "1 session moved to the trash"
		}
		return fmt.Sprintf("%d sessions moved to the trash", n)
	case actArchive:
		if one {
			return "1 session archived"
		}
		return fmt.Sprintf("%d sessions archived", n)
	case actEmpty:
		if one {
			return "1 session deleted for good"
		}
		return fmt.Sprintf("%d sessions deleted for good", n)
	default:
		if one {
			return "1 session restored"
		}
		return fmt.Sprintf("%d sessions restored", n)
	}
}

// Messages from commands that run outside the update loop. Only reading
// runs that way; moves happen inside Update (see runOp).
type (
	purgedMsg struct {
		n   int
		err error
	}
	loadedMsg struct {
		loc      location
		sessions []*Session
		err      error
	}
)

func loadCmd(p paths, loc location) tea.Cmd {
	return func() tea.Msg {
		list, err := scanLocation(p, loc)
		if loc == locActive {
			live := liveSessions(p.claude)
			for _, s := range list {
				if info, ok := live[s.ID]; ok {
					s.Live = &info
				}
			}
		}
		return loadedMsg{loc: loc, sessions: list, err: err}
	}
}

func purgeCmd(p paths) tea.Cmd {
	return func() tea.Msg {
		n, err := purgeTrash(p, trashDays*24*time.Hour, time.Now())
		return purgedMsg{n: n, err: err}
	}
}

// opResult is the outcome of moving a set of sessions.
type opResult struct {
	act     action
	src     location
	moved   []*Session
	skipped []*Session // open in Claude Code
	failed  []string
}

// runOp moves targets from src according to act, or deletes them for good
// when emptying the trash, right away. The moves are renames and take
// milliseconds; doing them in Update rather than in a command means no key
// or signal can end the program halfway through. Whether a session is open
// is checked again, since that can change while the list is on screen.
func runOp(p paths, act action, src location, targets []*Session) opResult {
	res := opResult{act: act, src: src}
	if act == actEmpty {
		for _, s := range targets {
			if err := deleteTrashed(p, s); err != nil {
				res.failed = append(res.failed, fmt.Sprintf("%s: %v", clipWidth(s.Title, 30), err))
				continue
			}
			res.moved = append(res.moved, s)
		}
		return res
	}
	var live map[string]liveInfo
	if src == locActive {
		live = liveSessions(p.claude)
	}
	now := time.Now()
	for _, s := range targets {
		if _, open := live[s.ID]; open {
			res.skipped = append(res.skipped, s)
			continue
		}
		if err := moveSession(p, s, act.dest(), now); err != nil {
			res.failed = append(res.failed, fmt.Sprintf("%s: %v", clipWidth(s.Title, 30), err))
			continue
		}
		res.moved = append(res.moved, s)
	}
	return res
}

// confirmState is an open yes/no question about moving sessions.
type confirmState struct {
	act     action
	targets []*Session
	skipped int // open sessions left out
}

type model struct {
	p        paths
	startDir string
	now      func() time.Time

	view     location
	sessions [numLocations][]*Session
	loaded   [numLocations]bool
	marks    [numLocations]map[string]bool // Session.key(), per view
	visible  []*Session                    // filtered and sorted sessions of the view
	cursor   int
	offset   int // index of the first row on screen

	query       string
	searching   bool
	local       bool // only sessions under startDir
	bySize      bool
	preview     bool
	about       bool // the About tab, to the right of the trash
	forkDefault bool // Enter forks instead of resuming (--fork)

	confirm *confirmState
	status  string
	isErr   bool

	width, height int

	resume *Session // chosen session; main resumes it after the TUI exits
	fork   bool     // resume as a fork: a new session from a copy of the history
}

func newModel(p paths, startDir string, local, fork bool) *model {
	m := &model{p: p, startDir: startDir, local: local, forkDefault: fork, preview: true, now: time.Now}
	for i := range m.marks {
		m.marks[i] = map[string]bool{}
	}
	return m
}

func (m *model) Init() tea.Cmd {
	// The trash is listed once old entries are gone.
	return tea.Batch(loadCmd(m.p, locActive), loadCmd(m.p, locArchive), purgeCmd(m.p))
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scroll()
	case purgedMsg:
		if msg.err != nil {
			m.setError("Could not empty the trash: " + msg.err.Error())
		} else if msg.n > 0 {
			m.setStatus(fmt.Sprintf("Deleted %s that had been in the trash for more than %d days", sessionsWord(msg.n), trashDays))
		}
		return m, loadCmd(m.p, locTrash)
	case loadedMsg:
		m.sessions[msg.loc] = msg.sessions
		m.loaded[msg.loc] = true
		m.pruneMarks(msg.loc)
		if msg.err != nil {
			m.setError("Could not read the sessions: " + msg.err.Error())
		}
		if msg.loc == m.view {
			m.refresh()
		}
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

// opDone reports the result of a move and reloads the two locations.
func (m *model) opDone(res opResult) tea.Cmd {
	moved := map[string]bool{}
	for _, s := range res.moved {
		moved[s.key()] = true
		delete(m.marks[res.src], s.key())
	}
	// Drop the moved sessions at once; the reload fills in the rest.
	kept := make([]*Session, 0, len(m.sessions[res.src]))
	for _, s := range m.sessions[res.src] {
		if !moved[s.key()] {
			kept = append(kept, s)
		}
	}
	m.sessions[res.src] = kept

	var parts []string
	if n := len(res.moved); n > 0 {
		parts = append(parts, res.act.doneText(n))
	}
	if n := len(res.skipped); n > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped because they are open in Claude Code", n))
	}
	if n := len(res.failed); n > 0 {
		parts = append(parts, fmt.Sprintf("%d failed: %s", n, strings.Join(res.failed, "; ")))
		m.setError(strings.Join(parts, " · "))
	} else {
		m.setStatus(strings.Join(parts, " · "))
	}
	m.refresh()
	if res.act.dest() == res.src {
		return loadCmd(m.p, res.src)
	}
	return tea.Batch(loadCmd(m.p, res.src), loadCmd(m.p, res.act.dest()))
}

func (m *model) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.Type == tea.KeyCtrlC {
		return m, tea.Quit
	}
	if m.about {
		return m.aboutKey(k)
	}
	if m.confirm != nil {
		return m.confirmKey(k)
	}
	if m.searching {
		return m.searchKey(k)
	}
	if k.Type == tea.KeyRunes && !k.Alt && (k.Paste || len(k.Runes) > 1) {
		return m.runesKey(k)
	}
	m.status, m.isErr = "", false
	switch k.String() {
	case "q":
		return m, tea.Quit
	case "up", "k":
		m.moveCursor(-1)
	case "down", "j":
		m.moveCursor(1)
	case "pgup", "ctrl+b":
		m.moveCursor(-m.listHeight())
	case "pgdown", "ctrl+f":
		m.moveCursor(m.listHeight())
	case "home", "g":
		m.moveCursor(-len(m.visible))
	case "end", "G":
		m.moveCursor(len(m.visible))
	case " ":
		m.toggleMark()
	case "*":
		m.toggleAll()
	case "enter":
		return m.startResume(m.forkDefault)
	case "f":
		return m.startResume(true)
	case "d":
		m.startMove(actTrash)
	case "a":
		m.startMove(actArchive)
	case "r":
		return m.restore()
	case "E":
		m.startEmpty()
	case "/":
		m.searching = true
		m.scroll()
	case "esc":
		m.escape()
	case "tab":
		m.switchView(1)
	case "shift+tab":
		m.switchView(-1)
	case "l":
		m.local = !m.local
		m.refresh()
	case "s":
		m.bySize = !m.bySize
		m.refresh()
	case "p":
		m.preview = !m.preview
		m.scroll()
	case "?":
		m.about = true
	}
	return m, nil
}

// runesKey handles several characters in one key event, which is how the
// terminal reports fast typing or key repeat ("jjj"). They are handled one
// at a time. After a key that opens a question or the About tab the rest is
// dropped, so it does not act on the list; after / the rest becomes the
// search text. Pasted text means nothing in the list.
func (m *model) runesKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.Paste {
		return m, nil
	}
	var cmds []tea.Cmd
	for i, r := range k.Runes {
		_, cmd := m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		cmds = append(cmds, cmd)
		if m.searching {
			m.setQuery(m.query + printable(string(k.Runes[i+1:])))
			break
		}
		if m.confirm != nil || m.resume != nil || m.about || cmd != nil {
			break
		}
	}
	return m, tea.Batch(cmds...)
}

func (m *model) searchKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.Type {
	case tea.KeyEnter:
		m.searching = false
		m.scroll()
	case tea.KeyEsc:
		m.searching = false
		m.setQuery("")
	case tea.KeyBackspace, tea.KeyCtrlH:
		if r := []rune(m.query); len(r) > 0 {
			m.setQuery(string(r[:len(r)-1]))
		}
	case tea.KeyCtrlU:
		m.setQuery("")
	case tea.KeyCtrlW:
		m.setQuery(dropLastWord(m.query))
	case tea.KeyUp:
		m.moveCursor(-1)
	case tea.KeyDown:
		m.moveCursor(1)
	case tea.KeySpace:
		m.setQuery(m.query + " ")
	case tea.KeyRunes:
		if !k.Alt {
			m.setQuery(m.query + printable(string(k.Runes)))
		}
	}
	return m, nil
}

// confirmKey answers the open question. Only y says yes: j is down in the
// list, so it must never confirm by accident. Emptying the trash cannot be
// undone, so there Enter does nothing either.
func (m *model) confirmKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if key == "enter" && m.confirm.act == actEmpty {
		return m, nil
	}
	switch key {
	case "y", "Y", "enter":
		c := m.confirm
		m.confirm = nil
		return m, m.opDone(runOp(m.p, c.act, m.view, c.targets))
	case "n", "N", "esc", "q":
		m.confirm = nil
		m.setStatus("Cancelled")
		m.scroll()
	}
	return m, nil
}

// targets returns the sessions an action applies to: every marked session
// in the view, including any the filter hides, or else the one under the
// cursor. Open sessions are left out and counted.
func (m *model) targets() (list []*Session, skipped int) {
	marks := m.marks[m.view]
	if len(marks) == 0 {
		s := m.current()
		switch {
		case s == nil:
			return nil, 0
		case s.Live != nil:
			return nil, 1
		}
		return []*Session{s}, 0
	}
	seen := map[string]bool{}
	add := func(s *Session) {
		k := s.key()
		if !marks[k] || seen[k] {
			return
		}
		seen[k] = true
		if s.Live != nil {
			skipped++
			return
		}
		list = append(list, s)
	}
	for _, s := range m.visible {
		add(s)
	}
	for _, s := range m.sessions[m.view] {
		add(s)
	}
	return list, skipped
}

// startMove opens the question for moving the targets to the trash or the
// archive.
func (m *model) startMove(act action) {
	if act.dest() == m.view {
		if act == actTrash {
			m.setStatus("These sessions are already in the trash")
		} else {
			m.setStatus("These sessions are already archived")
		}
		return
	}
	list, skipped := m.targets()
	if len(list) == 0 {
		if skipped > 0 {
			m.setError("The session is open in Claude Code and cannot be moved")
		}
		return
	}
	m.confirm = &confirmState{act: act, targets: list, skipped: skipped}
	m.scroll()
}

// startEmpty asks whether to delete everything in the trash for good. It
// applies to every trashed session, also those the filter hides.
func (m *model) startEmpty() {
	if m.view != locTrash {
		m.setStatus("E empties the trash; switch to it with tab")
		return
	}
	if len(m.sessions[locTrash]) == 0 {
		m.setStatus("The trash is already empty")
		return
	}
	all := make([]*Session, 0, len(m.sessions[locTrash]))
	seen := map[string]bool{}
	for _, list := range [][]*Session{m.visible, m.sessions[locTrash]} {
		for _, s := range list {
			if !seen[s.key()] {
				seen[s.key()] = true
				all = append(all, s)
			}
		}
	}
	m.confirm = &confirmState{act: actEmpty, targets: all}
	m.scroll()
}

// restore moves the targets back to Claude Code. It asks nothing: a
// restore is the undo of a move and harms nothing.
func (m *model) restore() (tea.Model, tea.Cmd) {
	if m.view == locActive {
		m.setStatus("r restores from the archive or the trash; switch view with tab")
		return m, nil
	}
	list, _ := m.targets()
	if len(list) == 0 {
		return m, nil
	}
	return m, m.opDone(runOp(m.p, actRestore, m.view, list))
}

// startResume ends the TUI with the session under the cursor chosen, to be
// resumed or, with fork, forked. An archived or trashed session is
// restored first: Claude Code only finds sessions in its own tree.
func (m *model) startResume(fork bool) (tea.Model, tea.Cmd) {
	s := m.current()
	if s == nil {
		return m, nil
	}
	if err := checkResumable(s, fork); err != nil {
		m.setError(capitalize(err.Error()))
		return m, nil
	}
	if s.Loc != locActive {
		res := runOp(m.p, actRestore, m.view, []*Session{s})
		if len(res.moved) == 0 {
			return m, m.opDone(res)
		}
		restored := *s
		restored.Loc = locActive
		s = &restored
	}
	m.resume, m.fork = s, fork
	return m, tea.Quit
}

func (m *model) toggleMark() {
	s := m.current()
	if s == nil {
		return
	}
	if s.Live != nil {
		m.setError("The session is open in Claude Code and cannot be marked")
		return
	}
	if marks := m.marks[m.view]; marks[s.key()] {
		delete(marks, s.key())
	} else {
		marks[s.key()] = true
	}
	m.moveCursor(1)
}

// toggleAll marks every visible session that can be marked, or unmarks
// them all if they already are.
func (m *model) toggleAll() {
	marks := m.marks[m.view]
	markable, allMarked := 0, true
	for _, s := range m.visible {
		if s.Live == nil {
			markable++
			allMarked = allMarked && marks[s.key()]
		}
	}
	if markable == 0 {
		return
	}
	for _, s := range m.visible {
		switch {
		case s.Live != nil:
		case allMarked:
			delete(marks, s.key())
		default:
			marks[s.key()] = true
		}
	}
}

func (m *model) escape() {
	switch {
	case m.query != "":
		m.setQuery("")
	case len(m.marks[m.view]) > 0:
		m.marks[m.view] = map[string]bool{}
		m.setStatus("Marks cleared")
	}
}

// tabIndex is the highlighted tab: the three session locations, then About.
func (m *model) tabIndex() int {
	if m.about {
		return numLocations
	}
	return int(m.view)
}

func (m *model) switchView(d int) {
	const n = numLocations + 1
	i := (m.tabIndex() + d + n) % n
	m.cursor, m.offset = 0, 0
	if i == numLocations {
		m.about = true
		return
	}
	m.about = false
	m.view = location(i)
	m.refresh()
}

// aboutKey handles the About tab. q quits; tab moves on. Other keys wait.
func (m *model) aboutKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "q":
		return m, tea.Quit
	case "tab":
		m.switchView(1)
	case "shift+tab":
		m.switchView(-1)
	}
	return m, nil
}

func (m *model) setQuery(q string) {
	m.query = q
	m.refresh()
}

// refresh rebuilds the visible list of the view, keeping the cursor on the
// same session while it is still shown.
func (m *model) refresh() {
	var keep string
	if s := m.current(); s != nil {
		keep = s.key()
	}
	terms := strings.Fields(strings.ToLower(m.query))
	vis := make([]*Session, 0, len(m.sessions[m.view]))
	for _, s := range m.sessions[m.view] {
		if m.local && !under(s.CWD, m.startDir) {
			continue
		}
		if s.matches(terms) {
			vis = append(vis, s)
		}
	}
	sort.SliceStable(vis, func(i, j int) bool {
		a, b := vis[i], vis[j]
		if m.bySize && a.Size != b.Size {
			return a.Size > b.Size
		}
		if !a.LastActive.Equal(b.LastActive) {
			return a.LastActive.After(b.LastActive)
		}
		return a.key() < b.key()
	})
	m.visible = vis
	m.cursor = 0
	for i, s := range vis {
		if s.key() == keep {
			m.cursor = i
			break
		}
	}
	m.scroll()
}

func (m *model) pruneMarks(loc location) {
	keys := make(map[string]bool, len(m.sessions[loc]))
	for _, s := range m.sessions[loc] {
		keys[s.key()] = true
	}
	for k := range m.marks[loc] {
		if !keys[k] {
			delete(m.marks[loc], k)
		}
	}
}

func (m *model) current() *Session {
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return nil
	}
	return m.visible[m.cursor]
}

func (m *model) moveCursor(d int) {
	m.cursor = max(0, min(m.cursor+d, len(m.visible)-1))
	m.scroll()
}

// scroll keeps the cursor row on screen.
func (m *model) scroll() {
	h := m.listHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
	m.offset = max(0, min(m.offset, len(m.visible)-h))
}

// Status text can hold titles and paths, so it is sanitized here.
func (m *model) setStatus(s string) { m.status, m.isErr = sanitize(s), false }
func (m *model) setError(s string)  { m.status, m.isErr = sanitize(s), true }

// under reports whether dir is root or lies below it.
func under(dir, root string) bool {
	if root == "" || root == "/" {
		return true
	}
	return dir == root || strings.HasPrefix(dir, root+"/")
}

func sessionsWord(n int) string {
	if n == 1 {
		return "1 session"
	}
	return fmt.Sprintf("%d sessions", n)
}

func dropLastWord(s string) string {
	s = strings.TrimRightFunc(s, unicode.IsSpace)
	if i := strings.LastIndexFunc(s, unicode.IsSpace); i >= 0 {
		return s[:i+1]
	}
	return ""
}

// printable drops control characters, such as newlines in pasted text.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func capitalize(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}
