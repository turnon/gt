# gt

A native desktop window for [pi](../../pi)'s RPC mode. `gt` starts pi as a
long-lived child process and speaks the JSONL RPC protocol over its
stdin/stdout, then draws the conversation with MyGo's native UI: a sidebar
of saved sessions, streamed Markdown replies, thinking blocks, live tool
calls, extension dialogs, and a model/thinking picker.

```
┌────────────────────┬─────────────────────────────────────────┐
│ gt         sessions │  You                    Review the RPC  │
│                     │                         client          │
│ [+ New session]     │                                         │
│                     │  I read rpc.go and found two things:    │
│ Fix the parser      │  • framed reads split only on LF        │
│ now · 4 msgs        │  • responses correlate by id            │
│                     │                                         │
│ Review the RPC…     │  ✓ read  rpc.go                0.8s     │
│ 2h · 2 msgs         │  — 3.4s · 1.2k tokens · $0.0023         │
│                     ├─────────────────────────────────────────┤
│                     │ [ Message gt…                   ] [Send]│
│ [Session]           ├─────────────────────────────────────────┤
│                     │ Sonnet 4.5  thinking: high  12k          │
└────────────────────┴─────────────────────────────────────────┘
```

## Requirements

- Go 1.27+ and MyGo 1.0.0-beta.10 (the `go.mod` pins them)
- `pi2` on `PATH` (override with `-pi <path>` or `GT_PI`)

The RPC child is always started as:

```bash
pi2 --mode rpc
```

Pass `-no-session` if you want pi to use an ephemeral session instead.

## Build and run

```bash
cd gt
go tool mygo dev        # development window, rebuilt on save
```

```bash
go build -o gt .
./gt
```

```bash
go test ./...
go tool mygo vet .
```

## Flags

| Flag | Meaning |
|---|---|
| `-pi <path>` | pi executable (default `pi2`, or `$GT_PI`/`$GI_PI`) |
| `-dir <dir>` | working directory for pi |
| `-provider <name>` | passed through to pi (requires `-model`) |
| `-model <pattern>` | passed through to pi |
| `-name <name>` | session display name |
| `-no-session` | pass `--no-session` to pi |
| `-streaming-behavior <mode>` | how input sent mid-run is queued: `steer` (default) or `followUp` |
| `-verbose` | show raw event types and full tool output |

Anything after `--` is forwarded to pi, for example:

```bash
./gt -- -t read,bash,edit -n "refactor"
```

## Using the window

- **Sessions sidebar.** The left side lists this project's saved pi
  sessions, newest first, showing the name or first message and when it
  last changed. Clicking one switches pi to that session and redraws its
  history. The selected row is the session in use; **New session** starts
  another. Sessions come from pi's session directory
  (`$PI_CODING_AGENT_SESSION_DIR`, or
  `$PI_CODING_AGENT_DIR/sessions/<cwd>` under `~/.pi/agent` by default), so
  `-no-session` leaves the sidebar empty.
- **Composer.** Type a prompt and press `⌘↩` (Ctrl+Enter elsewhere) or click
  **Send**. While pi works, **Stop** aborts the run, and sending again steers
  the current run instead of rejecting the message.
- **Model and thinking** are chips in the status bar, below the prompt.
  Either raises a sheet from the bottom, as wide as the status bar and
  with square corners, listing the choices with the current one checked;
  choosing an entry switches to it and closes the sheet. The model sheet
  has a field to filter by name (blank lists everything) and lists what
  pi reports through `get_available_models`, with the models declared in
  pi's `models.json` (`$PI_CODING_AGENT_DIR/models.json`, or
  `~/.pi/agent/models.json`) first; the thinking sheet lists the levels
  from `get_available_thinking_levels`, with no filter. `⌘M` and `⌘⇧M`
  open the full choosers from anywhere, and `/model` and `/thinking` with
  no argument do the same.
- **Session** menu (bottom of the sidebar): new session, rename, stats,
  conversation messages, help, quit. `⌘N` starts a new session and `⌘K`
  focuses the composer.
- **Transcript.** Assistant text is Markdown streamed as tokens arrive.
  Thinking blocks are collapsed by default; tool calls show their arguments,
  status, duration, and an expandable output. A summary line ends each run.
- **Status bar.** The model and thinking-level chips, working/queued
  state, extension status entries, tokens, cost, and context-window usage.
- **Notifications** from extensions appear as toasts. `select`, `confirm`,
  `input`, and `editor` requests open a modal dialog and are always answered,
  including when the window closes.

## Commands

Anything not starting with `/` is sent as a prompt. Unknown slash commands are
forwarded to pi, so extension commands, skills (`/skill:name`) and prompt
templates keep working.

| Command | Action |
|---|---|
| `/help` | command list |
| `/quit`, `/exit` | close the window |
| `/abort`, `/stop` | abort the active run |
| `/new` | start a fresh session |
| `/clear` | clear the conversation on screen |
| `/state` | model, thinking level, streaming state, session |
| `/stats` | token, cost, and context-window usage |
| `/models` | list configured models (current marked `←`) |
| `/model [provider/id]` | open the model chooser, or switch to it (also fuzzy-matches ids) |
| `/thinking [level]` | open the thinking chooser, or set one |
| `/compact [instructions]` | compact the conversation |
| `/bash <command>` | run a shell command through pi (output streams live) |
| `/name <name>` | set the session display name |
| `/messages` | list conversation messages |
| `/last` | show the last assistant text |
| `/json {"type":"..."}` | send a raw RPC command and show its data |

## Behavior notes

- **Streaming**: `message_update` deltas append to a signal per content block;
  Markdown is parsed once per block and only the last block updates. Tool calls
  are correlated by `toolCallId`, so start/update/end replace one row.
- **Ordering**: commands run one at a time on a worker goroutine. The main
  thread stays free to answer extension dialogs, which avoids the classic
  "extension asks a question while the client waits for the prompt response"
  deadlock.
- **Threading**: RPC events arrive on goroutines and reach the UI through
  `Context.Post`; signals are written only in handlers. `mygo vet` checks this.
- **Framing**: stdout is parsed strictly on `LF` (never on `U+2028`/`U+2029`),
  matching pi's framing rules; pi's stderr passes through untouched.

## Layout

| File | Purpose |
|---|---|
| `main.go` | flags, window startup, RPC process, event delivery, shutdown |
| `rpc.go` | RPC child process client: framing, command/response correlation, events |
| `model.go` | conversation model: message/tool/thinking/compaction events → rows |
| `sessions.go` | sidebar sessions on disk, switching, and history rows |
| `view.go` | native UI: transcript, composer, bars, dialogs |
| `commands.go` | slash commands, model/state/stats requests |
| `extension.go` | `extension_ui_request` handling and modal dialogs |
| `format.go` | token, duration, tool argument/result formatting |
| `main_test.go` | view tests with a fake backend, streaming, commands, dialogs |
