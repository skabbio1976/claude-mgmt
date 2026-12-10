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
)

var viewNames = [numLocations]string{"Sessioner", "Arkiv", "Papperskorg"}

func (m *model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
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
		if location(i) == m.view {
			tabs = append(tabs, styleTabOn.Render(label))
		} else {
			tabs = append(tabs, styleFaint.Render(label))
		}
	}
	left := styleBold.Render("claude-mgmt") + "  " + strings.Join(tabs, " ")
	scope := "alla projekt"
	if m.local {
		scope = "under " + sanitize(m.p.tildePath(m.startDir))
	}
	order := "senast aktiv"
	if m.bySize {
		order = "storlek"
	}
	right := scope + " · " + order
	if m.forkDefault {
		right += " · enter forkar"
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
	return styleFaint.Render(fit("filter: "+sanitize(m.query)+"   (/ ändrar, esc rensar)", m.width))
}

func (m *model) listLines(h int) []string {
	lines := make([]string, 0, h)
	switch {
	case !m.loaded[m.view]:
		lines = append(lines, styleFaint.Render(" Läser sessioner…"))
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
		return "Inga träffar på " + fmt.Sprintf("%q", m.query) // %q escapes control characters
	case m.local && len(m.sessions[m.view]) > 0:
		return "Inga sessioner under " + sanitize(m.p.tildePath(m.startDir)) + " (l visar alla projekt)"
	case m.view == locArchive:
		return "Arkivet är tomt"
	case m.view == locTrash:
		return "Papperskorgen är tom"
	}
	return "Inga sessioner"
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
		question = fmt.Sprintf("Arkivera %s?", sessionsWord(n))
	case actEmpty:
		question = fmt.Sprintf("Töm papperskorgen? %s raderas för gott.", capitalize(sessionsWord(n)))
	default:
		question = fmt.Sprintf("Flytta %s till papperskorgen?", sessionsWord(n))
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
		body = append(body, fmt.Sprintf("…och %d till", n-shown))
	}
	info := "Totalt " + humanSize(total) + ". "
	answer := "[j] ja   [n] nej"
	switch c.act {
	case actTrash:
		info += fmt.Sprintf("Papperskorgen töms efter %d dagar.", trashDays)
	case actEmpty:
		info += "Det går inte att ångra."
		answer = "[j] ja, radera   [n] nej"
	default:
		info += "Arkivet töms aldrig och Claude Code rensar det inte."
	}
	if c.skipped > 0 {
		info += fmt.Sprintf(" %d öppna sessioner hoppas över.", c.skipped)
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
			where = "(okänd mapp)"
		}
		if s.Branch != "" && s.Branch != "HEAD" {
			where += " · " + sanitize(s.Branch)
		}
		add(where)
		dates := "Senast aktiv " + fmtTime(s.LastActive)
		if !s.Created.IsZero() {
			dates = "Skapad " + fmtTime(s.Created) + " · " + strings.ToLower(dates[:1]) + dates[1:]
		}
		add(dates)
		add(humanSize(s.Size) + " · " + s.ID)
		add(m.stateText(s))
		if s.Live != nil {
			add(styleLive.Render(fmt.Sprintf("● Öppen i Claude Code (pid %d) · f forkar den", s.Live.PID)))
		}
		text := func(label, t string) {
			if t == "" {
				return
			}
			wrapped := ansi.Wrap(styleFaint.Render(label+":")+" "+sanitize(t), w, "")
			lines = append(lines, strings.Split(wrapped, "\n")...)
		}
		text("Första prompt", s.FirstPrompt)
		if s.LastPrompt != s.FirstPrompt {
			text("Senaste prompt", s.LastPrompt)
		}
		text("Senaste svar", s.LastReply)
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
		return "Arkiverad " + fmtTime(s.ModTime) + " · rensas aldrig"
	case locTrash:
		left := trashDays - age
		if left <= 0 {
			return "Slängd " + fmtTime(s.ModTime) + " · töms nästa gång claude-mgmt startar"
		}
		return "Slängd " + fmtTime(s.ModTime) + " · töms om " + daysWord(left)
	}
	if m.p.cleanupDays <= 0 {
		return ""
	}
	left := m.p.cleanupDays - age
	if left <= 0 {
		return styleErr.Render("Rensas av Claude Code nästa gång den startar · arkivera för att behålla")
	}
	text := "Rensas av Claude Code om " + daysWord(left) + " om den inte används"
	if left <= 7 {
		return styleErr.Render(text)
	}
	return text
}

func (m *model) statusLine() string {
	left := m.status
	if left == "" && !m.loaded[m.view] {
		left = "Läser sessioner…"
	}
	right := fmt.Sprintf("%d av %d", len(m.visible), len(m.sessions[m.view]))
	if n := len(m.marks[m.view]); n > 0 {
		shown := 0
		for _, s := range m.visible {
			if m.marks[m.view][s.key()] {
				shown++
			}
		}
		marked := fmt.Sprintf("%d markerade", n)
		if hidden := n - shown; hidden > 0 {
			marked += fmt.Sprintf(" (%d dolda av filtret)", hidden)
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
	case m.confirm != nil && m.confirm.act == actEmpty:
		keys = "j radera för gott · n/esc avbryt"
	case m.confirm != nil:
		keys = "j/enter bekräfta · n/esc avbryt"
	case m.searching:
		keys = "skriv för att söka · enter klar · esc rensa · ↑↓ flytta"
	case m.view == locActive:
		keys = "mellanslag markera · * alla · " + m.enterHelp("") + " · d papperskorg · a arkivera · / sök · tab vy · l lokalt · s sortera · p förhandsvisning · q avsluta"
	case m.view == locArchive:
		keys = "mellanslag markera · * alla · " + m.enterHelp("återställ och ") + " · r återställ · d papperskorg · / sök · tab vy · l lokalt · s sortera · p förhandsvisning · q avsluta"
	default:
		keys = "mellanslag markera · * alla · " + m.enterHelp("återställ och ") + " · r återställ · a arkivera · T töm · / sök · tab vy · l lokalt · s sortera · p förhandsvisning · q avsluta"
	}
	return styleFaint.Render(fit(keys, m.width))
}

// enterHelp describes Enter and f, which fork when --fork is set.
func (m *model) enterHelp(prefix string) string {
	if m.forkDefault {
		return "enter/f " + prefix + "forka"
	}
	return "enter " + prefix + "återuppta · f " + prefix + "forka"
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
		return "nyss"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d tim", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d d", int(d.Hours()/24))
	}
	return t.Local().Format("2006-01-02")
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return "okänt"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func daysWord(n int) string {
	if n == 1 {
		return "1 dag"
	}
	return fmt.Sprintf("%d dagar", n)
}

// humanSize formats a byte count the Swedish way, with a decimal comma.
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
	s := fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTP"[exp])
	return strings.Replace(s, ".", ",", 1)
}
