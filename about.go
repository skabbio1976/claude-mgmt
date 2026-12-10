package main

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The About tab is a release NFO: a framed page with a block logo, dotted
// info lines and a credit plate. Tab and ? open it. The layout fills the
// space under the tab bar and sheds pieces when that space is small, but
// the credit stays as long as it fits.

// ANSI Shadow "CLAUDE", 49 columns.
var logoClaude = []string{
	" ██████╗██╗      █████╗ ██╗   ██╗██████╗ ███████╗",
	"██╔════╝██║     ██╔══██╗██║   ██║██╔══██╗██╔════╝",
	"██║     ██║     ███████║██║   ██║██║  ██║█████╗  ",
	"██║     ██║     ██╔══██║██║   ██║██║  ██║██╔══╝  ",
	"╚██████╗███████╗██║  ██║╚██████╔╝██████╔╝███████╗",
	" ╚═════╝╚══════╝╚═╝  ╚═╝ ╚═════╝ ╚═════╝ ╚══════╝",
}

// ANSI Shadow "MGMT", same family as logoClaude. 43 columns.
var logoMGMT = []string{
	"███╗   ███╗  ██████╗  ███╗   ███╗ ████████╗",
	"████╗ ████║ ██╔════╝  ████╗ ████║ ╚══██╔══╝",
	"██╔████╔██║ ██║  ███╗ ██╔████╔██║    ██║   ",
	"██║╚██╔╝██║ ██║   ██║ ██║╚██╔╝██║    ██║   ",
	"██║ ╚═╝ ██║ ╚██████╔╝ ██║ ╚═╝ ██║    ██║   ",
	"╚═╝     ╚═╝  ╚═════╝  ╚═╝     ╚═╝    ╚═╝   ",
}

// Three-line "CLAUDE" for terminals that cannot hold the shadow logo.
var glyphSmall = [][]string{
	{"█▀▀", "█  ", "▀▀▀"},
	{"█  ", "█  ", "▀▀▀"},
	{"█▀█", "███", "▀ ▀"},
	{"█ █", "█ █", "▀▀▀"},
	{"█▀▄", "█ █", "▀▀▀"},
	{"█▀▀", "█▀ ", "▀▀▀"},
}

const (
	nfoHandle = "skabbio76"
	nfoCredit = "created by " + nfoHandle
)

type nfoKind int

const (
	kindLogo nfoKind = iota
	kindSub
	kindRule
	kindField
	kindValue
	kindSig
	kindBlank
)

type nfoRow struct {
	kind nfoKind
	text string
}

func joinGlyphs(glyphs [][]string) []string {
	h := len(glyphs[0])
	rows := make([]string, h)
	for i := 0; i < h; i++ {
		parts := make([]string, len(glyphs))
		for j, g := range glyphs {
			parts[j] = g[i]
		}
		rows[i] = strings.Join(parts, " ")
	}
	return rows
}

// aboutTab is the header, the NFO in whatever height is left, and the help line.
func (m *model) aboutTab() string {
	header := m.headerLine()
	if m.height <= 1 {
		return header
	}
	help := m.helpLine()
	bodyH := m.height - 2
	if bodyH < 1 {
		return header + "\n" + help
	}
	return header + "\n" + placeBlock(nfoFrame(m.width, bodyH), m.width, bodyH) + "\n" + help
}

// nfoFrame is the NFO page, one visual line per entry, no outer padding.
func nfoFrame(width, height int) []string {
	if width < 2 || height < 1 {
		return nil
	}
	inner := width - 2
	if inner > 68 {
		inner = 68
	}
	rows := nfoRows(inner, height-2)
	if len(rows) == 0 || len(rows)+2 > height {
		return nfoTiny(width, height)
	}
	out := make([]string, 0, len(rows)+2)
	out = append(out, nfoTop(inner))
	for _, row := range rows {
		out = append(out, styleNFOFrame.Render("║")+paintRow(row, inner)+styleNFOFrame.Render("║"))
	}
	out = append(out, nfoBottom(inner))
	return out
}

// nfoRows picks a logo that leaves room for the credit, then spends what
// is left on the info block, the MGMT line and a little air.
func nfoRows(inner, maxBody int) []nfoRow {
	if maxBody < 1 || inner < 1 {
		return nil
	}
	credit := nfoSignature(inner)
	if len(credit) > maxBody {
		credit = []nfoRow{{kindValue, nfoCredit}}
	}
	if len(credit) > maxBody {
		return nil
	}
	left := maxBody - len(credit)

	var logo []string
	shadow := false
	switch {
	case inner >= 54 && left >= len(logoClaude):
		logo, shadow = logoClaude, true
	case inner >= 24 && left >= len(glyphSmall[0]):
		logo = joinGlyphs(glyphSmall)
	case left >= 1:
		logo = []string{"CLAUDE-MGMT"}
	}
	left -= len(logo)

	var info []nfoRow
	if inner >= 54 {
		if rows := nfoInfo(inner); left >= len(rows) {
			info = rows
			left -= len(rows)
		}
	}
	rule := false
	const blurb = "resume · fork · archive · trash"
	if len(info) == 0 && lipgloss.Width(blurb) <= inner && left >= 2 {
		rule = true
		left -= 2
	}
	showMGMT := shadow && left >= len(logoMGMT)
	if showMGMT {
		left -= len(logoMGMT)
	}
	blankMid := showMGMT && left >= 1
	if blankMid {
		left--
	}
	blankTop := left >= 1
	if blankTop {
		left--
	}

	var rows []nfoRow
	if blankTop {
		rows = append(rows, nfoRow{kind: kindBlank})
	}
	for _, l := range logo {
		rows = append(rows, nfoRow{kind: kindLogo, text: l})
	}
	if blankMid {
		rows = append(rows, nfoRow{kind: kindBlank})
	}
	if showMGMT {
		for _, l := range logoMGMT {
			rows = append(rows, nfoRow{kind: kindSub, text: l})
		}
	}
	switch {
	case len(info) > 0:
		rows = append(rows, info...)
	case rule:
		rows = append(rows, nfoRow{kind: kindRule, text: strings.Repeat("▓", max(inner-2, 1))})
		rows = append(rows, nfoRow{kind: kindValue, text: blurb})
	}
	rows = append(rows, credit...)
	if len(rows) > maxBody {
		rows = rows[:maxBody]
	}
	return rows
}

func nfoInfo(inner int) []nfoRow {
	rule := nfoRow{kind: kindRule, text: strings.Repeat("▓", max(inner-2, 1))}
	return []nfoRow{
		rule,
		{kind: kindField, text: nfoField("name", "claude-mgmt", versionString(), inner)},
		{kind: kindField, text: nfoField("type", "session manager for claude code", "", inner)},
		{kind: kindField, text: nfoField("platform", "linux / go", "", inner)},
		{kind: kindField, text: nfoField("protection", "none", "", inner)},
	}
}

// nfoField is a dotted release line, "  name ...........: claude-mgmt",
// with an optional note after the value.
func nfoField(label, value, right string, inner int) string {
	const col = 16
	dots := col - utf8.RuneCountInString(label)
	if dots < 2 {
		dots = 2
	}
	left := "  " + label + " " + strings.Repeat(".", dots-1) + ": " + value
	if right == "" || lipgloss.Width(left)+3+lipgloss.Width(right) > inner {
		return left
	}
	return left + " · " + right
}

// nfoSignature is the credit plate. The middle line contains nfoCredit
// verbatim so paintRow can color the handle.
func nfoSignature(inner int) []nfoRow {
	pre, post := " ", " "
	plate := pre + nfoCredit + post
	if lipgloss.Width(plate)+2 > inner {
		return []nfoRow{{kind: kindValue, text: nfoCredit}}
	}
	bar := strings.Repeat("═", lipgloss.Width(plate))
	return []nfoRow{
		{kind: kindSig, text: "╔" + bar + "╗"},
		{kind: kindSig, text: "║" + plate + "║"},
		{kind: kindSig, text: "╚" + bar + "╝"},
	}
}

func nfoTop(inner int) string {
	// ╔═ ABOUT ═══…═══ claude-mgmt.nfo ═╗
	const left = "╔═ "
	const about = "ABOUT"
	const mid = " ══ "
	const file = "claude-mgmt.nfo"
	const end = " ═╗"
	// mid keeps two ═ even when the filler is empty, so the words stay separated.
	fixed := lipgloss.Width(left) + lipgloss.Width(about) + lipgloss.Width(mid) + lipgloss.Width(file) + lipgloss.Width(end)
	fill := inner + 2 - fixed
	if fill < 0 {
		return styleNFOFrame.Render("╔" + strings.Repeat("═", inner) + "╗")
	}
	return styleNFOFrame.Render(left) + styleNFOLogo.Render(about) +
		styleNFOFrame.Render(" ═"+strings.Repeat("═", fill)+"═ ") +
		styleNFOLogo.Render(file) + styleNFOFrame.Render(end)
}

func nfoBottom(inner int) string {
	hint := "[ tab switches tab ]"
	gap := inner - lipgloss.Width(hint)
	if gap < 2 {
		return styleNFOFrame.Render("╚" + strings.Repeat("═", inner) + "╝")
	}
	left := gap / 2
	right := gap - left
	return styleNFOFrame.Render("╚"+strings.Repeat("═", left)) +
		styleNFOValue.Render(hint) +
		styleNFOFrame.Render(strings.Repeat("═", right)+"╝")
}

func paintRow(row nfoRow, inner int) string {
	var s string
	switch row.kind {
	case kindBlank:
		s = strings.Repeat(" ", inner)
	case kindField:
		s = paintField(padRight(row.text, inner))
	case kindSig:
		s = paintSig(centerPlain(row.text, inner))
	case kindLogo:
		s = styleNFOLogo.Render(centerPlain(row.text, inner))
	case kindSub:
		s = styleNFOSub.Render(centerPlain(row.text, inner))
	case kindRule:
		s = styleNFORule.Render(centerPlain(row.text, inner))
	default:
		s = styleNFOValue.Render(centerPlain(row.text, inner))
	}
	if w := lipgloss.Width(s); w < inner {
		s += strings.Repeat(" ", inner-w)
	}
	if lipgloss.Width(s) > inner {
		s = ansi.Truncate(s, inner, "")
	}
	return s
}

func paintField(padded string) string {
	i := strings.Index(padded, ": ")
	if i < 0 {
		return styleNFOLabel.Render(padded)
	}
	return styleNFOLabel.Render(padded[:i+2]) + styleNFOValue.Render(padded[i+2:])
}

func paintSig(padded string) string {
	hi := strings.Index(padded, nfoHandle)
	pre := "created by "
	if hi < 0 {
		return styleNFOCredit.Render(padded)
	}
	ps := hi - len(pre)
	if ps < 0 || padded[ps:hi] != pre {
		return styleNFOCredit.Render(padded[:hi]) + styleNFOHandle.Render(nfoHandle) + styleNFOCredit.Render(padded[hi+len(nfoHandle):])
	}
	return styleNFOCredit.Render(padded[:ps]) + styleNFOValue.Render(pre) + styleNFOHandle.Render(nfoHandle) + styleNFOCredit.Render(padded[hi+len(nfoHandle):])
}

// nfoTiny is the page for a terminal too small for a frame.
func nfoTiny(width, height int) []string {
	lines := []string{"CLAUDE-MGMT", nfoCredit, "[ tab ]"}
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, l := range lines {
		lines[i] = fit(l, width)
	}
	return lines
}

func centerPlain(s string, w int) string {
	sw := lipgloss.Width(s)
	if sw >= w {
		return ansi.Truncate(s, w, "")
	}
	left := (w - sw) / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", w-sw-left)
}

func padRight(s string, w int) string {
	if lipgloss.Width(s) > w {
		return ansi.Truncate(s, w, "")
	}
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

// placeBlock centers lines in the terminal and pads the screen to height.
func placeBlock(lines []string, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	bw := 0
	for _, l := range lines {
		if w := lipgloss.Width(l); w > bw {
			bw = w
		}
	}
	if bw > width {
		bw = width
	}
	pad := strings.Repeat(" ", (width-bw)/2)
	top := (height - len(lines)) / 2
	out := make([]string, 0, height)
	for i := 0; i < top; i++ {
		out = append(out, "")
	}
	for _, l := range lines {
		out = append(out, fit(pad+l, width))
	}
	for len(out) < height {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}
