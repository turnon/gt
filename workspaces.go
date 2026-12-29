package main

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"github.com/turnon/editor/lib/tree"
	layout "github.com/turnon/layout/lib"
)

// gtConfigPath is ~/.gt97/layout.json, the file that lists the folders gt
// browses in its tabs.
func gtConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gt97", "layout.json")
}

// gtSettingsPath is ~/.gt97/settings.json, the file that holds gt's own
// settings, such as each workspace's shell setup commands.
func gtSettingsPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gt97", "settings.json")
}

// gtOpenedPath is ~/.gt97/opened.json, the file that lists what is open in
// each sub-window by its layout node id.
func gtOpenedPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gt97", "opened.json")
}

// gtClientConfigPath is the configuration of a window connected to a remote
// server: its own tabs, workspaces and layouts, keyed by the server layout's
// ID and separate from the server's workspace configuration.
func gtClientConfigPath(layoutID ...string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	id := ""
	if len(layoutID) > 0 {
		id = layoutID[0]
	}
	return filepath.Join(home, ".gt97", "layout_"+id+".json")
}

// configFile is the configuration path the command line chose.
func (c config) configFile() string {
	if c.configPath != "" {
		return c.configPath
	}
	if c.connect != "" {
		return gtClientConfigPath(c.clientLayoutID)
	}
	return gtConfigPath()
}

func (c config) configLabel() string {
	if c.configPath != "" {
		return c.configPath
	}
	if c.connect != "" {
		return "~/.gt97/layout_" + c.clientLayoutID + ".json"
	}
	return "~/.gt97/layout.json"
}

// fileNode and newFileNode keep the window's older tests and helpers naming
// the tree package's node type.
type fileNode = tree.Node

func newFileNode(path, name string, dir, root bool) *fileNode {
	return tree.NewNode(path, name, dir, root)
}

// readDirNodes reads a folder locally, as the tree package's ReadDirNodes
// does.
func readDirNodes(dir string) ([]*fileNode, error) {
	return tree.ReadDirNodes(dir)
}

// workspaceLayout is a workspace's layout tree, or the default one when the
// folder is not configured.
func (a *app) workspaceLayout(path string) layoutNode {
	return a.Layout.WorkspaceLayout(path)
}

// setConfig loads the configuration into the app: its workspaces, their
// tree roots, and the tabs open over them.
func (a *app) setConfig(cfg workspaceConfig) {
	a.Layout.SetConfig(cfg)
	// A workspace that left the configuration takes the files its editor
	// panes showed with it.
	a.syncEditors()
	a.rebuildRoots(a.Workspaces.Peek())
	a.restoreOpened()
}

// setWorkspaces loads workspaces as tabs, one tab each, for tests and
// callers that only know the folders.
func (a *app) setWorkspaces(list []workspace) {
	list = layout.NormalizeWorkspaces(list, configOptions())
	a.setConfig(workspaceConfig{Active: layout.WorkspaceIDs(list), Workspaces: list})
}

// rebuildRoots makes a tree root for every workspace, keeping the loaded
// nodes of the workspaces that were already listed.
func (a *app) rebuildRoots(list []workspace) {
	paths := make([]string, len(list))
	for i, w := range list {
		paths[i] = w.ID
	}
	a.tree.SetRoots(paths)
	// The files of the workspaces that came or went: following them is
	// possible only once the app runs.
	mygo.App.WhenReady(a.syncWatches)
}
