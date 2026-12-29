# layout

Workspaces, tabs, and a splittable pane layout for [MyGo](https://github.com/egoist/mygo) windows. The
package has no dependency on gt's application code — only the standard library and MyGo.

It provides the state and chrome that say what is open and where, while leaving what a pane shows to
the application:

- `Layout` — the open tabs, their workspaces, each workspace's layout tree, pane focus, and the
  dialogs and menus that change them.
- `Node` — one node of a layout tree: a pane named by `Type`, or a split of `Children` laid out
  horizontally or vertically. Nodes keep their `ID` across restarts, and splits keep the divider
  `Size` the user dragged.
- `Config` / `Workspace` — the JSON document a layout saves: a stable `ID`, the active workspaces
  opened as tabs, the active tab index, and every workspace with its layout.
- `Kind` — a pane kind the application registers, with its `Label`, optional `Header` and `Decorate`
  callbacks, and the `Body` that draws its contents.

The tab bar and pane chrome are drawn here; what each pane shows, including its own header tags and
icons, is left to the application's `Kind` callbacks.

## Usage

```go
l := layout.New(layout.Options{
    ConfigPath:       configPath,
    ConfigLabel:      "the configuration file",
    DefaultWorkspace: workspaceDir, // workspace of panes in a window without tabs
    DefaultLayout:    func() *layout.Node { return defaultLayout() },
    NewLayout:        func() *layout.Node { return layout.NewPaneLayout() },

    // Emitted when a workspace ID should be turned into a canonical ID,
    // and when a workspace should be named in the tab bar.
    ResolveWorkspace: resolveWorkspace,
    WorkspaceLabel:   workspaceLabel,

    Kinds: []layout.Kind{
        {
            Name:  "tree",
            Label: "Files",
            Header: func(s *layout.Layout, key layout.Key) {
                drawTreeTags(key)
            },
            Body: func(s *layout.Layout, key layout.Key, pane ui.Element) {
                treeView.Body(tree.Key{Tab: key.Tab, Cell: key.Cell})
            },
        },
        // ...
    },

    // Optional: draw the body when no tab is open.
    EmptyTabs: func(s *layout.Layout) { /* ... */ },

    // Optional: application hooks into layout changes.
    OnPaneClosed:        func(s *layout.Layout, key layout.Key, workspace string) { /* ... */ },
    OnTabClosed:         func(s *layout.Layout, id int) { /* ... */ },
    OnWorkspacesChanged: func(s *layout.Layout, list []layout.Workspace) { /* ... */ },
    OnConfigSaved:       func(s *layout.Layout) { /* ... */ },

    // Optional: ask the application for a new workspace input (a folder).
    PickWorkspace: func() (string, error) { /* ... */ },

    Post:  post,  // run fn on the UI main thread
    Toast: toast, // optional transient message
})

cfg, err := layout.LoadConfig(configPath, workspaceDir, layout.ConfigOptions{
    DefaultLayout: defaultLayout,
})
if err == nil {
    l.SetConfig(cfg)
}

// In the window view.
l.Header()           // tab bar with the new-tab button
l.Body()             // the active tab's panes
l.AddTabDialog()     // the + panel: existing and new workspaces
l.CloseTabDialog()   // close-tab confirmation
l.ClosePaneDialog()  // close-pane confirmation
```

## Pane menu

Each pane carries a `⋯` button (when the layout has a tab and pane ID) that opens a menu to:

- **Focus** — raise the pane above the others, enlarged, with the rest blurred beneath it; or
  **Restore** it to its place.
- **Split** left, right, up, or down, wrapping the pane in a split with a new pane of type
  `layout.PaneNew` that lists the registered kinds.
- **Swap** with another pane of the same workspace; choosing the same pane again cancels.
- **Close**, after a confirmation. The last close leaves an empty workspace layout rather than
  restoring the default one.

A freshly split pane and a new workspace start with `layout.NewPaneLayout()`, one `PaneNew` pane
whose centered list lets the user choose what it shows.

## Configuration

`LoadConfig` reads the JSON document, writing a new file with `firstID` as its workspace when the
file is missing. It drops blank and repeated workspace IDs, adds a workspace entry for every tab
named in `active`, keeps `activeTab` inside the tab list (defaulting to the first tab), and gives
every workspace a layout from `ConfigOptions.DefaultLayout` when it has none. A present but empty
layout stays empty.

`WriteConfig` and `WriteWorkspaces` save the document; the layout calls them itself on every tab
selection, tab, pane, split, and divider change through `PersistConfig`. `NormalizeConfig` and
`NormalizeWorkspaces` apply the same cleanup. Legacy files using `"path"` for a workspace ID, `"tabs"` for the active
list, or `"layout"` for a node's direction are still read.

## Layout tree helpers

The `Node` tree is plain data and can be manipulated without a `Layout`:

- `Find`, `Replace`, `PanesOf`, `HasPanes`, `Empty`, `IsLeaf`
- `Split(root, id, kind, side)`, `Swap(root, a, b)`, `Remove(root, id)`
- `Normalize(root, def)`, `NormalizeSize`, `SetSize`, `ResetSizes`
- `NewUUID7` for node, workspace, and configuration IDs.

## Layout helpers

- `Key{Tab, Cell}` names one pane in a layout; `Tab` is a `Tab.ID` and `Cell` a layout node ID.
- `SetConfig(cfg)` and `SetWorkspaces(list)` load open tabs and workspaces.
- `TabByID`, `ActiveWorkspacePeek`, `PaneWorkspace`, and `WorkspaceLayout` read layout state.
- `AddTab`, `CreateWorkspaceTab`, `EnsureWorkspace`, `ShowAddTab`, and `BrowseWorkspace` manage tabs
  and workspaces.
- `SplitPane`, `FocusPane`, `RestorePane`, `SwapPane`, `ClosePane`, `OpenPane`, and `ChoosePaneType`
  change a workspace layout directly.
- `PersistConfig` saves the current tabs and workspaces.
- `AlertDialog` draws a square-cornered confirmation dialog from `AlertButton`s; `CloseTabDialog`,
  `ClosePaneDialog`, and `AddTabDialog` are built on it.
