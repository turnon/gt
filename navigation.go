package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// editorLocation is where an editor pane was: the file it showed and the
// selection it had, in lines and byte columns of the file so it stays put
// across edits made before the user goes back to it.
type editorLocation struct {
	Path         string
	Anchor, Head editor.Pos
}

// sameEditorLocation reports whether two places in an editor are the same.
func sameEditorLocation(a, b editorLocation) bool {
	return a.Path == b.Path && a.Anchor == b.Anchor && a.Head == b.Head
}

// editorLocationAt returns the place the active file of an editor pane is,
// nil when the pane has no file open.
func (a *app) editorLocationAt(key editorKey) (editorLocation, bool) {
	p := a.editors.pane(key)
	if p == nil {
		return editorLocation{}, false
	}
	return editorTabLocation(p.activeTab())
}

// editorTabLocation returns the place a tab is, in lines and byte columns.
func editorTabLocation(f *editorTab) (editorLocation, bool) {
	if f == nil {
		return editorLocation{}, false
	}
	loc := editorLocation{Path: f.Path}
	if f.loaded {
		sel := f.State.Selection()
		loc.Anchor = f.State.Buffer.Pos(sel.Anchor)
		loc.Head = f.State.Buffer.Pos(sel.Head)
	}
	return loc, true
}

// recordEditorNavigation notes where an editor pane is before it jumps
// somewhere else, clearing the places it went forward to.
func (a *app) recordEditorNavigation(key editorKey) {
	p := a.editors.pane(key)
	if p == nil {
		return
	}
	p.forward = nil
	if cur, ok := a.editorLocationAt(key); ok {
		a.pushEditorBack(p, cur)
	}
}

// pushEditorBack adds a place to an editor pane's back history, skipping a
// repeat of the place at its top.
func (a *app) pushEditorBack(p *editorPane, loc editorLocation) {
	if n := len(p.back); n > 0 && sameEditorLocation(p.back[n-1], loc) {
		return
	}
	p.back = append(p.back, loc)
}

// editorBack returns the active editor pane to where it was before its last
// jump, as Ctrl+- does.
func (a *app) editorBack() { a.stepEditorHistory(true) }

// editorForward goes again to the place an editor pane left when it went
// back, as Ctrl+Shift+- does.
func (a *app) editorForward() { a.stepEditorHistory(false) }

// stepEditorHistory moves one editor pane back or forward through its own
// history. The place it leaves becomes the place the other direction goes.
func (a *app) stepEditorHistory(back bool) {
	key, ok := a.fileEditorKey()
	if !ok {
		return
	}
	p := a.editors.pane(key)
	if p == nil {
		return
	}
	current, hasCurrent := a.editorLocationAt(key)
	for {
		var stack, other *[]editorLocation
		if back {
			stack, other = &p.back, &p.forward
		} else {
			stack, other = &p.forward, &p.back
		}
		if len(*stack) == 0 {
			return
		}
		loc := (*stack)[len(*stack)-1]
		*stack = (*stack)[:len(*stack)-1]
		if hasCurrent && sameEditorLocation(current, loc) {
			continue
		}
		if hasCurrent {
			*other = append(*other, current)
		}
		a.restoreEditorLocation(key, loc)
		return
	}
}

// restoreEditorLocation opens the place's file in an editor pane and puts
// its selection back, without recording a jump.
func (a *app) restoreEditorLocation(key editorKey, loc editorLocation) {
	f := a.openEditorFileIn(key, loc.Path)
	if f != nil && f.loaded {
		b := f.State.Buffer
		f.State.Select(b.Offset(loc.Anchor), b.Offset(loc.Head))
		a.saveOpened()
		return
	}
	a.setPendingReveal(loc.Path, revealTarget{selection: &loc})
}

// editorNavigationShortcuts binds going back and forward in an editor pane.
func (a *app) editorNavigationShortcuts() {
	ui.Shortcut(ui.Ctrl, ui.KeyMinus, a.editorBack)
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyMinus, a.editorForward)
}
