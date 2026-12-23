package layout

import (
	s "github.com/egoist/mygo/style"
)

// Styles the layout's chrome: the tab bar, the panes, the focused pane, and
// the panels and dialogs that open a workspace.
var (
	header           = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill), s.Padding(6, 10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Transparent))
	tabList          = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.MinWidth(0.01), s.MinHeight(32))
	tabStyle         = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(6, 6, 6, 10), s.Radius(0), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text)))
	tabText          = s.Of(s.FontSize(13), s.MaxLines(1), s.MaxWidth(220))
	tabClose         = s.Of(s.FontSize(12), s.Padding(1, 4), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Transparent), s.TextColor(s.Palette.Danger)))
	paneHeaderBar    = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(26), s.Overflow(s.ClipX), s.Background(s.Palette.Surface))
	paneHeaderLine   = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(1), s.Background(s.Palette.Border), s.ZIndex(-1))
	addTabButton     = s.Of(s.FontSize(18), s.Padding(2, 8), s.Radius(0), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)))
	pane             = s.Of(s.Direction(s.Vertical), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(s.Palette.Background))
	layoutHost       = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0))
	focusedPaneStyle = s.Of(s.Direction(s.Vertical), s.Position(s.Absolute), s.Left(focusInset), s.Right(focusInset), s.Top(focusInset), s.Bottom(focusInset), s.MinWidth(0), s.MinHeight(0), s.ZIndex(1), s.Background(s.Palette.Background), s.BorderWidth(0, 1, 1, 1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.28)}))
	paneMenuButton   = s.Of(s.FontSize(12), s.Padding(1, 4), s.MarginRight(4), s.Radius(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Transparent), s.TextColor(s.Palette.Accent)), s.AlignSelf(s.Center))
	mainEmpty        = s.Of(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8))
	emptyHead        = s.Of(s.FontSize(13), s.MaxLines(1))
	emptySub         = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
	pickRow          = s.Of(s.Width(s.Fill), s.Padding(6, 8), s.Radius(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.BorderColor(s.Palette.Border)))
	dialogTitle      = s.Of(s.FontSize(18), s.FontWeight(s.Bold))
	small            = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	sheetInput       = s.Of(s.Width(s.Fill), s.Padding(7, 10), s.Radius(0), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Focused(s.BorderColor(s.Palette.Accent)))
	errorText        = s.Of(s.FontSize(13), s.TextColor(s.Palette.Danger))
)

const (
	focusInset = 16
	focusBlur  = 4
)
