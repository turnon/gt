package main

import (
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// termView fills the room a pane gives its terminal, and termErrText wraps
// why one could not start.
var (
	termView    = s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	termErrText = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(4))
)

// initTerminals prepares the terminal panes: each runs its own shell, made
// when the pane is first drawn. Tests replace newTerminal to draw the panes
// without one.
func (a *app) initTerminals() {
	a.terms = map[paneKey]*terminal.Terminal{}
	a.termErrs = map[paneKey]string{}
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		// The font matches the panes' other output, and no theme leaves the
		// terminal the colors of the window's appearance.
		return terminal.New(terminal.Options{
			Dir:  dir,
			Font: terminal.Font{Size: 12},
		})
	}
}

// terminalAt returns the terminal of one terminal pane, starting its shell
// in the pane's folder on first use. A pane whose shell could not start
// returns why, kept so that the failure is not tried again on every frame.
func (a *app) terminalAt(key paneKey) (*terminal.Terminal, string) {
	if t := a.terms[key]; t != nil {
		return t, ""
	}
	if msg := a.termErrs[key]; msg != "" {
		return nil, msg
	}
	t, err := a.newTerminal(a.PaneWorkspace(key))
	if err != nil {
		msg := err.Error()
		a.termErrs[key] = msg
		return nil, msg
	}
	a.terms[key] = t
	return t, ""
}

// stopTerminal forgets a pane's terminal and hangs its shell up off the
// main thread.
func (a *app) stopTerminal(key paneKey) {
	t := a.terms[key]
	delete(a.terms, key)
	delete(a.termErrs, key)
	if t != nil {
		go t.Close()
	}
}

// stopTerminals closes the terminals of the panes sel takes, as a pane, a
// tab, or the window closes them.
func (a *app) stopTerminals(sel func(paneKey) bool) {
	for key := range a.terms {
		if sel(key) {
			a.stopTerminal(key)
		}
	}
	for key := range a.termErrs {
		if sel(key) {
			delete(a.termErrs, key)
		}
	}
}

// terminalBody is a terminal pane: the pane's folder in the user's shell,
// with the keys, scrollback and copy and paste of a terminal app.
func (a *app) terminalBody(key paneKey) {
	term, msg := a.terminalAt(key)
	if term == nil {
		ui.Column().Style(s.Gap(4), s.Padding(6, 10)).Children(func() {
			ui.Text("The terminal could not start.").Style(emptyHead)
			ui.Text(msg).Style(termErrText)
		})
		return
	}
	terminal.View(term).Style(termView)
}
