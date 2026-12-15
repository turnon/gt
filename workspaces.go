package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Sub-window types a workspace layout can place.
const (
	paneTree         = "tree"
	paneConversation = "conversation"
	paneEditor       = "editor"
	paneTerminal     = "terminal"
)

// workspace is one folder gt browses, as ~/.gt97.json lists it, and the
// tree of sub-windows its tab shows.
type workspace struct {
	Path   string      `json:"path"`
	Layout *layoutNode `json:"layout,omitempty"`
}

// workspaceConfig is the document ~/.gt97.json holds: the tabs open at
// startup, and the workspaces they refer to, with each workspace's layout.
type workspaceConfig struct {
	Tabs       []string    `json:"tabs"`
	Workspaces []workspace `json:"workspaces"`
}

// gtConfigPath is ~/.gt97.json, the file that lists the folders gt
// browses in its tabs.
func gtConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gt97.json")
}

// loadConfig reads the gt configuration, writing a new file with the
// current directory when it is missing. Paths in the file may start with
// ~, and are made absolute; blank and repeated workspaces are dropped.
// Every tab gets a workspace entry, and every workspace gets a layout. A
// file that cannot be parsed is an error, and what it held is lost, so
// that the mistake shows rather than being half read.
func loadConfig(path, cwd string) (workspaceConfig, error) {
	if path == "" {
		return normalizeConfig(defaultConfig(cwd)), nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		cfg := normalizeConfig(defaultConfig(cwd))
		if err := writeConfig(path, cfg); err != nil {
			return cfg, err
		}
		return cfg, nil
	}
	if err != nil {
		return normalizeConfig(defaultConfig(cwd)), err
	}

	var cfg workspaceConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return workspaceConfig{}, fmt.Errorf("%s: %w", path, err)
	}
	return normalizeConfig(cfg), nil
}

// loadWorkspaces reads just the workspaces of the configuration, for
// callers that only browse them.
func loadWorkspaces(path, cwd string) ([]workspace, error) {
	cfg, err := loadConfig(path, cwd)
	return cfg.Workspaces, err
}

// defaultConfig is what a new ~/.gt97.json holds: one tab for the
// directory gt was started in, and that directory as a workspace.
func defaultConfig(cwd string) workspaceConfig {
	list := defaultWorkspaces(cwd)
	return workspaceConfig{Tabs: workspacePaths(list), Workspaces: list}
}

// defaultWorkspaces is what a new ~/.gt97.json lists: the directory gt
// was started in, with the default layout.
func defaultWorkspaces(cwd string) []workspace {
	if cwd == "" {
		return nil
	}
	if abs, err := filepath.Abs(cwd); err == nil {
		cwd = abs
	}
	return []workspace{{Path: cwd, Layout: defaultLayout()}}
}

// defaultLayout opens a tree beside the conversation.
func defaultLayout() *layoutNode {
	return &layoutNode{ID: "root", Layout: "horizontal", Children: []layoutNode{
		{ID: "tree", Type: paneTree},
		{ID: "conversation", Type: paneConversation},
	}}
}

// newWorkspaceLayout is what a workspace gt has just created shows: one
// sub-window of type new, which lists the kinds it can become, so the user
// chooses what the new workspace opens with.
func newWorkspaceLayout() *layoutNode {
	return &layoutNode{ID: "root", Type: paneNew}
}

// writeConfig writes path, creating its parent directory if needed.
func writeConfig(path string, cfg workspaceConfig) error {
	cfg = normalizeConfig(cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// writeWorkspaces writes a configuration with these workspaces, and a tab
// for each of them.
func writeWorkspaces(path string, list []workspace) error {
	return writeConfig(path, workspaceConfig{Tabs: workspacePaths(list), Workspaces: list})
}

// normalizeConfig expands paths, drops blanks and repeated workspaces,
// gives every workspace a layout, and makes a tab for every workspace when
// none is listed. Workspaces named by a tab but not listed are added.
func normalizeConfig(cfg workspaceConfig) workspaceConfig {
	workspaces := normalizeWorkspaces(cfg.Workspaces)
	index := make(map[string]int, len(workspaces))
	for i, w := range workspaces {
		index[w.Path] = i
	}

	tabs := make([]string, 0, len(cfg.Tabs))
	for _, raw := range cfg.Tabs {
		path := normalizeWorkspacePath(raw)
		if path == "" {
			continue
		}
		if _, ok := index[path]; !ok {
			index[path] = len(workspaces)
			workspaces = append(workspaces, workspace{Path: path, Layout: defaultLayout()})
		}
		// Repeated tabs are kept: two tabs may show one workspace.
		tabs = append(tabs, path)
	}
	if len(tabs) == 0 {
		tabs = append(tabs, workspacePaths(workspaces)...)
	}
	return workspaceConfig{Tabs: tabs, Workspaces: workspaces}
}

// normalizeWorkspaces drops blank and repeated paths, expands ~, makes the
// rest absolute, and gives every workspace a layout.
func normalizeWorkspaces(list []workspace) []workspace {
	out := make([]workspace, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, w := range list {
		path := normalizeWorkspacePath(w.Path)
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, workspace{Path: path, Layout: normalizeLayout(w.Layout)})
	}
	return out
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

// workspacePaths lists the paths of a workspace list.
func workspacePaths(list []workspace) []string {
	paths := make([]string, 0, len(list))
	for _, w := range list {
		paths = append(paths, w.Path)
	}
	return paths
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
// case-insensitively. Hidden entries, as .git, stay out of the tree.
func readDirNodes(dir string) ([]*fileNode, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return noKids, err
	}
	dirs := make([]*fileNode, 0, len(entries))
	files := make([]*fileNode, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		isDir := entry.IsDir()
		if !isDir && entry.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				isDir = true
			}
		}
		node := newFileNode(path, name, isDir, false)
		if isDir {
			dirs = append(dirs, node)
		} else {
			files = append(files, node)
		}
	}
	sortNodes(dirs)
	sortNodes(files)
	return append(dirs, files...), nil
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

// workspaceLabel is a workspace's row: its folder name, or ~ for the home
// directory itself.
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

// workspaceLayout is a workspace's layout tree, or the default one when
// the folder is not configured.
func (a *app) workspaceLayout(path string) layoutNode {
	if ws := workspaceByPath(a.workspaces.Peek(), path); ws != nil && ws.Layout != nil {
		return *ws.Layout
	}
	return *defaultLayout()
}

// setConfig loads the configuration into the app: its workspaces, their
// tree roots, and the tabs open over them.
func (a *app) setConfig(cfg workspaceConfig) {
	cfg = normalizeConfig(cfg)
	a.configured = true
	a.focusedPane.Set(paneKey{})
	a.workspaces.Set(cfg.Workspaces)
	// A workspace that left the configuration takes the files its editor
	// panes showed with it.
	a.syncEditors()
	a.rebuildRoots(cfg.Workspaces)

	tabs := make([]tab, 0, len(cfg.Tabs))
	for _, path := range cfg.Tabs {
		a.nextTabID++
		tabs = append(tabs, tab{ID: a.nextTabID, Path: path})
	}
	a.tabs.Set(tabs)
	a.activeTab.Set(0)
}

// setWorkspaces loads workspaces as tabs, one tab each, for tests and
// callers that only know the folders.
func (a *app) setWorkspaces(list []workspace) {
	list = normalizeWorkspaces(list)
	a.setConfig(workspaceConfig{Tabs: workspacePaths(list), Workspaces: list})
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
		root := old[w.Path]
		if root == nil {
			root = newFileNode(w.Path, workspaceLabel(w.Path), true, true)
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
		kids, err := readDirNodes(dir)
		a.post(func() {
			n.loading = false
			n.loaded = true
			n.kids.Set(kids)
			if err != nil {
				a.toast(fmt.Sprintf("Cannot read %s: %v", dir, err))
			}
		})
	}()
}
