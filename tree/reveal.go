package tree

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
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

// revealState is one tree pane's pending reveal request and the one its
// scroll already served.
type revealState struct {
	reveal *ui.Signal[treeReveal]
	seq    uint64
	done   uint64
}

func (m *Model) revealStateAt(key Key) *revealState {
	if rs := m.reveals[key]; rs != nil {
		return rs
	}
	rs := &revealState{reveal: ui.NewSignal(treeReveal{})}
	m.reveals[key] = rs
	return rs
}

// treeRowIndex returns the row index path has in a tree of items, or -1 when
// it is not shown: below folders not open, or in folders not listed yet.
func treeRowIndex(roots []*Node, expanded *ui.Set[string], path string) int {
	idx := 0
	var walk func(items []*Node) bool
	walk = func(items []*Node) bool {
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

// Reveal shows path in the tree of the workspace that contains it.
func (m *Model) Reveal(path string) {
	workspace, ok := m.workspaceRootFor(path)
	if !ok {
		if roots := m.Roots.Peek(); len(roots) == 1 {
			workspace, ok = roots[0].Path, true
		}
	}
	if !ok {
		return
	}
	m.RevealIn(workspace, path)
}

// RevealIn shows path in the tree of its workspace: the last tree touched
// there, else its first tree. The folders above the file open and the row
// scrolls into view.
func (m *Model) RevealIn(workspace, path string) {
	if workspace == "" || path == "" {
		return
	}
	target := path
	if !within(target, workspace) {
		target = symlinkAlias(workspace, target)
	}
	target = filepath.Clean(target)
	if target == workspace || !within(target, workspace) {
		return
	}
	root := m.treeRoot(workspace)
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
		m.Expanded.Add(dir)
	}
	m.loadTreeRevealPath(root, parts)
	// Choose the row without opening the file again: it is already the
	// active tag, perhaps under the workspace path rather than this alias.
	if m.Selected.Peek() != target {
		m.skipSelOpen = target
		m.Selected.Set(target)
	}
	pane, ok := m.revealTreePane(workspace)
	if !ok {
		return
	}
	rs := m.revealStateAt(pane)
	rs.seq++
	rs.reveal.Set(treeReveal{Path: target, Seq: rs.seq})
}

// treeRoot finds the configured tree root of a workspace.
func (m *Model) treeRoot(workspace string) *Node {
	for _, root := range m.Roots.Peek() {
		if root.Path == workspace {
			return root
		}
	}
	return nil
}

// revealTreePane picks the tree pane an editor tag reveals in: the pane of
// the workspace the user touched last when its layout still has it, else
// the first tree pane of the workspace. The application's FindTreePane
// callback locates panes in its layout; without it, a pane already seen in
// the workspace is used.
func (m *Model) revealTreePane(workspace string) (Key, bool) {
	lastCell := m.lastTree[workspace]
	if m.opts.FindTreePane != nil {
		return m.opts.FindTreePane(workspace, lastCell)
	}
	for _, panes := range []map[Key]*revealState{m.reveals} {
		for key := range panes {
			if m.paneWorkspace(key) != workspace {
				continue
			}
			if lastCell == "" || key.Cell == lastCell {
				return key, true
			}
		}
	}
	for key := range m.fileLists {
		if m.paneWorkspace(key) != workspace {
			continue
		}
		if lastCell == "" || key.Cell == lastCell {
			return key, true
		}
	}
	for key := range m.searches {
		if m.paneWorkspace(key) != workspace {
			continue
		}
		if lastCell == "" || key.Cell == lastCell {
			return key, true
		}
	}
	return Key{}, false
}

// loadTreeRevealPath lists the folders from root down to parts, whose names
// are the path's parts relative to the workspace, so the target's row can be
// placed in the tree.
func (m *Model) loadTreeRevealPath(n *Node, parts []string) {
	if len(parts) == 0 {
		return
	}
	m.whenTreeDirLoaded(n, func() {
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
				m.Expanded.Add(kid.Path)
				m.loadTreeRevealPath(kid, parts[1:])
			}
			return
		}
	})
}

// whenTreeDirLoaded starts listing a folder if needed and runs fn once its
// children are there, immediately when it was listed already.
func (m *Model) whenTreeDirLoaded(n *Node, fn func()) {
	if n == nil || !n.Dir {
		return
	}
	if n.loaded {
		fn()
		return
	}
	n.onLoaded = append(n.onLoaded, fn)
	m.loadDir(n)
}
