# Contributing

Contributions are welcome. The project is maintained by skabbio76, who reviews and merges every change.

## How

1. Fork the repository on GitHub and clone your fork.
2. Make your change on a branch.
3. Open a pull request against `main`. Describe what changes for the user and how you tested it.

Open an issue first for anything large, so we can agree on the direction before you spend time on it.

## Before you open a pull request

```sh
gofmt -l .          # should print nothing
go vet ./...
go test -race ./...
```

Changes in behaviour need tests. The tests build their own sessions in temporary directories; look at `helpers_test.go` for the fixtures.

## Ground rules

These keep users' sessions safe. Please do not loosen them without discussing it first.

- **A move is a rename.** It goes within one file system, never copies, and never overwrites anything; see `renameNoReplace` in `rename_*.go`. If any step fails, the parts already moved are put back.
- **Only the four parts of a session move.** `memory/`, other sessions, `history.jsonl`, `~/.claude.json`, `plans/` and `debug/` are never touched.
- **Open sessions are never moved.** A session that a running Claude Code has open can't be moved, and this is checked again right before the move.
- **Questions protect destructive actions.** Anything destructive asks first. Only `y` confirms; `j` is down in the list.
- **Transcript text is sanitized.** Text from transcripts goes through `sanitize` before it reaches the terminal.
- **English only.** The UI, error messages and docs are in English.
- **Keep it small.** The code is a flat `package main` split into files by concern. Please ask before adding dependencies.

## Trying it without risk

**Your real sessions:** this reads your real sessions and changes nothing:

```sh
CLAUDE_MGMT_TEST_ROOT=~/.claude go test -run TestScanRealRoot -v
```

**A sandbox:** to click around freely, point the app at a copy and a separate data folder. A `CLAUDE_CONFIG_DIR` other than `~/.claude` also gets its own trash and archive automatically.

```sh
CLAUDE_CONFIG_DIR=/path/to/sandbox/claude XDG_DATA_HOME=/path/to/sandbox/share ./claude-mgmt
```

Put a fake `claude` script first in `PATH` to see what resume and fork would run.

## macOS

The author has no Mac, so reports from macOS are especially useful: what works, what looks odd, and the output of `go test ./...`.
