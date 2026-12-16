package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/turnon/gt/layout"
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
	return &layout.Node{ID: "root", Layout: "horizontal", Children: []layout.Node{
		{ID: "tree", Type: paneTree},
		{ID: "conversation", Type: paneConversation},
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

// expandUserPath expands a leading ~ to the home directory.
func expandUserPath(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

// normalizeWorkspacePath expands ~, makes a path absolute, and trims it.
// gt uses the folder path as its workspace ID.
func normalizeWorkspacePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = expandUserPath(path)
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return path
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
		NormalizeID:   normalizeWorkspacePath,
	}
}

// loadConfig reads gt's configuration, giving workspaces missing a layout
// gt's default one.
func loadConfig(path, cwd string) (workspaceConfig, error) {
	return layout.LoadConfig(path, cwd, configOptions())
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
