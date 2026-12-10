# claude-mgmt

A terminal app that lists your Claude Code sessions from every project.

- Pick a session and press Enter to resume it in the directory it was started in.
- Mark several and move them to the trash or the archive in one go.

It is built on the same idea as claude-resume, but it can handle many sessions at once.

## Installing

Requires Go 1.24 or later, and Claude Code (`claude` in your `PATH`).

```sh
go install github.com/skabbio1976/claude-mgmt@latest    # ends up in ~/go/bin
```

Or build it from a clone:

```sh
git clone https://github.com/skabbio1976/claude-mgmt.git
cd claude-mgmt
go build -o claude-mgmt .
cp claude-mgmt ~/.local/bin/
```

To build a binary you can copy to another Linux machine, build it statically:

```sh
CGO_ENABLED=0 go build -o claude-mgmt .
```

## Usage

```sh
claude-mgmt          # all projects
claude-mgmt -l       # only sessions under the current directory
claude-mgmt --fork   # Enter forks instead of resuming
```

**Rows:** each row shows

- the mark, and `●` if the session is open in a running Claude Code,
- when it was last active,
- the project directory and git branch,
- the size, side files included,
- the title.

**The title** is the name from `/rename` if there is one. Otherwise it is Claude Code's own generated title, and failing that the first prompt. Empty sessions (only `/rename` or similar) are shown dimmed.

**The preview** shows the directory, dates, id, the first and last prompt and the last reply. It also shows how many days are left before Claude Code itself deletes the session; that line turns red in the last week.

| Key | Does |
|---|---|
| ↑ ↓, j k, PgUp PgDn, g G | move |
| space | mark or unmark, and move down |
| `*` | mark or unmark all visible sessions |
| Enter | resume (in the archive and the trash the session is restored first) |
| `f` | fork: a new session from a copy of the history, see below |
| `d` | move to the trash |
| `a` | archive |
| `r` | restore (in the archive and the trash) |
| `E` | empty the trash (in the trash view); deletes everything in it for good |
| `/` | search; every word must occur in the title, directory, branch, prompts or id. Enter keeps the filter, Esc clears it |
| Tab, Shift+Tab | switch view: Sessions, Archive, Trash, About |
| `l` | toggle between all projects and the current directory only |
| `s` | sort by last active or size |
| `p` | show or hide the preview |
| `?` | jump to the About tab, an NFO |
| Esc | clear the search, then the marks |
| `q`, Ctrl+C | quit |

**What `d` and `a` act on:** the marked sessions, including any the search hides at the moment; the status line says how many are hidden. With nothing marked, they act on the row under the cursor.

**Confirming:** before anything moves, the app asks and lists the sessions involved. Answer `y` or `n`. `j` never confirms, since it means down in the list.

## Forking

`f` starts Claude Code with `claude --resume <id> --fork-session` in the session's directory. Claude Code then creates a new session from a copy of the history. The original is left alone and stays in the list.

- **Open sessions:** a session that is open in another terminal can be forked, because the fork gets its own id and never writes to the original. Enter refuses such sessions and points to `f`.
- **Archive and trash:** there the session is restored first, as with Enter, because Claude Code only finds sessions in its own directory.
- **`--fork`:** with this flag Enter forks too. The top right corner says so.

## What is moved

A session consists of up to four parts. They all move together and keep the same relative path in the new place:

```
projects/<project>/<id>.jsonl    the conversation itself
projects/<project>/<id>/         title file, subagents, tool results
file-history/<id>/               file versions for /rewind
session-env/<id>/
```

**Never touched:**

- `projects/<project>/memory/`
- other sessions
- `history.jsonl`, `~/.claude.json`, `plans/` and `debug/`

**Moves are safe:**

- Every move is a rename within one file system. Nothing is copied and nothing is overwritten.
- If something already exists at the destination, the move is cancelled for that session.
- If a step fails, the parts already moved are put back.
- A session that is open in a running Claude Code cannot be marked or moved. This is checked again right before the move.

## Where things go

```
~/.local/share/claude-mgmt/trash/      the trash     ($XDG_DATA_HOME/claude-mgmt/...)
~/.local/share/claude-mgmt/archive/    the archive
```

- **The trash** is emptied automatically when claude-mgmt starts: anything that has been there for more than 30 days is deleted for good.
  - To empty it right away, press `E` in the trash view.
  - The app asks first and shows the count and size.
  - Only `y` confirms, not Enter, because it cannot be undone.
- **The archive** is never emptied. Claude Code deletes conversations that have not changed in `cleanupPeriodDays` days (30 by default), but only in `~/.claude`, so the archive is the place for anything you want to keep.
- **Restored sessions** get today's date as their modification time, or Claude Code could delete them right away.

**Claude Code directory:** it is `$CLAUDE_CONFIG_DIR`, or else `~/.claude`. A directory other than `~/.claude` gets its own trash and archive under `~/.local/share/claude-mgmt/profiles/`, so a session can never be restored into the wrong one.

**Same file system:** the trash and the archive must be on the same file system as the Claude Code directory. Otherwise the app refuses to move anything and says why.

## Limitations

- Built and tested on Linux. It builds for macOS, where moves are just as atomic (`renamex_np` with `RENAME_EXCL` instead of `renameat2`), but it has not been run on a Mac yet. Reports are welcome; run `go test ./...` there too.
- macOS has no `/proc`, so an open session is recognised only by its process id still existing. If an old process id has been reused, a closed session can look open: it cannot be moved until Claude Code drops its stale entry, but `f` still forks it.
- Needs a terminal. There are no commands for scripts.
- Old sessions may lack a recorded directory, and a directory that has been removed cannot be resumed in. The app says so instead of starting Claude Code.

## Tests

```sh
go vet ./...
go test ./...
go test -race ./...
CLAUDE_MGMT_TEST_ROOT=~/.claude go test -run TestScanRealRoot -v   # reads real sessions, changes nothing
```

The tests build their own sessions in temporary directories. They never touch `~/.claude`.

## Contributing

Pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT, see [LICENSE](LICENSE).

## Exit status

| Code | Meaning |
|---|---|
| 0 | done |
| 1 | error, for example `claude` could not be started |
| 2 | bad usage, or no terminal |
