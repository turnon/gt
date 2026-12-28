package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/layout"
	"github.com/turnon/gt/symlinkdir"
)

// treeReveal is one request to show a file in a tree pane, numbered so the
// same file can be revealed again.
type treeReveal struct {
	Path string
	Seq  uint64
}

// treeRevealRow is the row a tree reveal asks for, and the request it
// serves: Index is -1 until the file's folders have loaded and the row is
// part of the tree.
type treeRevealRow struct {
	Seq   uint64
	Index int
}

// touchTree notes the tree pane of a workspace the user touched last, where
// an editor tag's file is revealed.
func (a *app) touchTree(key paneKey) {
	workspace := a.PaneWorkspace(key)
	if workspace == "" || key.Cell == "" {
		return
	}
	if a.lastTree == nil {
		a.lastTree = map[string]string{}
	}
	a.lastTree[workspace] = key.Cell
}

// treeRowIndex returns the row index path has in a tree of items, or -1 when
// it is not shown: below folders not open, or in folders not listed yet.
func treeRowIndex(roots []*fileNode, expanded *ui.Set[string], path string) int {
	idx := 0
	var walk func(items []*fileNode) bool
	walk = func(items []*fileNode) bool {
		for _, n := range items {
			if n.Path == path {
				return true
			}
			idx++
			if n.Dir {
				kids := n.children()
				if kids != nil && expanded.Has(n.Path) && walk(kids) {
					return true
				}
			}
		}
		return false
	}
	if walk(roots) {
		return idx
	}
	return -1
}

// revealEditorTag shows the file of an activated editor tag in the tree of
// its workspace: the last tree touched there, else its first tree.
func (a *app) revealEditorTag(key editorKey, path string) {
	workspace := key.path
	if workspace == "" || path == "" {
		return
	}
	target := path
	if !pathWithin(target, workspace) {
		target = symlinkdir.Alias(workspace, target)
	}
	target = filepath.Clean(target)
	if target == workspace || !pathWithin(target, workspace) {
		return
	}
	root := a.treeRoot(workspace)
	if root == nil {
		return
	}
	rel, err := filepath.Rel(workspace, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	// Open every folder above the file, so its row shows once the folders
	// list. This is done whether or not each node is loaded yet; the walk
	// below lists them as needed.
	dir := workspace
	for _, part := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, part)
		a.filesExpanded.Add(dir)
	}
	a.loadTreeRevealPath(root, parts)
	// Choose the row without opening the file again: it is already the
	// active tag, perhaps under the workspace path rather than this alias.
	if a.fileSel.Peek() != target {
		a.skipTreeSelOpen = target
		a.fileSel.Set(target)
	}
	pane, ok := a.revealTreePane(workspace)
	if !ok {
		return
	}
	st := a.treeStateAt(pane)
	st.revealSeq++
	st.reveal.Set(treeReveal{Path: target, Seq: st.revealSeq})
}

// treeRoot finds the configured tree root of a workspace.
func (a *app) treeRoot(workspace string) *fileNode {
	for _, root := range a.workspaceRoots.Peek() {
		if root.Path == workspace {
			return root
		}
	}
	return nil
}

// revealTreePane picks the tree pane an editor tag reveals in: the pane of
// the workspace the user touched last when its layout still has it, else
// the first tree pane of the workspace, in a tab showing the workspace.
func (a *app) revealTreePane(workspace string) (paneKey, bool) {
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
		return paneKey{}, false
	}
	panes := layout.PanesOf(a.workspaceLayout(workspace), paneTree)
	if len(panes) == 0 {
		return paneKey{}, false
	}
	cell := ""
	if want := a.lastTree[workspace]; want != "" {
		for _, pane := range panes {
			if pane.ID == want {
				cell = want
				break
			}
		}
	}
	if cell == "" {
		cell = panes[0].ID
	}
	if cell == "" {
		return paneKey{}, false
	}
	return paneKey{Tab: tabID, Cell: cell}, true
}

// loadTreeRevealPath lists the folders from root down to parts, whose names
// are the path's parts relative to the workspace, so the target's row can be
// placed in the tree.
func (a *app) loadTreeRevealPath(n *fileNode, parts []string) {
	if len(parts) == 0 {
		return
	}
	a.whenTreeDirLoaded(n, func() {
		if !n.loaded {
			return
		}
		for _, kid := range n.kids.Peek() {
			if kid.Name != parts[0] {
				continue
			}
			if len(parts) == 1 {
				return
			}
			if kid.Dir {
				a.filesExpanded.Add(kid.Path)
				a.loadTreeRevealPath(kid, parts[1:])
			}
			return
		}
	})
}

// whenTreeDirLoaded starts listing a folder if needed and runs fn once its
// children are there, immediately when it was listed already.
func (a *app) whenTreeDirLoaded(n *fileNode, fn func()) {
	if n == nil || !n.Dir {
		return
	}
	if n.loaded {
		fn()
		return
	}
	n.onLoaded = append(n.onLoaded, fn)
	a.loadDir(n)
}
