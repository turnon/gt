# gt

A native desktop window for [pi](../../pi)'s RPC mode. `gt` starts a
long-lived pi child process for each conversation pane, in the workspace
folder the pane shows, and speaks the JSONL RPC protocol over its
stdin/stdout. It then draws the conversation with MyGo's native UI: tabs of
workspaces and their files, saved sessions, streamed Markdown replies,
thinking blocks, live tool calls, extension dialogs, and a model/thinking
picker.

```
┌──────────────────────────────────────────────────────────────┐
│ [gt ×] [pig ×]                                   +           │
├────────────────────┬─────────────────────────────────────────┤
│ tree            ⋯  │ conversation                         ⋯  │
│ ▾ pig              │  You                    Review the RPC  │
│   ▾ gt             │                         client          │
│     main.go        │  I read rpc.go and found two things:    │
│     rpc.go         │  • framed reads split only on LF        │
│                    │  • responses correlate by id            │
│                    │  ✓ read  rpc.go                0.8s     │
│                    │  — 3.4s · 1.2k tokens · $0.0023         │
│                    │ [ Message gt…                   ] [Send]│
├────────────────────┴─────────────────────────────────────────┤
│ Sonnet 4.5  thinking: high  Fix the…                12k      │
└──────────────────────────────────────────────────────────────┘
```

## Requirements

- Go 1.27+ and MyGo 1.0.0-beta.10 (the `go.mod` pins them)
- `pi2` on `PATH` (override with `-pi <path>` or `GT_PI`)

Each conversation pane starts its own RPC child, with the pane's workspace
folder as its working directory:

```bash
cd /path/to/workspace && pi2 --mode rpc
```

Pass `-no-session` if you want pi to use an ephemeral session instead.

## Tabs and workspaces

The header is a row of tabs, one per workspace, with a `×` on each tab and a
`+` on the right. Choosing a tab shows its workspace's layout. Pressing `+`
raises a panel listing the configured workspaces; choosing one opens another
tab for it, and the panel's field creates a workspace from any folder (with
**Browse…** to pick one in the system's dialog) and opens it in a new tab. A
new workspace starts with a single sub-window that lists the kinds it can
become, so the first thing it shows is the choice of what to open.
Closing a tab with its `×` asks for confirmation; the workspace stays in the
configuration, only the tab goes. Each sub-window has a `⋯` button in its top
right corner whose menu splits or closes it.
A closed `conversation` pane stops its pi agent; the other tabs and panes
keep their own.

On startup gt reads `~/.gt97.json`, creating it with the directory gt was
started in when it is missing:

```json
{
  "tabs": ["/path/to/dir1", "/path/to/dir2"],
  "workspaces": [
    {
      "path": "/path/to/dir1",
      "layout": {
        "layout": "horizontal",
        "children": [
          {"type": "tree"},
          {
            "layout": "vertical",
            "children": [
              {"type": "editor"},
              {"type": "conversation"}
            ]
          }
        ]
      }
    }
  ]
}
```

- `tabs` lists the workspace paths open as tabs, in order. A path may repeat,
  so two tabs can show one workspace. A workspace named by a tab but missing
  from `workspaces` is added with the default layout.
- `workspaces` lists the folders the tabs can show. Paths may start with `~`
  and are made absolute.
- `layout` is a tree of sub-windows. A node with a `type` is a pane; `type` is
  one of `tree`, `conversation`, `editor`, or `terminal`. A node with
  `"layout": "horizontal"` places its `children` side by side, and
  `"layout": "vertical"` places them one above the other; children share their
  room equally unless the split sets `size`, the percentage of the room its
  first child takes (for example `"size": 28` puts the tree at 28% beside the
  conversation). Dragging a divider saves its `size` back to the file, and a
  double click resets it to an even split. Nodes nest freely, so the layout
  above is a tree beside a column of an editor over a conversation. `id` names
  a node; gt fills in unique ids for nodes that lack one, and keeps them in
  the file. A split first makes a pane of type `new`, which lists the other
  types in its center; choosing one gives the pane that type. A newly created
  workspace starts as a single pane of type `new` for the same reason. Each
  `conversation` pane is a separate conversation with its own pi agent, so a
  workspace can hold two panes talking to two agents.

The default layout is a tree beside the conversation. Folders in the tree open
when clicked and their contents are read off the main thread; hidden entries
(dotfiles and folders) are not listed. The tree, tab list, and workspaces are
saved back to the file when tabs or workspaces are added or closed, and when a
pane is split or closed. Closing a pane re-arranges the panes left: a split
that loses one of its two children closes up, and the remaining panes share
their room evenly again. Closing every pane leaves an empty layout, where the
tab offers the pane kinds to open a new sub-window with.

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
| `-dir <dir>` | working directory of the window, and of a tab-less conversation |
| `-provider <name>` | passed through to pi (requires `-model`) |
| `-model <pattern>` | passed through to pi |
| `-name <name>` | session display name |
| `-no-session` | pass `--no-session` to pi |
| `-streaming-behavior <mode>` | how input sent mid-run is queued: `steer` (default) or `followUp` |
| `-verbose` | show raw event types and full tool output |
| `-serve <addr>` | run headless as a remote server, as `:7777` |
| `-connect <url>` | open a window connected to a remote server, as `ws://host:7777` |
| `-token <token>` | token a remote server requires, or a client sends (default `$GT_TOKEN`) |
| `-config <path>` | configuration file (default `~/.gt97.json`, or `~/.gt97-client.json` with `-connect`) |

Anything after `--` is forwarded to pi, for example:

```bash
./gt -- -t read,bash,edit -n "refactor"
```

## Remote mode

`gt` can separate the window from the work. Run a headless server in the
workspace folder:

```bash
gt -serve :7777 -token secret
```

and connect a client window on another machine:

```bash
gt -connect ws://server:7777 -token secret
```

The server owns the workspace files, git status, search and replace,
language servers (`gopls`, `ty`), pi agents and terminal shells. The client
runs only the native UI and its editor model; the two speak one WebSocket
connection, so the client renders at its own window size and DPI, and its
tabs, workspaces and layouts live in its own `~/.gt97-client.json` (the
first connection seeds it with the server's folder). The server's
`~/.gt97.json` is not touched in remote mode, so a client's layout changes
never change another window's. Each connection starts its own agents,
language servers and terminals on the server, and its disconnect stops
them. A client never reads or writes the workspace's files directly.

For remote access outside a trusted network, put TLS in front of the
server and connect with `wss://`; `-token` authenticates every connection.
The server's `-dir`, `-pi`, `-model` and `--` flags configure its workspace
and pi agents; the client's layout is local, while its files, git state,
language servers, agents and terminals are the server's.
Terminal panes need a Unix pseudo-terminal on the server (macOS and Linux);
a Windows server reports them as unsupported.

## Using the window

- **Tabs.** The header lists the open tabs with a `×` to close one and a `+`
  to open another. A new tab's panel picks an existing workspace or creates
  one from a folder. Each tab shows its workspace's layout: a tree of
  `tree`, `conversation`, `editor`, and `terminal` panes, as described above.
- **Sub-windows.** Every pane carries a `⋯` menu on the right. The menu
  has **Focus**, which enlarges the sub-window over the others with the rest
  blurred, **Split** with **Left**, **Right**, **Up**,
  and **Down**, and **Swap**. A split makes a new sub-window on that side and
  lists the pane types (`Tree`,
  `Conversation`, `Editor`, `Terminal`) in its center; choosing one fills the
  sub-window. A focused sub-window's menu only has **Restore**, which puts it
  back in its place. **Close** asks for confirmation before removing the pane and
  saving the change. Closing a conversation pane stops its pi agent and closing
  a terminal pane hangs up its shell; closing a tab stops all of that tab's
  agents and shells.
- **Tree pane.** Its header has two icon-only tags: a file tree and a
  magnifier for search and replace. The file tree opens and closes the
  workspace's folders when clicked, with their files indented below; hidden
  entries are left out. Search finds the query in the workspace's files
  (skipping hidden entries, `node_modules`, binaries, and files over 2 MiB),
  with `Aa` to match case and `.*` to use a regular expression. It lists
  matches grouped by file, each group folding with the arrow beside its name
  and keeping its file name pinned while its entries scroll, with the matched
  words highlighted in each entry, and opens a file at the match when clicked. **Replace all** replaces every match in those files,
  including the text of an editor open on one without unsaved changes.
- **Editor and terminal panes.** Choosing a file in the tree shows it in an
  `editor` pane (`github.com/egoist/mygo/ui/editor`), read off the main thread,
  with syntax highlighting, line numbers, and selection. A workspace may hold
  several editor panes, each with its own tags; gt remembers the editor pane
  the user viewed or edited last, clicking a pane even when it is empty, and
  shows the next file opened there, so a file goes to the editor the user is
  working in rather than to every editor. Files up to 512 KiB open for
  editing; larger files show a read-only copy. Every file opened there gets a
  tag in the pane's header: choosing a tag shows that file again, its `×`
  closes it, and the tags scroll sideways with a horizontal scroll bar when they
  outgrow the pane. Each tag keeps its own carets, folds, and scroll, and a dot
  marks unsaved changes. `⌘S` saves the file showing in the remembered editor;
  closing an edited tag asks whether to save, discard, or cancel. The gutter
  marks the lines that differ from HEAD, as Git's do, and follows HEAD: gt
  follows the repository's HEAD and refs, so a commit, checkout, or reset
  leaves the gutter nothing to mark; clicking a marked line
  opens the file's diff against HEAD — unified, in a layer as wide as the
  editor's sub-window, centered in it, ten lines high at most and never taller
  than the sub-window, scrolled to that change — and clicking a line without
  one selects it. Escape or the layer's `×` closes it. A `terminal`
  pane is a real terminal: the
  user's login shell in the workspace folder, with Ghostty's emulator
  (`github.com/egoist/mygo/plugins/terminal`), its
  scrollback, colors, selection, copy and paste, and links. Each terminal pane
  has a shell of its own, started when the pane is first drawn and hung up when
  the pane, its tab, or the window closes. Click a pane to type in it; `⌘K`
  clears it, and the shell's own prompt is the composer's, not gt's. The
  terminal draws with `monospace` at 12 DIPs and takes the window's light or
  dark appearance. The plugin loads libghostty-vt at run time: `mygo dev` and
  `mygo build` put the library into the app, and `go run` and `go test`
  download it once into `~/Library/Caches/mygo/natives`, so `mygo.json` sets
  macOS's `minimumSystemVersion` to 13.0. A pane whose terminal cannot start
  says why in place of the shell.
- **Language servers.** An editor file that has a language server gets
  completions (`⌃Space`, or as a word is typed), hovers as the pointer rests
  on a symbol, go-to-definition (`F12` or `⌘`-click), go-to-references
  (`⇧F12`, or **Find References** in the context menu), diagnostics from the
  server, and a save notification. Pressing `F12` on a definition itself
  also asks for its references, so `F12` on a caller jumps to the callee and
  `F12` there lists its callers. One caller jumps straight to it; several
  open in a layer over the editor, with the callers grouped by file on the
  right and an editable editor on the left showing the selected caller's
  file with the caller selected, flush against the tree and split by a
  divider the user can drag. Choosing another caller previews it;
  double-clicking the preview editor or a caller line closes the layer and
  jumps there, keeping unsaved preview edits as open tags. Escape or `×`
  closes the layer, as does switching files. Go files use `gopls`, one server per
  Go module, started when the first file of the module opens; `GT_GOPLS`
  names another executable. Python files use `ty server`, one server per
  project (`pyproject.toml`, `setup.py`, or `setup.cfg`), started when the
  first file of the project opens; `GT_TY` names another executable.
  Files without a server, and copies cut short at
  512 KiB, stay with the editor alone. The client is package
  `github.com/turnon/gt/lsp`.
- **Composer.** Type a prompt and press `⌘↩` (Ctrl+Enter elsewhere) or click
  **Send**. While pi works, **Stop** aborts the run, and sending again steers
  the current run instead of rejecting the message. Each conversation pane
  has its own composer, history, session, and agent, started from the tab's
  workspace folder; `/model`, `/thinking`, `⌘M`, and `⌘N` act on the active
  tab's first conversation, and a status-bar sheet speaks for the pane that
  raised it.
- **Model and thinking** are chips in the conversation pane's status bar,
  below its prompt.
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
- **Session** button (status bar): shows the first prompt of the current
  session and raises a panel from the bottom, like the model and thinking
  panels, listing this project's saved pi sessions, newest first, with the
  current one checked and a row to start another. Choosing one switches pi
  to it and redraws its history. Sessions come from pi's session directory
  (`$PI_CODING_AGENT_SESSION_DIR`, or
  `$PI_CODING_AGENT_DIR/sessions/<cwd>` under `~/.pi/agent` by default), so
  `-no-session` leaves only the New session row. Rename, stats, messages,
  help, and quit stay in the slash commands. `⌘N` starts a new session and
  `⌘K` focuses the composer.
- **Transcript.** Assistant text is Markdown streamed as tokens arrive.
  Thinking blocks are collapsed by default; tool calls show their arguments,
  status, duration, and an expandable output. A summary line ends each run.
- **Status bar.** Each conversation pane has its own, under the prompt: model
  and thinking chips, the current session (its first prompt), working/queued
  state, extension status entries, and token, cost, and context-window stats.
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
- **Agents**: one pi child per conversation pane, keyed by tab and layout
  node id, started in the tab's workspace folder. Agents are made when their
  pane is first drawn and stopped when the pane or its tab closes; a tab
  reopened later starts a fresh agent.
- **Ordering**: each agent's commands run one at a time on its own worker
  goroutine. The main thread stays free to answer extension dialogs, which
  avoids the classic "extension asks a question while the client waits for
  the prompt response" deadlock.
- **Threading**: RPC events arrive on goroutines and reach the UI through
  `Context.Post`; signals are written only in handlers. `mygo vet` checks this.
- **Framing**: stdout is parsed strictly on `LF` (never on `U+2028`/`U+2029`),
  matching pi's framing rules; pi's stderr passes through untouched.
- **Tabs**: `~/.gt97.json` is the source of truth. The tab list and each
  tab's workspace layout tree are read at startup and written back when a tab
  is opened or closed, a workspace is added, or a pane is split or closed, so
  the tree and its node ids survive the next launch.

## Layout

| File | Purpose |
|---|---|
| `main.go` | flags, window startup, pane split/close, the pi host, shutdown |
| `workspaces.go` | `~/.gt97.json` tabs, workspaces, layouts, and the file tree |
| `backend.go` | the local/remote boundary for files, git, search and references |
| `remote_proto.go` | remote protocol messages and the WebSocket RPC connection |
| `remote_client.go` | the client backend, agents, watches and event routing |
| `remote_server.go` | the headless server session, agents, language servers, terminals and watches |
| `remote_run.go` | the client mode window |
| `pty_server_*.go` | pseudo-terminals for server-side terminal panes |
| `treeSearch.go` | tree pane views: search and replace across the workspace |
| `tabs.go` | tabs: opening, closing with confirmation, persistence, and the editor load |
| `references.go` | go-to-references: the callers tree and preview layer |
| `layout.go` | layout tree: splits, ids, normalization, and removing a pane |
| `view.go` | native UI: tabs, panes, transcript, composer, bars, dialogs |
| `extension.go` | extension dialogs and their queue |
| `pi/agent.go` | one pi child per conversation pane: RPC lifecycle and event routing |
| `pi/rpc.go` | RPC child process client: framing, command/response correlation, events |
| `pi/model.go` | conversation model: message/tool/thinking/compaction events → rows |
| `pi/commands.go` | slash commands, model/state/stats requests |
| `pi/extension.go` | `extension_ui_request` handling |
| `pi/sessions.go` | sessions on disk, switching, and history |
| `pi/modelsconfig.go` | `models.json` providers and their order |
| `pi/format.go` | token, duration, tool argument/result formatting |
| `main_test.go` | view tests with a fake backend, streaming, commands, dialogs |
| `tabs_test.go` | tab open/close, workspace creation, layout placement |
| `workspaces_test.go` | the config file, normalization, and the file tree |
| `pi/rpc_test.go` | framing, dispatch, and child process startup |
