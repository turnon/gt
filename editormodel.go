package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// editorKey names one editor pane: its workspace's folder and the layout
// node of that workspace. The files open there follow the workspace rather
// than the tab, so two tabs showing the same workspace show the same
// editors, and closing a tab loses none of them.
type editorKey struct {
	path string
	cell string
}

// editorTab is one file open in an editor pane, with the editor state it
// keeps across switches: its text, carets, folds, and scroll.
type editorTab struct {
	Path string
	Name string
	// Root is the workspace folder the file opened from, which decides the
	// language server that serves it with the module it is in.
	Root      string
	State     *editor.State
	Err       *ui.Signal[string]
	Modified  *ui.Signal[bool]
	Truncated *ui.Signal[bool]
	// Deleted says the file is gone from disk while its text stays open: its
	// tag shows it struck through, and saving it brings the file back.
	Deleted *ui.Signal[bool]
	// loaded says the file's text is in State, rather than the empty buffer a
	// tag starts with, so the language server may open it.
	loaded bool
	// pendingLine is the 1-based line restored from opened.json, applied once
	// the file's text has loaded.
	pendingLine int
	// savedLine is the 1-based line last written to opened.json.
	savedLine int
	// baseRead is the read of the base the gutter marks changes against
	// that the editor applies: the last one asked for, as it reads HEAD no
	// earlier than those before it.
	baseRead int
}

// editorPane is one editor pane's files: the tags open in it, the one
// showing, and where its tag strip scrolls.
type editorPane struct {
	Tabs      *ui.Signal[[]*editorTab]
	Active    *ui.Signal[int]
	TagScroll *ui.ScrollState
	reveal    *tagActivation
	// back and forward are the places this pane was before jumping: a
	// definition, a reference, a search match, or another file. Each retains
	// its own history, so going back in one pane never moves another.
	back    []editorLocation
	forward []editorLocation
}

// activeTab returns the file the pane shows, nil when it has none open.
func (p *editorPane) activeTab() *editorTab {
	tabs := p.Tabs.Get()
	i := p.Active.Get()
	if i < 0 || i >= len(tabs) {
		return nil
	}
	return tabs[i]
}

// activate chooses the tab at i and marks it to be scrolled into view.
func (p *editorPane) activate(i int) {
	tabs := p.Tabs.Peek()
	if i >= 0 && i < len(tabs) && tabs[i] != nil {
		p.reveal.activate(tabs[i].Path)
	}
	p.Active.Set(i)
}

// editorModel is the editor panes' state: the files open in each pane, and
// the pane of each workspace the user viewed or edited last, where a file
// opened from the tree shows. It is the state the views make their elements
// from, and holds nothing of those elements: they go as their pane leaves
// the tab showing it, and come again from this.
//
// A pane's state is worth keeping exactly as long as its workspace's layout
// places that pane, which reap enforces. Layout node ids are UUID7s and are
// never reused, so state kept past its pane can never come back on a new one.
type editorModel struct {
	panes map[editorKey]*editorPane
	last  map[string]string
}

// pane returns one editor pane's state, nil when it has none.
func (m *editorModel) pane(key editorKey) *editorPane {
	return m.panes[key]
}

// paneAt returns one editor pane's state, making it on first use.
func (m *editorModel) paneAt(key editorKey) *editorPane {
	if p := m.panes[key]; p != nil {
		return p
	}
	if m.panes == nil {
		m.panes = map[editorKey]*editorPane{}
	}
	p := &editorPane{
		Tabs:      ui.NewSignalFunc[[]*editorTab](nil, nil),
		Active:    ui.NewSignal(-1),
		TagScroll: ui.NewScrollState(),
		reveal:    newTagActivation(),
	}
	m.panes[key] = p
	return p
}

// tags are the files open in one editor pane.
func (m *editorModel) tags(key editorKey) []*editorTab {
	if p := m.panes[key]; p != nil {
		return p.Tabs.Peek()
	}
	return nil
}

// activeTab is the file one editor pane shows, nil when it has none open.
func (m *editorModel) activeTab(key editorKey) *editorTab {
	if p := m.panes[key]; p != nil {
		return p.activeTab()
	}
	return nil
}

// dirty counts the files open in one editor pane with unsaved changes.
func (m *editorModel) dirty(key editorKey) int {
	n := 0
	for _, f := range m.tags(key) {
		if f.State.Buffer.Modified() {
			n++
		}
	}
	return n
}

// remember notes the editor pane the user viewed or edited last, so the next
// file opened from the tree comes to it.
func (m *editorModel) remember(key editorKey) {
	if key.path == "" || key.cell == "" {
		return
	}
	if m.last == nil {
		m.last = map[string]string{}
	}
	m.last[key.path] = key.cell
}

// recall returns the editor pane a file opened from the tree goes to in a
// workspace: the one viewed or edited last when live lists it, else the
// first one live lists.
func (m *editorModel) recall(path string, live []editorKey) (editorKey, bool) {
	if len(live) == 0 {
		return editorKey{}, false
	}
	if cell, ok := m.last[path]; ok {
		for _, key := range live {
			if key.cell == cell {
				return key, true
			}
		}
	}
	return live[0], true
}

// tabsAt are the files open in the editor panes at exactly path.
func (m *editorModel) tabsAt(path string) []*editorTab {
	var out []*editorTab
	for _, p := range m.panes {
		for _, f := range p.Tabs.Peek() {
			if f.Path == path {
				out = append(out, f)
			}
		}
	}
	return out
}

// tabsWithin are the files open in the editor panes at path or under it, as
// of a folder that went away.
func (m *editorModel) tabsWithin(path string) []*editorTab {
	prefix := path + string(filepath.Separator)
	var out []*editorTab
	for _, p := range m.panes {
		for _, f := range p.Tabs.Peek() {
			if f.Path == path || strings.HasPrefix(f.Path, prefix) {
				out = append(out, f)
			}
		}
	}
	return out
}

// forget drops one editor pane's state, and what it remembered of it.
func (m *editorModel) forget(key editorKey) {
	delete(m.panes, key)
	if m.last[key.path] == key.cell {
		delete(m.last, key.path)
	}
}

// reap drops the state of the editor panes live does not list, and returns
// the files they had open.
func (m *editorModel) reap(live map[editorKey]bool) []*editorTab {
	var gone []*editorTab
	for key, p := range m.panes {
		if !live[key] {
			gone = append(gone, p.Tabs.Peek()...)
			m.forget(key)
		}
	}
	return gone
}

// liveEditors is the editor panes the configured workspaces place: a pane's
// state is worth keeping exactly while its workspace's layout places it. A
// tab that closes places none of them again, as the layout belongs to the
// workspace rather than the tab.
func (a *app) liveEditors() map[editorKey]bool {
	live := map[editorKey]bool{}
	for _, ws := range a.Workspaces.Peek() {
		layout := *defaultLayout()
		if ws.Layout != nil {
			layout = *ws.Layout
		}
		for _, node := range editorPanes(layout) {
			if node.ID == "" {
				continue
			}
			live[editorKey{path: ws.ID, cell: node.ID}] = true
		}
	}
	return live
}

// syncEditors drops the files open in the editor panes the workspaces no
// longer place: a pane that was closed, and those of a workspace taken out of
// the configuration. Their files go with their pane, as the confirmation
// closing a pane says.
func (a *app) syncEditors() {
	for _, f := range a.editors.reap(a.liveEditors()) {
		if len(a.editors.tabsAt(f.Path)) == 0 {
			a.languageServers.closeDocument(f)
		}
	}
}
