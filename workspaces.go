package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/backend"
	"github.com/turnon/gt/layout"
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

// fileNode is one row of the tree pane: a workspace's root, a
// folder, or a file. A folder's children are read off the main thread the
// first time it opens, into kids.
type fileNode struct {
	Path string
	Name string
	Root bool
	Dir  bool

	kids    *ui.Signal[[]*fileNode]
	loaded  bool
	loading bool
	// onLoaded runs on the main thread once the folder's children arrived,
	// for a reveal that has to walk down through folders not listed yet.
	onLoaded []func()
}

// noKids is what an unloaded folder's children are: non-nil, so the tree
// gives the folder its arrow, yet empty until its listing arrives.
var noKids = []*fileNode{}

func newFileNode(path, name string, dir, root bool) *fileNode {
	return &fileNode{
		Path: path,
		Name: name,
		Root: root,
		Dir:  dir,
		kids: ui.NewSignalFunc[[]*fileNode](nil, nil),
	}
}

// children is the tree's children function. It reads kids even before they
// are loaded, so the tree follows them as they arrive.
func (n *fileNode) children() []*fileNode {
	if !n.Dir {
		return nil
	}
	list := n.kids.Get()
	if !n.loaded {
		return noKids
	}
	return list
}

// readDirNodes lists dir, folders first then files, both by name and
// case-insensitively, hidden entries included.
func readDirNodes(dir string) ([]*fileNode, error) {
	entries, err := backend.ReadDirEntries(dir)
	if err != nil {
		return noKids, err
	}
	return fileNodesFromEntries(dir, entries), nil
}

// fileNodesFromEntries makes tree rows for a folder's entries, as the local
// tree does.
func fileNodesFromEntries(dir string, entries []backend.Entry) []*fileNode {
	nodes := make([]*fileNode, 0, len(entries))
	for _, e := range entries {
		nodes = append(nodes, newFileNode(filepath.Join(dir, e.Name), e.Name, e.Dir, false))
	}
	return nodes
}

// readDirNodes lists a folder through the app's backend, reading it on the
// server when the window is remote.
func (a *app) readDirNodes(dir string) ([]*fileNode, error) {
	entries, err := a.backend.ReadDir(dir)
	if err != nil {
		return noKids, err
	}
	return fileNodesFromEntries(dir, entries), nil
}

// sortNodes puts nodes by name, case-insensitively.
func sortNodes(nodes []*fileNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := strings.ToLower(nodes[i].Name), strings.ToLower(nodes[j].Name)
		if a != b {
			return a < b
		}
		return nodes[i].Name < nodes[j].Name
	})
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
	old := make(map[string]*fileNode, len(list))
	for _, node := range a.workspaceRoots.Peek() {
		old[node.Path] = node
	}
	roots := make([]*fileNode, 0, len(list))
	for _, w := range list {
		root := old[w.ID]
		if root == nil {
			root = newFileNode(w.ID, workspaceLabel(w.ID), true, true)
		}
		roots = append(roots, root)
		a.filesExpanded.Add(root.Path)
	}
	a.workspaceRoots.Set(roots)
	// The files of the workspaces that came or went: following them is
	// possible only once the app runs.
	mygo.App.WhenReady(a.syncWatches)
}

// loadDir reads a folder's children off the main thread the first time the
// tree opens it. A folder that cannot be read shows as empty, with a
// notice.
func (a *app) loadDir(n *fileNode) {
	if !n.Dir || n.loaded || n.loading {
		return
	}
	a.refreshDir(n)
}

// refreshDir reads a folder's children again, as one the watch saw change or
// one the tree opens for the first time: the files that came show in it and
// those gone drop out.
func (a *app) refreshDir(n *fileNode) {
	if !n.Dir || n.loading {
		return
	}
	n.loading = true
	dir := n.Path
	go func() {
		kids, err := a.readDirNodes(dir)
		a.post(func() {
			n.loading = false
			n.loaded = true
			n.kids.Set(kids)
			if err != nil {
				a.toast(fmt.Sprintf("Cannot read %s: %v", dir, err))
			}
			callbacks := n.onLoaded
			n.onLoaded = nil
			for _, fn := range callbacks {
				fn()
			}
		})
	}()
}
