# Using `committime` with Claude Code

`committime` includes a built-in stdio MCP server (`committime mcp`) and an HTTP endpoint (`/api/timers.add`) that tracks **Human** vs. **AI** coding time in `refs/notes/time-spent`.

## 1. Build `committime` and `committime-daemon`

```bash
go build -o /usr/local/bin/committime .
go build -o /usr/local/bin/committime-daemon ./glass-daemon
```

Start the daemon (or install it as a service with `committime install`):

```bash
committime-daemon
```

## 2. Configure Claude Code MCP (`.mcp.json`)

Add this to your project's `.mcp.json` (or `~/.claude.json`):

```json
{
  "mcpServers": {
    "committime": {
      "command": "committime",
      "args": ["mcp"]
    }
  }
}
```

### Exposed MCP Tools
* `timer_status` — Get `paused`, `total`, `human`, and `ai` durations for a repository.
* `list_projects` — List all repositories currently tracked in `ledger.json`.
* `timer_control` — `start`, `pause`, or `reset` a repository timer (with optional `source`: `"human"` | `"ai"`).
* `sum_commits` — Sum `total`, `human`, and `ai` time across a commit list or git `range` (e.g. `HEAD~5..HEAD`).
* `punch_commit` — Manually log time onto `HEAD` with optional `source` (`"human"` | `"ai"`).

## 3. Configure Claude Code Hooks (`.claude/settings.json`)

Add this to `.claude/settings.json` to automatically start the timer on session start, attribute AI-driven file edits via `PostToolUse`, report session time on `Stop`, and pause on `SessionEnd`:

```json
{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "committime start"
          }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "Edit|Write|MultiEdit",
        "hooks": [
          {
            "type": "command",
            "command": "curl -fsS \"http://127.0.0.1:3838/api/timers.add?dir=$(pwd)&source=ai\" >/dev/null || true"
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "committime -s status -t 'committime: {{.}}'"
          }
        ]
      }
    ],
    "SessionEnd": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "committime pause"
          }
        ]
      }
    ]
  }
}
```

## 4. Summarize Human vs. AI Time

```bash
# Legacy or extended git notes in refs/notes/time-spent
committime sum HEAD~10..HEAD
# Output: total=1h15m0s human=30m0s ai=45m0s
```
