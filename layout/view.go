package layout

import (
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Header is the row of tabs, with the button that opens another.
func (s *Layout) Header() {
	ui.Row().Style(header).Children(func() {
		ui.Dynamic(func() {
			open := s.Tabs.Get()
			tabs := ui.TabsBase(s.ActiveTab)
			tabs.List.Style(tabList).Children(func() {
				for _, t := range open {
					t := t
					el := tabs.Tab().Style(tabStyle).Label(s.workspaceLabel(t.Workspace))
					el.Children(func() {
						ui.Text(s.workspaceLabel(t.Workspace)).Style(tabText).Tooltip(t.Workspace)
						ui.Button("×").Style(tabClose).Label("Close tab").Tooltip("Close tab").
							OnClick(func() { s.AskCloseTab(t.ID) })
					})
				}
			})
		})
		ui.Spacer()
		ui.Button("+").Style(addTabButton).Label("New tab").Tooltip("New tab").OnClick(s.ShowAddTab)
	})
}

// Body draws the active tab's panes, or the empty state when there is no
// tab yet.
func (s *Layout) Body() {
	ui.Dynamic(func() {
		tabs := s.Tabs.Get()
		if len(tabs) == 0 {
			if s.opts.EmptyTabs != nil {
				s.opts.EmptyTabs(s)
				return
			}
			ui.Column().Style(mainEmpty).Children(func() {
				ui.Text("No tabs open").Style(emptyHead)
				ui.Text("Press + to open a workspace in a tab.").Style(emptySub)
			})
			return
		}

		i := s.ActiveTab.Get()
		if i < 0 || i >= len(tabs) {
			i = 0
		}
		ws := WorkspaceByID(s.Workspaces.Get(), tabs[i].Workspace)
		root := *s.defaultLayout()
		if ws != nil && ws.Layout != nil {
			root = *ws.Layout
		}
		s.renderLayout(root, tabs[i].ID)
	})
}

// renderLayout lays the panes out as the layout tree says: a split divides
// its room between its children, and each pane takes the room its split
// gives it. tabID names the tab the panes belong to.
func (s *Layout) renderLayout(root Node, tabID int) {
	if !HasPanes(root) {
		s.paneChooser("No sub-windows", "Choose a sub-window to open.", func(kind string) {
			s.OpenPane(tabID, kind)
		})
		return
	}
	ui.Dynamic(func() {
		var focused Node
		focusedCell := ""
		if key := s.FocusedPane.Get(); key != (Key{}) && key.Tab == tabID && key.Cell != "" {
			if node, ok := Find(root, key.Cell); ok && node.IsLeaf() {
				focused = node
				focusedCell = key.Cell
			}
		}
		ui.Box().Style(layoutHost).Children(func() {
			if focusedCell == "" {
				s.renderLayoutNode(root, tabID, "")
				return
			}
			base := ui.Box().Style(layoutHost).IgnoreInput(true).AccessHidden(true)
			base.Blur(focusBlur)
			base.Children(func() {
				s.renderLayoutNode(root, tabID, focusedCell)
			})
			ui.Box().Style(focusedPaneStyle).Children(func() {
				s.Pane(tabID, focused)
			})
		})
	})
}

// renderLayoutNode draws one node of a layout: a pane, or a split of its
// children. skippedCell names the focused pane, whose body is drawn in the
// raised copy instead; its place stays as an empty box beneath the blur.
func (s *Layout) renderLayoutNode(node Node, tabID int, skippedCell string) {
	if node.IsLeaf() {
		if skippedCell != "" && node.ID == skippedCell {
			ui.Box().Style(pane)
			return
		}
		s.Pane(tabID, node)
		return
	}
	if len(node.Children) == 0 {
		return
	}
	s.renderLayoutChildren(tabID, node.ID, node.ID, node.Size, node.Children, node.Direction == "vertical", skippedCell)
}

// renderLayoutChildren divides the room between children with mygo's Split,
// the first child against the rest: size is a percentage, and a split with
// more than two children nests another split for the rest. nodeID names the
// layout split whose divider this is, empty for the nested splits a layout
// with more than two children makes.
func (s *Layout) renderLayoutChildren(tabID int, key, nodeID string, saved float32, children []Node, vertical bool, skippedCell string) {
	if len(children) == 1 {
		s.renderLayoutNode(children[0], tabID, skippedCell)
		return
	}
	first, rest := children[0], children[1:]
	size := s.splitSize(tabID, key, saved, len(children))
	restKey := key + "/" + first.ID
	second := func() {
		s.renderLayoutChildren(tabID, restKey, "", 0, rest, vertical, skippedCell)
	}
	var split *ui.SplitElement
	if vertical {
		split = ui.SplitVerticalPercent(size, func() { s.renderLayoutNode(first, tabID, skippedCell) }, second)
	} else {
		split = ui.SplitPercent(size, func() { s.renderLayoutNode(first, tabID, skippedCell) }, second)
	}
	split.Style(st.Width(st.Fill), st.Height(st.Fill))
	split.Reset(float32(100) / float32(len(children)))
	if nodeID != "" {
		split.OnChange(func() { s.saveSplitSize(tabID, nodeID, size.Peek()) })
	}
}

// splitSize is the divider size of one split, kept across redraws so a
// divider the user dragged stays where they left it. Its percentage starts
// at the saved size, or evenly: one share of the room for each child.
func (s *Layout) splitSize(tabID int, key string, saved float32, children int) *ui.Signal[float32] {
	at := Key{Tab: tabID, Cell: key}
	if size := s.SplitSizes[at]; size != nil {
		return size
	}
	initial := NormalizeSize(saved)
	if initial == 0 {
		initial = float32(100) / float32(children)
	}
	size := ui.NewSignal(initial)
	s.SplitSizes[at] = size
	return size
}

// saveSplitSize writes a divider the user dragged to its split in the
// workspace layout, and saves the configuration, so the workspace opens
// with the same pane sizes next time.
func (s *Layout) saveSplitSize(tabID int, nodeID string, percent float32) {
	if tabID == 0 || nodeID == "" {
		return
	}
	t := s.TabByID(tabID)
	if t == nil {
		return
	}
	ws := WorkspaceByID(s.Workspaces.Peek(), t.Workspace)
	if ws == nil || ws.Layout == nil {
		return
	}
	if !SetSize(ws.Layout, nodeID, percent) {
		return
	}
	s.PersistConfig()
}

// Pane makes one pane of the layout: a column carrying the menu button that
// splits or closes it. It has no padding of its own, so that what it shows
// reaches its edges.
func (s *Layout) Pane(tabID int, node Node) {
	key := Key{Tab: tabID, Cell: node.ID}
	el := ui.Column().Style(pane).Label(node.Type)
	el.Children(func() {
		s.paneHeader(node, key, el)
		kind, ok := s.Kind(node.Type)
		switch {
		case node.Type == PaneNew:
			s.choosePaneBody(key)
		case ok && kind.Body != nil:
			kind.Body(s, key, el)
		case !ok:
			ui.Text("Unknown sub-window type.").Style(emptySub)
		}
	})
}

// paneHeader is a pane's bar: the tags a pane kind draws, and the menu
// button that splits or closes the pane, on the face the header has with a
// line along its top for an active tag's accent to cover, and one along its
// bottom. A pane with neither shows no bar.
func (s *Layout) paneHeader(node Node, key Key, paneEl ui.Element) {
	kind, ok := s.Kind(node.Type)
	hasMenu := key.Tab != 0 && key.Cell != ""
	hasHeader := ok && (kind.Header != nil || kind.Decorate != nil)
	if !hasHeader && !hasMenu {
		return
	}
	bar := ui.Row().Style(paneHeaderBar)
	// The top line is drawn under the tags, so the active tag's accent
	// covers it.
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, st.Palette.Border, 0)
	})
	bar.Children(func() {
		ui.Box().Style(paneHeaderLine).IgnoreInput(true)
		if ok && kind.Header != nil {
			kind.Header(s, key)
		} else {
			ui.Spacer()
		}
		if hasMenu {
			ui.Button("⋯").Style(paneMenuButton).Label(node.Type+" pane menu").
				PopoverMenuButton(func(m *ui.Menu) { s.paneMenu(m, key, node.Type) }, ui.PopoverMenuButtonOptions{Panel: st.Radius(0)})
		}
	})
	if ok && kind.Decorate != nil {
		kind.Decorate(s, key, bar, paneEl)
	}
}

// paneMenu is the context menu of a pane: split it on a side, or close it.
func (s *Layout) paneMenu(m *ui.Menu, key Key, kind string) {
	if s.FocusedPane.Peek() == key {
		m.Item("Restore").OnClick(func() { s.RestorePane(key) })
		return
	}
	m.Item("Focus").OnClick(func() { s.FocusPane(key) })
	m.Submenu("Split", func(m *ui.Menu) {
		for _, side := range []SplitDirection{SplitLeft, SplitRight, SplitUp, SplitDown} {
			side := side
			m.Item(side.Label()).OnClick(func() { s.SplitPane(key, side) })
		}
	})
	m.Item("Swap").OnClick(func() { s.SwapPane(key) })
	m.Separator()
	m.Item("Close").OnClick(func() { s.AskClosePane(key, kind) })
}

// choosePaneBody fills a freshly split pane with the kinds it can show,
// centered in its room. Choosing one turns the pane into that kind.
func (s *Layout) choosePaneBody(key Key) {
	s.paneChooser("Open a pane", "Choose what this sub-window shows.", func(kind string) {
		s.ChoosePaneType(key, kind)
	})
}

// paneChooser offers the pane kinds, centered in its room, and calls choose
// with the one the user picked.
func (s *Layout) paneChooser(title, subtitle string, choose func(kind string)) {
	ui.Column().Style(st.Grow(1), st.Width(st.Fill), st.MinHeight(0), st.Align(st.Center), st.Justify(st.Center), st.Gap(10)).Children(func() {
		ui.Text(title).Style(st.FontSize(16), st.FontWeight(st.Bold))
		ui.Text(subtitle).Style(emptySub)
		ui.Column().Style(st.Width(st.Fill), st.MaxWidth(260), st.Gap(4)).Children(func() {
			for i, kind := range s.kindOrder {
				kind := kind
				choice := ui.Button(kind.Label).Style(pickRow, st.Width(st.Fill)).Label(kind.Label)
				choice.OnClick(func() { choose(kind.Name) })
				if i == 0 {
					choice.Focus()
				}
			}
		})
	})
}

// AddTabDialog is the panel the plus opens: existing workspaces, and a field
// to create a new one from the application's input.
func (s *Layout) AddTabDialog() {
	ui.Dialog(s.AddTabOpen, func(panel ui.Element) {
		panel.Label("New tab")
		panel.Style(st.Width(580), st.MaxWidth(720), st.Radius(0))

		ui.Text("New tab").Style(dialogTitle)
		hint := s.opts.NewWorkspaceHint
		if hint == "" {
			hint = "Choose a workspace, or create one."
		}
		ui.Text(hint).Style(small)

		ui.ScrollView().Style(st.MaxHeight(240), st.Width(st.Fill)).Children(func() {
			ui.Column().Style(st.Width(st.Fill), st.Gap(2)).Children(func() {
				ui.Show(func() bool { return len(s.Workspaces.Get()) == 0 }, func() {
					ui.Text("No workspaces yet.").Style(small)
				})
				ui.For(s.Workspaces, func(w Workspace) string { return w.ID }, func(w Workspace) {
					id := w.ID
					ui.Button("").Style(pickRow).Label(s.workspaceLabel(id)).Children(func() {
						ui.Row().Style(st.Direction(st.Horizontal), st.Gap(8), st.Align(st.Center), st.Width(st.Fill)).Children(func() {
							ui.Column().Style(st.Grow(1), st.MinWidth(0.01), st.Gap(1)).Children(func() {
								ui.Text(s.workspaceLabel(id)).Style(st.FontSize(13), st.MaxLines(1))
								ui.Text(id).Style(st.FontSize(11), st.TextColor(st.Palette.TextMuted), st.MaxLines(1))
							})
							ui.Text("Open").Style(small)
						})
					}).OnClick(func() { s.AddTab(id) })
				})
			})
		})

		ui.Divider()
		ui.Text("Create a workspace").Style(st.FontSize(13), st.FontWeight(st.Bold))
		ui.Row().Style(st.Direction(st.Horizontal), st.Gap(8), st.Align(st.End), st.Width(st.Fill)).Children(func() {
			field := ui.TextInput(s.AddTabInput)
			field.Placeholder(s.opts.WorkspaceInputPlaceholder).
				OnSubmit(func() { s.CreateWorkspaceTab() })
			label := s.opts.WorkspaceInputLabel
			if label == "" {
				label = "Workspace"
			}
			field.Label(label)
			field.Style(sheetInput, st.Grow(1), st.MinWidth(0.01))
			field.Focus()
			if s.opts.PickWorkspace != nil {
				ui.Button("Browse…").OnClick(s.BrowseWorkspace)
			}
		})
		ui.Show(func() bool { return strings.TrimSpace(s.AddTabErr.Get()) != "" }, func() {
			ui.Text(s.AddTabErr).Style(errorText)
		})
		ui.Row().Style(st.Gap(8), st.Justify(st.End), st.Padding(4, 0, 0, 0)).Children(func() {
			ui.Button("Cancel").OnClick(func() { s.AddTabOpen.Set(false) })
			ui.PrimaryButton("Create workspace").OnClick(s.CreateWorkspaceTab)
		})
	})
}

// AlertDialog is a confirmation dialog with square corners: its panel takes
// the window's, over the theme's rounded dialog style.
func AlertDialog(open *ui.Signal[bool], title, message *ui.Signal[string], buttons ...ui.AlertButton) {
	def := -1
	for i, b := range buttons {
		if !b.Destructive {
			def = i
		}
	}
	c := ui.Current()
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label(title)
		panel.Style(st.MinWidth(280), st.MaxWidth(420), st.Radius(0))
		ui.Text(title).Style(st.FontWeight(st.Bold), st.FontSize(func() float32 { return c.Theme().FontSize + 2 }))
		ui.Text(message).Style(st.TextColor(st.Palette.TextMuted))
		ui.Row().Style(st.Gap(8), st.Wrap(true), st.Justify(st.End), st.Padding(8, 0, 0, 0)).Children(func() {
			for i, b := range buttons {
				var el ui.Element
				if i == def {
					el = ui.PrimaryButton(b.Label)
				} else {
					el = ui.Button(b.Label)
				}
				el.Style(st.MaxWidth(st.Fill), st.Radius(0))
				if b.Destructive {
					el.Style(st.TextColor(st.Palette.Danger))
				}
				el.OnClick(func() {
					open.Set(false)
					if b.OnClick != nil {
						b.OnClick()
					}
				})
				if i == def {
					el.Focus()
				}
			}
		})
	})
}

// CloseTabDialog confirms closing a tab; the workspace stays configured.
func (s *Layout) CloseTabDialog() {
	AlertDialog(s.CloseTabOpen, s.CloseTabTitle, s.CloseTabMessage,
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Close", Destructive: true, OnClick: s.ClosePendingTab},
	)
}

// ClosePaneDialog confirms closing one pane.
func (s *Layout) ClosePaneDialog() {
	AlertDialog(s.ClosePaneOpen, s.ClosePaneTitle, s.ClosePaneMessage,
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Close", Destructive: true, OnClick: s.ClosePendingPane},
	)
}
