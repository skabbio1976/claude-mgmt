// claude-mgmt lists Claude Code sessions from every project, resumes the
// one you pick, and moves several at a time to its trash or archive.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
	flag "github.com/spf13/pflag"
)

// version is set at build time with -ldflags "-X main.version=...".
var version string

type config struct {
	local   bool
	fork    bool
	version bool
}

func main() {
	var cfg config
	flag.BoolVarP(&cfg.local, "local", "l", false, "Visa bara sessioner under mappen du står i (växla med l)")
	flag.BoolVarP(&cfg.fork, "fork", "f", false, "Låt Enter forka sessionen i stället för att återuppta den (som tangenten f)")
	flag.BoolVarP(&cfg.version, "version", "v", false, "Visa version")
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, `Användning: claude-mgmt [flaggor]

Listar Claude Code-sessioner från alla projekt. Välj en och tryck Enter för
att återuppta den i mappen där den startades, eller markera flera med
mellanslag och flytta dem till papperskorgen (d) eller arkivet (a).

f forkar sessionen: Claude Code startar en ny session med en kopia av
historiken (claude --resume ID --fork-session) och originalet lämnas orört.
Det fungerar även för en session som är öppen i en annan terminal.

Tangenter:
  ↑↓ j k        flytta            mellanslag  markera, * markera alla
  enter         återuppta         f  forka
  d             papperskorg       a  arkivera      r  återställ
  T             töm papperskorgen (i papperskorgsvyn; går inte att ångra)
  /             sök               tab  byt vy: sessioner, arkiv, papperskorg
  l             bara aktuell mapp s  sortera efter tid eller storlek
  p             förhandsvisning   esc  rensa sökning/markeringar   q  avsluta

Papperskorgen och arkivet ligger i $XDG_DATA_HOME/claude-mgmt (normalt
~/.local/share/claude-mgmt). Papperskorgen töms efter 30 dagar, eller
direkt med T. Arkivet töms aldrig och nås inte av Claude Code:s egen
rensning. Claude Code-katalogen är $CLAUDE_CONFIG_DIR eller ~/.claude.

Slutstatus: 0 klart, 1 fel, 2 felaktig användning eller ingen terminal.

Flaggor:
`)
		flag.PrintDefaults()
	}
	flag.Parse()
	os.Exit(claudeMgmt(&cfg, flag.Args(), os.Stdout, os.Stderr))
}

// claudeMgmt runs one invocation and returns the exit status. On a resume
// it does not return: the process becomes claude.
func claudeMgmt(cfg *config, args []string, stdout, stderr io.Writer) int {
	if cfg.version {
		fmt.Fprintln(stdout, "claude-mgmt", versionString())
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintf(stderr, "claude-mgmt: okänt argument %q (se claude-mgmt -h)\n", args[0])
		return 2
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		fmt.Fprintln(stderr, "claude-mgmt: behöver en terminal")
		return 2
	}
	p, err := resolvePaths()
	if err != nil {
		fmt.Fprintln(stderr, "claude-mgmt:", err)
		return 1
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "claude-mgmt:", err)
		return 1
	}

	final, err := tea.NewProgram(newModel(p, cwd, cfg.local, cfg.fork), tea.WithAltScreen()).Run()
	if err != nil {
		fmt.Fprintln(stderr, "claude-mgmt:", err)
		return 1
	}
	m, ok := final.(*model)
	if !ok || m.resume == nil {
		return 0
	}
	if err := resumeSession(m.resume, m.fork); err != nil {
		fmt.Fprintln(stderr, "claude-mgmt:", err)
		return 1
	}
	return 0
}

// versionString is the -ldflags version, or else the commit the binary
// was built from.
func versionString() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "okänd"
	}
	var rev, when string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.time":
			when = s.Value
		}
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if rev == "" {
		return "dev"
	}
	return rev + " " + when
}
