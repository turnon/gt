package tree

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

// Node is one row of a tree view: a workspace's root, a folder, or a file. A
// folder's children are read off the main thread the first time it opens,
// into kids.
type Node struct {
	Path string
	Name string
	Root bool
	Dir  bool

	kids    *ui.Signal[[]*Node]
	loaded  bool
	loading bool
	// onLoaded runs on the main thread once the folder's children arrived,
	// for a reveal that has to walk down through folders not listed yet.
	onLoaded []func()
}

// noKids is what an unloaded folder's children are: non-nil, so the tree
// gives the folder its arrow, yet empty until its listing arrives.
var noKids = []*Node{}

// NewNode makes a tree row for path. dir marks a folder, root a workspace
// root.
func NewNode(path, name string, dir, root bool) *Node {
	return &Node{
		Path: path,
		Name: name,
		Root: root,
		Dir:  dir,
		kids: ui.NewSignalFunc[[]*Node](nil, nil),
	}
}

// children is the tree's children function. It reads kids even before they
// are loaded, so the tree follows them as they arrive.
func (n *Node) children() []*Node {
	if !n.Dir {
		return nil
	}
	list := n.kids.Get()
	if !n.loaded {
		return noKids
	}
	return list
}

// Children returns the folder's currently listed children, or nil while it
// is unloaded or a file. Unlike the tree binding, it does not subscribe to
// the listing.
func (n *Node) Children() []*Node {
	if !n.Dir || !n.loaded {
		return nil
	}
	return n.kids.Peek()
}

// Loaded reports whether the folder's listing has arrived.
func (n *Node) Loaded() bool { return n.loaded }

// ReadDirNodes lists dir, folders first then files, both by name and
// case-insensitively, hidden entries included.
func ReadDirNodes(dir string) ([]*Node, error) {
	entries, err := ReadDirEntries(dir)
	if err != nil {
		return noKids, err
	}
	return nodesFromEntries(dir, entries), nil
}

// nodesFromEntries makes tree rows for a folder's entries, as the local tree
// does.
func nodesFromEntries(dir string, entries []Entry) []*Node {
	nodes := make([]*Node, 0, len(entries))
	for _, e := range entries {
		nodes = append(nodes, NewNode(filepath.Join(dir, e.Name), e.Name, e.Dir, false))
	}
	return nodes
}

// readDirNodes lists a folder through the model's backend, reading it on the
// server when the window is remote.
func (m *Model) readDirNodes(dir string) ([]*Node, error) {
	entries, err := m.backend.ReadDir(dir)
	if err != nil {
		return noKids, err
	}
	return nodesFromEntries(dir, entries), nil
}

// loadDir reads a folder's children off the main thread the first time the
// tree opens it. A folder that cannot be read shows as empty, with a notice.
func (m *Model) loadDir(n *Node) {
	if !n.Dir || n.loaded || n.loading {
		return
	}
	m.refreshDir(n)
}

// refreshDir reads a folder's children again, as one the watch saw change or
// one the tree opens for the first time: the files that came show in it and
// those gone drop out.
func (m *Model) refreshDir(n *Node) {
	if !n.Dir || n.loading {
		return
	}
	n.loading = true
	dir := n.Path
	go func() {
		kids, err := m.readDirNodes(dir)
		m.post(func() {
			n.loading = false
			n.loaded = true
			n.kids.Set(kids)
			if err != nil {
				m.toast(fmt.Sprintf("Cannot read %s: %v", dir, err))
			}
			callbacks := n.onLoaded
			n.onLoaded = nil
			for _, fn := range callbacks {
				fn()
			}
		})
	}()
}

// ReloadDirs lists again the folders the tree shows that the watch saw
// change, so the files that came show and those gone drop out. The file
// lists that follow the folders reload too.
func (m *Model) ReloadDirs(paths map[string]bool) {
	if len(paths) == 0 {
		return
	}
	nodes := m.loadedDirs()
	for path := range paths {
		for _, n := range nodes[path] {
			m.refreshDir(n)
		}
	}
	for _, fn := range m.listChanged {
		fn()
	}
}

// refreshDirPath lists again a single folder, when it is shown.
func (m *Model) refreshDirPath(path string) {
	for _, n := range m.loadedDirs()[path] {
		m.refreshDir(n)
	}
}

// loadedDirs is the folders of the workspaces' trees that are listed, by
// path: a folder may show in more than one tree, as one workspace opened
// inside another shows in both.
func (m *Model) loadedDirs() map[string][]*Node {
	dirs := map[string][]*Node{}
	var walk func(n *Node)
	walk = func(n *Node) {
		if !n.Dir || !n.loaded {
			return
		}
		dirs[n.Path] = append(dirs[n.Path], n)
		for _, kid := range n.kids.Peek() {
			walk(kid)
		}
	}
	for _, root := range m.Roots.Peek() {
		walk(root)
	}
	return dirs
}
