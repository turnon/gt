// Package layout provides the sub-window layout tree, its workspaces and
// tabs, and the layout that draws them. An application registers the kinds of
// pane it can show, and the layout fills each pane with the registered body.
package layout

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// Node is one node of a layout tree: either a pane, which Type names, or a
// split of Children laid out horizontally or vertically. ID names the node,
// so a pane keeps its content across restarts and a split keeps its divider
// where the user put it. Size is the percentage of a split's room its first
// child takes; zero shares the room evenly between the children.
type Node struct {
	ID        string  `json:"id,omitempty"`
	Type      string  `json:"type,omitempty"`
	Direction string  `json:"direction,omitempty"`
	Size      float32 `json:"size,omitempty"`
	Children  []Node  `json:"children,omitempty"`
}

// UnmarshalJSON reads a node, accepting the legacy "layout" key as its
// direction when "direction" is absent.
func (n *Node) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID        string  `json:"id,omitempty"`
		Type      string  `json:"type,omitempty"`
		Direction string  `json:"direction,omitempty"`
		Layout    string  `json:"layout,omitempty"`
		Size      float32 `json:"size,omitempty"`
		Children  []Node  `json:"children,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	direction := raw.Direction
	if direction == "" {
		direction = raw.Layout
	}
	n.ID = raw.ID
	n.Type = raw.Type
	n.Direction = direction
	n.Size = raw.Size
	n.Children = raw.Children
	return nil
}

// IsLeaf reports whether the node is a pane.
func (n Node) IsLeaf() bool { return n.Type != "" }

// Empty reports whether the node holds no pane at all.
func (n Node) Empty() bool { return n.Type == "" && len(n.Children) == 0 }

// HasPanes reports whether a layout places any pane at all.
func HasPanes(n Node) bool {
	if n.Type != "" {
		return true
	}
	for _, child := range n.Children {
		if HasPanes(child) {
			return true
		}
	}
	return false
}

// PanesOf lists a layout's panes of one kind, in reading order.
func PanesOf(n Node, kind string) []Node {
	if n.Type == kind {
		return []Node{n}
	}
	var panes []Node
	for _, child := range n.Children {
		panes = append(panes, PanesOf(child, kind)...)
	}
	return panes
}

// PaneNew is the type of a pane a split has just made: it lists the kinds
// it can become, and takes one when the user chooses it.
const PaneNew = "new"

// SplitDirection is where a split command puts its new pane.
type SplitDirection int

const (
	SplitLeft SplitDirection = iota
	SplitRight
	SplitUp
	SplitDown
)

// Label is the direction as the pane menu shows it.
func (d SplitDirection) Label() string {
	switch d {
	case SplitLeft:
		return "Left"
	case SplitRight:
		return "Right"
	case SplitUp:
		return "Up"
	case SplitDown:
		return "Down"
	}
	return ""
}

// Vertical reports whether the split puts its panes one above the other.
func (d SplitDirection) Vertical() bool { return d == SplitUp || d == SplitDown }

// Before reports whether the new pane comes before the pane it splits.
func (d SplitDirection) Before() bool { return d == SplitLeft || d == SplitUp }

// Find finds the node with this id.
func Find(n Node, id string) (Node, bool) {
	if id != "" && n.ID == id {
		return n, true
	}
	for _, child := range n.Children {
		if found, ok := Find(child, id); ok {
			return found, true
		}
	}
	return Node{}, false
}

// Replace replaces the node with this id with repl, and reports whether it
// found it. The copy it returns shares the branches it did not change.
func Replace(n Node, id string, repl Node) (Node, bool) {
	if id != "" && n.ID == id {
		return repl, true
	}
	for i, child := range n.Children {
		found, ok := Replace(child, id, repl)
		if !ok {
			continue
		}
		children := append([]Node(nil), n.Children...)
		children[i] = found
		n.Children = children
		return n, true
	}
	return n, false
}

// Split wraps the pane with this id in a split, placing a new pane of kind
// on side of it. It reports whether the pane was there.
func Split(root Node, id, kind string, side SplitDirection) (Node, bool) {
	target, ok := Find(root, id)
	if !ok {
		return root, false
	}
	ids := &layoutIDs{used: collectIDs(root)}
	leaf := Node{ID: ids.take("", "c"), Type: kind}
	children := []Node{leaf, target}
	if !side.Before() {
		children[0], children[1] = children[1], children[0]
	}
	direction := "horizontal"
	if side.Vertical() {
		direction = "vertical"
	}
	split := Node{ID: ids.take("", "s"), Direction: direction, Children: children}
	return Replace(root, id, split)
}

// Swap swaps the positions of two pane nodes in a layout, keeping each
// pane's id and contents with it. It reports whether both panes were found.
func Swap(root Node, a, b string) (Node, bool) {
	if a == "" || b == "" || a == b {
		return root, false
	}
	paneA, ok := Find(root, a)
	if !ok || !paneA.IsLeaf() {
		return root, false
	}
	paneB, ok := Find(root, b)
	if !ok || !paneB.IsLeaf() {
		return root, false
	}
	next, ok := swapIn(root, a, b, paneA, paneB)
	if !ok {
		return root, false
	}
	return next, true
}

// swapIn swaps the two pane nodes in one pass, so the temporary duplicate id
// of a one-by-one replacement cannot collide.
func swapIn(n Node, a, b string, paneA, paneB Node) (Node, bool) {
	if n.IsLeaf() {
		switch n.ID {
		case a:
			return paneB, true
		case b:
			return paneA, true
		}
		return n, false
	}
	children := make([]Node, len(n.Children))
	changed := false
	for i, child := range n.Children {
		out, ok := swapIn(child, a, b, paneA, paneB)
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

// Remove removes the pane with this id, and re-arranges what is left: a
// split whose children are gone lets its parent close up, and one left with
// a single child becomes that child. Removing the last pane leaves an empty
// node, so its tab shows a blank layout rather than the default one.
func Remove(n Node, id string) Node {
	if n.IsLeaf() {
		if n.ID == id {
			return Node{}
		}
		return n
	}
	children := make([]Node, 0, len(n.Children))
	for _, child := range n.Children {
		kept := Remove(child, id)
		if kept.Empty() {
			continue
		}
		children = append(children, kept)
	}
	switch len(children) {
	case 0:
		return Node{}
	case 1:
		return children[0]
	}
	n.Children = children
	return n
}

// collectIDs lists the ids of a layout's nodes.
func collectIDs(n Node) map[string]bool {
	used := make(map[string]bool)
	var walk func(Node)
	walk = func(n Node) {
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

// Normalize lower-cases pane types and directions, drops empty nodes,
// collapses splits with one child, gives every node a unique id, and gives a
// layout that is missing altogether the default one def makes. A layout that
// is present but empty stays empty: that is how a tab whose panes were all
// closed looks.
func Normalize(root *Node, def func() *Node) *Node {
	if root == nil {
		if def == nil {
			return nil
		}
		return def()
	}
	ids := &layoutIDs{used: make(map[string]bool)}
	n := normalizeNode(*root, ids)
	return &n
}

// normalizeNode is Normalize over one node.
func normalizeNode(n Node, ids *layoutIDs) Node {
	kind := NormalizePaneType(n.Type)
	direction := strings.ToLower(strings.TrimSpace(n.Direction))
	if direction != "" || len(n.Children) > 0 {
		if direction != "vertical" {
			direction = "horizontal"
		}
		children := make([]Node, 0, len(n.Children))
		for _, child := range n.Children {
			out := normalizeNode(child, ids)
			if out.Empty() {
				continue
			}
			children = append(children, out)
		}
		switch len(children) {
		case 0:
			return Node{}
		case 1:
			return children[0]
		}
		return Node{ID: ids.take(n.ID, "s"), Direction: direction, Size: NormalizeSize(n.Size), Children: children}
	}
	if kind == "" {
		return Node{}
	}
	return Node{ID: ids.take(n.ID, "c"), Type: kind}
}

// NormalizeSize keeps a saved divider size that lies strictly inside the
// split's room, and treats anything else as an even split.
func NormalizeSize(size float32) float32 {
	if math.IsNaN(float64(size)) || math.IsInf(float64(size), 0) || size <= 0 || size >= 100 {
		return 0
	}
	return size
}

// ResetSizes clears every split's saved divider size, so the panes share
// their room evenly.
func ResetSizes(n *Node) {
	if n.IsLeaf() {
		return
	}
	n.Size = 0
	for i := range n.Children {
		ResetSizes(&n.Children[i])
	}
}

// SetSize stores a split's divider size by node id, and reports whether it
// found the split.
func SetSize(n *Node, id string, size float32) bool {
	if id == "" {
		return false
	}
	if n.ID == id && !n.IsLeaf() {
		n.Size = NormalizeSize(size)
		return true
	}
	for i := range n.Children {
		if SetSize(&n.Children[i], id, size) {
			return true
		}
	}
	return false
}

// NormalizePaneType lower-cases a pane type.
func NormalizePaneType(kind string) string {
	return strings.ToLower(strings.TrimSpace(kind))
}
