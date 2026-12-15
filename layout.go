package main

import (
	"fmt"
	"math"
	"strings"
)

// layoutNode is one node of a workspace's layout tree: either a pane,
// which Type names, or a split of Children laid out horizontally or
// vertically. Id names the node, so a conversation keeps its agent across
// restarts and a split keeps its divider where the user put it. Size is
// the percentage of a split's room its first child takes; zero shares the
// room evenly between the children.
type layoutNode struct {
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type,omitempty"`
	Layout   string       `json:"layout,omitempty"`
	Size     float32      `json:"size,omitempty"`
	Children []layoutNode `json:"children,omitempty"`
}

// isLeaf reports whether the node is a pane.
func (n layoutNode) isLeaf() bool { return n.Type != "" }

// empty reports whether the node holds no pane at all.
func (n layoutNode) empty() bool { return n.Type == "" && len(n.Children) == 0 }

// hasLayoutPanes reports whether a layout places any sub-window at all.
func hasLayoutPanes(n layoutNode) bool {
	if n.Type != "" {
		return true
	}
	for _, child := range n.Children {
		if hasLayoutPanes(child) {
			return true
		}
	}
	return false
}

// conversationPanes lists a layout's conversation panes, in reading order.
func conversationPanes(n layoutNode) []layoutNode {
	if n.Type == paneConversation {
		return []layoutNode{n}
	}
	var panes []layoutNode
	for _, child := range n.Children {
		panes = append(panes, conversationPanes(child)...)
	}
	return panes
}

// editorPanes lists a layout's editor panes, in reading order.
func editorPanes(n layoutNode) []layoutNode {
	if n.Type == paneEditor {
		return []layoutNode{n}
	}
	var panes []layoutNode
	for _, child := range n.Children {
		panes = append(panes, editorPanes(child)...)
	}
	return panes
}

// paneNew is the type of a pane a split has just made: it lists the kinds
// it can become, and takes one when the user chooses it.
const paneNew = "new"

// layoutPaneKinds are the pane types the chooser offers, in the order it
// lists them.
var layoutPaneKinds = []string{paneTree, paneConversation, paneEditor, paneTerminal}

// paneKindLabel is a pane type as the split menu shows it.
func paneKindLabel(kind string) string {
	switch kind {
	case paneTree:
		return "Tree"
	case paneConversation:
		return "Conversation"
	case paneEditor:
		return "Editor"
	case paneTerminal:
		return "Terminal"
	}
	return kind
}

// splitDirection is where the split command puts its new pane.
type splitDirection int

const (
	splitLeft splitDirection = iota
	splitRight
	splitUp
	splitDown
)

// label is the direction as the pane menu shows it.
func (d splitDirection) label() string {
	switch d {
	case splitLeft:
		return "Left"
	case splitRight:
		return "Right"
	case splitUp:
		return "Up"
	case splitDown:
		return "Down"
	}
	return ""
}

// vertical reports whether the split puts its panes one above the other.
func (d splitDirection) vertical() bool { return d == splitUp || d == splitDown }

// before reports whether the new pane comes before the pane it splits.
func (d splitDirection) before() bool { return d == splitLeft || d == splitUp }

// findLayoutNode finds the node with this id.
func findLayoutNode(n layoutNode, id string) (layoutNode, bool) {
	if id != "" && n.ID == id {
		return n, true
	}
	for _, child := range n.Children {
		if found, ok := findLayoutNode(child, id); ok {
			return found, true
		}
	}
	return layoutNode{}, false
}

// replaceLayoutNode replaces the node with this id with repl, and reports
// whether it found it. The copy it returns shares the branches it did not
// change.
func replaceLayoutNode(n layoutNode, id string, repl layoutNode) (layoutNode, bool) {
	if id != "" && n.ID == id {
		return repl, true
	}
	for i, child := range n.Children {
		found, ok := replaceLayoutNode(child, id, repl)
		if !ok {
			continue
		}
		children := append([]layoutNode(nil), n.Children...)
		children[i] = found
		n.Children = children
		return n, true
	}
	return n, false
}

// splitLayoutNode wraps the pane with this id in a split, placing a new
// pane of kind on side of it. It reports whether the pane was there.
func splitLayoutNode(root layoutNode, id, kind string, side splitDirection) (layoutNode, bool) {
	target, ok := findLayoutNode(root, id)
	if !ok {
		return root, false
	}
	ids := &layoutIDs{used: collectLayoutIDs(root)}
	leaf := layoutNode{ID: ids.take("", "c"), Type: kind}
	children := []layoutNode{leaf, target}
	if !side.before() {
		children[0], children[1] = children[1], children[0]
	}
	direction := "horizontal"
	if side.vertical() {
		direction = "vertical"
	}
	split := layoutNode{ID: ids.take("", "s"), Layout: direction, Children: children}
	return replaceLayoutNode(root, id, split)
}

// swapLayoutPanes swaps the positions of two pane nodes in a layout, keeping
// each pane's id and contents with it. It reports whether both panes were
// found.
func swapLayoutPanes(root layoutNode, a, b string) (layoutNode, bool) {
	if a == "" || b == "" || a == b {
		return root, false
	}
	paneA, ok := findLayoutNode(root, a)
	if !ok || !paneA.isLeaf() {
		return root, false
	}
	paneB, ok := findLayoutNode(root, b)
	if !ok || !paneB.isLeaf() {
		return root, false
	}
	next, ok := swapLayoutPanesIn(root, a, b, paneA, paneB)
	if !ok {
		return root, false
	}
	return next, true
}

// swapLayoutPanesIn swaps the two pane nodes in one pass, so the temporary
// duplicate id of a one-by-one replacement cannot collide.
func swapLayoutPanesIn(n layoutNode, a, b string, paneA, paneB layoutNode) (layoutNode, bool) {
	if n.isLeaf() {
		switch n.ID {
		case a:
			return paneB, true
		case b:
			return paneA, true
		}
		return n, false
	}
	children := make([]layoutNode, len(n.Children))
	changed := false
	for i, child := range n.Children {
		out, ok := swapLayoutPanesIn(child, a, b, paneA, paneB)
		if ok {
			changed = true
			children[i] = out
		} else {
			children[i] = child
		}
	}
	if !changed {
		return n, false
	}
	n.Children = children
	return n, true
}

// removeLayoutNode removes the pane with this id, and re-arranges what is
// left: a split whose children are gone lets its parent close up, and one
// left with a single child becomes that child. Removing the last pane
// leaves an empty node, so its tab shows a blank layout rather than the
// default one.
func removeLayoutNode(n layoutNode, id string) layoutNode {
	if n.isLeaf() {
		if n.ID == id {
			return layoutNode{}
		}
		return n
	}
	children := make([]layoutNode, 0, len(n.Children))
	for _, child := range n.Children {
		kept := removeLayoutNode(child, id)
		if kept.empty() {
			continue
		}
		children = append(children, kept)
	}
	switch len(children) {
	case 0:
		return layoutNode{}
	case 1:
		return children[0]
	}
	n.Children = children
	return n
}

// collectLayoutIDs lists the ids of a layout's nodes.
func collectLayoutIDs(n layoutNode) map[string]bool {
	used := make(map[string]bool)
	var walk func(layoutNode)
	walk = func(n layoutNode) {
		if n.ID != "" {
			used[n.ID] = true
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(n)
	return used
}

// layoutIDs gives out ids a layout does not use yet.
type layoutIDs struct {
	used map[string]bool
}

// take returns id when it is free, else the first free id made with prefix.
func (g *layoutIDs) take(id, prefix string) string {
	id = strings.TrimSpace(id)
	if id != "" && !g.used[id] {
		g.used[id] = true
		return id
	}
	for n := 1; ; n++ {
		next := fmt.Sprintf("%s%d", prefix, n)
		if !g.used[next] {
			g.used[next] = true
			return next
		}
	}
}

// normalizeLayout lower-cases pane types and directions, drops empty
// nodes, collapses splits with one child, gives every node a unique id,
// and gives a layout that is missing altogether the default one. A layout
// that is present but empty stays empty: that is how a tab whose panes
// were all closed looks.
func normalizeLayout(root *layoutNode) *layoutNode {
	if root == nil {
		return defaultLayout()
	}
	ids := &layoutIDs{used: make(map[string]bool)}
	n := normalizeLayoutNode(*root, ids)
	return &n
}

// normalizeLayoutNode is normalizeLayout over one node.
func normalizeLayoutNode(n layoutNode, ids *layoutIDs) layoutNode {
	kind := normalizePaneType(n.Type)
	direction := strings.ToLower(strings.TrimSpace(n.Layout))
	if direction != "" || len(n.Children) > 0 {
		if direction != "vertical" {
			direction = "horizontal"
		}
		children := make([]layoutNode, 0, len(n.Children))
		for _, child := range n.Children {
			out := normalizeLayoutNode(child, ids)
			if out.empty() {
				continue
			}
			children = append(children, out)
		}
		switch len(children) {
		case 0:
			return layoutNode{}
		case 1:
			return children[0]
		}
		return layoutNode{ID: ids.take(n.ID, "s"), Layout: direction, Size: normalizeSplitSize(n.Size), Children: children}
	}
	if kind == "" {
		return layoutNode{}
	}
	return layoutNode{ID: ids.take(n.ID, "c"), Type: kind}
}

// normalizeSplitSize keeps a saved divider size that lies strictly inside
// the split's room, and treats anything else as an even split.
func normalizeSplitSize(size float32) float32 {
	if math.IsNaN(float64(size)) || math.IsInf(float64(size), 0) || size <= 0 || size >= 100 {
		return 0
	}
	return size
}

// resetLayoutSizes clears every split's saved divider size, so that after a
// pane closes the panes left share their room evenly.
func resetLayoutSizes(n *layoutNode) {
	if n.isLeaf() {
		return
	}
	n.Size = 0
	for i := range n.Children {
		resetLayoutSizes(&n.Children[i])
	}
}

// setLayoutNodeSize stores a split's divider size by node id, and reports
// whether it found the split.
func setLayoutNodeSize(n *layoutNode, id string, size float32) bool {
	if id == "" {
		return false
	}
	if n.ID == id && !n.isLeaf() {
		n.Size = normalizeSplitSize(size)
		return true
	}
	for i := range n.Children {
		if setLayoutNodeSize(&n.Children[i], id, size) {
			return true
		}
	}
	return false
}

// normalizePaneType lower-cases a pane type.
func normalizePaneType(kind string) string {
	return strings.ToLower(strings.TrimSpace(kind))
}
