package main

import (
	"slices"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/turnon/gt/pi"
)

var suggestions = []string{
	"Explain this repository",
	"Review my changes",
	"Run the tests and fix failures",
}

// closeIcon is the cross that closes a tag, as the single image view's
// tags close with: under the pointer it turns red.
var closeIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>`))

// fileTreeIcon and searchIcon are the tree pane header's tags: the file
// system tree and search and replace.
var (
	fileTreeIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/></svg>`))
	searchIcon       = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>`))
	chevronRightIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m9 18 6-6-6-6"/></svg>`))
	chevronDownIcon  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>`))
	replaceAllIcon   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 17V3"/><path d="m6 11 6 6 6-6"/><path d="M19 21H5"/></svg>`))
)

var (
	page             = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background))
	header           = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill), s.Padding(6, 10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
	tabList          = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.MinWidth(0.01), s.MinHeight(32))
	tabStyle         = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(6, 10), s.Radius(0), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text)))
	tabText          = s.Of(s.FontSize(13), s.MaxLines(1), s.MaxWidth(220))
	tabClose         = s.Of(s.FontSize(12), s.Padding(1, 4), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Transparent), s.TextColor(s.Palette.Danger)))
	paneHeaderBar    = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(26), s.Overflow(s.ClipX), s.Background(s.Palette.Surface))
	paneHeaderLine   = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(1), s.Background(s.Palette.Border), s.ZIndex(-1))
	statusRow        = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0), s.Padding(0, 10))
	editorTagList    = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Grow(1), s.MinWidth(0), s.NoShrink(false), s.Overflow(s.ScrollX))
	editorTag        = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Width(editorTagWidth), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border), s.Radius(0), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(s.Palette.Background), s.TextColor(s.Palette.Text)))
	editorTagFace    = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Grow(1), s.MinWidth(0), s.Padding(3, 8, 3, 10), s.BorderWidth(2, 0, 0, 0), s.BorderColor(s.Transparent))
	editorTagText    = s.Of(s.FontSize(12), s.MaxLines(1), s.Grow(1), s.MinWidth(0))
	editorTagDirty   = s.Of(s.FontSize(9), s.TextColor(s.Palette.Accent), s.MaxLines(1))
	editorTagClose   = s.Of(s.Padding(2, 4), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Transparent), s.TextColor(s.Palette.Danger)))
	treeTagList      = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Grow(1), s.MinWidth(0), s.NoShrink(false))
	treeTag          = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Width(32), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border), s.Radius(0), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)), s.Checked(s.Background(s.Palette.Background), s.TextColor(s.Palette.Text)))
	treeTagFace      = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Grow(1), s.MinWidth(0), s.BorderWidth(2, 0, 0, 0), s.BorderColor(s.Transparent))
	treeGroupToggle  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Width(18), s.Height(18), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
	searchToggle     = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Width(24), s.Height(24), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)), s.Checked(s.TextColor(s.Palette.Accent)))
	replaceAllButton = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Width(28), s.Height(28), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
	addTabButton     = s.Of(s.FontSize(18), s.Padding(2, 8), s.Radius(0), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)))
	pane             = s.Of(s.Direction(s.Vertical), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(s.Palette.Background))
	layoutHost       = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0))
	focusedPaneStyle = s.Of(s.Direction(s.Vertical), s.Position(s.Absolute), s.Left(focusInset), s.Right(focusInset), s.Top(focusInset), s.Bottom(focusInset), s.MinWidth(0), s.MinHeight(0), s.ZIndex(1), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.28)}))
	paneMenuButton   = s.Of(s.FontSize(12), s.Padding(1, 4), s.Radius(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.AlignSelf(s.Center))
	mainEmpty        = s.Of(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8))
	workspaceList    = s.Of(s.Grow(3), s.MinHeight(0), s.Gap(1))
	workspaceRoot    = s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.MaxLines(1))
	workspaceDir     = s.Of(s.FontSize(12), s.MaxLines(1))
	workspaceFile    = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
	emptyHead        = s.Of(s.FontSize(13), s.MaxLines(1))
	emptySub         = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
	mainColumn       = s.Of(s.Grow(1), s.MinWidth(0.01), s.Height(s.Fill), s.MinHeight(0), s.Direction(s.Vertical))
	muted            = s.TextColor(s.Palette.TextMuted)
	small            = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	body             = s.Of(s.Grow(1), s.MinHeight(0))
	welcome          = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(40, 24))
	greeting         = s.Of(s.FontSize(30), s.FontWeight(s.Bold))
	chips            = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.Center), s.Padding(16, 0, 0, 0))
	chip             = s.Of(s.Padding(9, 14), s.Radius(0), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(13), s.Hover(s.Background(s.Palette.SurfaceHover)))
	listStyle        = s.Of(s.Grow(1), s.Padding(18, 20, 8, 20), s.Gap(14))
	rowStyle         = s.Of(s.Width(s.Fill))
	columnStyle      = s.Of(s.Width(s.Fill), s.MaxWidth(760), s.Gap(6))
	userBubble       = s.Of(s.Padding(9, 13), s.Radius(0), s.Background(s.Palette.Surface), s.MaxWidth(560))
	noticeText       = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	errorText        = s.Of(s.FontSize(13), s.TextColor(s.Palette.Danger))
	thinkingBox      = s.Of(s.Padding(8, 10), s.Radius(0), s.Background(s.Palette.Surface), s.Gap(6))
	thinkingTxt      = s.Of(s.FontSize(13), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
	card             = s.Of(s.Padding(8, 10), s.Radius(0), s.Background(s.Palette.Surface), s.Gap(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	toolName         = s.Of(s.FontSize(13), s.FontWeight(s.Bold))
	outputTxt        = s.Of(s.Font("monospace"), s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.Text), s.Background(s.Palette.Background), s.Padding(8), s.Radius(0))
	editorBox        = s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Background(s.Palette.Background), s.Radius(0))
	linkButton       = s.Of(s.FontSize(12), s.Padding(2, 6), s.Radius(0))
	composerWrap     = s.Of(s.Direction(s.Horizontal), s.Justify(s.Center), s.Padding(0, 20, 8, 20))
	composerBox      = s.Of(s.Direction(s.Vertical), s.Gap(6), s.Width(s.Fill), s.MaxWidth(860), s.Padding(8, 10), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0), s.Background(s.Palette.Surface))
	composerRow      = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.End), s.Width(s.Fill))
	inputStyle       = s.Of(s.Grow(1), s.MinHeight(0), s.Radius(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Padding(4, 6), s.Focused(s.BorderColor(s.Transparent)))
	statusChip       = s.Of(s.FontSize(12), s.Padding(2, 8), s.Radius(0), s.NoShrink(true), s.TextColor(s.Palette.TextMuted), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.BorderColor(s.Palette.Border)))
	pickRow          = s.Of(s.Width(s.Fill), s.Padding(6, 8), s.Radius(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.BorderColor(s.Palette.Border)))
	menuPanel        = s.Of(s.Padding(12), s.Gap(8), s.Radius(0), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip), ui.Animate(&ui.Transition{Animation: ui.Snappy, Flip: true}), s.Enter(s.Opacity(0), s.Y(-6)), s.Exit(s.Opacity(0), s.Y(-6)))
	sheetInput       = s.Of(s.Width(s.Fill), s.Padding(7, 10), s.Radius(0), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Focused(s.BorderColor(s.Palette.Accent)))
	widgetBar        = s.Of(s.Padding(4, 20), s.Gap(2))
	dialogTitle      = s.Of(s.FontSize(18), s.FontWeight(s.Bold))
	infoText         = s.Of(s.FontSize(13), s.LineHeight(1.5))
	diffLayer        = s.Of(s.Position(s.Absolute), s.Attach(s.AnchorCenter, s.AnchorCenter), s.Width(s.Fill), s.MaxHeight(s.Fill), s.ZIndex(2), s.Direction(s.Vertical), s.Gap(8), s.Padding(10), s.Radius(0), s.Background(s.Palette.Background), s.BorderWidth(1, 0, 1, 0), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip))
	referencesLayer  = s.Of(s.Position(s.Absolute), s.Attach(s.AnchorCenter, s.AnchorCenter), s.Width(s.Fill), s.MaxHeight(s.Fill), s.ZIndex(2), s.Direction(s.Vertical), s.Gap(8), s.Padding(10, 0, 0, 0), s.Radius(0), s.Background(s.Palette.Background), s.BorderWidth(1, 0, 1, 0), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip))
	layerResizeGrip  = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(6), s.Cursor(s.CursorResizeNS), s.ZIndex(1))
	referencePane    = s.Of(s.Direction(s.Vertical), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Gap(0), s.Background(s.Palette.Background), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
	referenceList    = s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(1))
)

// The diff layer shows ten lines of its text at most, centered in its
// sub-window, and no taller than the sub-window is. A line is taken to be
// 20 DIPs high: the editor's default 13 DIP font at its default 1.5 line
// height, as the window's scale rounds it.
const (
	diffPeekLines      = 10
	diffPeekLineHeight = 20
	diffPeekHeight     = diffPeekLines * diffPeekLineHeight
	layerMinHeight     = 100
	focusInset         = 16
	focusBlur          = 4
)

// squareRadius takes the corners off every built-in control: their
// styles round by their own radius at the default theme Radius of 6, and
// follow the theme's, so 6 below that leaves none.
const squareRadius = -6

// squareCorners makes the window's controls, scrollbars, tooltips and
// popovers square-cornered.
func (a *app) squareCorners() {
	if a.cornersSet {
		return
	}
	a.cornersSet = true
	light, dark := ui.LightTheme(), ui.DarkTheme()
	for _, t := range []*ui.Theme{light, dark} {
		t.Radius = squareRadius
		t.ScrollbarStyle.Square = true
	}
	a.c.SetThemes(light, dark)
	a.c.SetTooltipStyle(s.Radius(0))
}

func (a *app) view() {
	a.c = ui.Current()
	a.squareCorners()

	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.withAgent((*pi.Agent).NewSession) })
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		a.withAgent(func(g *pi.Agent) {
			if c := a.composers[g]; c != nil {
				c.Focus()
			}
		})
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.referenceOpen.Peek() {
			a.closeReferences()
			return
		}
		a.withAgent(func(g *pi.Agent) {
			if g.Busy.Peek() {
				g.Abort()
			}
		})
	})
	ui.Shortcut(ui.Cmd, ui.KeyM, func() { a.withAgent((*pi.Agent).ShowModelPicker) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyM, func() { a.withAgent((*pi.Agent).ShowThinkingPicker) })
	ui.Shortcut(ui.Cmd, ui.KeyS, a.saveActiveEditor)
	a.watchSelectedFile()
	a.watchGitStatus()
	a.refreshGitStatus()

	ui.Column().Style(page).Children(func() {
		a.header()
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(mainColumn).Children(func() {
				ui.Dynamic(a.layoutBody)
			})
		})
		a.infoDialog()
		a.nameDialog()
		a.pickerDialog()
		a.addTabDialog()
		a.closeTabDialog()
		a.closePaneDialog()
		a.closeFileDialog()
		ui.DialogFor(a.pending, func(ask *uiAsk, panel ui.Element) {
			panel.Style(s.Radius(0))
			a.extensionDialog(ask, panel)
		})
	})

}

// header is the row of tabs, with the button that opens another.
func (a *app) header() {
	ui.Row().Style(header).Children(func() {
		ui.Dynamic(func() {
			open := a.tabs.Get()
			tabs := ui.TabsBase(a.activeTab)
			tabs.List.Style(tabList).Children(func() {
				for _, t := range open {
					t := t
					el := tabs.Tab().Style(tabStyle).Label(tabTitle(t))
					el.Children(func() {
						ui.Text(tabTitle(t)).Style(tabText).Tooltip(t.Path)
						ui.Button("×").Style(tabClose).Label("Close tab").Tooltip("Close tab").
							OnClick(func() { a.askCloseTab(t.ID) })
					})
				}
			})
		})
		ui.Spacer()
		ui.Button("+").Style(addTabButton).Label("New tab").Tooltip("New tab").OnClick(a.showAddTab)
	})
}

// layoutBody draws the active tab's sub-windows, or the welcome view when
// there is no tab yet.
func (a *app) layoutBody() {
	tabs := a.tabs.Get()
	if len(tabs) == 0 {
		if a.configured {
			ui.Column().Style(mainEmpty).Children(func() {
				ui.Text("No tabs open").Style(emptyHead)
				ui.Text("Press + to open a workspace in a tab.").Style(emptySub)
			})
			return
		}
		a.pane(0, layoutNode{ID: defaultPaneKey.cell, Type: paneConversation})
		return
	}

	i := a.activeTab.Get()
	if i < 0 || i >= len(tabs) {
		i = 0
	}
	ws := workspaceByPath(a.workspaces.Get(), tabs[i].Path)
	layout := *defaultLayout()
	if ws != nil && ws.Layout != nil {
		layout = *ws.Layout
	}
	a.renderLayout(layout, tabs[i].ID)
}

// renderLayout lays the sub-windows out as the layout tree says: a split
// divides its room between its children, and each pane takes the room its
// split gives it. tabID names the tab the panes belong to, so their
// conversations have their own agents.
func (a *app) renderLayout(root layoutNode, tabID int) {
	if !hasLayoutPanes(root) {
		a.paneChooser("No sub-windows", "Choose a sub-window to open.", func(kind string) {
			a.openPane(tabID, kind)
		})
		return
	}
	var focused layoutNode
	focusedCell := ""
	if key := a.focusedPane.Get(); key != (paneKey{}) && key.tab == tabID && key.cell != "" {
		if node, ok := findLayoutNode(root, key.cell); ok && node.isLeaf() {
			focused = node
			focusedCell = key.cell
		}
	}
	ui.Box().Style(layoutHost).Children(func() {
		if focusedCell == "" {
			a.renderLayoutNode(root, tabID, "")
			return
		}
		base := ui.Box().Style(layoutHost).IgnoreInput(true).AccessHidden(true)
		base.Blur(focusBlur)
		base.Children(func() {
			a.renderLayoutNode(root, tabID, focusedCell)
		})
		ui.Box().Style(focusedPaneStyle).Children(func() {
			a.pane(tabID, focused)
		})
	})
}

// renderLayoutNode draws one node of a layout: a pane, or a split of its
// children. skippedCell names the focused pane, whose body is drawn in the
// raised copy instead; its place stays as an empty box beneath the blur.
func (a *app) renderLayoutNode(node layoutNode, tabID int, skippedCell string) {
	if node.isLeaf() {
		if skippedCell != "" && node.ID == skippedCell {
			ui.Box().Style(pane)
			return
		}
		a.pane(tabID, node)
		return
	}
	if len(node.Children) == 0 {
		return
	}
	a.renderLayoutChildren(tabID, node.ID, node.ID, node.Size, node.Children, node.Layout == "vertical", skippedCell)
}

// renderLayoutChildren divides the room between children with mygo's
// Split, the first child against the rest: size is a percentage, and a
// split with more than two children nests another split for the rest.
// nodeID names the layout split whose divider this is, empty for the
// nested splits a layout with more than two children makes.
func (a *app) renderLayoutChildren(tabID int, key, nodeID string, saved float32, children []layoutNode, vertical bool, skippedCell string) {
	if len(children) == 1 {
		a.renderLayoutNode(children[0], tabID, skippedCell)
		return
	}
	first, rest := children[0], children[1:]
	size := a.splitSize(tabID, key, saved, len(children))
	restKey := key + "/" + first.ID
	second := func() {
		a.renderLayoutChildren(tabID, restKey, "", 0, rest, vertical, skippedCell)
	}
	var split *ui.SplitElement
	if vertical {
		split = ui.SplitVerticalPercent(size, func() { a.renderLayoutNode(first, tabID, skippedCell) }, second)
	} else {
		split = ui.SplitPercent(size, func() { a.renderLayoutNode(first, tabID, skippedCell) }, second)
	}
	split.Style(s.Width(s.Fill), s.Height(s.Fill))
	// The split draws its own 1 DIP line between the panes, and the panes
	// draw no border of their own: a border on each would double to two
	// DIPs where siblings meet. The line still shows where a drag on the
	// divider lands, and is the divider's only width.
	split.Reset(float32(100) / float32(len(children)))
	if nodeID != "" {
		split.OnChange(func() { a.saveSplitSize(tabID, nodeID, size.Peek()) })
	}
}

// splitSize is the divider size of one split, kept across redraws so a
// divider the user dragged stays where they left it. Its percentage starts
// at the saved size, or evenly: one share of the room for each child.
func (a *app) splitSize(tabID int, key string, saved float32, children int) *ui.Signal[float32] {
	if a.splitSizes == nil {
		a.splitSizes = map[paneKey]*ui.Signal[float32]{}
	}
	at := paneKey{tab: tabID, cell: key}
	if size := a.splitSizes[at]; size != nil {
		return size
	}
	initial := normalizeSplitSize(saved)
	if initial == 0 {
		initial = float32(100) / float32(children)
	}
	size := ui.NewSignal(initial)
	a.splitSizes[at] = size
	return size
}

// saveSplitSize writes a divider the user dragged to its split in the
// workspace layout, and saves the configuration, so the workspace opens
// with the same sub-window sizes next time.
func (a *app) saveSplitSize(tabID int, nodeID string, percent float32) {
	if tabID == 0 || nodeID == "" {
		return
	}
	t := a.tabByID(tabID)
	if t == nil {
		return
	}
	ws := workspaceByPath(a.workspaces.Peek(), t.Path)
	if ws == nil || ws.Layout == nil {
		return
	}
	if !setLayoutNodeSize(ws.Layout, nodeID, percent) {
		return
	}
	a.persistConfig()
}

// pane makes one sub-window of the layout: a column carrying the menu
// button that splits or closes it. It has no padding of its own, so that
// what it shows reaches its edges, as the single image view's tags and
// photo do: each body pads its content as it needs.
func (a *app) pane(tabID int, node layoutNode) {
	key := paneKey{tab: tabID, cell: node.ID}
	el := ui.Column().Style(pane).Label(node.Type)
	el.Children(func() {
		a.paneHeader(node, key, el)
		switch node.Type {
		case paneTree:
			a.treePaneBody(key)
		case paneConversation:
			a.conversationBody(key)
		case paneEditor:
			a.editorBody(key)
			a.editorDiffLayer(key)
			a.editorReferencesLayer(key)
		case paneTerminal:
			a.terminalBody(key)
		case paneNew:
			a.choosePaneBody(key)
		default:
			ui.Text("Unknown sub-window type.").Style(emptySub)
		}
	})
}

// paneHeader is a sub-window's bar: the tags of an editor pane, the status
// bar of a conversation, and the menu button that splits or closes the
// pane, on the face the header has with the line along its bottom. A pane
// with none of them shows no bar.
func (a *app) paneHeader(node layoutNode, key paneKey, paneEl ui.Element) {
	hasMenu := key.tab != 0 && key.cell != ""
	if node.Type != paneEditor && node.Type != paneConversation && node.Type != paneTree && !hasMenu {
		return
	}
	bar := ui.Row().Style(paneHeaderBar)
	bar.Children(func() {
		ui.Box().Style(paneHeaderLine).IgnoreInput(true)
		switch node.Type {
		case paneTree:
			a.treeTags(key)
		case paneEditor:
			// The tag showing takes the pane's background and covers the
			// line, so that it looks one with the file below, as a tab bar
			// does.
			a.editorTags(key)
		case paneConversation:
			a.conversationHeader(key)
		default:
			ui.Spacer()
		}
		if hasMenu {
			ui.Button("⋯").Style(paneMenuButton).Label(node.Type+" pane menu").
				PopoverMenuButton(func(m *ui.Menu) { a.paneMenu(m, key, node.Type) }, ui.PopoverMenuButtonOptions{Panel: s.Radius(0)})
		}
	})
	if node.Type == paneConversation {
		g := a.agentAt(key)
		sh := a.sheetsAt(key)
		a.modelSheet(g, bar, paneEl, sh.model, sh.query)
		a.thinkingSheet(g, bar, paneEl, sh.thinking)
		a.sessionSheet(g, bar, paneEl, sh.session)
	}
}

// treeTags is the tree pane's header: a tag for the file system tree and
// one for search and replace, each just an icon.
func (a *app) treeTags(key paneKey) {
	st := a.treeStateAt(key)
	items := []struct {
		label string
		icon  *ui.SVG
	}{
		{"File system tree", fileTreeIcon},
		{"Search and replace", searchIcon},
	}
	tabs := ui.TabsBase(st.mode)
	tabs.List.Style(treeTagList).Children(func() {
		for i, item := range items {
			i, item := i, item
			el := tabs.Tab().Style(treeTag).Label(item.label).Tooltip(item.label)
			el.Children(func() {
				ui.Row().Style(s.Of(treeTagFace, s.When(func() bool { return st.mode.Get() == i }, s.BorderColor(s.Palette.Accent)))).Children(func() {
					ui.Icon(item.icon).Style(s.Width(14), s.Height(14))
				})
			})
		}
	})
}

// conversationHeader is the status bar of a conversation pane's agent, so
// that the next turn is aimed from the top of the pane. The model,
// thinking, and session menus open below it, from the top of the
// sub-window.
func (a *app) conversationHeader(key paneKey) {
	g := a.agentAt(key)
	ui.Row().Style(statusRow).Children(func() {
		a.statusArea(g)
	})
}

// paneMenu is the context menu of a sub-window: split it on a side, or
// close it.
func (a *app) paneMenu(m *ui.Menu, key paneKey, kind string) {
	if a.focusedPane.Peek() == key {
		m.Item("Restore").OnClick(func() { a.restorePane(key) })
		return
	}
	m.Item("Focus").OnClick(func() { a.focusPane(key) })
	m.Submenu("Split", func(m *ui.Menu) {
		for _, side := range []splitDirection{splitLeft, splitRight, splitUp, splitDown} {
			side := side
			m.Item(side.label()).OnClick(func() { a.splitPane(key, side) })
		}
	})
	m.Item("Swap").OnClick(func() { a.swapPane(key) })
	m.Separator()
	m.Item("Close").OnClick(func() { a.askClosePane(key, kind) })
}

// choosePaneBody fills a freshly split pane with the kinds it can show,
// centered in its room. Choosing one turns the pane into that kind.
func (a *app) choosePaneBody(key paneKey) {
	a.paneChooser("Open a pane", "Choose what this sub-window shows.", func(kind string) {
		a.choosePaneType(key, kind)
	})
}

// paneChooser offers the pane kinds, centered in its room, and calls
// choose with the one the user picked.
func (a *app) paneChooser(title, subtitle string, choose func(kind string)) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
		ui.Text(title).Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(subtitle).Style(emptySub)
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(260), s.Gap(4)).Children(func() {
			for i, kind := range layoutPaneKinds {
				kind := kind
				choice := ui.Button(paneKindLabel(kind)).Style(pickRow, s.Width(s.Fill)).Label(paneKindLabel(kind))
				choice.OnClick(func() { choose(kind) })
				if i == 0 {
					choice.Focus()
				}
			}
		})
	})
}

// conversationBody makes one conversation sub-window. Each talks to its
// own pi agent, started in the workspace folder of the tab that shows it.
func (a *app) conversationBody(key paneKey) {
	g := a.agentAt(key)
	a.paneBody(g)
	// Starting writes signals, so it goes through the main thread after the
	// pane is made.
	if a.autoStart {
		a.c.Post(g.Start)
	}
}

// editorTagWidth is how wide a tag of an editor pane is, whatever the
// length of the file's name: the name cuts with an ellipsis.
const editorTagWidth = 150

// editorTags is the strip of open files in an editor pane's header: one
// tag per file, the chosen one sharing the pane's background and marked
// with the accent along its top, each with the cross that closes it. A
// line on a tag's right sets it apart from the tag beside it. The strip
// scrolls sideways when the tags need more room than the pane has.
// Choosing or pressing a tag makes the pane the last one viewed.
func (a *app) editorTags(key paneKey) {
	ek := a.editorKeyAt(key)
	p := a.editors.paneAt(ek)
	tabs := ui.TabsBase(p.Active)
	tabs.List.Style(editorTagList).KeepScrollbars(true).TrackScroll(p.TagScroll).
		ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 4, ThumbWidth: 4, MinLength: 24}).
		ScrollbarAxes(true, false).Children(func() {
		ui.For(p.Tabs, func(f *editorTab) string { return f.Path }, func(f *editorTab) {
			el := tabs.Tab().Style(editorTag).Label("Open " + f.Name).Tooltip(func() string {
				if f.Deleted.Get() {
					return f.Path + " (deleted from disk)"
				}
				return f.Path
			})
			el.OnPress(func(down bool) {
				if down {
					a.editors.remember(ek)
				}
			})
			el.Children(func() {
				// The accent runs along the top of the tag showing, over the
				// face both its name and its cross sit on.
				ui.Row().Style(s.Of(editorTagFace, s.When(func() bool { return p.activeTab() == f }, s.BorderColor(s.Palette.Accent)))).Children(func() {
					ui.Show(f.Modified, func() {
						ui.Text("●").Label("Unsaved changes").Style(editorTagDirty)
					})
					ui.Text(f.Name).Style(editorTagText, editorTagDeleted(f, s.Palette.Text))
					ui.Button("").Style(editorTagClose).Label("Close " + f.Name).
						Tooltip(func() string {
							if f.Modified.Get() {
								return "Close " + f.Name + " (unsaved changes)"
							}
							return "Close " + f.Name
						}).
						OnClick(func() { a.askCloseEditorFile(ek, slices.Index(p.Tabs.Peek(), f)) }).
						Children(func() {
							ui.Icon(closeIcon).Style(s.Width(10), s.Height(10))
						})
				})
			})
		})
	})
}

// editorBody shows the file the editor pane's chosen tag holds.
func (a *app) editorBody(key paneKey) {
	ek := a.editorKeyAt(key)
	p := a.editors.paneAt(ek)
	body := ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(6))
	// A press anywhere in the pane, on its path, or on its empty state makes
	// it the editor viewed last; the editor itself says so on its own presses.
	body.OnPointer(func(ui.PointerEvent) { a.editors.remember(ek) })
	body.Children(func() {
		tab := p.activeTab()
		if tab == nil {
			ui.Text("Select a file in the tree.").Style(s.Font("monospace"), s.FontSize(12), s.MaxLines(2), s.TextColor(s.Palette.TextMuted), s.Padding(6, 10))
			return
		}
		ui.Text(tab.Path).Style(s.Font("monospace"), s.FontSize(12), s.MaxLines(2), s.TextColor(s.Palette.TextMuted), s.Padding(6, 10, 0, 10), editorTagDeleted(tab, s.Palette.TextMuted))
		ui.Show(func() bool { return tab.Err.Get() != "" }, func() {
			ui.Text(tab.Err).Style(errorText, s.Padding(0, 10))
		})
		ui.Show(func() bool { return tab.Truncated.Get() }, func() {
			ui.Text("This file is larger than 512 KiB; showing a read-only copy.").Style(small, s.Padding(0, 10))
		})
		ui.Show(tab.Deleted, func() {
			ui.Text("This file was deleted from disk; saving writes it again.").Style(errorText, s.Padding(0, 10))
		})
		// The tag's mark follows the buffer's saved text, as undo can take an
		// edit back to it. Moving the caret or editing also makes the pane the
		// one viewed last, where the next file opened shows.
		used := false
		ui.Watch(func() uint64 { return tab.State.Version() }, func(_, _ uint64) {
			tab.Modified.Set(tab.State.Buffer.Modified())
			a.languageServers.syncDocument(tab)
			if used {
				a.editors.remember(ek)
			}
			used = true
		})
		ui.Dynamic(func() {
			if tab := a.editors.paneAt(ek).activeTab(); tab != nil {
				ed := editor.View(tab.State).Style(editorBox)
				// A press anywhere in the editor makes its pane the last one
				// viewed, even before the caret moves.
				ed.OnPointer(func(ui.PointerEvent) { a.editors.remember(ek) })
			}
		})
	})
}

// activeTreeRoots is the tab's workspace root, or every root when no tab
// is open.
func (a *app) activeTreeRoots() []*fileNode {
	tabs := a.tabs.Get()
	roots := a.workspaceRoots.Get()
	if len(tabs) == 0 {
		return roots
	}
	i := a.activeTab.Get()
	if i < 0 || i >= len(tabs) {
		return nil
	}
	path := tabs[i].Path
	for _, root := range roots {
		if root.Path == path {
			return []*fileNode{root}
		}
	}
	return nil
}

// activeTreeItems is the tree pane's rows: the files and folders under the
// tab's workspace root, without a row for the root itself. When no tab is
// open there is no current workspace, so every root shows.
func (a *app) activeTreeItems() []*fileNode {
	roots := a.activeTreeRoots()
	if len(roots) != 1 {
		return roots
	}
	return roots[0].children()
}

// workspaceTree is the tree pane's file tree: the active tab's workspace
// contents, its folders opening to the files inside.
func (a *app) workspaceTree() {
	roots := ui.NewMemoFunc(a.activeTreeRoots, func(x, y []*fileNode) bool {
		return slices.Equal(x, y)
	})
	items := ui.NewMemoFunc(a.activeTreeItems, func(x, y []*fileNode) bool {
		return slices.Equal(x, y)
	})
	ui.Show(func() bool { return len(roots.Get()) == 0 }, func() {
		ui.Column().Style(s.Gap(2), s.Padding(6, 10)).Children(func() {
			ui.Text("No workspaces").Style(emptyHead)
			ui.Text("Add a workspace with the + in the header").Style(emptySub)
		})
	})
	ui.Show(func() bool { return len(roots.Get()) > 0 }, func() {
		// The root has no row of its own, so its listing is read here.
		ui.Effect(func() {
			for _, root := range roots.Get() {
				a.loadDir(root)
			}
		})
		ui.Tree(items, func(n *fileNode) string { return n.Path }, func(n *fileNode) []*fileNode {
			return n.children()
		}, func(n *fileNode, r ui.TreeRow) {
			a.workspaceRow(n, r)
		}).Select(a.fileSel).Expanded(a.filesExpanded).
			RowLabel(func(n *fileNode) string { return n.Name }).
			Label("Workspaces").Style(workspaceList).
			SelectionColor(s.Palette.SurfacePressed)
	})
}

func (a *app) workspaceRow(n *fileNode, r ui.TreeRow) {
	// A folder is listed the first time it opens, off the main thread.
	ui.Effect(func() {
		if r.Expanded() {
			a.loadDir(n)
		}
	})
	switch {
	case n.Root:
		ui.Text(n.Name).Style(workspaceRoot, s.MinWidth(0.01)).Tooltip(n.Path)
	case n.Dir:
		ui.Text(n.Name).Style(workspaceDir, s.MinWidth(0.01), treeChangeColor(a, n.Path, s.Palette.Text)).Tooltip(n.Path)
	default:
		r.Element().OnPointer(func(ev ui.PointerEvent) {
			// A click on the file already chosen changes no signal, so the
			// selection watcher does not hear it. Open it here: the file may
			// have been chosen before an editor pane existed, or its tag may
			// have been closed since.
			if ev.Kind == ui.PointerPress && ev.Button == 0 && a.fileSel.Peek() == n.Path {
				a.openEditorFile(n.Path)
			}
		})
		ui.Text(n.Name).Style(workspaceFile, s.MinWidth(0.01), treeChangeColor(a, n.Path, s.Palette.TextMuted)).Tooltip(n.Path)
	}
}

// treeChangeColor colors a tree row whose file, or folder with files inside,
// differs from HEAD: green for what HEAD does not have, amber for what it
// changed, red for what it lost, and none for a row without changes.
func treeChangeColor(a *app, path string, none s.Color) s.Attr {
	return s.TextColor(func() s.Color {
		if c := a.changeAt(path); c != changeClean {
			return changeColor(c)
		}
		return none
	})
}

func changeColor(c fileChange) s.Color {
	switch c {
	case changeAdded, changeUntracked:
		return s.Palette.Success
	case changeDeleted, changeConflicted:
		return s.Palette.Danger
	case changeRenamed:
		return s.Palette.Accent
	default:
		return s.Palette.Warning
	}
}

// editorTagDeleted marks a file deleted from disk: its name red and struck
// through, as editors show a file that is gone, and none its color while
// it is there.
func editorTagDeleted(f *editorTab, none s.Color) s.Attr {
	return s.Of(
		s.TextColor(func() s.Color {
			if f.Deleted.Get() {
				return s.Palette.Danger
			}
			return none
		}),
		s.Strikethrough(func() bool { return f.Deleted.Get() }),
		s.DecorationColor(s.Palette.Danger),
		s.DecorationThickness(1.5),
	)
}

func (a *app) body(g *pi.Agent) {
	ui.Column().Style(body).Children(func() {
		ui.Show(func() bool { return len(g.Entries.Get()) == 0 }, func() { a.welcome(g) }, func() { a.conversation(g) })
	})
}

func (a *app) welcome(g *pi.Agent) {
	ui.Column().Style(welcome).Children(func() {
		ui.Text("How can I help?").Style(greeting)
		ui.Text("gt is a window for pi's agent. Ask below, or start with one of these.").Style(muted)
		ui.Row().Style(chips).Children(func() {
			for _, q := range suggestions {
				q := q
				ui.Button(q).Style(chip).OnClick(func() {
					g.Input.Set(q)
					if c := a.composers[g]; c != nil {
						c.Focus()
					}
				})
			}
		})
		ui.Text("⌘K focuses the composer · /help lists commands").Style(small)
	})
}

func (a *app) conversation(g *pi.Agent) {
	list := ui.List(g.Entries, func(e *pi.Entry) int { return e.ID }, func(e *pi.Entry, _ ui.ListRow) {
		a.entryRow(g, e)
	}).Style(listStyle).RowStyle(rowStyle).FollowEnd().Label("Conversation")
	a.lists[g] = list
	g.ScrollToEnd = list.ScrollToEnd
	list.ScrollToEnd()
}

func (a *app) entryRow(g *pi.Agent, e *pi.Entry) {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Column().Style(columnStyle).Children(func() {
			switch e.Kind {
			case pi.EntryUser:
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
					ui.Text(e.Text).Selectable().Style(userBubble)
				})

			case pi.EntryAssistant:
				markdown.Stream(e.Text, e.Done, &a.md)

			case pi.EntryThinking:
				a.thinkingRow(g, e)

			case pi.EntryTool:
				a.toolRow(g, e, "⚙")

			case pi.EntryCommand:
				a.toolRow(g, e, "$")

			case pi.EntryError:
				ui.Text(e.Text).Selectable().Style(errorText)

			default:
				ui.Text(e.Text).Selectable().Style(noticeText)
			}
		})
	})
}

func (a *app) thinkingRow(g *pi.Agent, e *pi.Entry) {
	ui.Column().Style(thinkingBox).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if e.Done.Get() {
					return "Thinking"
				}
				return "Thinking…"
			}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			ui.Button(func() string {
				if e.Expanded.Get() {
					return "Hide"
				}
				return "Show"
			}).Style(linkButton).OnClick(func() { e.Expanded.Set(!e.Expanded.Get()) })
		})
		ui.Show(e.Expanded, func() {
			ui.ScrollView().Style(s.MaxHeight(280), s.Width(s.Fill)).Children(func() {
				ui.Text(e.Text).Selectable().Style(thinkingTxt)
			})
		})
	})
}

func (a *app) toolRow(g *pi.Agent, e *pi.Entry, icon string) {
	ui.Column().Style(card).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if e.Failed.Get() {
					return "✗"
				}
				if e.Done.Get() {
					return "✓"
				}
				return icon
			}).Style(s.FontSize(13), s.TextColor(s.Palette.Accent))

			ui.Text(e.Name).Style(toolName)

			if e.Args != "" {
				ui.Text(e.Args).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0.01))
			} else {
				ui.Spacer()
			}

			ui.Text(e.Status).Style(small)

			ui.Show(func() bool { return strings.TrimSpace(e.Text.Get()) != "" }, func() {
				ui.Button(func() string {
					if e.Expanded.Get() {
						return "Hide output"
					}
					return "Output"
				}).Style(linkButton).OnClick(func() { e.Expanded.Set(!e.Expanded.Get()) })
			})
		})
		ui.Show(e.Expanded, func() {
			ui.ScrollView().Style(s.MaxHeight(360), s.Width(s.Fill)).Children(func() {
				ui.Text(e.Text).Selectable().Style(outputTxt)
			})
		})
	})
}

func (a *app) widgetArea(g *pi.Agent) {
	ui.Show(func() bool { return len(g.Widgets.Get()) > 0 }, func() {
		ui.Column().Style(widgetBar).Children(func() {
			ui.Text(func() string { return strings.Join(g.Widgets.Get(), "\n") }).Style(small)
		})
	})
}

func (a *app) composerArea(g *pi.Agent) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(composerWrap).Children(func() {
			ui.Column().Style(composerBox).Children(func() {
				ui.Row().Style(composerRow).Children(func() {
					area := ui.TextArea(g.Input).
						Placeholder("Message gt…  (/help for commands)").
						Lines(1, 8).
						OnSubmit(g.Submit)
					area.Style(inputStyle)
					area.Label("Message")
					area.Focus()
					a.composers[g] = area

					ui.Show(g.Busy, func() {
						ui.Button("Stop").Tooltip("Abort the running turn").OnClick(g.Abort)
					})
					ui.PrimaryButton("Send").
						Disabled(func() bool { return strings.TrimSpace(g.Input.Get()) == "" }).
						OnClick(g.Submit)
				})
			})
		})
	})
}

// paneBody draws the conversation: the transcript, the widgets, and the
// composer of this pane's agent. Its status bar is in the pane's header.
func (a *app) paneBody(g *pi.Agent) {
	a.body(g)
	a.widgetArea(g)
	a.composerArea(g)
}

// modelSelector is the status bar's model button: it raises the model
// menu below the header.
func (a *app) modelSelector(g *pi.Agent) {
	ui.Button(g.ModelLabel).Style(statusChip).Label("Model").Tooltip("Switch model (⌘M)").OnClick(g.ShowModelSheet)
}

// thinkingSelector is the status bar's thinking button: it raises the
// thinking menu below the header.
func (a *app) thinkingSelector(g *pi.Agent) {
	ui.Button(func() string {
		if t := g.Thinking.Get(); t != "" {
			return "thinking: " + t
		}
		return "thinking"
	}).Style(statusChip).Label("Thinking").Tooltip("Thinking level (⌘⇧M)").OnClick(g.ShowThinkingSheet)
}

// sessionSelector is the status bar's session button: it names the session
// in use and raises the session menu below the header.
func (a *app) sessionSelector(g *pi.Agent) {
	ui.Button(func() string { return g.CurrentSessionTitle() }).
		Style(statusChip, s.MaxWidth(280)).
		Label("Session").
		Tooltip("Switch session").
		OnClick(g.ShowSessionSheet)
}

// statusArea fills a conversation pane's header: the status bar of its
// agent, moved to the top of the sub-window so a turn is aimed there. The
// agent's state takes the room left, and the stats keep their room.
func (a *app) statusArea(g *pi.Agent) {
	// Model and thinking lead the status bar, so a turn can be aimed
	// without reaching back into the composer; the session follows, with
	// its first prompt as its name.
	a.modelSelector(g)
	a.thinkingSelector(g)
	a.sessionSelector(g)
	ui.Text(func() string {
		var parts []string
		if !g.Connected.Get() && a.autoStart {
			parts = append(parts, "offline")
		}
		if g.Busy.Get() {
			parts = append(parts, "working…")
		}
		if q := g.QueueLine.Get(); q != "" {
			parts = append(parts, q)
		}
		if st := g.Statuses.Get(); len(st) > 0 {
			keys := make([]string, 0, len(st))
			for k := range st {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				parts = append(parts, k+": "+st[k])
			}
		}
		return strings.Join(parts, " · ")
	}).Style(small, s.Grow(1), s.MinWidth(0.01), s.MaxLines(1))
	ui.Show(func() bool { return g.Fatal.Get() != "" }, func() {
		ui.Text(g.Fatal).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.NoShrink(true), s.MaxLines(1))
	})
	ui.Text(func() string { return g.Stats.Get().Line() }).Style(small, s.NoShrink(true))
}

// sheetItem is one choice in a menu: its main label, some detail on the
// right, whether it is the current one, and what choosing it does.
type sheetItem struct {
	key     string
	label   string
	detail  string
	current bool
	choose  func()
}

// menuWidth is how wide a conversation header's menu is: as wide as the
// sub-window lets it be, so a session's name and detail fit, and never past
// the sub-window's edges.
func menuWidth(pane ui.Element) float32 {
	if w := pane.LayoutBounds().W; w > 0 {
		return max(w-22, 0)
	}
	return 360
}

// menuRoom is the height a conversation header's menu has: from the header
// down to the sub-window's bottom, less a margin, and never too short to
// show anything.
func menuRoom(pane, header ui.Element) float32 {
	pr, hr := pane.LayoutBounds(), header.LayoutBounds()
	if pr.H <= 0 || hr.H <= 0 {
		return 360
	}
	return max(pr.Y+pr.H-(hr.Y+hr.H)-12, 96)
}

// paneMenuPanel raises one of a conversation header's menus below the
// header: the panel opens from the top of the sub-window, and no wider or
// taller than the sub-window lets it be. A nil query leaves the filter out;
// given one, a field over the list filters it by name.
func (a *app) paneMenuPanel(anchor, pane ui.Element, open *ui.Signal[bool], query *ui.Signal[string], title, placeholder, filterLabel string, items func() []sheetItem) {
	ui.Popover(anchor, open, func(panel ui.Element) {
		room := menuRoom(pane, anchor)
		panel.Label(title)
		panel.Style(menuPanel, s.Width(menuWidth(pane)), s.MaxHeight(room))

		ui.Text(title).Style(dialogTitle)
		listHeight := room - 96
		if query != nil {
			filter := ui.TextInput(query).Placeholder(placeholder)
			filter.Style(sheetInput)
			filter.Label(filterLabel)
			filter.Focus()
			listHeight = room - 130
		}

		matches := ui.NewMemoFunc(func() []sheetItem {
			list := items()
			if query == nil {
				return list
			}
			return filterSheetItems(list, query.Get())
		}, func(x, y []sheetItem) bool {
			return slices.EqualFunc(x, y, func(p, q sheetItem) bool { return p.key == q.key })
		})
		if query != nil {
			ui.Show(func() bool { return len(matches.Get()) == 0 }, func() {
				ui.Text("No matches.").Style(small)
			})
		}
		ui.ScrollView().Style(s.MaxHeight(max(listHeight, 80)), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.For(matches, func(it sheetItem) string { return it.key }, func(it sheetItem) {
					choiceRow(open, it)
				})
			})
		})
		hint := "Esc to close"
		if query != nil {
			hint = "Type to filter · " + hint
		}
		ui.Text(hint).Style(small)
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4})
}

// choiceRow is one choice in a menu, marked when it is the current one.
func choiceRow(open *ui.Signal[bool], it sheetItem) {
	ui.Button("").Style(pickRow).Label(it.label).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Text(func() string {
				if it.current {
					return "✓"
				}
				return ""
			}).Style(s.Width(14), s.FontSize(12), s.TextColor(s.Palette.Accent))
			ui.Text(it.label).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0.01), s.MaxLines(2))
			if it.detail != "" {
				ui.Text(it.detail).Style(small, s.NoShrink(true))
			}
		})
	}).OnClick(func() {
		open.Set(false)
		if it.choose != nil {
			it.choose()
		}
	})
}

// filterSheetItems returns the items matching query by label, key or
// detail, all of them when the query is blank.
func filterSheetItems(items []sheetItem, query string) []sheetItem {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return items
	}
	matches := make([]sheetItem, 0, len(items))
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.label), q) ||
			strings.Contains(strings.ToLower(it.key), q) ||
			strings.Contains(strings.ToLower(it.detail), q) {
			matches = append(matches, it)
		}
	}
	return matches
}

// modelSheet raises the model menu below a conversation pane's header,
// with the models models.json declares first.
func (a *app) modelSheet(g *pi.Agent, anchor, pane ui.Element, open *ui.Signal[bool], query *ui.Signal[string]) {
	a.paneMenuPanel(anchor, pane, open, query, "Switch model", "Filter models…", "Filter models", func() []sheetItem {
		models := g.Models.Get()
		current := g.ModelKey.Get()
		items := make([]sheetItem, 0, len(models))
		for _, mi := range models {
			mi := mi
			items = append(items, sheetItem{
				key:     mi.Key(),
				label:   pi.ModelName(mi),
				detail:  pi.ModelDetail(mi),
				current: mi.Key() == current,
				choose:  func() { g.ApplyModel(mi.Provider, mi.ID) },
			})
		}
		return items
	})
}

// thinkingSheet raises the thinking-level menu below a conversation pane's
// header for the current model: the levels are few, so it has no filter.
func (a *app) thinkingSheet(g *pi.Agent, anchor, pane ui.Element, open *ui.Signal[bool]) {
	a.paneMenuPanel(anchor, pane, open, nil, "Thinking level", "", "", func() []sheetItem {
		levels := g.ThinkingLevels.Get()
		current := g.Thinking.Get()
		items := make([]sheetItem, 0, len(levels))
		for _, level := range levels {
			level := level
			items = append(items, sheetItem{
				key:     level,
				label:   level,
				current: level == current,
				choose:  func() { g.SetThinking(level) },
			})
		}
		return items
	})
}

// sessionSheet raises the session menu below a conversation pane's header:
// this project's saved sessions, newest first, with the one in use marked,
// and a row to start another.
func (a *app) sessionSheet(g *pi.Agent, anchor, pane ui.Element, open *ui.Signal[bool]) {
	a.paneMenuPanel(anchor, pane, open, nil, "Switch session", "", "", func() []sheetItem {
		list := g.Sessions.Get()
		id, path := g.SessionID.Get(), g.SessionPath.Get()
		items := make([]sheetItem, 0, len(list)+1)
		items = append(items, sheetItem{
			key:    "\x00new",
			label:  "New session",
			detail: "⌘N",
			choose: g.NewSession,
		})
		for _, s := range list {
			s := s
			key := s.ID
			if key == "" {
				key = s.Path
			}
			items = append(items, sheetItem{
				key:     key,
				label:   pi.SessionTitle(s),
				detail:  pi.SessionMeta(s),
				current: id != "" && s.ID == id || path != "" && s.Path == path,
				choose:  func() { g.SwitchSession(s) },
			})
		}
		return items
	})
}

// addTabDialog is the panel the plus opens: existing workspaces, and a
// field to make a new one from a folder.
func (a *app) addTabDialog() {
	ui.Dialog(a.addTabOpen, func(panel ui.Element) {
		panel.Label("New tab")
		panel.Style(s.Width(580), s.MaxWidth(720), s.Radius(0))

		ui.Text("New tab").Style(dialogTitle)
		ui.Text("Choose a workspace, or create one from a folder.").Style(small)

		ui.ScrollView().Style(s.MaxHeight(240), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Show(func() bool { return len(a.workspaces.Get()) == 0 }, func() {
					ui.Text("No workspaces yet.").Style(small)
				})
				ui.For(a.workspaces, func(w workspace) string { return w.Path }, func(w workspace) {
					path := w.Path
					ui.Button("").Style(pickRow).Label(workspaceLabel(path)).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0.01), s.Gap(1)).Children(func() {
								ui.Text(workspaceLabel(path)).Style(s.FontSize(13), s.MaxLines(1))
								ui.Text(path).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
							})
							ui.Text("Open").Style(small)
						})
					}).OnClick(func() { a.addTabForPath(path) })
				})
			})
		})

		ui.Divider()
		ui.Text("Create a workspace").Style(s.FontSize(13), s.FontWeight(s.Bold))
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.End), s.Width(s.Fill)).Children(func() {
			field := ui.TextInput(a.addTabPath)
			field.Placeholder("/path/to/folder").
				OnSubmit(func() { a.createWorkspaceTab() })
			field.Label("Workspace folder")
			field.Style(sheetInput, s.Grow(1), s.MinWidth(0.01))
			field.Focus()
			ui.Button("Browse…").OnClick(a.browseWorkspace)
		})
		ui.Show(func() bool { return strings.TrimSpace(a.addTabErr.Get()) != "" }, func() {
			ui.Text(a.addTabErr).Style(errorText)
		})
		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Padding(4, 0, 0, 0)).Children(func() {
			ui.Button("Cancel").OnClick(func() { a.addTabOpen.Set(false) })
			ui.PrimaryButton("Create workspace").OnClick(a.createWorkspaceTab)
		})
	})
}

// closeTabDialog confirms closing a tab; the workspace stays configured.
// alertDialog is AlertDialog with square corners: its panel takes the
// app's, over the theme's rounded dialog style.
func (a *app) alertDialog(open *ui.Signal[bool], title, message *ui.Signal[string], buttons ...ui.AlertButton) {
	def := -1
	for i, b := range buttons {
		if !b.Destructive {
			def = i
		}
	}
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label(title)
		panel.Style(s.MinWidth(280), s.MaxWidth(420), s.Radius(0))
		ui.Text(title).Style(s.FontWeight(s.Bold), s.FontSize(ui.Current().Theme().FontSize+2))
		ui.Text(message).Style(s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End), s.Padding(8, 0, 0, 0)).Children(func() {
			for i, b := range buttons {
				var el ui.Element
				if i == def {
					el = ui.PrimaryButton(b.Label)
				} else {
					el = ui.Button(b.Label)
				}
				el.Style(s.MaxWidth(s.Fill), s.Radius(0))
				if b.Destructive {
					el.Style(s.TextColor(s.Palette.Danger))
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

func (a *app) closeTabDialog() {
	a.alertDialog(a.closeTabOpen, a.closeTabTitle, a.closeTabMessage,
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Close", Destructive: true, OnClick: a.closePendingTab},
	)
}

// closePaneDialog confirms closing one sub-window; a conversation's agent
// stops with it.
func (a *app) closePaneDialog() {
	a.alertDialog(a.closePaneOpen, a.closePaneTitle, a.closePaneMessage,
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Close", Destructive: true, OnClick: a.closePendingPane},
	)
}

// closeFileDialog confirms closing a file tag with unsaved changes.
func (a *app) closeFileDialog() {
	a.alertDialog(a.closeFileOpen, a.closeFileTitle, a.closeFileMessage,
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Discard", Destructive: true, OnClick: a.discardPendingEditorFile},
		ui.AlertButton{Label: "Save", OnClick: a.savePendingEditorFile},
	)
}

// editorDiffLayer shows a file's changes against HEAD over the editor
// sub-window whose gutter raised them: a layer as wide as the sub-window,
// centered in it, as high as ten lines at most and never taller than the
// sub-window, its diff unified and every unchanged line shown. The keyboard
// goes to the layer, so that the editor it covers takes no keys while it
// shows, and Escape closes it, as does the pane showing another file.
func (a *app) editorDiffLayer(key paneKey) {
	ek := a.editorKeyAt(key)
	// The layer shows the file that raised it: the pane showing another file,
	// as a tag or the tree chose, closes it.
	shown := func() bool {
		return a.diffOpen.Get() && a.diffKey == ek && a.editors.paneAt(ek).activeTab() == a.diffTab
	}
	ui.Watch(shown, func(on, _ bool) {
		if on || !a.diffOpen.Peek() {
			return
		}
		// Another file shows where the diff was: it goes.
		if a.diffKey == ek && a.editors.paneAt(ek).activeTab() != a.diffTab {
			a.diffOpen.Set(false)
		}
	})
	ui.Show(shown, func() {
		panel := ui.Column().Style(diffLayer, s.Height(a.diffHeight)).Label("Changes against HEAD")
		panel.OnShortcut(0, ui.KeyEscape, func() { a.diffOpen.Set(false) })
		panel.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("HEAD → working tree").Style(small)
				ui.Spacer()
				ui.Button("×").Style(tabClose).Label("Close diff").Tooltip("Close diff").
					OnClick(func() { a.diffOpen.Set(false) })
			})
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Background(s.Palette.Surface)).Children(func() {
				if a.diffState != nil {
					editor.DiffView(a.diffState).Style(s.Width(s.Fill), s.Height(s.Fill))
				}
			})
			a.layerResizeHandle(a.diffHeight, "Resize diff")
		})
		panel.Focusable().Focus()
	})
}

// layerResizeHandle adds the strip along a layer's bottom border that resizes
// it as the pointer drags. The layer is centered in its sub-window, so both
// edges move: the height changes by twice the pointer's travel along the
// vertical axis, keeping the bottom border under the pointer.
func (a *app) layerResizeHandle(height *ui.Signal[float32], label string) {
	var fromY, fromH float32
	var dragging bool
	ui.Box().Style(layerResizeGrip).Label(label).OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 && (ev.Kind == ui.PointerPress || ev.Kind == ui.PointerMove) {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			dragging = true
			fromY, fromH = ev.Window.Y, height.Peek()
		case ui.PointerMove:
			if !dragging {
				return
			}
			h := fromH + 2*(ev.Window.Y-fromY)
			if maxH := ui.Current().Size().Get().Height; maxH > layerMinHeight {
				h = min(h, maxH)
			}
			height.Set(max(h, layerMinHeight))
		case ui.PointerRelease, ui.PointerCancel:
			dragging = false
		}
	})
}

func (a *app) infoDialog() {
	ui.Dialog(a.infoOpen, func(panel ui.Element) {
		panel.Label(a.infoTitle.Peek())
		panel.Style(s.Width(620), s.MaxWidth(720), s.Radius(0))
		ui.Text(a.infoTitle).Style(dialogTitle)
		ui.ScrollView().Style(s.MaxHeight(420), s.Width(s.Fill)).Children(func() {
			ui.Text(a.infoBody).Selectable().Style(infoText)
		})
		ui.Row().Style(s.Justify(s.End), s.Padding(4, 0, 0, 0)).Children(func() {
			ui.PrimaryButton("Close").OnClick(func() { a.infoOpen.Set(false) })
		})
	})
}

// pickerDialog is the chooser that /model, /thinking and the ⌘M and ⌘⇧M
// shortcuts open: a scrollable list of choices, the current one marked.
func (a *app) pickerDialog() {
	ui.Dialog(a.pickOpen, func(panel ui.Element) {
		panel.Label(a.pickTitle.Peek())
		panel.Style(s.Width(560), s.MaxWidth(680), s.Radius(0))
		ui.Text(a.pickTitle).Style(dialogTitle)
		ui.ScrollView().Style(s.MaxHeight(420), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.For(a.pickItems, func(it pi.PickItem) string { return it.Key }, func(it pi.PickItem) {
					ui.Button("").Style(pickRow).Label(it.Label).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
							ui.Text(func() string {
								if it.Current {
									return "✓"
								}
								return ""
							}).Style(s.Width(14), s.FontSize(12), s.TextColor(s.Palette.Accent))
							ui.Text(it.Label).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0.01), s.MaxLines(1))
							if it.Detail != "" {
								ui.Text(it.Detail).Style(small)
							}
						})
					}).OnClick(func() {
						a.pickOpen.Set(false)
						if it.Choose != nil {
							it.Choose()
						}
					})
				})
			})
		})
		ui.Row().Style(s.Justify(s.End), s.Padding(4, 0, 0, 0)).Children(func() {
			ui.Button("Close").OnClick(func() { a.pickOpen.Set(false) })
		})
	})
}

// renameSession gives the active conversation's session a display name.
func (a *app) renameSession() {
	a.withAgent(func(g *pi.Agent) { g.SetName(strings.TrimSpace(a.nameDraft.Peek())) })
}

func (a *app) nameDialog() {
	ui.Dialog(a.nameOpen, func(panel ui.Element) {
		panel.Label("Rename session")
		panel.Style(s.Radius(0))
		ui.Text("Rename session").Style(dialogTitle)
		name := ui.TextInput(a.nameDraft).Placeholder("A short name").
			OnSubmit(func() { a.renameSession() })
		name.Label("Session name")
		name.Focus()
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("Cancel").OnClick(func() { a.nameOpen.Set(false) })
			ui.PrimaryButton("Save").OnClick(a.renameSession)
		})
	})
}
