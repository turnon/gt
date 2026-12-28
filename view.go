package main

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/turnon/gt/layout"
	"github.com/turnon/gt/pi"

	"github.com/turnon/gt/git"
)

// closeIcon is the cross that closes a tag, as the single image view's
// tags close with: under the pointer it turns red.
var closeIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>`))

// plusIcon is the session selector's plus, centered by its square button.
var plusIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 5v14"/><path d="M5 12h14"/></svg>`))

// fileTreeIcon, fileListIcon and searchIcon are the tree pane header's
// tags: the file system tree, the file list by name, and search and replace.
var (
	fileTreeIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 10a1 1 0 0 0 1-1V6a1 1 0 0 0-1-1h-2.5a1 1 0 0 1-.8-.4l-.9-1.2A1 1 0 0 0 15 3h-2a1 1 0 0 0-1 1v5a1 1 0 0 0 1 1Z"/><path d="M20 21a1 1 0 0 0 1-1v-3a1 1 0 0 0-1-1h-2.9a1 1 0 0 1-.88-.55l-.42-.85a1 1 0 0 0-.92-.6H13a1 1 0 0 0-1 1v5a1 1 0 0 0 1 1Z"/><path d="M3 5a2 2 0 0 0 2 2h3"/><path d="M3 3v13a2 2 0 0 0 2 2h3"/></svg>`))
	fileListIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12h.01"/><path d="M3 18h.01"/><path d="M3 6h.01"/><path d="M8 12h13"/><path d="M8 18h13"/><path d="M8 6h13"/></svg>`))
	searchIcon       = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>`))
	chevronRightIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m9 18 6-6-6-6"/></svg>`))
	chevronDownIcon  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>`))
	chevronUpIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m18 15-6-6-6 6"/></svg>`))
	replaceAllIcon   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 17V3"/><path d="m6 11 6 6 6-6"/><path d="M19 21H5"/></svg>`))
)

var (
	page                 = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background))
	tabClose             = s.Of(s.FontSize(12), s.Padding(1, 4), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Transparent), s.TextColor(s.Palette.Danger)))
	statusRow            = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0), s.Padding(0, 10))
	editorTagList        = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Grow(1), s.MinWidth(0), s.NoShrink(false), s.Overflow(s.ScrollX))
	editorTag            = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border), s.Radius(0), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(s.Palette.Background), s.TextColor(s.Palette.Text)))
	editorTagFace        = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Grow(1), s.MinWidth(0), s.Padding(1, 6, 4, 10), s.BorderWidth(2, 0, 0, 0), s.BorderColor(s.Transparent))
	editorTagText        = s.Of(s.FontSize(12), s.MaxLines(1), s.Grow(1), s.MinWidth(0))
	editorTagDirty       = s.Of(s.FontSize(9), s.TextColor(s.Palette.Accent), s.MaxLines(1))
	editorTagClose       = s.Of(s.Padding(3, 4, 1), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Transparent), s.TextColor(s.Palette.Danger)))
	treeTagList          = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Grow(1), s.MinWidth(0), s.NoShrink(false))
	treeTag              = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Width(32), s.NoShrink(true), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border), s.Radius(0), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)), s.Checked(s.Background(s.Palette.Background), s.TextColor(s.Palette.Text)))
	treeTagFace          = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Grow(1), s.MinWidth(0), s.BorderWidth(2, 0, 0, 0), s.BorderColor(s.Transparent))
	sessionAddButton     = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.AlignSelf(s.Center), s.Width(26), s.Height(26), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Transparent), s.TextColor(s.Palette.Accent)), s.Focused(s.BorderColor(s.Palette.Border)))
	sessionTagList       = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.MinWidth(0), s.NoShrink(false), s.Overflow(s.ScrollX))
	sessionTagBar        = s.Of(s.Width(1), s.Height(s.Fill), s.NoShrink(true), s.Background(s.Palette.Border))
	sessionTag           = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.NoShrink(true), s.MaxWidth(240), s.Padding(0), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border), s.Radius(0), s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)))
	sessionTagFace       = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Grow(1), s.MinWidth(0), s.Padding(1, 6, 4, 10), s.BorderWidth(2, 0, 0, 0), s.BorderColor(s.Transparent))
	sessionTagDot        = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true), s.Background(s.Palette.TextMuted), s.Margin(0, 3, 0, 0), s.Translate(0, 2))
	sessionTagText       = s.Of(s.FontSize(12), s.MaxLines(1), s.Grow(1), s.MinWidth(0))
	treeGroupToggle      = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Width(18), s.Height(18), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
	searchToggle         = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Width(24), s.Height(24), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)), s.Checked(s.TextColor(s.Palette.Accent)))
	replaceAllButton     = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Width(28), s.Height(28), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
	mainEmpty            = s.Of(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8))
	workspaceList        = s.Of(s.Grow(3), s.MinHeight(0), s.Gap(1))
	workspaceRoot        = s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.MaxLines(1))
	workspaceDir         = s.Of(s.FontSize(12), s.MaxLines(1))
	workspaceFile        = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
	treeRenameInput      = s.Of(s.FontSize(12), s.Grow(1), s.MinWidth(0.01), s.Padding(1, 4), s.Radius(0), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent))
	emptyHead            = s.Of(s.FontSize(13), s.MaxLines(1))
	emptySub             = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
	mainColumn           = s.Of(s.Grow(1), s.MinWidth(0.01), s.Height(s.Fill), s.MinHeight(0), s.Direction(s.Vertical))
	muted                = s.TextColor(s.Palette.TextMuted)
	small                = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	body                 = s.Of(s.Grow(1), s.MinHeight(0))
	listStyle            = s.Of(s.Grow(1), s.Padding(18, 20, 8, 20), s.Gap(14))
	rowStyle             = s.Of(s.Width(s.Fill))
	columnStyle          = s.Of(s.Width(s.Fill), s.MaxWidth(760), s.Gap(6))
	conversationBox      = s.Of(s.Radius(0), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Gap(8))
	userBubble           = s.Of(s.Width(s.Fill), s.Padding(9, 13), s.Radius(0), s.Background(s.Palette.Surface))
	noticeText           = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	errorText            = s.Of(s.FontSize(13), s.TextColor(s.Palette.Danger))
	thinkingBox          = s.Of(s.Radius(0), s.Gap(6))
	thinkingTxt          = s.Of(s.FontSize(13), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
	card                 = s.Of(s.Radius(0), s.Gap(6))
	responseInBox        = s.Of(s.Width(s.Fill), s.Padding(0, 12))
	thinkToolBox         = s.Of(s.Width(s.Fill), s.Radius(0), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Gap(0))
	thinkToolContent     = s.Of(s.Width(s.Fill), s.Padding(8, 0), s.Gap(6))
	thinkToolMessage     = s.Of(s.Width(s.Fill), s.Padding(0, 20))
	thinkToolLine        = s.Of(s.Width(s.Fill), s.Height(18), s.Align(s.Center))
	thinkToolDivider     = s.Of(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Background(s.Palette.Border))
	thinkToolDividerWrap = s.Of(s.Width(s.Fill), s.Padding(0, 12))
	thinkToolFoldBar     = s.Of(s.Width(s.Fill), s.Height(16), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Transparent), s.TextColor(s.Palette.Text)))
	toolName             = s.Of(s.FontSize(13), s.FontWeight(s.Bold))
	outputTxt            = s.Of(s.Font("monospace"), s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.Text), s.Background(s.Palette.Background), s.Padding(8), s.Radius(0))
	commandTxt           = s.Of(s.Font("monospace"), s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.Text), s.Background(s.Palette.Surface), s.Padding(8), s.Radius(0))
	editorBox            = s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Background(s.Palette.Background), s.Radius(0))
	entryToggle          = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Width(18), s.Height(18), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
	composerWrap         = s.Of(s.Direction(s.Horizontal), s.Justify(s.Center), s.Padding(0, 20, 8, 20))
	composerBox          = s.Of(s.Direction(s.Vertical), s.Gap(6), s.Width(s.Fill), s.MaxWidth(860), s.Padding(8, 10), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(0), s.Background(s.Palette.Surface))
	composerRow          = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.End), s.Width(s.Fill))
	composerFooter       = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Width(s.Fill), s.MinWidth(0), s.Padding(4, 10, 0, 2))
	inputStyle           = s.Of(s.Grow(1), s.MinHeight(0), s.Radius(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Padding(4, 6), s.Focused(s.BorderColor(s.Transparent)))
	statusChip           = s.Of(s.FontSize(12), s.Padding(2, 8), s.Radius(0), s.NoShrink(true), s.TextColor(s.Palette.TextMuted), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.BorderColor(s.Palette.Border)))
	statsChip            = s.Of(statusChip, s.Underline(false), s.Hover(s.Background(s.Palette.SurfaceHover), s.Underline(false)))
	promptForkSwitch     = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	pickRow              = s.Of(s.Width(s.Fill), s.Padding(6, 8), s.Radius(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.BorderColor(s.Palette.Border)))
	menuPanel            = s.Of(s.Padding(12), s.Gap(8), s.Radius(0), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip), ui.Animate(&ui.Transition{Animation: ui.Snappy, Flip: true}), s.Enter(s.Opacity(0), s.Y(-6)), s.Exit(s.Opacity(0), s.Y(-6)))
	sheetInput           = s.Of(s.Width(s.Fill), s.Padding(7, 10), s.Radius(0), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Focused(s.BorderColor(s.Palette.Accent)))
	widgetBar            = s.Of(s.Padding(4, 20), s.Gap(2))
	dialogTitle          = s.Of(s.FontSize(18), s.FontWeight(s.Bold))
	infoText             = s.Of(s.FontSize(13), s.LineHeight(1.5))
	diffLayer            = s.Of(s.Position(s.Absolute), s.Attach(s.AnchorCenter, s.AnchorCenter), s.Width(s.Fill), s.MaxHeight(s.Fill), s.ZIndex(2), s.Direction(s.Vertical), s.Gap(8), s.Padding(10), s.Radius(0), s.Background(s.Palette.Background), s.BorderWidth(1, 0, 1, 0), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip))
	referencesLayer      = s.Of(s.Position(s.Absolute), s.Attach(s.AnchorCenter, s.AnchorCenter), s.Width(s.Fill), s.MaxHeight(s.Fill), s.ZIndex(2), s.Direction(s.Vertical), s.Gap(8), s.Padding(10, 0, 0, 0), s.Radius(0), s.Background(s.Palette.Background), s.BorderWidth(1, 0, 1, 0), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip))
	layerResizeGrip      = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(6), s.Cursor(s.CursorResizeNS), s.ZIndex(1))
	referencePane        = s.Of(s.Direction(s.Vertical), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Gap(0), s.Background(s.Palette.Background), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
	referenceList        = s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(1))
	referenceTagList     = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Justify(s.Start), s.Gap(0), s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
	referenceTag         = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderColor(s.Palette.Border), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)), s.Checked(s.Background(s.Palette.Background), s.TextColor(s.Palette.Text)))
	referenceTagFace     = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(4, 10), s.BorderWidth(2, 0, 0, 0), s.BorderColor(s.Transparent))
	referenceTagText     = s.Of(s.FontSize(12), s.MaxLines(1))
	referenceEmpty       = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8, 10))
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
	a.postsMu.Lock()
	a.c = ui.Current()
	a.postsMu.Unlock()
	a.flushPendingPosts()
	a.squareCorners()

	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.withConversation((*conversation).NewSession) })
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
	a.editorNavigationShortcuts()
	a.watchSelectedFile()
	a.watchGitStatus()
	a.refreshGitStatus()

	ui.Column().Style(page).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			a.sidebar()
			ui.Column().Style(mainColumn).Blur(func() float64 {
				if a.robotOpen.Get() {
					return robotBlur
				}
				return 0
			}).Children(func() {
				ui.Show(func() bool { return a.sidebarSection.Get() == sidebarSettings }, func() {
					a.settingsPage()
				})
				ui.Show(func() bool { return a.sidebarSection.Get() == sidebarRobot }, func() {
					a.robotPage()
				})
				ui.Show(func() bool { return a.sidebarSection.Get() == sidebarFolder }, func() {
					a.Header()
					ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
						ui.Column().Style(mainColumn).Children(func() {
							a.Body()
						})
					})
				})
			})
		})
		a.infoDialog()
		a.nameDialog()
		a.pickerDialog()
		a.robotDialog()
		a.AddTabDialog()
		a.CloseTabDialog()
		a.ClosePaneDialog()
		a.closeFileDialog()
		a.deleteDialog()
		ui.DialogFor(a.pending, func(ask *uiAsk, panel ui.Element) {
			panel.Style(s.Radius(0))
			a.extensionDialog(ask, panel)
		})
	})

}

// treeTags is the tree pane's header: a tag for the file system tree, one
// for the file list by name, and one for search and replace, each just an
// icon.
func (a *app) treeTags(key paneKey) {
	st := a.treeStateAt(key)
	items := []struct {
		label string
		icon  *ui.SVG
	}{
		{"File system tree", fileTreeIcon},
		{"File list", fileListIcon},
		{"Search and replace", searchIcon},
	}
	tabs := ui.TabsBase(st.mode)
	tabs.List.Style(treeTagList).OnHover(func(in bool) {
		if in {
			a.touchTree(key)
		}
	}).Children(func() {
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

// conversationHeader is the header of a conversation pane: the plus that
// picks sessions, the tags of the sessions picked, and its state. The session
// menu opens below it, from the top of the sub-window.
func (a *app) conversationHeader(key paneKey) {
	c := a.convAt(key)
	g := c.ShownAgent()
	ui.Row().Style(statusRow, s.Align(s.Stretch), s.PaddingLeft(6)).Children(func() {
		a.statusArea(c, g)
	})
}

// conversationBody makes one conversation sub-window. Each tag talks to its
// own pi agent, started in the workspace folder of the tab that shows it.
func (a *app) conversationBody(key paneKey, pane ui.Element) {
	c := a.convAt(key)
	g := c.ShownAgent()
	a.paneBody(g, key, pane)
	// Starting writes signals, so it goes through the main thread after the
	// pane is made.
	if a.autoStart {
		a.c.Post(g.Start)
	}
}

// tagActivation numbers each activation of a tag, so the tag strip reveals
// the active tag once per activation. Its signal wakes the tags' watches even
// when the same tag is activated again, and pending tells which activation
// still needs revealing so a tag row rebuilt as its state changes does not
// scroll back after the user scrolled away.
type tagActivation struct {
	signal  *ui.Signal[uint64]
	seq     uint64
	pending map[string]uint64
}

func newTagActivation() *tagActivation {
	return &tagActivation{signal: ui.NewSignal(uint64(0)), pending: map[string]uint64{}}
}

func (t *tagActivation) activate(key string) {
	t.seq++
	t.pending = map[string]uint64{key: t.seq}
	t.signal.Set(t.seq)
}

type tagActivationState struct {
	active bool
	seq    uint64
}

// revealActiveTag scrolls the tag strip around el to show el as little as
// it takes when the tag is activated. It watches the tag's active state and
// the activation number, not the tag's changing state, so scrolling away
// from an active tag later is left alone.
func revealActiveTag(el ui.Element, key string, active func() bool, act *tagActivation) {
	ui.Watch(func() tagActivationState {
		if !active() {
			return tagActivationState{}
		}
		return tagActivationState{active: true, seq: act.signal.Get()}
	}, func(state, prev tagActivationState) {
		if state.active && state.seq != prev.seq && act.pending[key] == state.seq {
			delete(act.pending, key)
			el.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
		}
	})
}

// editorTags is the strip of open files in an editor pane's header: one
// tag per file, as wide as its name and cross together, the chosen one
// sharing the pane's background and marked with the accent along its top,
// each with the cross that closes it. A line on a tag's right sets it apart
// from the tag beside it. The strip scrolls sideways when the tags need more
// room than the pane has.
// Choosing or pressing a tag makes the pane the last one viewed.
func (a *app) editorTags(key paneKey) {
	ek := a.editorKeyAt(key)
	p := a.editors.paneAt(ek)
	ui.Watch(func() string {
		if tab := p.activeTab(); tab != nil {
			return tab.Path
		}
		return ""
	}, func(path, prev string) {
		if path == "" || path == prev {
			return
		}
		a.revealEditorTag(ek, path)
	})
	tabs := ui.TabsBase(p.Active)
	tabs.List.Style(editorTagList).KeepScrollbars(true).TrackScroll(p.TagScroll).
		ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 4, ThumbWidth: 4, MinLength: 24}).
		ScrollbarAxes(true, false).OnScroll(func(ev ui.ScrollEvent) bool {
		return horizontalWheel(ev, p.TagScroll)
	}).Children(func() {
		ui.For(p.Tabs, func(f *editorTab) string { return f.Path }, func(f *editorTab) {
			el := tabs.Tab().Style(editorTag).Label("Open " + f.Name).Tooltip(func() string {
				if f.Deleted.Get() {
					return f.Path + " (deleted from disk)"
				}
				return f.Path
			})
			el = el.PopoverMenu(func(m *ui.Menu) {
				m.Style(s.Radius(0))
				m.Item("Close").OnClick(func() {
					if i := a.editorTabIndex(ek, f); i >= 0 {
						a.askCloseEditorFile(ek, i)
					}
				})
				m.Item("Close Others").OnClick(func() { a.askCloseOtherEditorFiles(ek, f) })
				m.Item("Close to the Right").OnClick(func() { a.askCloseEditorFilesToRight(ek, f) })
				m.Item("Close All").OnClick(func() { a.askCloseAllEditorFiles(ek) })
				m.Separator()
				m.Item("Copy Path").OnClick(func() { a.copyText(f.Path) })
				m.Item("Copy Relative Path").OnClick(func() { a.copyText(a.treeRelativePath(f.Path)) })
			})
			el.OnPress(func(down bool) {
				if down {
					if p.activeTab() != f {
						a.recordEditorNavigation(ek)
					}
					a.editors.remember(ek)
					if p.activeTab() == f {
						a.revealEditorTag(ek, f.Path)
					}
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
			revealActiveTag(el, f.Path, func() bool { return p.activeTab() == f }, p.reveal)
		})
	})
}

// editorBody shows the file the editor pane's chosen tag holds.
func (a *app) editorBody(key paneKey) {
	ek := a.editorKeyAt(key)
	p := a.editors.paneAt(ek)
	ui.Watch(func() int { return p.Active.Get() }, func(_, _ int) { a.saveOpened() })
	body := ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(6))
	// A press anywhere in the pane, on its path, or on its empty state makes
	// it the editor viewed last; the editor itself says so on its own presses.
	body.OnPointer(func(ui.PointerEvent) { a.editors.remember(ek) })
	body.Children(func() {
		// The body follows the pane's chosen file here, not by the layout's
		// Dynamic around the panes: that would remake the whole layout, the
		// tree included, and lose its scroll.
		ui.Dynamic(func() {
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
			ed := editor.View(tab.State).Style(editorBox)
			// A press anywhere in the editor makes its pane the last one
			// viewed, even before the caret moves.
			ed.OnPointer(func(ui.PointerEvent) { a.editors.remember(ek) })
		})
	})
}

// activeTreeRoots is the tab's workspace root, or every root when no tab
// is open.
func (a *app) activeTreeRoots() []*fileNode {
	return activeTreeRootsOf(a.Tabs.Get(), a.ActiveTab.Get(), a.workspaceRoots.Get())
}

// activeTreeRootsPeek is activeTreeRoots without reading the signals
// reactively, for callbacks and menus that run outside the view's bindings.
func (a *app) activeTreeRootsPeek() []*fileNode {
	return activeTreeRootsOf(a.Tabs.Peek(), a.ActiveTab.Peek(), a.workspaceRoots.Peek())
}

func activeTreeRootsOf(tabs []layout.Tab, active int, roots []*fileNode) []*fileNode {
	if len(tabs) == 0 {
		return roots
	}
	if active < 0 || active >= len(tabs) {
		return nil
	}
	path := tabs[active].Workspace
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
func (a *app) workspaceTree(key paneKey) {
	roots := ui.NewMemoFunc(a.activeTreeRoots, func(x, y []*fileNode) bool {
		return slices.Equal(x, y)
	})
	items := ui.NewMemoFunc(a.activeTreeItems, func(x, y []*fileNode) bool {
		return slices.Equal(x, y)
	})
	st := a.treeStateAt(key)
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
		tree := ui.Tree(items, func(n *fileNode) string { return n.Path }, func(n *fileNode) []*fileNode {
			return n.children()
		}, func(n *fileNode, r ui.TreeRow) {
			a.workspaceRow(n, r)
		}).Select(a.fileSel).Expanded(a.filesExpanded).
			RowLabel(func(n *fileNode) string { return n.Name }).
			Label("Workspaces").Style(workspaceList).
			SelectionColor(s.Palette.SurfacePressed)
		tree.OnHover(func(in bool) {
			if in {
				a.touchTree(key)
			}
		})
		tree.OnFocus(func(on bool) {
			if on {
				a.touchTree(key)
			}
		})
		ui.Watch(func() treeRevealRow {
			req := st.reveal.Get()
			if req.Path == "" {
				return treeRevealRow{}
			}
			return treeRevealRow{Seq: req.Seq, Index: treeRowIndex(items.Get(), a.filesExpanded, req.Path)}
		}, func(cur, _ treeRevealRow) {
			if cur.Seq == 0 || cur.Index < 0 || st.revealDone == cur.Seq {
				return
			}
			tree.ScrollTo(cur.Index, 0)
			st.revealDone = cur.Seq
		})
	})
}

func (a *app) workspaceRow(n *fileNode, r ui.TreeRow) {
	// A folder is listed the first time it opens, off the main thread.
	ui.Effect(func() {
		if r.Expanded() {
			a.loadDir(n)
		}
	})
	r.Element().PopoverMenu(a.treePathMenu(n.Path, a.treeRelativePath(n.Path), !n.Root))
	ui.Show(func() bool { return a.renamePath.Get() == n.Path }, func() {
		a.treeRenameField(n.Path)
	}, func() {
		switch {
		case n.Root:
			ui.Text(n.Name).Style(workspaceRoot, s.MinWidth(0.01))
		case n.Dir:
			ui.Text(n.Name).Style(workspaceDir, s.MinWidth(0.01), treeChangeColor(a, n.Path, s.Palette.Text))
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
			ui.Text(n.Name).Style(workspaceFile, s.MinWidth(0.01), treeChangeColor(a, n.Path, s.Palette.TextMuted))
		}
	})
}

// treeChangeColor colors a tree row whose file, or folder with files inside,
// differs from HEAD: green for what HEAD does not have, amber for what it
// changed, red for what it lost, and none for a row without changes.
func treeChangeColor(a *app, path string, none s.Color) s.Attr {
	return s.TextColor(func() s.Color {
		if c := a.changeAt(path); c != git.Clean {
			return changeColor(c)
		}
		return none
	})
}

func changeColor(c git.Change) s.Color {
	switch c {
	case git.Added, git.Untracked:
		return s.Palette.Success
	case git.Deleted, git.Conflicted:
		return s.Palette.Danger
	case git.Renamed:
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
		a.conversation(g)
	})
}

// conversationGroup is one box of the transcript: a user prompt and the
// rows its loop produced, or an unboxed run of rows outside any prompt.
type conversationGroup struct {
	key     int
	entries []*pi.Entry
	boxed   bool
}

// conversationGroups splits entries into boxes. Entries carry the group of
// the loop that made them; rows without one fall back to a new box at each
// user prompt.
func conversationGroups(entries []*pi.Entry) []conversationGroup {
	groups := make([]conversationGroup, 0)
	legacy := 0
	for _, e := range entries {
		key := e.Group
		if key == 0 {
			if e.Kind == pi.EntryUser || len(groups) == 0 {
				legacy--
				key = legacy
			} else {
				key = groups[len(groups)-1].key
			}
		}
		if len(groups) == 0 || groups[len(groups)-1].key != key {
			groups = append(groups, conversationGroup{key: key})
		}
		gr := &groups[len(groups)-1]
		gr.entries = append(gr.entries, e)
		if e.Kind == pi.EntryUser {
			gr.boxed = true
		}
	}
	return groups
}

// entryBlock is one child of a conversation box: either a single row or a
// run of consecutive thinking and tool rows kept together.
type entryBlock struct {
	key       int
	entries   []*pi.Entry
	thinkTool bool
}

func thinkToolEntry(e *pi.Entry) bool {
	return e.Kind == pi.EntryThinking || e.Kind == pi.EntryTool || e.Kind == pi.EntryCommand
}

// entryBlocks splits a box's rows into blocks, keeping consecutive thinking
// and tool rows together until another kind of row (a steering prompt, an
// answer, a notice) breaks the run.
func entryBlocks(entries []*pi.Entry) []entryBlock {
	blocks := make([]entryBlock, 0)
	for _, e := range entries {
		if thinkToolEntry(e) {
			if len(blocks) > 0 && blocks[len(blocks)-1].thinkTool {
				blocks[len(blocks)-1].entries = append(blocks[len(blocks)-1].entries, e)
				continue
			}
			blocks = append(blocks, entryBlock{key: e.ID, entries: []*pi.Entry{e}, thinkTool: true})
			continue
		}
		blocks = append(blocks, entryBlock{key: e.ID, entries: []*pi.Entry{e}})
	}
	return blocks
}

func (a *app) conversation(g *pi.Agent) {
	keys := ui.NewMemoFunc(func() []int {
		groups := conversationGroups(g.Entries.Get())
		out := make([]int, len(groups))
		for i, gr := range groups {
			out[i] = gr.key
		}
		return out
	}, slices.Equal)
	list := ui.List(keys, func(key int) int { return key }, func(key int, r ui.ListRow) {
		a.conversationGroupRow(g, key)
	}).Style(listStyle).RowStyle(rowStyle).FollowEnd().Label("Conversation")
	a.lists[g] = list
	g.ScrollToEnd = list.ScrollToEnd
	list.ScrollToEnd()
}

func (a *app) conversationGroupRow(g *pi.Agent, key int) {
	group := ui.NewMemoFunc(func() conversationGroup {
		for _, gr := range conversationGroups(g.Entries.Get()) {
			if gr.key == key {
				return gr
			}
		}
		return conversationGroup{key: key}
	}, func(x, y conversationGroup) bool {
		return x.key == y.key && x.boxed == y.boxed && slices.Equal(x.entries, y.entries)
	})
	blocks := ui.NewMemoFunc(func() []int {
		list := entryBlocks(group.Get().entries)
		keys := make([]int, len(list))
		for i, bl := range list {
			keys[i] = bl.key
		}
		return keys
	}, slices.Equal)
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Column().Style(columnStyle,
			s.When(func() bool { return group.Get().boxed }, conversationBox),
			s.When(func() bool {
				entries := group.Get().entries
				return group.Get().boxed && len(entries) > 0 && entries[len(entries)-1].Kind != pi.EntryUser
			}, s.Padding(0, 0, 10, 0)),
		).Children(func() {
			ui.For(blocks, func(key int) int { return key }, func(key int) {
				a.conversationBlockRow(g, group, key)
			})
		})
	})
}

func (a *app) conversationBlockRow(g *pi.Agent, group *ui.Memo[conversationGroup], key int) {
	block := ui.NewMemoFunc(func() entryBlock {
		for _, bl := range entryBlocks(group.Get().entries) {
			if bl.key == key {
				return bl
			}
		}
		return entryBlock{key: key}
	}, func(x, y entryBlock) bool {
		return x.key == y.key && x.thinkTool == y.thinkTool && slices.Equal(x.entries, y.entries)
	})
	ui.Show(func() bool { return block.Get().thinkTool }, func() {
		ui.Column().Style(responseInBox).Children(func() {
			a.thinkToolBox(block)
		})
	}, func() {
		ui.For(func() []*pi.Entry { return block.Get().entries }, func(e *pi.Entry) int { return e.ID }, func(e *pi.Entry) {
			if e.Kind == pi.EntryUser {
				a.entryRow(g, e)
				return
			}
			ui.Column().Style(responseInBox).Children(func() {
				a.entryRow(g, e)
			})
		})
	})
}

func (a *app) thinkToolBox(block *ui.Memo[entryBlock]) {
	unfolded := ui.NewSignal(false)
	ui.Column().Style(thinkToolBox).Children(func() {
		a.thinkToolFoldBar(unfolded, true)
		ui.Show(unfolded, func() {
			ui.Column().Style(thinkToolContent).Children(func() {
				ui.For(func() []*pi.Entry { return block.Get().entries }, func(e *pi.Entry) int { return e.ID }, func(e *pi.Entry) {
					id := e.ID
					ui.Column().Style(thinkToolMessage).Children(func() {
						a.thinkToolRow(e)
					})
					ui.Show(func() bool {
						entries := block.Get().entries
						return len(entries) > 0 && entries[len(entries)-1].ID != id
					}, func() {
						ui.Column().Style(thinkToolDividerWrap).Children(func() {
							ui.Box().Style(thinkToolDivider)
						})
					})
				})
			})
		}, func() {
			ui.Column().Style(thinkToolContent).Children(func() {
				ui.For(func() []*pi.Entry {
					entries := block.Get().entries
					if len(entries) == 0 {
						return nil
					}
					return entries[len(entries)-1:]
				}, func(e *pi.Entry) int { return e.ID }, func(e *pi.Entry) {
					ui.Column().Style(thinkToolMessage).Children(func() {
						ui.Row().Style(thinkToolLine).Children(func() {
							a.thinkToolPreview(e)
						})
					})
				})
			})
		})
		a.thinkToolFoldBar(unfolded, false)
	})
}

// thinkToolFoldBar is the arrow at the top or bottom edge of a think/tool
// box. When the box folds, the top arrow points up and the bottom one down;
// unfolded, they flip to point down and up.
func (a *app) thinkToolFoldBar(unfolded *ui.Signal[bool], top bool) {
	ui.ButtonBase().Style(thinkToolFoldBar).Label(func() string {
		if unfolded.Get() {
			return "Fold thinking and tools"
		}
		return "Unfold thinking and tools"
	}).OnClick(func() { unfolded.Set(!unfolded.Get()) }).Children(func() {
		ui.Icon(func() *ui.SVG {
			if unfolded.Get() {
				if top {
					return chevronDownIcon
				}
				return chevronUpIcon
			}
			if top {
				return chevronUpIcon
			}
			return chevronDownIcon
		}).Style(s.Width(12), s.Height(12))
	})
}

func (a *app) thinkToolPreview(e *pi.Entry) {
	switch e.Kind {
	case pi.EntryThinking:
		ui.Text(func() string {
			if text := strings.TrimSpace(e.Text.Get()); text != "" {
				return text
			}
			if e.Done.Get() {
				return "Thinking"
			}
			return "Thinking…"
		}).Style(s.FontSize(12), s.LineHeight(1.2), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
	case pi.EntryTool, pi.EntryCommand:
		icon := "⚙"
		if e.Kind == pi.EntryCommand {
			icon = "$"
		}
		a.toolHeader(e, icon)
	}
}

// entryToggle is a thinking or tool row's fold button: a right chevron
// while the row is folded and a down one while it is open.
func (a *app) entryToggle(e *pi.Entry, label string) {
	ui.ButtonBase().Style(entryToggle).Label(func() string {
		if e.Expanded.Get() {
			return "Hide " + label
		}
		return "Show " + label
	}).OnClick(func() { e.Expanded.Set(!e.Expanded.Get()) }).Children(func() {
		ui.Icon(func() *ui.SVG {
			if e.Expanded.Get() {
				return chevronDownIcon
			}
			return chevronRightIcon
		}).Style(s.Width(12), s.Height(12))
	})
}

func (a *app) thinkToolRow(e *pi.Entry) {
	switch e.Kind {
	case pi.EntryThinking:
		ui.Column().Style(thinkingBox).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if e.Done.Get() {
						return "Thinking"
					}
					return "Thinking…"
				}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
				ui.Spacer()
				a.entryToggle(e, "thinking")
			})
			ui.Show(e.Expanded, func() {
				ui.ScrollView().Style(s.MaxHeight(280), s.Width(s.Fill)).Children(func() {
					ui.Text(e.Text).Selectable().Style(thinkingTxt)
				})
			}, func() {
				ui.Text(func() string {
					if text := strings.TrimSpace(e.Text.Get()); text != "" {
						return text
					}
					if e.Done.Get() {
						return ""
					}
					return "Thinking…"
				}).Style(thinkingTxt, s.MaxLines(3))
			})
		})
	case pi.EntryTool, pi.EntryCommand:
		icon := "⚙"
		if e.Kind == pi.EntryCommand {
			icon = "$"
		}
		fullArgs := e.FullArgs
		if fullArgs == "" {
			fullArgs = e.Args
		}
		ui.Column().Style(card).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
				a.toolHeader(e, icon)
				ui.Show(func() bool {
					return strings.TrimSpace(e.Text.Get()) != "" || fullArgs != ""
				}, func() {
					a.entryToggle(e, "details")
				})
			})
			ui.Show(e.Expanded, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Show(func() bool { return fullArgs != "" }, func() {
						ui.ScrollView().Style(s.MaxHeight(240), s.Width(s.Fill)).Children(func() {
							ui.Text(fullArgs).Selectable().Style(commandTxt)
						})
					})
					ui.Show(func() bool { return strings.TrimSpace(e.Text.Get()) != "" }, func() {
						ui.ScrollView().Style(s.MaxHeight(360), s.Width(s.Fill)).Children(func() {
							ui.Text(e.Text).Selectable().Style(outputTxt)
						})
					})
				})
			}, func() {
				ui.Show(func() bool { return strings.TrimSpace(e.Text.Get()) != "" }, func() {
					ui.Text(e.Text).Selectable().Style(outputTxt, s.MaxLines(3))
				})
			})
		})
	}
}

func (a *app) entryRow(g *pi.Agent, e *pi.Entry) {
	switch e.Kind {
	case pi.EntryUser:
		ui.Text(e.Text).Selectable().Style(userBubble)

	case pi.EntryAssistant:
		markdown.Stream(e.Text, e.Done, &a.md)

	case pi.EntryThinking, pi.EntryTool, pi.EntryCommand:
		a.thinkToolRow(e)

	case pi.EntryError:
		ui.Text(e.Text).Selectable().Style(errorText)

	default:
		ui.Text(e.Text).Selectable().Style(noticeText)
	}
}

func (a *app) toolHeader(e *pi.Entry, icon string) {
	ui.Text(func() string {
		if e.Failed.Get() {
			return "✗"
		}
		if e.Done.Get() {
			return "✓"
		}
		return icon
	}).Style(s.FontSize(13), s.TextColor(s.Palette.Accent))

	ui.Text(e.Name).Style(toolName, s.MaxLines(1))

	if e.Args != "" {
		ui.Text(e.Args).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0.01), s.MaxLines(1))
	} else {
		ui.Spacer()
	}

	ui.Text(e.Status).Style(small, s.MaxLines(1))
}

func (a *app) widgetArea(g *pi.Agent) {
	ui.Show(func() bool { return len(g.Widgets.Get()) > 0 }, func() {
		ui.Column().Style(widgetBar).Children(func() {
			ui.Text(func() string { return strings.Join(g.Widgets.Get(), "\n") }).Style(small)
		})
	})
}

func (a *app) composerArea(g *pi.Agent, key paneKey, pane ui.Element) {
	a.composerAreaWith(g, key, pane, a.sheetsAt(key))
}

// composerAreaWith draws the composer of g using sh for its model, thinking
// and prompt menus, so the conversation pane and the robot page's dialog
// keep separate menu state while sharing the agent.
func (a *app) composerAreaWith(g *pi.Agent, key paneKey, pane ui.Element, sh *paneSheets) {
	var footer ui.Element
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(composerWrap).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(860)).Children(func() {
				// The queue line sits above the input, where the queued
				// turns will land.
				ui.Show(func() bool { return g.QueueLine.Get() != "" }, func() {
					ui.Text(g.QueueLine).Style(small, s.MaxLines(1))
				})
				ui.Column().Style(composerBox).Children(func() {
					ui.Row().Style(composerRow).Children(func() {
						area := ui.TextArea(g.Input).
							Lines(1, 8).
							OnSubmit(g.Submit).
							OnTextKey(func(k ui.TextKey) bool {
								if k.Key == ui.KeyEnter && k.Mods == ui.Shift {
									g.Submit()
									return true
								}
								return false
							})
						area.Style(inputStyle)
						area.Label("Message")
						area.Focus()
						a.composers[g] = area

						ui.Show(g.Busy, func() {
							ui.Button("Stop").Tooltip("Abort the running turn").OnClick(g.Abort)
						})
					})
				})
				// Model, thinking, and context stats sit outside the box,
				// under the input, where the next turn is aimed.
				footer = ui.Row().Style(composerFooter)
				footer.Children(func() {
					a.modelSelector(g)
					a.thinkingSelector(g)
					ui.Spacer()
					a.statsLine(g, sh)
				})
			})
		})
	})
	a.modelSheet(g, footer, pane, sh.model, sh.query)
	a.thinkingSheet(g, footer, pane, sh.thinking)
	a.promptSheet(g, a.convAt(key), footer, pane, sh.prompts, sh.promptFork)
}

// statsLine is the composer's usage line, which opens the session's prompts
// when clicked.
func (a *app) statsLine(g *pi.Agent, sh *paneSheets) ui.Element {
	return ui.Link(func() string { return g.Stats.Get().Line() }, "").Style(statsChip).OnClick(func() {
		if sh.prompts.Peek() {
			sh.prompts.Set(false)
			return
		}
		a.openSheet(g, sheetPrompts)
	})
}

// promptSheet raises the menu of a session's prompts above the composer's
// stats: every user prompt in the conversation, oldest first, and choosing
// one scrolls the transcript to it. Its fork switch turns a choice into a
// fork of that prompt into a new tag.
func (a *app) promptSheet(g *pi.Agent, c *conversation, anchor, pane ui.Element, open, fork *ui.Signal[bool]) {
	a.paneMenuPanel(anchor, pane, ui.SideTop, open, nil, "Jump to prompt", "", "", func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text("fork").Style(promptForkSwitch)
			ui.Switch(fork, "").Label("fork").Style(promptForkSwitch)
		})
	}, func() []sheetItem {
		entries := g.Entries.Get()
		items := make([]sheetItem, 0)
		for _, e := range entries {
			if e.Kind != pi.EntryUser {
				continue
			}
			text := strings.TrimSpace(e.Text.Peek())
			if text == "" {
				continue
			}
			id := e.ID
			label := text
			items = append(items, sheetItem{
				key:   strconv.Itoa(id),
				label: label,
				choose: func() {
					if fork.Peek() {
						c.ForkPrompt(g, id, label)
						return
					}
					a.jumpToEntry(g, id)
				},
			})
		}
		return items
	})
}

// jumpToEntry scrolls the conversation of g to the entry with id.
func (a *app) jumpToEntry(g *pi.Agent, id int) {
	index := -1
	for i, gr := range conversationGroups(g.Entries.Peek()) {
		for _, e := range gr.entries {
			if e.ID == id {
				index = i
				break
			}
		}
		if index >= 0 {
			break
		}
	}
	if index < 0 {
		return
	}
	if list := a.lists[g]; list != nil {
		list.ScrollTo(index, s.Start)
	}
}

// paneBody draws the conversation: the transcript, the widgets, and the
// composer of this pane's agent. Its header holds the session and state.
func (a *app) paneBody(g *pi.Agent, key paneKey, pane ui.Element) {
	a.body(g)
	a.widgetArea(g)
	a.composerArea(g, key, pane)
}

// modelSelector is the composer's model button: it raises the model menu
// above the input.
func (a *app) modelSelector(g *pi.Agent) {
	ui.Button(g.ModelLabel).Style(statusChip).Label("Model").Tooltip("Switch model (⌘M)").OnClick(g.ShowModelSheet)
}

// thinkingSelector is the composer's thinking button: it raises the
// thinking menu above the input.
func (a *app) thinkingSelector(g *pi.Agent) {
	ui.Button(func() string {
		if t := g.Thinking.Get(); t != "" {
			return t
		}
		return "thinking"
	}).Style(statusChip).Label("Thinking").Tooltip("Thinking level (⌘⇧M)").OnClick(g.ShowThinkingSheet)
}

// horizontalWheel lets a vertical wheel scroll a horizontal tag strip
// sideways, while leaving a sideways wheel or swipe to the container.
func horizontalWheel(ev ui.ScrollEvent, scroll *ui.ScrollState) bool {
	if ev.DX != 0 || ev.DY == 0 {
		return false
	}
	scroll.ScrollTo(scroll.X()+ev.DY, scroll.Y())
	return true
}

// sessionTagPromptLabel turns a session tag's prompt into one line, leaving
// the cutting to the tag's width and keeping the whole prompt for its tip.
func sessionTagPromptLabel(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "New session"
	}
	return text
}

// sessionSelector is the plus at the left of the conversation header: it
// raises the session menu below the header.
func (a *app) sessionSelector(g *pi.Agent) {
	el := ui.Button("").
		Style(sessionAddButton).
		Label("Session").
		Tooltip("Switch session").
		OnClick(g.ShowSessionSheet)
	el.Children(func() {
		ui.Icon(plusIcon).Style(s.Width(14), s.Height(14))
	})
}

// sessionTags are the tags of the sessions picked into the conversation
// header: each shows its session's last prompt, cut to fit, with the whole
// prompt on hover, and choosing one switches back to it. The strip scrolls
// sideways with a horizontal scroll bar when the tags outgrow the header.
func (a *app) sessionTags(c *conversation) {
	tags := ui.NewMemoFunc(c.DisplayTags, pi.SessionTagEqual)
	ui.Show(func() bool { return len(tags.Get()) > 0 }, func() {
		ui.Row().Style(sessionTagList).KeepScrollbars(true).TrackScroll(c.Scroll).
			ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 4, ThumbWidth: 4, MinLength: 24}).
			ScrollbarAxes(true, false).OnScroll(func(ev ui.ScrollEvent) bool {
			return horizontalWheel(ev, c.Scroll)
		}).Children(func() {
			ui.Box().Style(sessionTagBar)
			ui.For(tags, func(tag pi.SessionTag) string { return tag.Key }, func(tag pi.SessionTag) {
				key := tag.Key
				el := ui.Button("").
					Style(sessionTag, s.When(func() bool { return c.TagActive(key) }, s.Background(s.Palette.Background), s.TextColor(s.Palette.Text))).
					Label(func() string { return sessionTagPromptLabel(c.TagPrompt(key)) }).
					Tooltip(func() string { return c.TagPrompt(key) }).
					OnClick(func() { c.ActivateSessionTag(key) }).
					PopoverMenu(func(m *ui.Menu) {
						m.Style(s.Radius(0))
						m.Item("Close").OnClick(func() { c.CloseSessionTag(key) })
						m.Item("Close Others").OnClick(func() { c.CloseOtherSessionTags(key) })
						m.Item("Close to the Right").OnClick(func() { c.CloseSessionTagsToRight(key) })
						m.Item("Close All").OnClick(func() { c.CloseAllSessionTags() })
					})
				el.Children(func() {
					ui.Row().Style(s.Of(sessionTagFace, s.When(func() bool { return c.TagActive(key) }, s.BorderColor(s.Palette.Accent)))).Children(func() {
						ui.Box().Style(s.Of(sessionTagDot,
							s.When(tag.Done, s.Background(s.Palette.Accent)),
							s.When(tag.Streaming, s.Background(s.Palette.Warning))))
						ui.Text(func() string { return sessionTagPromptLabel(c.TagPrompt(key)) }).Style(sessionTagText)
						ui.Button("").Style(editorTagClose).Label("Close session").
							OnClick(func() { c.CloseSessionTag(key) }).
							Children(func() {
								ui.Icon(closeIcon).Style(s.Width(10), s.Height(10))
							})
					})
				})
				revealActiveTag(el, key, func() bool { return c.TagActive(key) }, c.reveal)
			})
		})
	})
}

// statusArea fills a conversation pane's header: its session picker and
// tags, and a fatal error when the agent has one. Model, thinking, context
// stats, and the queue line live by the composer instead.
func (a *app) statusArea(c *conversation, g *pi.Agent) {
	a.sessionSelector(g)
	a.sessionTags(c)
	ui.Show(func() bool { return g.Fatal.Get() != "" }, func() {
		ui.Text(g.Fatal).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.NoShrink(true), s.MaxLines(1), s.AlignSelf(s.Center))
	})
}

// sheetItem is one choice in a menu: its main label, some detail on the
// right, whether it is the current one, and what choosing it does.
type sheetItem struct {
	key     string
	label   string
	detail  string
	current bool
	// streaming and done color the item's prompt like the conversation
	// header's session tag dots: warning while streaming, accent when settled.
	streaming bool
	done      bool
	choose    func()
}

// menuWidth is how wide a conversation pane's menu is: as wide as the
// sub-window lets it be, so a session's name and detail fit, and never past
// the sub-window's edges.
func menuWidth(pane ui.Element) float32 {
	if w := pane.LayoutBounds().W; w > 0 {
		return max(w-22, 0)
	}
	return 360
}

// menuRoom is the height a conversation pane's menu has on side: from the
// anchor to that edge of the sub-window, less a margin, and never too short
// to show anything.
func menuRoom(pane, anchor ui.Element, side ui.Side) float32 {
	pr, ar := pane.LayoutBounds(), anchor.LayoutBounds()
	if pr.H <= 0 || ar.H <= 0 {
		return 360
	}
	if side == ui.SideTop {
		return max(ar.Y-pr.Y-12, 96)
	}
	return max(pr.Y+pr.H-(ar.Y+ar.H)-12, 96)
}

// paneMenuPanel raises one of a conversation pane's menus on side of the
// anchor: the panel stays inside the sub-window it is raised in, and no
// wider or taller than the sub-window lets it be. A nil query leaves the
// filter out; given one, a field over the list filters it by name.
func (a *app) paneMenuPanel(anchor, pane ui.Element, side ui.Side, open *ui.Signal[bool], query *ui.Signal[string], title, placeholder, filterLabel string, headerRight func(), items func() []sheetItem) {
	ui.Popover(anchor, open, func(panel ui.Element) {
		room := menuRoom(pane, anchor, side)
		panel.Label(title)
		panel.Style(menuPanel, s.Width(menuWidth(pane)), s.MaxHeight(room))

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(title).Style(dialogTitle)
			if headerRight != nil {
				ui.Spacer()
				headerRight()
			}
		})
		listHeight := room - 96
		if query != nil {
			filter := ui.TextInput(query).Placeholder(placeholder)
			filter.Style(sheetInput)
			filter.Label(filterLabel)
			filter.Focus()
			listHeight = room - 130
		}
		// The list takes its content's height at most, and never more than
		// 70% of the sub-window, so a long list leaves the panes around it
		// in view.
		if h := pane.LayoutBounds().H; h > 0 {
			listHeight = min(listHeight, 0.7*h)
		}

		matches := ui.NewMemoFunc(func() []sheetItem {
			list := items()
			if query == nil {
				return list
			}
			return filterSheetItems(list, query.Get())
		}, func(x, y []sheetItem) bool {
			return slices.EqualFunc(x, y, func(p, q sheetItem) bool {
				return p.key == q.key && p.label == q.label && p.detail == q.detail &&
					p.current == q.current && p.streaming == q.streaming && p.done == q.done
			})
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
	}, ui.Placement{Side: side, Align: s.Center, Offset: 4})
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
			ui.Text(it.label).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0.01), s.MaxLines(2),
				s.When(it.done, s.TextColor(s.Palette.Accent)),
				s.When(it.streaming, s.TextColor(s.Palette.Warning)))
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

// modelSheet raises the model menu above the composer's model chip, with
// the models models.json declares first.
func (a *app) modelSheet(g *pi.Agent, anchor, pane ui.Element, open *ui.Signal[bool], query *ui.Signal[string]) {
	a.paneMenuPanel(anchor, pane, ui.SideTop, open, query, "Switch model", "Filter models…", "Filter models", nil, func() []sheetItem {
		models := g.Models.Get()
		current := g.ModelKey.Get()
		items := make([]sheetItem, 0, len(models))
		for _, mi := range models {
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

// thinkingSheet raises the thinking-level menu above the composer's
// thinking chip for the current model: the levels are few, so it has no
// filter.
func (a *app) thinkingSheet(g *pi.Agent, anchor, pane ui.Element, open *ui.Signal[bool]) {
	a.paneMenuPanel(anchor, pane, ui.SideTop, open, nil, "Thinking level", "", "", nil, func() []sheetItem {
		levels := g.ThinkingLevels.Get()
		current := g.Thinking.Get()
		items := make([]sheetItem, 0, len(levels))
		for _, level := range levels {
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

// sessionAgentState reports whether a live agent owns session s in any
// conversation, including one still retiring after its tag closed, and
// whether its run is streaming or settled.
func (a *app) sessionAgentState(s pi.SessionInfo) (streaming, done bool) {
	for _, c := range a.convs {
		for _, t := range c.order {
			info := pi.MergeSessionInfo(t.info, pi.SessionInfo{
				ID:   t.agent.SessionID.Peek(),
				Path: t.agent.SessionPath.Peek(),
				Name: t.agent.SessionName.Peek(),
			})
			if !pi.SameSession(info, s) {
				continue
			}
			if t.agent.Busy.Get() {
				streaming = true
			}
			if t.agent.Done.Get() {
				done = true
			}
		}
	}
	for g, info := range a.retiring {
		if !pi.SameSession(info, s) {
			continue
		}
		if g.Busy.Get() {
			streaming = true
		}
		if g.Done.Get() {
			done = true
		}
	}
	return
}

// sessionSheet raises the session menu below a conversation pane's header
// plus: this project's saved sessions, newest first, with the one in use
// marked, prompts of sessions with a live agent highlighted, and a row to
// start another. Choosing one adds its tag to the header.
func (a *app) sessionSheet(c *conversation, g *pi.Agent, anchor, pane ui.Element, open *ui.Signal[bool]) {
	a.paneMenuPanel(anchor, pane, ui.SideBottom, open, nil, "Switch session", "", "", nil, func() []sheetItem {
		list := g.Sessions.Get()
		id, path := g.SessionID.Get(), g.SessionPath.Get()
		items := make([]sheetItem, 0, len(list)+1)
		items = append(items, sheetItem{
			key:    "\x00new",
			label:  "New session",
			detail: "⌘N",
			choose: c.NewSession,
		})
		for _, s := range list {
			key := s.ID
			if key == "" {
				key = s.Path
			}
			streaming, done := a.sessionAgentState(s)
			items = append(items, sheetItem{
				key:       key,
				label:     pi.SessionTitle(s),
				detail:    pi.SessionMeta(s),
				current:   id != "" && s.ID == id || path != "" && s.Path == path,
				streaming: streaming,
				done:      done,
				choose:    func() { c.OpenSession(s) },
			})
		}
		return items
	})
}

// alertDialog is AlertDialog with square corners: its panel takes the
// app's, over the theme's rounded dialog style.
func (a *app) alertDialog(open *ui.Signal[bool], title, message *ui.Signal[string], buttons ...ui.AlertButton) {
	layout.AlertDialog(open, title, message, buttons...)
}

// closeFileDialog confirms closing a file tag with unsaved changes.
func (a *app) closeFileDialog() {
	a.alertDialog(a.closeFileOpen, a.closeFileTitle, a.closeFileMessage,
		ui.AlertButton{Label: "Cancel", OnClick: a.cancelPendingEditorClose},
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

// pickerDialog is the chooser that the ⌘M and ⌘⇧M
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
