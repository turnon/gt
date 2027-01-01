package main

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/turnon/editor/lib/shellenv"
	"github.com/turnon/gt/shellsetup"
)

// termView fills the room a pane gives its terminal, and termErrText wraps
// why one could not start.
var (
	termView    = s.Of(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	termErrText = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(4))
)

// terminalPane is one terminal pane's tags: each tag is a shell of its own,
// showing its working directory in the pane's header, and the pane shows the
// chosen tag's terminal.
type terminalPane struct {
	app  *app
	key  paneKey
	path string

	// Active is the key of the tag whose terminal the pane shows.
	Active *ui.Signal[string]
	// version changes when tags are added or removed, so the memo listing
	// them refreshes.
	version *ui.Signal[int]

	order []*terminalTag
	tags  map[string]*terminalTag
	seq   int

	// Scroll is where the header's tags scroll sideways.
	Scroll *ui.ScrollState

	reveal *tagActivation
}

// terminalTag is one tag in a terminal pane's header and the shell it runs.
type terminalTag struct {
	key string
	// historyID names the tag's saved scrollback across restarts.
	historyID string
	term      *terminal.Terminal
	err       string
	// dir is the working directory the tag shows, from the workspace folder
	// until the shell reports a change (OSC 7).
	dir *ui.Signal[string]
	// status is the shell activity its prompt markers (OSC 133) report.
	status *ui.Signal[terminal.ShellStatus]
}

// initTerminals prepares the terminal panes: each tag runs its own shell,
// made when the tag is first shown. Tests replace newTerminal to draw the
// panes without one.
func (a *app) initTerminals() {
	a.terms = map[paneKey]*terminal.Terminal{}
	a.termErrs = map[paneKey]string{}
	a.termPanes = map[paneKey]*terminalPane{}
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		sink := a.termSink
		statusSink := a.termStatusSink
		// The font matches the panes' other output, and no theme leaves the
		// terminal the colors of the window's appearance. Shell integration
		// makes zsh report its working directory and shell status for the tag.
		setup, err := shellsetup.SetupTerminal(shellenv.DefaultShell(), a.workspaceShell(dir))
		if err != nil {
			return nil, err
		}
		opts := terminal.Options{
			Dir:              dir,
			Font:             terminal.Font{Size: 12},
			ShellIntegration: true,
		}
		if len(setup.Env) > 0 {
			opts.Env = setup.Env
		}
		if len(setup.Command) > 0 {
			opts.Command = setup.Command
		}
		if setup.Cleanup != nil {
			opts.OnExit = func(int) { setup.Cleanup() }
		}
		if sink != nil {
			opts.OnDirChange = sink
		}
		if statusSink != nil {
			opts.OnShellStatus = statusSink
		}
		term, err := terminal.New(opts)
		if err != nil && setup.Cleanup != nil {
			setup.Cleanup()
		}
		return term, err
	}
}

// termPaneAt returns one terminal pane's tags, making the initial tag on
// first use.
func (a *app) termPaneAt(key paneKey) *terminalPane {
	if p := a.termPanes[key]; p != nil {
		return p
	}
	if a.termPanes == nil {
		a.termPanes = map[paneKey]*terminalPane{}
	}
	// A pane asks for its terminal while its body runs, where signals may
	// only be read: the tags and the initial signal values are set here
	// rather than through addTag, which activates and bumps.
	p := &terminalPane{
		app:     a,
		key:     key,
		path:    a.PaneWorkspace(key),
		version: ui.NewSignal(1),
		tags:    map[string]*terminalTag{},
		Scroll:  ui.NewScrollState(),
		reveal:  newTagActivation(),
	}
	dirs, ids, active := a.restoredTerminalState(key.Cell, p.path)
	for i, dir := range dirs {
		id := ""
		if i < len(ids) {
			id = ids[i]
		}
		if id == "" {
			id = newTerminalTagID()
		}
		t := &terminalTag{
			key:       fmt.Sprintf("tag-%d", i+1),
			historyID: id,
			dir:       ui.NewSignal(dir),
			status:    ui.NewSignal(terminal.ShellStatus{}),
		}
		p.order = append(p.order, t)
		p.tags[t.key] = t
	}
	p.seq = len(p.order)
	p.Active = ui.NewSignal(p.order[active].key)
	a.termPanes[key] = p
	return p
}

// addTag adds a tag for a fresh shell and optionally activates it.
func (p *terminalPane) addTag(activate bool) *terminalTag {
	p.seq++
	t := &terminalTag{
		key:       fmt.Sprintf("tag-%d", p.seq),
		historyID: newTerminalTagID(),
		dir:       ui.NewSignal(p.path),
		status:    ui.NewSignal(terminal.ShellStatus{}),
	}
	p.order = append(p.order, t)
	p.tags[t.key] = t
	if activate {
		p.activate(t.key)
	}
	p.bump()
	return t
}

func (p *terminalPane) bump() {
	p.version.Set(p.version.Peek() + 1)
}

// NewTag adds a tag with a fresh shell in the pane's workspace folder and
// shows it.
func (p *terminalPane) NewTag() {
	p.addTag(true)
	p.app.saveOpened()
}

// tagByKey finds a tag of the pane.
func (p *terminalPane) tagByKey(key string) *terminalTag {
	return p.tags[key]
}

// activeTag is the tag the pane shows, nil when it has none.
func (p *terminalPane) activeTag() *terminalTag {
	return p.tags[p.Active.Peek()]
}

// ShownTag is the active tag, subscribing to Active so the pane redraws when
// the chosen tag changes.
func (p *terminalPane) ShownTag() *terminalTag {
	return p.tags[p.Active.Get()]
}

// TagActive reports whether key is the tag the pane shows.
func (p *terminalPane) TagActive(key string) bool {
	return p.Active.Get() == key
}

// TagDir is the working directory a tag tracks, the whole path.
func (p *terminalPane) TagDir(key string) string {
	p.version.Get()
	t := p.tags[key]
	if t == nil {
		return ""
	}
	return t.dir.Get()
}

// TagStatus is the shell activity a tag's prompt markers report.
func (p *terminalPane) TagStatus(key string) terminal.ShellStatus {
	p.version.Get()
	t := p.tags[key]
	if t == nil {
		return terminal.ShellStatus{}
	}
	return t.status.Get()
}

// terminalTagLabel is what a terminal tag shows of its directory: the last
// folder in the path.
func terminalTagLabel(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Base(dir)
}

// ActivateTag shows the terminal of one tag.
func (p *terminalPane) ActivateTag(key string) {
	if _, ok := p.tags[key]; !ok {
		return
	}
	p.activate(key)
	p.app.saveOpened()
}

func (p *terminalPane) activate(key string) {
	if _, ok := p.tags[key]; !ok {
		return
	}
	p.reveal.activate(key)
	p.Active.Set(key)
	p.app.syncActiveTerminal(p)
}

// setDir updates the working directory a tag shows, once its shell reports
// one.
func (p *terminalPane) setDir(t *terminalTag, dir string) {
	if dir == "" {
		return
	}
	if p.app.c == nil {
		if t.dir.Peek() != dir {
			t.dir.Set(dir)
			p.app.saveOpened()
		}
		return
	}
	p.app.post(func() {
		if p.app.termPanes[p.key] == p && p.tags[t.key] == t && t.dir.Peek() != dir {
			t.dir.Set(dir)
			p.app.saveOpened()
		}
	})
}

// setStatus updates the shell activity a tag shows, once its prompt markers
// report one.
func (p *terminalPane) setStatus(t *terminalTag, status terminal.ShellStatus) {
	if p.app.c == nil {
		t.status.Set(status)
		return
	}
	p.app.post(func() {
		if p.app.termPanes[p.key] == p && p.tags[t.key] == t {
			t.status.Set(status)
		}
	})
}

// ensureTerminal returns the terminal of one tag, starting its shell in the
// tag's directory on first use. A tag whose shell could not start returns
// why, kept so that the failure is not tried again on every frame.
func (p *terminalPane) ensureTerminal(t *terminalTag) (*terminal.Terminal, string) {
	if t.term != nil {
		return t.term, ""
	}
	if t.err != "" {
		return nil, t.err
	}
	p.app.termSink = func(dir string) { p.setDir(t, dir) }
	p.app.termStatusSink = func(status terminal.ShellStatus) { p.setStatus(t, status) }
	dir := t.dir.Peek()
	if dir == "" {
		dir = p.path
	}
	if dir != p.path {
		if st, err := p.app.backend.Stat(dir); err != nil || !st.Dir {
			// The directory a restored tag remembered is gone: start the
			// fresh shell in the pane's workspace folder instead.
			dir = p.path
			p.setDir(t, dir)
		}
	}
	term, err := p.app.newTerminal(dir)
	p.app.termSink = nil
	p.app.termStatusSink = nil
	if err != nil {
		t.err = err.Error()
	} else {
		if history := loadTerminalHistory(p.key.Cell, t.historyID); len(history) > 0 {
			term.Feed(history)
		}
		t.term = term
	}
	p.app.syncActiveTerminal(p)
	return t.term, t.err
}

// syncActiveTerminal updates the pane's active terminal mirrors.
func (a *app) syncActiveTerminal(p *terminalPane) {
	if a.terms == nil {
		a.terms = map[paneKey]*terminal.Terminal{}
	}
	if a.termErrs == nil {
		a.termErrs = map[paneKey]string{}
	}
	t := p.activeTag()
	if t == nil || t.term == nil {
		delete(a.terms, p.key)
	} else {
		a.terms[p.key] = t.term
	}
	if t == nil || t.err == "" {
		delete(a.termErrs, p.key)
	} else {
		a.termErrs[p.key] = t.err
	}
}

// stopTerminalTag hangs up one tag's shell off the main thread.
func (a *app) stopTerminalTag(t *terminalTag) {
	if t.term != nil {
		go t.term.Close()
		t.term = nil
	}
}

// stopTerminal forgets a pane's tags and hangs their shells up off the main
// thread.
func (a *app) stopTerminal(key paneKey) {
	p := a.termPanes[key]
	delete(a.termPanes, key)
	delete(a.terms, key)
	delete(a.termErrs, key)
	if p != nil {
		for _, t := range p.order {
			a.stopTerminalTag(t)
		}
	}
}

// stopTerminals closes the terminals of the panes sel takes, as a pane, a
// tab, or the window closes them.
func (a *app) stopTerminals(sel func(paneKey) bool) {
	for key := range a.termPanes {
		if sel(key) {
			a.stopTerminal(key)
		}
	}
	for key := range a.terms {
		if sel(key) {
			delete(a.terms, key)
		}
	}
	for key := range a.termErrs {
		if sel(key) {
			delete(a.termErrs, key)
		}
	}
}

// CloseTag removes a tag and hangs up its shell. Closing the active tag
// activates a neighbor, or a fresh tag when it was the last.
func (p *terminalPane) CloseTag(key string) {
	p.closeTags(func(k string) bool { return k == key })
}

// CloseOtherTags removes every tag but key, hanging up their shells.
func (p *terminalPane) CloseOtherTags(key string) {
	if p.tags[key] == nil {
		return
	}
	p.closeTags(func(k string) bool { return k != key })
}

// CloseTagsToRight removes the tags after key, hanging up their shells.
func (p *terminalPane) CloseTagsToRight(key string) {
	idx := -1
	for i, t := range p.order {
		if t.key == key {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	right := make(map[string]bool, len(p.order)-idx-1)
	for _, t := range p.order[idx+1:] {
		right[t.key] = true
	}
	p.closeTags(func(k string) bool { return right[k] })
}

// CloseAllTags removes every tag, hanging up their shells.
func (p *terminalPane) CloseAllTags() {
	p.closeTags(func(string) bool { return true })
}

// closeTags removes the tags remove matches and hangs up their shells.
// Closing the active tag activates a neighbor, or a fresh tag when none
// remains.
func (p *terminalPane) closeTags(remove func(key string) bool) {
	defer p.app.saveOpened()
	first := -1
	kept := make([]*terminalTag, 0, len(p.order))
	var removed []*terminalTag
	for i, t := range p.order {
		if remove(t.key) {
			if first < 0 {
				first = i
			}
			removed = append(removed, t)
			continue
		}
		kept = append(kept, t)
	}
	if len(removed) == 0 {
		return
	}
	activeKey := p.Active.Peek()
	activeRemoved := false
	for _, t := range removed {
		if t.key == activeKey {
			activeRemoved = true
		}
		delete(p.tags, t.key)
		if t.historyID != "" {
			deleteTerminalHistory(p.key.Cell, t.historyID)
		}
		p.app.stopTerminalTag(t)
	}
	p.order = kept
	if activeRemoved {
		if len(p.order) == 0 {
			p.addTag(true)
			return
		}
		next := p.order[min(first, len(p.order)-1)]
		p.activate(next.key)
	}
	p.bump()
}

// terminalHeader is the header of a terminal pane: the plus that adds a tag
// and the tags of the pane's shells, each showing its working directory.
func (a *app) terminalHeader(key paneKey) {
	p := a.termPaneAt(key)
	ui.Row().Style(statusRow, s.Align(s.Stretch), s.PaddingLeft(6)).Children(func() {
		el := ui.Button("").
			Style(sessionAddButton).
			Label("New terminal").
			Tooltip("New terminal").
			OnClick(p.NewTag)
		el.Children(func() {
			ui.Icon(plusIcon).Style(s.Width(14), s.Height(14))
		})
		a.terminalTags(p)
	})
}

// terminalTags are the tags of the shells in a terminal pane's header: each
// shows its shell's working directory, with the active tag sharing the
// pane's background and marked with the accent along its top. The strip
// scrolls sideways with a horizontal scroll bar when the tags outgrow the
// header.
func (a *app) terminalTags(p *terminalPane) {
	tags := ui.NewMemoFunc(func() []*terminalTag {
		p.version.Get()
		return append([]*terminalTag(nil), p.order...)
	}, func(x, y []*terminalTag) bool {
		return slices.Equal(x, y)
	})
	ui.Show(func() bool { return len(tags.Get()) > 0 }, func() {
		ui.Row().Style(sessionTagList).KeepScrollbars(true).TrackScroll(p.Scroll).
			ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 4, ThumbWidth: 4, MinLength: 24}).
			ScrollbarAxes(true, false).OnScroll(func(ev ui.ScrollEvent) bool {
			return horizontalWheel(ev, p.Scroll)
		}).Children(func() {
			ui.Box().Style(sessionTagBar)
			ui.For(tags, func(tag *terminalTag) string { return tag.key }, func(tag *terminalTag) {
				key := tag.key
				el := ui.Button("").
					Style(sessionTag, s.When(func() bool { return p.TagActive(key) }, s.Background(s.Palette.Background), s.TextColor(s.Palette.Text))).
					Label(func() string { return terminalTagLabel(p.TagDir(key)) }).
					Tooltip(func() string { return p.TagDir(key) }).
					OnClick(func() { p.ActivateTag(key) }).
					PopoverMenu(func(m *ui.Menu) {
						m.Style(s.Radius(0))
						m.Item("Close").OnClick(func() { p.CloseTag(key) })
						m.Item("Close Others").OnClick(func() { p.CloseOtherTags(key) })
						m.Item("Close to the Right").OnClick(func() { p.CloseTagsToRight(key) })
						m.Item("Close All").OnClick(func() { p.CloseAllTags() })
					})
				el.Children(func() {
					ui.Row().Style(s.Of(sessionTagFace, s.When(func() bool { return p.TagActive(key) }, s.BorderColor(s.Palette.Accent)))).Children(func() {
						ui.Box().Style(s.Of(sessionTagDot,
							s.When(func() bool { return p.TagStatus(key).Phase == terminal.ShellIdle }, s.Background(s.Palette.Accent)),
							s.When(func() bool { return p.TagStatus(key).Phase == terminal.ShellRunning }, s.Background(s.Palette.Warning))))
						ui.Text(func() string { return terminalTagLabel(p.TagDir(key)) }).Style(sessionTagText)
						ui.Button("").Style(editorTagClose).Label("Close terminal").
							OnClick(func() { p.CloseTag(key) }).
							Children(func() {
								ui.Icon(closeIcon).Style(s.Width(10), s.Height(10))
							})
					})
				})
				revealActiveTag(el, key, func() bool { return p.TagActive(key) }, p.reveal)
			})
		})
	})
}

// terminalBody is a terminal pane: the active tag's shell in the pane's
// folder, with the keys, scrollback and copy and paste of a terminal app.
func (a *app) terminalBody(key paneKey) {
	p := a.termPaneAt(key)
	tag := p.ShownTag()
	term, msg := p.ensureTerminal(tag)
	if term == nil {
		ui.Column().Style(s.Gap(4), s.Padding(6, 10)).Children(func() {
			ui.Text("The terminal could not start.").Style(emptyHead)
			ui.Text(msg).Style(termErrText)
		})
		return
	}
	terminal.View(term).Style(termView)
}
