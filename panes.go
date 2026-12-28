package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/backend"
	"github.com/turnon/gt/layout"
	"github.com/turnon/gt/search"
	"github.com/turnon/gt/tree"
)

// The tree pane's view modes, matching the tree package's modes.
const (
	treeModeFiles  = tree.ModeFiles
	treeModeList   = tree.ModeList
	treeModeSearch = tree.ModeSearch
)

// Sub-window types a workspace layout can place.
const (
	paneTree         = "tree"
	paneConversation = "conversation"
	paneEditor       = "editor"
	paneTerminal     = "terminal"
)

// The framework's layout and workspace types, under the names gt uses.
type (
	layoutNode      = layout.Node
	workspace       = layout.Workspace
	workspaceConfig = layout.Config
	paneKey         = layout.Key
	splitDirection  = layout.SplitDirection
)

// paneNew is the type of a pane a split has just made.
const paneNew = layout.PaneNew

// The directions a pane menu can split a pane on.
var (
	splitLeft  = layout.SplitLeft
	splitRight = layout.SplitRight
	splitUp    = layout.SplitUp
	splitDown  = layout.SplitDown
)

// defaultLayout opens a tree beside the conversation.
func defaultLayout() *layout.Node {
	return &layout.Node{ID: layout.NewUUID7(), Direction: "horizontal", Children: []layout.Node{
		{ID: layout.NewUUID7(), Type: paneTree},
		{ID: layout.NewUUID7(), Type: paneConversation},
	}}
}

// newWorkspaceLayout is what a workspace gt has just created shows: one
// sub-window of type new, which lists the kinds it can become, so the user
// chooses what the new workspace opens with.
func newWorkspaceLayout() *layout.Node {
	return layout.NewPaneLayout()
}

// conversationPanes lists a layout's conversation panes, in reading order.
func conversationPanes(n layout.Node) []layout.Node {
	return layout.PanesOf(n, paneConversation)
}

// editorPanes lists a layout's editor panes, in reading order.
func editorPanes(n layout.Node) []layout.Node {
	return layout.PanesOf(n, paneEditor)
}

// workspaceByPath finds a workspace entry.
func workspaceByPath(list []workspace, path string) *workspace {
	return layout.WorkspaceByID(list, path)
}

// workspaceLabel is a workspace's row: its folder name, or ~ for the home
// directory itself. gt shows a folder, while layout only needs a label.
func workspaceLabel(path string) string {
	if home, err := os.UserHomeDir(); err == nil && path == home {
		return "~"
	}
	name := filepath.Base(path)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return path
	}
	return name
}

// configOptions gives the layout package gt's default layout and path
// normalization: gt identifies a workspace by its folder path.
func configOptions() layout.ConfigOptions {
	return layout.ConfigOptions{
		DefaultLayout: defaultLayout,
		NormalizeID:   backend.NormalizeWorkspacePath,
	}
}

// configOptionsWithID gives the layout package gt's options for a
// configuration whose initial ID is already known, such as a client layout
// named after its server's layout.
func configOptionsWithID(id string) layout.ConfigOptions {
	opts := configOptions()
	opts.DefaultID = id
	return opts
}

// loadConfig reads gt's configuration, giving workspaces missing a layout
// gt's default one.
func loadConfig(path, cwd string) (workspaceConfig, error) {
	return layout.LoadConfig(path, cwd, configOptions())
}

// loadConfigWithID reads gt's configuration, giving a new configuration this
// ID instead of a fresh UUID7.
func loadConfigWithID(path, cwd, id string) (workspaceConfig, error) {
	return layout.LoadConfig(path, cwd, configOptionsWithID(id))
}

// loadWorkspaces reads just the workspaces of gt's configuration.
func loadWorkspaces(path, cwd string) ([]workspace, error) {
	return layout.LoadWorkspaces(path, cwd, configOptions())
}

// writeConfig writes gt's configuration, normalizing it with gt's default
// layout.
func writeConfig(path string, cfg workspaceConfig) error {
	return layout.WriteConfig(path, cfg, configOptions())
}

// copyText puts text on the window's clipboard.
func (a *app) copyText(text string) {
	if a.c != nil {
		a.c.WriteClipboard(text)
	}
}

// treeRelativePath is path relative to the workspace root that holds it.
func (a *app) treeRelativePath(path string) string {
	return a.tree.RelativePath(path)
}

// pluralCount formats n with one or many, as "1 match" or "2 matches".
func pluralCount(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// highlightSpans splits text into runs, marking each match of query with the
// accent background.
func highlightSpans(text, query string, opts search.Options) []ui.Span {
	return tree.HighlightSpans(text, query, tree.SearchOptions{MatchCase: opts.MatchCase, Regex: opts.Regex})
}

// treeKey converts a layout key to the tree package's pane key.
func treeKey(key paneKey) tree.Key {
	return tree.Key{Tab: key.Tab, Cell: key.Cell}
}

// activeRootPathsOf lists the workspace roots the tree views show for the
// active tab, or every root when no tab is open.
func activeRootPathsOf(tabs []layout.Tab, active int, roots []*fileNode) []string {
	if len(tabs) == 0 {
		paths := make([]string, len(roots))
		for i, root := range roots {
			paths[i] = root.Path
		}
		return paths
	}
	if active < 0 || active >= len(tabs) {
		return nil
	}
	path := tabs[active].Workspace
	for _, root := range roots {
		if root.Path == path {
			return []string{path}
		}
	}
	return nil
}

// treePaneFor locates the tree pane an editor tag reveals in: the pane of
// the workspace the user touched last when its layout still has it, else
// the first tree pane of the workspace, in a tab showing the workspace.
func (a *app) treePaneFor(workspace, lastCell string) (tree.Key, bool) {
	tabs := a.Tabs.Peek()
	tabID := 0
	if i := a.ActiveTab.Peek(); i >= 0 && i < len(tabs) && tabs[i].Workspace == workspace {
		tabID = tabs[i].ID
	} else {
		for _, tab := range tabs {
			if tab.Workspace == workspace {
				tabID = tab.ID
				break
			}
		}
	}
	if tabID == 0 {
		return tree.Key{}, false
	}
	panes := layout.PanesOf(a.workspaceLayout(workspace), paneTree)
	if len(panes) == 0 {
		return tree.Key{}, false
	}
	cell := ""
	if lastCell != "" {
		for _, pane := range panes {
			if pane.ID == lastCell {
				cell = lastCell
				break
			}
		}
	}
	if cell == "" {
		cell = panes[0].ID
	}
	if cell == "" {
		return tree.Key{}, false
	}
	return tree.Key{Tab: tabID, Cell: cell}, true
}

// appTreeState keeps the window's older test helper naming the tree pane's
// mode and content search signals.
type appTreeState struct {
	mode        *ui.Signal[int]
	query       *ui.Signal[string]
	replacement *ui.Signal[string]
	matchCase   *ui.Signal[bool]
	search      *tree.SearchState
}

func (a *app) treeStateAt(key paneKey) appTreeState {
	st := a.contentSearchView.Pane(treeKey(key))
	return appTreeState{
		mode:        a.treeModeAt(key),
		query:       st.Query,
		replacement: st.Replacement,
		matchCase:   st.MatchCase,
		search:      st,
	}
}

func (a *app) runTreeSearch(st appTreeState) {
	a.contentSearchView.RunSearchPane(st.search)
}
