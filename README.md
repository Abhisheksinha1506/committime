# committime

**Git-native automated time tracking with Human vs. AI split and a built-in stdio MCP server.**

`committime` tracks active coding time per repository via a local background daemon and stores time measurements directly in Git commit metadata (`refs/notes/time-spent`)—with **zero SaaS account, zero cloud database, and zero external runtimes**.

## Key Features

* **Git-native storage (`refs/notes/time-spent`):** Time travels with your repo via `git notes` and syncs with `committime push` / `committime pull`.
* **Human vs. AI time split:** Stores `total=<d> human=<d> ai=<d>` in Git notes (while staying backward-compatible with legacy `total=<d>` notes).
* **Built-in stdio MCP server (`committime mcp`):** Single Go binary speaking MCP JSON-RPC 2.0 over stdio with 5 focused tools:
  * `timer_status` — Get `paused`, `total`, `human`, and `ai` durations for a repo.
  * `list_projects` — List all tracked repositories from `ledger.json`.
  * `timer_control` — `start`, `pause`, or `reset` a repository timer (with optional `source`: `human` | `ai`).
  * `sum_commits` — Sum `total`, `human`, and `ai` time across a commit list or git range (e.g. `HEAD~5..HEAD`).
  * `punch_commit` — Manually log time onto `HEAD` with optional `source` (`human` | `ai`).
* **Local-only daemon:** Binds strictly to `127.0.0.1:3838` and watches file activity via `fsnotify`.

## Install & Build

```bash
go install github.com/Abhisheksinha1506/committime@latest
go install github.com/Abhisheksinha1506/committime/glass-daemon@latest
```

Or build from source:

```bash
go build -o committime .
go build -o committime-daemon ./glass-daemon
```

## Quick Start

```bash
# Start the background daemon (or install as an OS service with `committime install`)
./committime-daemon &

# Initialize git hooks and start tracking in your repository
committime init

# Check current timer status
committime status

# Summarize time across commits
committime sum HEAD~10..HEAD
# Output: total=1h15m0s human=30m0s ai=45m0s
```

## Claude Code Integration

See [docs/claude-code.md](docs/claude-code.md) for copy-pasteable `.mcp.json` and `.claude/settings.json` (`SessionStart`, `PostToolUse`, `Stop`, `SessionEnd`) configurations.

## License

MIT — see [LICENSE](LICENSE).
