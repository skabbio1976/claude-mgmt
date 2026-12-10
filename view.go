package main

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	styleBold   = lipgloss.NewStyle().Bold(true)
	styleFaint  = lipgloss.NewStyle().Faint(true)
	styleTabOn  = lipgloss.NewStyle().Bold(true).Reverse(true)
	styleCursor = lipgloss.NewStyle().Reverse(true)
	styleMark   = lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Bold(true)
	styleLive   = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	styleErr    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	styleBox    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("11")).Padding(0, 1)

	// NFO colors are the classic ANSI set: cyan frame, white text, yellow credit.
	styleNFOFrame  = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	styleNFOLogo   = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true)
	styleNFOSub    = lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true)
	styleNFORule   = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	styleNFOLabel  = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	styleNFOValue  = lipgloss.NewStyle().Foreground(lipgloss.Color("15"))
	styleNFOCredit = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	styleNFOHandle = lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Bold(true)
)

var viewNames = [numLocations]string{"Sessions", "Archive", "Trash"}

func (m *model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	if m.about {
		return m.aboutTab()
	}
	lines := []string{m.headerLine()}
	if m.searching || m.query != "" {
		lines = append(lines, m.searchLine())
	}
	lines = append(lines, m.listLines(m.listHeight())...)
	lines = append(lines, m.panelLines()...)
	lines = append(lines, m.statusLine(), m.helpLine())
	return strings.Join(lines, "\n")
}

// listHeight is the number of session rows that fit on screen.
func (m *model) listHeight() int {
	h := m.height - 3 // header, status and help lines
	if m.searching || m.query != "" {
		h--
	}
	h -= m.panelHeight()
	return max(h, 1)
}

// panelHeight is the height of the area under the list: the confirm
// question when one is open, else the preview if there is room for it.
func (m *model) panelHeight() int {
	switch {
	case m.width <= 0:
		return 0
	case m.confirm != nil:
		return len(m.confirmLines())
	case m.preview && m.height >= 18:
		return max(9, m.height*2/5)
	}
	return 0
}

// panelLines renders the area under the list.
func (m *model) panelLines() []string {
	switch h := m.panelHeight(); {
	case h == 0:
		return nil
	case m.confirm != nil:
		return m.confirmLines()
	default:
		return m.previewLines(h)
	}
}

func (m *model) headerLine() string {
	var tabs []string
	for i, name := range viewNames {
		label := name
		if m.loaded[i] {
			label = fmt.Sprintf("%s %d", name, len(m.sessions[i]))
		}
		label = " " + label + " "
		if !m.about && location(i) == m.view {
			tabs = append(tabs, styleTabOn.Render(label))
		} else {
			tabs = append(tabs, styleFaint.Render(label))
		}
	}
	about := " About "
	if m.about {
		tabs = append(tabs, styleTabOn.Render(about))
	} else {
		tabs = append(tabs, styleFaint.Render(about))
	}
	left := styleBold.Render("claude-mgmt") + "  " + strings.Join(tabs, " ")
	scope := "all projects"
	if m.local {
		scope = "under " + sanitize(m.p.tildePath(m.startDir))
	}
	order := "last active"
	if m.bySize {
		order = "size"
	}
	right := scope + " · " + order
	if m.forkDefault {
		right += " · enter forks"
	}
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		return ansi.Truncate(left, m.width, "…")
	}
	return left + strings.Repeat(" ", gap) + styleFaint.Render(right)
}

func (m *model) searchLine() string {
	if m.searching {
		return fit("/ "+sanitize(m.query)+"█", m.width)
	}
	return styleFaint.Render(fit("filter: "+sanitize(m.query)+"   (/ edits, esc clears)", m.width))
}

func (m *model) listLines(h int) []string {
	lines := make([]string, 0, h)
	switch {
	case !m.loaded[m.view]:
		lines = append(lines, styleFaint.Render(" Reading sessions…"))
	case len(m.visible) == 0:
		lines = append(lines, styleFaint.Render(" "+m.emptyText()))
	default:
		marks := m.marks[m.view]
		end := min(m.offset+h, len(m.visible))
		for i := m.offset; i < end; i++ {
			s := m.visible[i]
			lines = append(lines, m.row(s, i == m.cursor, marks[s.key()]))
		}
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines
}

func (m *model) emptyText() string {
	switch {
	case m.query != "":
		return "No matches for " + fmt.Sprintf("%q", m.query) // %q escapes control characters
	case m.local && len(m.sessions[m.view]) > 0:
		return "No sessions under " + sanitize(m.p.tildePath(m.startDir)) + " (l shows all projects)"
	case m.view == locArchive:
		return "The archive is empty"
	case m.view == locTrash:
		return "The trash is empty"
	}
	return "No sessions"
}

// row renders one session: mark, open marker, time, project, branch, size
// and title. Narrow terminals drop the branch and then the project.
func (m *model) row(s *Session, cursor, marked bool) string {
	projW, branchW := 0, 0
	switch {
	case m.width >= 130:
		projW, branchW = 30, 14
	case m.width >= 100:
		projW, branchW = 24, 10
	case m.width >= 76:
		projW = 20
	}
	mark := "[ ]"
	if marked {
		mark = "[x]"
	}
	live := " "
	if s.Live != nil {
		live = "●"
	}
	when := padLeft(relTime(s.LastActive, m.now()), 10)
	size := padLeft(humanSize(s.Size), 9)
	used := 3 + 1 + 1 + 1 + 10 + 1 + 9 + 1
	var proj, branch string
	if projW > 0 {
		proj = fitLeft(sanitize(m.p.tildePath(s.CWD)), projW) + " "
		used += projW + 1
	}
	if branchW > 0 {
		b := s.Branch
		if b == "HEAD" {
			b = "" // not a git repository, or a detached checkout
		}
		branch = fit(sanitize(b), branchW) + " "
		used += branchW + 1
	}
	title := fit(sanitize(s.Title), max(m.width-used, 4))

	if cursor {
		return styleCursor.Render(fit(mark+" "+live+" "+when+" "+proj+branch+size+" "+title, m.width))
	}
	if marked {
		mark = styleMark.Render(mark)
	}
	if s.Live != nil {
		live = styleLive.Render(live)
	}
	if !s.HasPrompt {
		title = styleFaint.Render(title)
	}
	return ansi.Truncate(mark+" "+live+" "+styleFaint.Render(when)+" "+proj+styleFaint.Render(branch)+size+" "+title, m.width, "")
}

func (m *model) confirmLines() []string {
	c := m.confirm
	inner := max(m.width-4, 10) // border and padding take four columns
	n := len(c.targets)
	var question string
	switch c.act {
	case actArchive:
		question = fmt.Sprintf("Archive %s?", sessionsWord(n))
	case actEmpty:
		question = fmt.Sprintf("Empty the trash? %s will be deleted for good.", capitalize(sessionsWord(n)))
	default:
		question = fmt.Sprintf("Move %s to the trash?", sessionsWord(n))
	}
	body := []string{styleBold.Render(fit(question, inner))}
	var total int64
	const shown = 5
	for i, s := range c.targets {
		total += s.Size
		if i < shown {
			size := humanSize(s.Size)
			body = append(body, "• "+fit(sanitize(s.Title), max(inner-4-len(size), 4))+" "+size)
		}
	}
	if n > shown {
		body = append(body, fmt.Sprintf("…and %d more", n-shown))
	}
	info := "Total " + humanSize(total) + ". "
	answer := "[y] yes   [n] no"
	switch c.act {
	case actTrash:
		info += fmt.Sprintf("The trash is emptied after %d days.", trashDays)
	case actEmpty:
		info += "This cannot be undone."
		answer = "[y] yes, delete   [n] no"
	default:
		info += "The archive is never emptied and Claude Code does not clean it up."
	}
	if c.skipped > 0 {
		info += fmt.Sprintf(" %d open sessions are skipped.", c.skipped)
	}
	infoLine := styleFaint.Render(fit(info, inner))
	if c.act == actEmpty {
		infoLine = styleErr.Render(fit(info, inner))
	}
	body = append(body, infoLine, fit(answer, inner))
	box := styleBox.Width(inner + 2).Render(strings.Join(body, "\n"))
	return strings.Split(box, "\n")
}

func (m *model) previewLines(h int) []string {
	w := m.width
	lines := []string{styleFaint.Render(strings.Repeat("─", w))}
	add := func(s string) { lines = append(lines, fit(s, w)) }
	if s := m.current(); s != nil {
		add(styleBold.Render(sanitize(s.Title)))
		where := sanitize(m.p.tildePath(s.CWD))
		if where == "" {
			where = "(unknown folder)"
		}
		if s.Branch != "" && s.Branch != "HEAD" {
			where += " · " + sanitize(s.Branch)
		}
		add(where)
		dates := "Last active " + fmtTime(s.LastActive)
		if !s.Created.IsZero() {
			dates = "Created " + fmtTime(s.Created) + " · " + strings.ToLower(dates[:1]) + dates[1:]
		}
		add(dates)
		add(humanSize(s.Size) + " · " + s.ID)
		add(m.stateText(s))
		if s.Live != nil {
			add(styleLive.Render(fmt.Sprintf("● Open in Claude Code (pid %d) · f forks it", s.Live.PID)))
		}
		text := func(label, t string) {
			if t == "" {
				return
			}
			wrapped := ansi.Wrap(styleFaint.Render(label+":")+" "+sanitize(t), w, "")
			lines = append(lines, strings.Split(wrapped, "\n")...)
		}
		text("First prompt", s.FirstPrompt)
		if s.LastPrompt != s.FirstPrompt {
			text("Last prompt", s.LastPrompt)
		}
		text("Last reply", s.LastReply)
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines
}

// stateText says what will happen to the session if nothing is done.
func (m *model) stateText(s *Session) string {
	age := int(m.now().Sub(s.ModTime).Hours() / 24)
	switch s.Loc {
	case locArchive:
		return "Archived " + fmtTime(s.ModTime) + " · never cleaned up"
	case locTrash:
		left := trashDays - age
		if left <= 0 {
			return "Trashed " + fmtTime(s.ModTime) + " · deleted the next time claude-mgmt starts"
		}
		return "Trashed " + fmtTime(s.ModTime) + " · deleted in " + daysWord(left)
	}
	if m.p.cleanupDays <= 0 {
		return ""
	}
	left := m.p.cleanupDays - age
	if left <= 0 {
		return styleErr.Render("Claude Code deletes it the next time it starts · archive it to keep it")
	}
	text := "Claude Code deletes it in " + daysWord(left) + " unless it is used"
	if left <= 7 {
		return styleErr.Render(text)
	}
	return text
}

func (m *model) statusLine() string {
	left := m.status
	if left == "" && !m.loaded[m.view] {
		left = "Reading sessions…"
	}
	right := fmt.Sprintf("%d of %d", len(m.visible), len(m.sessions[m.view]))
	if n := len(m.marks[m.view]); n > 0 {
		shown := 0
		for _, s := range m.visible {
			if m.marks[m.view][s.key()] {
				shown++
			}
		}
		marked := fmt.Sprintf("%d marked", n)
		if hidden := n - shown; hidden > 0 {
			marked += fmt.Sprintf(" (%d hidden by the filter)", hidden)
		}
		right = marked + " · " + right
	}
	leftW := max(m.width-lipgloss.Width(right)-1, 0)
	l := fit(left, leftW)
	if m.isErr {
		l = styleErr.Render(l)
	}
	return l + " " + styleMark.Render(right)
}

func (m *model) helpLine() string {
	var keys string
	switch {
	case m.about:
		keys = "tab/shift+tab switch tab · q quit"
	case m.confirm != nil && m.confirm.act == actEmpty:
		keys = "y delete for good · n/esc cancel"
	case m.confirm != nil:
		keys = "y/enter confirm · n/esc cancel"
	case m.searching:
		keys = "type to search · enter done · esc clear · ↑↓ move"
	case m.view == locActive:
		keys = "? about · space mark · * all · " + m.enterHelp("") + " · d trash · a archive · / search · tab view · l local · s sort · p preview · q quit"
	case m.view == locArchive:
		keys = "? about · space mark · * all · " + m.enterHelp("restore and ") + " · r restore · d trash · / search · tab view · l local · s sort · p preview · q quit"
	default:
		keys = "? about · space mark · * all · " + m.enterHelp("restore and ") + " · r restore · a archive · E empty · / search · tab view · l local · s sort · p preview · q quit"
	}
	return styleFaint.Render(fit(keys, m.width))
}

// enterHelp describes Enter and f, which fork when --fork is set.
func (m *model) enterHelp(prefix string) string {
	if m.forkDefault {
		return "enter/f " + prefix + "fork"
	}
	return "enter " + prefix + "resume · f " + prefix + "fork"
}

// fit cuts s to w columns with an ellipsis and pads it to exactly w. It
// keeps styling; text from transcripts must go through sanitize first.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

// fitLeft is fit that keeps the end of s, for paths.
func fitLeft(s string, w int) string {
	if sw := ansi.StringWidth(s); sw > w {
		s = ansi.TruncateLeft(s, sw-w+1, "…")
	}
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

func padLeft(s string, w int) string {
	if ansi.StringWidth(s) >= w {
		return ansi.Truncate(s, w, "…")
	}
	return strings.Repeat(" ", w-ansi.StringWidth(s)) + s
}

// clipWidth shortens s to w columns, for messages.
func clipWidth(s string, w int) string { return ansi.Truncate(sanitize(s), w, "…") }

// sanitize makes text from transcripts, paths and the file system safe to
// print: control characters (ESC included) become spaces and invalid UTF-8
// becomes U+FFFD, so nothing in a prompt can drive the terminal.
func sanitize(s string) string {
	if utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size <= 1:
			b.WriteRune('\uFFFD')
		case unicode.IsControl(r):
			b.WriteByte(' ')
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func relTime(t, now time.Time) string {
	if t.IsZero() {
		return "?"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d d ago", int(d.Hours()/24))
	}
	return t.Local().Format("2006-01-02")
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func daysWord(n int) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

// humanSize formats a byte count with one decimal, in units of 1024.
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 4; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTP"[exp])
}
