package tree

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TreeView draws a workspace's folder and file tree: the active roots'
// contents, folders opening to the files inside, context menus, inline
// rename, and git marks on changed entries.
type TreeView struct {
	m *Model
}

// NewTreeView makes a tree view over a shared model.
func NewTreeView(m *Model) *TreeView { return &TreeView{m: m} }

// Body draws the tree view's body into the current parent.
func (v *TreeView) Body(key Key) {
	m := v.m
	roots := ui.NewMemoFunc(m.activeRoots, func(x, y []*Node) bool {
		return slices.Equal(x, y)
	})
	items := ui.NewMemoFunc(m.ActiveItems, func(x, y []*Node) bool {
		return slices.Equal(x, y)
	})
	ui.Show(func() bool { return len(roots.Get()) == 0 }, func() {
		ui.Column().Style(s.Gap(2), s.Padding(6, 10)).Children(func() {
			ui.Text("No workspaces").Style(workspaceRoot)
			ui.Text("Add a workspace with the + in the header").Style(small)
		})
	})
	ui.Show(func() bool { return len(roots.Get()) > 0 }, func() {
		// The root has no row of its own, so its listing is read here.
		ui.Effect(func() {
			for _, root := range roots.Get() {
				m.loadDir(root)
			}
		})
		tree := ui.Tree(items, func(n *Node) string { return n.Path }, func(n *Node) []*Node {
			return n.children()
		}, func(n *Node, r ui.TreeRow) {
			v.row(n, r)
		}).Select(m.Selected).Expanded(m.Expanded).
			RowLabel(func(n *Node) string { return n.Name }).
			Label("Workspaces").Style(workspaceList).
			SelectionColor(s.Palette.SurfacePressed)
		tree.OnHover(func(in bool) {
			if in {
				m.touchTree(key)
			}
		})
		tree.OnFocus(func(on bool) {
			if on {
				m.touchTree(key)
			}
		})
		rs := m.revealStateAt(key)
		ui.Watch(func() treeRevealRow {
			req := rs.reveal.Get()
			if req.Path == "" {
				return treeRevealRow{}
			}
			return treeRevealRow{Seq: req.Seq, Index: treeRowIndex(items.Get(), m.Expanded, req.Path)}
		}, func(cur, _ treeRevealRow) {
			if cur.Seq == 0 || cur.Index < 0 || rs.done == cur.Seq {
				return
			}
			tree.ScrollTo(cur.Index, 0)
			rs.done = cur.Seq
		})
	})
}

func (v *TreeView) row(n *Node, r ui.TreeRow) {
	m := v.m
	// A folder is listed the first time it opens, off the main thread.
	ui.Effect(func() {
		if r.Expanded() {
			m.loadDir(n)
		}
	})
	r.Element().PopoverMenu(m.pathMenu(n.Path, m.RelativePath(n.Path), !n.Root))
	ui.Show(func() bool { return m.renamePath.Get() == n.Path }, func() {
		m.renameField(n.Path)
	}, func() {
		switch {
		case n.Root:
			ui.Text(n.Name).Style(workspaceRoot, s.MinWidth(0.01))
		case n.Dir:
			ui.Text(n.Name).Style(workspaceDir, s.MinWidth(0.01), m.treeChangeColor(n.Path, s.Palette.Text))
		default:
			r.Element().OnPointer(func(ev ui.PointerEvent) {
				// A click on the file already chosen changes no signal, so the
				// selection watcher does not hear it. Open it here: the file may
				// have been chosen before an editor pane existed, or its tag may
				// have been closed since.
				if ev.Kind == ui.PointerPress && ev.Button == 0 && m.Selected.Peek() == n.Path {
					m.openFile(n.Path)
				}
			})
			ui.Text(n.Name).Style(workspaceFile, s.MinWidth(0.01), m.treeChangeColor(n.Path, s.Palette.TextMuted))
		}
	})
}
