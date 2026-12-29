package main

import (
	"encoding/json"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The editor sub-window's layout: two columns, the files view chosen by the
// header tags on the left and the editor on the right. The divider between
// them adjusts their widths.
const (
	editorFilesPercent  = 30
	editorViewTagWidth  = 32
	editorViewTagsWidth = 3 * editorViewTagWidth
)

var (
	editorPaneSplit     = s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0))
	editorFilesPane     = s.Of(s.Direction(s.Vertical), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip))
	editorMainPane      = s.Of(s.Direction(s.Vertical), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip))
	editorHeader        = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Grow(1), s.MinWidth(0), s.Height(s.Fill))
	editorViewTagList   = s.Of(s.Direction(s.Horizontal), s.Align(s.Stretch), s.Gap(0), s.Width(editorViewTagsWidth), s.NoShrink(true))
	editorHeaderSpace   = s.Of(s.Height(s.Fill), s.NoShrink(true))
	editorHeaderDivider = s.Of(s.Width(1), s.Height(s.Fill), s.NoShrink(true), s.Background(s.Palette.Border))
)

// editorPaneHeader is the editor sub-window's header: the three views of
// the files column by default, a space matching the width the first column
// leaves after those tags, and the open file tags starting where the editor
// column starts.
func (a *app) editorPaneHeader(key paneKey) {
	ui.Row().Style(editorHeader).Children(func() {
		a.editorViewTags(key)
		ui.Box().Style(editorHeaderSpace, s.Width(func() float32 {
			space := a.editorColumnWidthAt(key).Get() - editorViewTagsWidth
			if space < 0 {
				return 0
			}
			return space
		}))
		// The header's vertical bar continues the divider between the two
		// columns through the header, with the file tags starting to its right.
		ui.Box().Style(editorHeaderDivider)
		a.editorTags(key)
	})
}

// editorViewTags are the editor header's first three tags: the file tree,
// the file list by name, and search and replace.
func (a *app) editorViewTags(key paneKey) {
	mode := a.treeModeAt(key)
	items := []struct {
		label string
		icon  *ui.SVG
	}{
		{"File system tree", fileTreeIcon},
		{"File list", fileListIcon},
		{"Search and replace", searchIcon},
	}
	tabs := ui.TabsBase(mode)
	tabs.List.Style(editorViewTagList).Label("Editor views").Children(func() {
		for i, item := range items {
			i, item := i, item
			el := tabs.Tab().Style(treeTag).Label(item.label).Tooltip(item.label)
			el.Children(func() {
				ui.Row().Style(s.Of(treeTagFace, s.When(func() bool { return mode.Get() == i }, s.BorderColor(s.Palette.Accent)))).Children(func() {
					ui.Icon(item.icon).Style(s.Width(14), s.Height(14))
				})
			})
		}
	})
}

// editorPaneBody draws an editor sub-window: the files view on the left and
// the editor on the right, split by a draggable divider.
func (a *app) editorPaneBody(key paneKey) {
	ui.SplitPercent(a.editorSplitAt(key), func() {
		a.editorFilesColumn(key)
	}, func() {
		ui.Column().Style(editorMainPane).Children(func() {
			a.editorBody(key)
			a.editorDiffLayer(key)
			a.editorReferencesLayer(key)
		})
	}).Reset(editorFilesPercent).Limits(ui.SplitLimits{FirstMin: editorViewTagsWidth}).Style(editorPaneSplit).OnChange(func() {
		a.PersistConfig()
		a.saveOpened()
	})
}

// editorFilesColumn is the first column of an editor sub-window. Its
// measured width lets the header put the file tags at the second column.
func (a *app) editorFilesColumn(key paneKey) {
	column := ui.Column().Style(editorFilesPane).Label("Files")
	width := a.editorColumnWidthAt(key)
	column.Children(func() {
		ui.AfterFrame(func() {
			if w := column.Bounds().W; w > 0 && width.Peek() != w {
				width.Set(w)
			}
		})
		a.treePaneBody(key)
	})
}

// editorColumnWidthAt is the measured width of one editor sub-window's
// files column, which its header follows to place the file tags.
func (a *app) editorColumnWidthAt(key paneKey) *ui.Signal[float32] {
	if width := a.editorColumnWidths[key]; width != nil {
		return width
	}
	if a.editorColumnWidths == nil {
		a.editorColumnWidths = map[paneKey]*ui.Signal[float32]{}
	}
	width := ui.NewSignal(float32(0))
	a.editorColumnWidths[key] = width
	return width
}

// editorSplitAt returns the draggable width of one editor sub-window's
// files column, restored from opened.json when it was saved there.
func (a *app) editorSplitAt(key paneKey) *ui.Signal[float32] {
	ek := a.editorKeyAt(key)
	if size := a.editorSplits[ek]; size != nil {
		return size
	}
	if a.editorSplits == nil {
		a.editorSplits = map[editorKey]*ui.Signal[float32]{}
	}
	initial := float32(editorFilesPercent)
	if entry, ok := a.openedEntries[key.Cell]; ok {
		if raw := entry.Fields["filesWidth"]; len(raw) > 0 {
			var width float32
			if json.Unmarshal(raw, &width) == nil && width >= 5 && width <= 95 {
				initial = width
			}
		}
	}
	size := ui.NewSignal(initial)
	a.editorSplits[ek] = size
	return size
}
