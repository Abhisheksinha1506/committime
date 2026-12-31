# `committime` Architecture & Workflow

This document illustrates how `committime`, `committime-daemon`, Git (`refs/notes/time-spent`), and AI coding assistants (via `committime mcp` and hooks) work together.

## System Architecture

![committime architecture diagram](committime-architecture.jpg)

```mermaid
flowchart LR
    Dev["Developer Edits"] -->|Filesystem events| Watch["fsnotify Watcher"]
    Claude["Claude Code / AI Agent"] -->|PostToolUse hook| API["HTTP API (127.0.0.1:3838)"]
    Claude <-->|JSON-RPC 2.0 stdio| MCP["committime mcp"]
    CLI["committime CLI"] -->|HTTP GET| API

    subgraph Daemon["committime-daemon"]
        Watch -->|Wakeup / Pause on timeout| Timer["Timer (Mutex)\ntotal | human | ai"]
        API --> Keeper["Keeper (RWMutex)"]
        Keeper <--> Timer
        Keeper <-->|Atomic snapshot write| Ledger["ledger.json"]
    end

    MCP -->|HTTP GET| API
    MCP -->|git notes / rev-list| GitNotes["Git Notes\nrefs/notes/time-spent"]
    CLI -->|punch / sum / push / pull| GitNotes
```

## Commit & Attribution Lifecycle

```mermaid
sequenceDiagram
    participant U as Developer / Claude Code
    participant D as committime-daemon
    participant G as Git (refs/notes/time-spent)

    U->>D: committime start (or SessionStart hook)
    loop Active Coding
        U->>D: File save (fsnotify) -> human time += MBU
        U->>D: PostToolUse hook (?source=ai) -> ai time += MBU
    end
    Note over D: No activity for 4 * MBU -> auto-pause
    U->>G: git commit
    G->>D: post-commit hook reads elapsed time
    G->>G: committime punch stores total= human= ai=
    G->>D: committime reset
    U->>G: committime sum HEAD~5..HEAD
```
