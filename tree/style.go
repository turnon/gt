package tree

import (
	s "github.com/egoist/mygo/style"
)

var (
	treeGroupToggle = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Width(18), s.Height(18), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
	searchToggle    = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Width(24), s.Height(24), s.Padding(0), s.NoShrink(true), s.Radius(0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)), s.Checked(s.TextColor(s.Palette.Accent)))
	workspaceList   = s.Of(s.Grow(3), s.MinHeight(0), s.Gap(1))
	workspaceRoot   = s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.MaxLines(1))
	workspaceDir    = s.Of(s.FontSize(12), s.MaxLines(1))
	workspaceFile   = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
	treeRenameInput = s.Of(s.FontSize(12), s.Grow(1), s.MinWidth(0.01), s.Padding(1, 4), s.Radius(0), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Accent))
	pickRow         = s.Of(s.Width(s.Fill), s.Padding(6, 8), s.Radius(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.BorderColor(s.Palette.Border)))
	sheetInput      = s.Of(s.Width(s.Fill), s.Padding(7, 10), s.Radius(0), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Focused(s.BorderColor(s.Palette.Accent)))
	small           = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
)
