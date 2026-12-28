# tree

Reusable file-browsing views for [MyGo](https://github.com/egoist/mygo) windows. The package has no
dependency on gt's application code — only the standard library and MyGo.

It provides three view structs over one shared `Model`:

- `TreeView` — the workspace's folder and file tree, with expandable folders,
  selection, context menu, inline rename, delete to trash, git status marks,
  and scrolling to a revealed file.
- `FileListView` — search workspace files by name, with a regular-expression
  switch, and list the matching files by relative path.
- `ContentSearchView` — search and replace across file contents, with
  match-case and regular-expression switches, grouped matches, and Replace all.

Pane headers, tabs and icons are intentionally **not** part of this package;
applications build their own chrome and call a view's `Body`.

## Usage

```go
m := tree.New(tree.Options{
    Post:  post,  // run fn on the UI main thread
    Toast: toast, // optional transient message

    // Emitted when the user opens a file from the tree or file list.
    OnOpenFile: func(path string) {
        openInEditor(path)
    },

    // Emitted when the user clicks a content search match.
    OnOpenSelection: func(path string, line, col, length int) {
        openAt(path, line, col, length)
    },

    // Optional: follow files renamed or deleted through the tree menus.
    Renamed: func(oldPath, newPath string, isDir bool) { /* update editors */ },
    Deleted: func(path string, isDir bool) { /* update editors */ },

    // Optional: keep editors in line after Replace all rewrites a file.
    ReplacedFile: func(path, text string) { /* reset open buffer */ },
})
m.SetRoots([]string{workspaceDir})

treeView := tree.NewTreeView(m)
fileListView := tree.NewFileListView(m)
contentSearchView := tree.NewContentSearchView(m)

// Call once while building the window view.
m.Mount()

// Draw dialogs (the delete confirmation) beside the window's other dialogs.
m.Dialogs()

// Draw a view body with the pane key it belongs to.
treeView.Body(tree.Key{Tab: 1, Cell: "tree"})
fileListView.Body(tree.Key{Tab: 1, Cell: "tree"})
contentSearchView.Body(tree.Key{Tab: 1, Cell: "tree"})
```

`Tree.Key` identifies one pane's view state. A single-view window can use the
zero `tree.Key{}`.

### Reveal

Send a reveal event to open the folders above a file and scroll its row into
view:

```go
m.Reveal(file)                 // workspace found from the configured roots
m.RevealIn(workspaceDir, file) // explicit workspace
```

`Reveal` also selects the row without emitting `OnOpenFile` again, so an
editor tag can reveal its file safely.

## Backend

By default `tree.New` uses `tree.Local`, which reads folders and files, moves
items to the platform trash, reads `git status`, and implements file listing,
content search and replace on the local machine.

To connect a window to another filesystem or a remote server, implement
`tree.Backend`:

```go
type Backend interface {
    ReadDir(dir string) ([]Entry, error)
    Stat(path string) (Stat, error)
    Rename(oldPath, newPath string) error
    Trash(path string) error
    GitStatus(root string) map[string]Change
    ListWorkspaceFiles(roots []string) []File
    SearchWorkspace(ctx context.Context, roots []string, query string, opts SearchOptions) ([]Match, int, error)
    ReplaceWorkspace(roots []string, query, replacement string, opts SearchOptions) ([]ReplacedFile, int, int, error)
}
```

Pass it as `Options.Backend`, or replace it later with `m.SetBackend(b)`.

## Integration helpers

- `ActiveRootPaths` / `ActiveRootPathsPeek` select which configured roots the
  views show, for example the active tab's workspace.
- `PaneWorkspace` and `FindTreePane` let a multi-pane layout keep the last
  touched tree pane and choose where `Reveal` scrolls.
- `m.RefreshGitStatus()` refreshes the git marks; call it after file changes
  or an active-workspace switch.
- `m.ReloadDirs(dirs)` reloads listed folders after watch events; file lists
  reload automatically.
- `m.ClosePane(key, workspace)` and `m.CloseTab(id)` release per-pane state.
