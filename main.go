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
	flag.BoolVarP(&cfg.local, "local", "l", false, "Only show sessions under the current directory (toggle with l)")
	flag.BoolVarP(&cfg.fork, "fork", "f", false, "Make Enter fork the session instead of resuming it (like the f key)")
	flag.BoolVarP(&cfg.version, "version", "v", false, "Show the version")
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, `Usage: claude-mgmt [flags]

Lists Claude Code sessions from every project. Pick one and press Enter to
resume it in the directory it was started in, or mark several with space
and move them to the trash (d) or the archive (a).

f forks the session: Claude Code starts a new session from a copy of the
history (claude --resume ID --fork-session) and leaves the original alone.
This also works for a session that is open in another terminal.

Keys:
  ↑↓ j k        move              space  mark, * mark all
  enter         resume            f      fork
  d             trash             a      archive      r  restore
  E             empty the trash (in the trash view; cannot be undone)
  /             search            tab    switch view: sessions, archive, trash, about
  l             current dir only  s      sort by time or size
  p             preview           ?      about
  esc           clear search, then marks                q  quit

The trash and the archive live in $XDG_DATA_HOME/claude-mgmt (usually
~/.local/share/claude-mgmt). The trash is emptied after 30 days, or right
away with E. The archive is never emptied and is out of reach of Claude
Code's own cleanup. The Claude Code directory is $CLAUDE_CONFIG_DIR or
~/.claude.

Exit status: 0 done, 1 error, 2 bad usage or no terminal.

Flags:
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
		fmt.Fprintf(stderr, "claude-mgmt: unknown argument %q (see claude-mgmt -h)\n", args[0])
		return 2
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		fmt.Fprintln(stderr, "claude-mgmt: needs a terminal")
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

// versionString is the -ldflags version, else the module version Go
// recorded (go install module@version, or since Go 1.24 a go build in a
// git checkout), else the commit the binary was built from.
func versionString() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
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
