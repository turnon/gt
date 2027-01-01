# gt

A native desktop window for pi's RPC mode. `gt` starts a
long-lived pi child process for each tag in each conversation pane, in the
workspace folder the pane shows, and speaks the JSONL RPC protocol over its
stdin/stdout. It then draws the conversation with MyGo's native UI: tabs of
workspaces and their files, saved sessions, streamed Markdown replies,
thinking blocks, live tool calls, extension dialogs, and a model/thinking
picker.

```
┌──────────────────────────────────────────────────────────────┐
│ [gt ×] [pig ×]                                   +           │
├────────────────────┬─────────────────────────────────────────┤
│ editor          ⋯  │ conversation                         ⋯  │
│ ▾ pig              │  You                    Review the RPC  │
│   ▾ gt             │                         client          │
│     main.go        │  I read rpc.go and found two things:    │
│     rpc.go         │  • framed reads split only on LF        │
│                    │  • responses correlate by id            │
│                    │  ✓ read  rpc.go                0.8s     │
│                    │  — 3.4s · 1.2k tokens · $0.0023         │
│                    │ [                                   ]│
│                    │ Sonnet 4.5  high          12k  │
└────────────────────┴─────────────────────────────────────────┘
```

## Requirements

- Go 1.27+ and MyGo 1.0.0-beta.15 (the `go.mod` pins them)
- `pi` on `PATH` (override with `-pi <path>` or `GT_PI`)

Each tag in a conversation pane starts its own RPC child, with the pane's
workspace folder as its working directory:

```bash
cd /path/to/workspace && pi --mode rpc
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
A closed `conversation` pane stops its pi agents; the other tabs and panes
keep their own.

On startup gt reads `~/.gt97/layout.json`, creating it with the directory gt was
started in when it is missing:

```json
{
  "id": "0195c3f0-7b1d-7a20-8e41-3c0a5a6f9b12",
  "active": ["/path/to/dir1", "/path/to/dir2"],
  "activeTab": 1,
  "workspaces": [
    {
      "id": "/path/to/dir1",
      "layout": {
        "id": "0195c3f0-7b1d-7a21-9a02-11b0c0d1e2f3",
        "direction": "horizontal",
        "children": [
          {"id": "0195c3f0-7b1d-7a22-8b10-42d3e4f5a6b7", "type": "tree"},
          {
            "id": "0195c3f0-7b1d-7a23-9c21-53e4f5a6b7c8",
            "direction": "vertical",
            "children": [
              {"id": "0195c3f0-7b1d-7a24-8d32-64f5a6b7c8d9", "type": "editor"},
              {"id": "0195c3f0-7b1d-7a25-9e43-75a6b7c8d9e0", "type": "conversation"}
            ]
          }
        ]
      }
    }
  ]
}
```

- `id` is the configuration's stable ID, minted when the file is created and
  preserved across saves.
- `active` lists the workspace paths open as tabs, in order. A path may
  repeat, so two tabs can show one workspace. A workspace named by a tab but
  missing from `workspaces` is added with the default layout.
- `activeTab` is the zero-based index into `active` of the tab that opens
  active on startup. Selecting a tab saves it; when it is missing or out of
  range the first tab opens active.
- `workspaces` lists the folders the tabs can show, each with its `id` and
  `layout`. Paths may start with `~` and are made absolute.
- `layout` is a tree of sub-windows. A node with a `type` is a pane; `type` is
  one of `editor`, `conversation`, or `terminal` (older files may still hold a
  `tree` pane, which keeps working but is not offered when opening a new
  sub-window). A node with
  `"direction": "horizontal"` places its `children` side by side, and
  `"direction": "vertical"` places them one above the other; children share their
  room equally unless the split sets `size`, the percentage of the room its
  first child takes (for example `"size": 28` puts the tree at 28% beside the
  conversation). Dragging a divider saves its `size` back to the file, and a
  double click resets it to an even split. Nodes nest freely, so the layout
  above is a tree beside a column of an editor over a conversation. `id` names
  a node; gt fills in unique UUID7 ids for nodes that lack one, and keeps them
  in the file. What is opened in each sub-window is saved in
  `~/.gt97/opened.json` under that node's id: an editor pane lists its open
  files as `path:lineno` in `opened` and its active file in `active`, a
  conversation pane lists its open session ids in `opened` and its active
  session in `active`, and a terminal pane lists its tags' working
  directories in `opened` and its active tag's directory in `active`. A split
  first makes a pane of type `new`, which lists the other
  types in its center; choosing one gives the pane that type. A newly created
  workspace starts as a single pane of type `new` for the same reason. Each
  tag in a `conversation` pane is a separate conversation with its own pi
  agent, so one pane can keep several agents running and a workspace can hold
  several panes, each with its own tags and agents.

Older files that use `"tabs"` for `active`, `"path"` for a workspace `id`, or
`"layout"` for a node's direction are still read and rewritten in the current
shape. The layout tree and configuration live in the reusable `layout`
package. The file tree and editor, including git
marks, language servers, references, file watching and the interaction
between tree and editor, live in the reusable editor library; `gt` imports it,
while keeping its own sub-window header file tags built on the library's
opened files.

Application settings live apart from the layout in `~/.gt97/settings.json`:

```json
{
  "workspaces": [
    {
      "id": "/path/to/dir",
      "shell": "export GT97_TEST=1 && echo ready",
      "systemPrompt": "Always answer in the repository's language."
    }
  ]
}
```

Each workspace's `shell` is a shell script run in the user's shell in that
workspace folder before a pi agent or language server starts there (its
exported environment carries into the process), and once during a terminal
shell's startup after its own startup files, in the interactive shell itself.
A workspace's `systemPrompt`, when set, is appended to pi's system prompt each
time gt starts a new pi process in that workspace.

The default layout is an editor beside the conversation. An editor sub-window
has two columns: the file tree, file list, or content search on the left, and
the editor on the right. Its header has the folder, file list, and magnifier
tags by default; opening a file adds its tag to the same header, with the file
tags starting where the editor column starts. Dragging the vertical divider
between the columns adjusts their widths, and the chosen width is saved in
`~/.gt97/opened.json`. Folders in the tree open when clicked and their contents
are read off the main thread; hidden entries (dotfiles and folders) are listed
too. The tab list and workspaces are saved back to the file when tabs or
workspaces are added or closed, and when a pane is split or closed. Closing a pane re-arranges the panes left: a split
that loses one of its two children closes up, and the closing pane's sibling
takes its room while the other panes keep their sizes. Closing every pane leaves an empty layout, where the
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
| `-pi <path>` | pi executable (default `pi`, or `$GT_PI`) |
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
| `-config <path>` | configuration file (default `~/.gt97/layout.json`, or `~/.gt97/layout_<id>.json` with `-connect`) |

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
language servers (`gopls`, `ty`, `jdtls`), pi agents and terminal shells. The client
runs only the native UI and its editor model; the two speak one WebSocket
connection, so the client renders at its own window size and DPI, and its
tabs, workspaces and layouts live in its own `~/.gt97/layout_<id>.json` (the
first connection seeds it with the server's folder). The server's
`~/.gt97/layout.json` is not touched in remote mode, so a client's layout changes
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

- **Sidebar.** A rail on the left, outside the pane layout, holds a folder
  icon and a gear icon. The folder shows the current layout view on the
  right; the gear shows the settings page, where each workspace's `shell`
  commands, one command per line, and `systemPrompt` can be edited and saved
  to `~/.gt97/settings.json`. Each workspace also has a **Delete** button,
  which asks for confirmation before removing the workspace from gt, closing
  its tabs and deleting its settings; files in the folder stay untouched.
- **Tabs.** The header lists the open tabs with a `×` to close one and a `+`
  to open another. A new tab's panel picks an existing workspace or creates
  one from a folder. Each tab shows its workspace's layout: `editor`,
  `conversation`, and `terminal` panes, as described above.
- **Sub-windows.** Every pane carries a `⋯` menu on the right. The menu
  has **Focus**, which enlarges the sub-window over the others with the rest
  blurred, **Split** with **Left**, **Right**, **Up**,
  and **Down**, and **Swap**. A split makes a new sub-window on that side and
  lists the pane types (`Editor`, `Conversation`, `Terminal`) in its center;
  choosing one fills the sub-window. A focused sub-window's menu only has **Restore**, which puts it
  back in its place. **Close** asks for confirmation before removing the pane and
  saving the change. Closing a conversation pane stops every tag's pi agent,
  closing a tag stops that tag's agent, and closing a terminal pane hangs up
  its shell; closing a tab stops all of that tab's agents and shells.
- **Editor files column.** The editor sub-window's header tags switch its
  first column between the file tree, the file list searching names, and the
  magnifier for search and replace. The file tree opens and closes the
  workspace's folders when clicked, with their files indented below; hidden
  entries, such as `.gitignore`, are listed too. Right-clicking an entry in
  the folder tree, file list, or search results offers **Copy Path**,
  **Copy Relative Path**, **Rename**, which renames the file or folder
  and keeps open editors following it, and **Delete**, which asks for
  confirmation before moving the entry to the trash. Search finds the query in the workspace's files
  (skipping hidden entries, `node_modules`, binaries, and files over 2 MiB),
  with `Aa` to match case and `.*` to use a regular expression. It lists
  matches grouped by file, each group folding with the arrow beside its name
  and keeping its file name pinned while its entries scroll, with the matched
  words highlighted in each entry, and opens a file at the match when clicked. **Replace all** replaces every match in those files,
  including the text of an editor open on one without unsaved changes.
- **Editor and terminal panes.** Choosing a file in the tree or file list shows
  it in the right column of an `editor` pane
  (`github.com/egoist/mygo/ui/editor`), read off the main thread,
  with syntax highlighting, line numbers, and selection. A workspace may hold
  several editor panes, each with its own tags; gt remembers the editor pane
  the user viewed or edited last, clicking a pane even when it is empty, and
  shows the next file opened there, so a file goes to the editor the user is
  working in rather than to every editor. Files up to 512 KiB open for
  editing; larger files show a read-only copy. Every file opened there gets a
  tag in the pane's header: choosing a tag shows that file again, its `×`
  closes it, its context menu offers **Close**, **Close Others**,
  **Close to the Right**, and **Close All**, then **Copy Path** and
  **Copy Relative Path** below a divider, and the tags scroll sideways with a horizontal scroll bar when they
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
  scrollback, colors, selection, copy and paste, and links. A terminal pane's
  header has a `+` that adds a tag with a fresh shell in the workspace folder,
  and tags showing a dot for the shell's state (accent at the prompt, amber
  while a command runs) followed by the last folder of its working directory
  (`$PWD`), with the whole path on hover and the active tag marked by the
  accent along its top, a `×` to close it, and a
  context menu offering **Close**, **Close Others**, **Close to the Right**,
  and **Close All**. Its tags, their working directories, and their
  scrollback are remembered across restarts: a fresh shell starts in the
  tag's directory under the history its tag showed before, and a directory
  that no longer exists falls back to the workspace folder. Closing a tag
  deletes its saved history. Its shells
  are hung up when their tag, the pane, its tab, or the window closes. Click
  a pane to type in it; `⌘K`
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
  jumps there, keeping unsaved preview edits as open tags. For Go and Java,
  the layer also asks the server for implementations and shows them beside
  the references under **References** and **Implements** tags, each grouped
  by file with its own summary and preview. Escape or `×`
  closes the layer, as does switching files. Go files use `gopls`, one server per
  Go module, started when the first file of the module opens; `GT_GOPLS`
  names another executable. Python files use `ty server`, one server per
  project (`pyproject.toml`, `setup.py`, or `setup.cfg`), started when the
  first file of the project opens; `GT_TY` names another executable. Java
  files use `jdtls`, one server per Maven or Gradle project (`pom.xml`,
  `build.gradle`, `build.gradle.kts`, `settings.gradle`, or
  `settings.gradle.kts`), started when the first file of the project opens;
  `GT_JDTLS` names another executable.
  Before showing references, gt checks that each returned location's range in
  the current file still spells the symbol under the cursor; when a server
  answers from a stale index, gt reports those files as changed to it and asks
  again, so shifted lines do not point at the old positions. For Java it leaves
  out positions inside comments and string literals, such as a Javadoc
  `{@link}` to the symbol, so references point at call sites.
  Files without a server, and copies cut short at
  512 KiB, stay with the editor alone. The client is package
  `github.com/turnon/editor/lib/lsp`.
- **Composer.** Type a prompt and press `⇧⏎` (Shift+Enter) to send; `⏎`
  (Enter) adds a newline. While pi works, **Stop** aborts the run, and sending
  again steers the current run instead of rejecting the message. Each conversation tag
  has its own composer, history, session, and pi agent, started from the tab's
  workspace folder; `⌘M`, `⌘⇧M`, and `⌘N` act on the active
  tab's first conversation, and a pane's menu speaks for the pane that
  raised it.
- **Model and thinking** are chips under the input box, outside the
  composer's border.
  Either raises a menu above the composer, as wide as the pane and with
  square corners, listing the choices with the current one checked;
  choosing an entry switches to it and closes the menu. The model menu
  has a field to filter by name (blank lists everything) and lists what
  pi reports through `get_available_models`, with the models declared in
  pi's `models.json` (`$PI_CODING_AGENT_DIR/models.json`, or
  `~/.pi/agent/models.json`) first; the thinking menu lists the levels
  from `get_available_thinking_levels`, with no filter. `⌘M` and `⌘⇧M`
  open the full choosers from anywhere.
- **Session selector** (conversation header): the `+` at the header's left
  raises a menu below the header, listing this project's saved pi sessions,
  newest first, with the current one checked and a row to start another.
  Choosing one adds a tag to the header showing the session's last prompt, cut
  short with the whole prompt on hover, and a cross that closes the tag and
  stops its pi agent once a running reply settles; its context menu offers
  **Close**, **Close Others**, **Close to the Right**, and **Close All**.
  The menu highlights a live session's prompt in warning while streaming and
  accent when settled, and the tag gets its own pi process, which is pointed
  at that session and redraws its history. Clicking a tag switches to its agent,
  and the tags scroll sideways with a horizontal scroll bar when they outgrow
  the header. Sessions come from
  pi's session directory (`$PI_CODING_AGENT_SESSION_DIR`, or
  `$PI_CODING_AGENT_DIR/sessions/<cwd>` under `~/.pi/agent` by default), so
  `-no-session` leaves only the New session row. Rename and stats come from
  pi. `⌘N` starts a new session and `⌘K` focuses the composer.
- **Transcript.** Assistant text is Markdown streamed as tokens arrive.
  Thinking blocks are collapsed by default; tool calls show their arguments,
  status, duration, and an expandable output. A summary line ends each run.
- **Conversation header.** Each conversation pane's header has the session
  selector `+` and tags of picked sessions showing their last prompts,
  followed by working/queued state, extension status entries, and any fatal
  error. Model, thinking, and input/output/reasoning token, cost, and
  context-window stats sit under the input box, outside its border.
- **Notifications** from extensions appear as toasts, and a desktop
  notification pops when a conversation run settles; clicking it brings the
  window forward and shows that session's tag. `select`, `confirm`, `input`,
  and `editor` requests open a modal dialog and are always answered, including
  when the window closes.

## Commands

The composer sends everything to pi as a prompt, including input starting
with `/`. Slash commands, extension commands, skills (`/skill:name`) and
prompt templates are handled by pi itself.

## Behavior notes

- **Streaming**: `message_update` deltas append to a signal per content block;
  Markdown is parsed once per block and only the last block updates. Tool calls
  are correlated by `toolCallId`, so start/update/end replace one row.
- **Agents**: one pi child per conversation tag, grouped by conversation pane
  and keyed by tab and layout node id, started in the tab's workspace folder.
  Agents are made when their pane is first drawn and stopped when their tag,
  pane, or tab closes; a tab reopened later starts fresh agents.
- **Ordering**: each agent's commands run one at a time on its own worker
  goroutine. The main thread stays free to answer extension dialogs, which
  avoids the classic "extension asks a question while the client waits for
  the prompt response" deadlock.
- **Threading**: RPC events arrive on goroutines and reach the UI through
  `Context.Post`; signals are written only in handlers. `mygo vet` checks this.
- **Framing**: stdout is parsed strictly on `LF` (never on `U+2028`/`U+2029`),
  matching pi's framing rules; pi's stderr passes through untouched.
- **Tabs**: `~/.gt97/layout.json` is the source of truth. The tab list, the
  active tab, and each tab's workspace layout tree are read at startup and
  written back when a tab is selected, opened or closed, a workspace is added,
  or a pane is split or closed, so the active workspace, the tree and its node
  ids survive the next launch.
- **Terminal tags**: A terminal pane's tags, their working directories, and
  the active tag are saved in `~/.gt97/opened.json` and restored at startup.
  Each restored tag starts a fresh shell in its remembered directory, or in
  the workspace folder when that directory is gone; the shells themselves do
  not survive the restart.

## Layout

| File | Purpose |
|---|---|
| `main.go` | flags, window startup, app state, the pi host, shutdown |
| `workspaces.go` | configuration file paths and workspace helpers |
| `panes.go` | pane kinds, workspace layout helpers, and tree pane modes |
| `editorpane.go` | the editor sub-window's header view tags, files column, and editor split |
| `view.go` | native UI: tabs, transcript, composer, bars, dialogs |
| `conversation.go` | conversation pane tags: one pi agent per tag |
| `extension.go` | extension dialogs and their queue |
| `terminal.go` | terminal pane view, tags, and shell lifecycle |
| `editorlib.go` | adapters from gt's layout and backend to the editor library |
| `opened.go` | `~/.gt97/opened.json`: editor files, conversation sessions, and terminal tag directories per node |
| `remoteeditor.go` | adapts the remote client to the editor library's watch and LSP interfaces |
| `notify.go` | system notifications when a conversation run settles |
| `settings.go`, `settingsconfig.go` | sidebar settings page and `~/.gt97/settings.json` |
| `robot.go` | robot-mode session listing for app tests |
| `remote_run.go` | remote server/client mode startup |
| `pi/agent.go` | one pi child per conversation tag: RPC lifecycle and event routing |
| `pi/rpc.go` | RPC child process client: framing, command/response correlation, events |
| `pi/model.go` | conversation model: message/tool/thinking/compaction events → rows |
| `pi/commands.go` | prompts and model/state/stats requests |
| `pi/extension.go` | `extension_ui_request` handling |
| `pi/sessions.go` | sessions on disk, switching, and history |
| `pi/modelsconfig.go` | `models.json` providers and their order |
| `pi/format.go` | token, duration, tool argument/result formatting |
| `remote/` | headless server, WebSocket protocol, and client backend, agents, terminals, and LSP |
| `pty/` | pseudo-terminals for server-side terminal panes |
| `main_test.go`, `navigation_test.go`, `references_test.go`, `robot_test.go` | view tests with a fake backend, streaming, commands, dialogs, and navigation |
| `workspaces_test.go`, `opened_test.go`, `settings_test.go`, `remote_test.go` | config, persistence, and remote-mode tests |
| `pi/rpc_test.go`, `pi/sessions_test.go` | framing, dispatch, and child process startup |
