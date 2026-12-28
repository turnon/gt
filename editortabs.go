package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// editorKeyAt names the editor pane a layout pane is.
func (a *app) editorKeyAt(key paneKey) editorKey {
	return editorKey{path: a.PaneWorkspace(key), cell: key.Cell}
}

// editorPaneKeys lists the editor panes of a workspace, in reading order.
func (a *app) editorPaneKeys(path string) []editorKey {
	var keys []editorKey
	for _, node := range editorPanes(a.workspaceLayout(path)) {
		if node.ID == "" {
			continue
		}
		keys = append(keys, editorKey{path: path, cell: node.ID})
	}
	return keys
}

// rememberedEditor returns the editor pane a file opened from the tree goes
// to in a workspace: the one viewed or edited last, else the first one.
func (a *app) rememberedEditor(path string) (editorKey, bool) {
	return a.editors.recall(path, a.editorPaneKeys(path))
}

// fileEditorKey returns the editor pane a file opened from the tree goes to:
// the one the active tab's workspace remembers, if that workspace has an
// editor pane. Files never open in another workspace's editor.
func (a *app) fileEditorKey() (editorKey, bool) {
	tabs := a.Tabs.Peek()
	if len(tabs) == 0 {
		return editorKey{}, false
	}
	i := a.ActiveTab.Peek()
	if i < 0 || i >= len(tabs) {
		i = 0
	}
	return a.rememberedEditor(tabs[i].Workspace)
}

// activeEditorTab returns the file showing in the editor pane the next
// opened file comes to, nil when there is none.
func (a *app) activeEditorTab() *editorTab {
	key, ok := a.fileEditorKey()
	if !ok {
		return nil
	}
	return a.editors.activeTab(key)
}

// watchSelectedFile opens the file the tree chooses in an editor pane.
func (a *app) watchSelectedFile() {
	ui.Watch(func() string { return a.fileSel.Get() }, func(path, prev string) {
		if path == prev || path == "" {
			return
		}
		// A reveal made for an editor tag chose its row: the tag is open
		// already, so it must not be opened again, possibly through another
		// path spelling as a symlink is.
		if a.skipTreeSelOpen == path {
			a.skipTreeSelOpen = ""
			return
		}
		a.skipTreeSelOpen = ""
		// A folder opens in the tree, not in the editor.
		if info, err := a.backend.Stat(path); err == nil && info.Dir {
			return
		}
		a.openEditorFile(path)
	})
}

// editorReadLimit is how much of a file an editor reads; larger files are
// shown cut short.
const editorReadLimit = 512 * 1024

// newEditorTab makes an editor tag for path in the editor pane key names,
// with its language server and editor callbacks wired up.
func (a *app) newEditorTab(key editorKey, path string) *editorTab {
	name := filepath.Base(path)
	f := &editorTab{
		Path:      path,
		Name:      name,
		Root:      key.path,
		Err:       ui.NewSignal(""),
		Modified:  ui.NewSignal(false),
		Truncated: ui.NewSignal(false),
		Deleted:   ui.NewSignal(false),
		State: &editor.State{
			Buffer:      editor.NewBuffer(""),
			ReadOnly:    true, // until the file is read
			LineNumbers: editor.LineNumbersOn,
			Placeholder: "Loading…",
			Label:       name,
		},
	}
	f.savedLine = 1
	// A click on a line's change in the gutter shows its diff against HEAD,
	// as Git's gutter marks it.
	f.State.OnGutterClick = func(line int) { a.showEditorDiff(key, f, line) }
	// The language server of the file, when it has one, answers what the
	// editor asks of it: completions, hovers, definitions and references.
	f.State.OnCompletion = func(req editor.CompletionRequest) { a.languageServers.complete(f, req) }
	f.State.OnHover = func(req editor.HoverRequest) { a.languageServers.hover(f, req) }
	f.State.OnDefinition = func(offset int) { a.languageServers.definition(f, key, offset) }
	// A hover can be longer than the window, as a long definition is:
	// scroll it inside a bounded panel instead of running past the edge.
	f.State.RenderHover = func(panel ui.Element, h *editor.HoverCard) {
		ui.ScrollView().Style(s.MaxHeight(360), s.Width(s.Fill)).Children(func() {
			body := ui.Column()
			body.Children(func() {
				editor.DefaultHover(body, h)
			})
		})
	}
	f.State.OnInput = func(ev editor.InputEvent) bool {
		// A double click in the references preview goes to the caller it
		// shows, closing the layer.
		if ev.Kind == editor.InputPointerDown && ev.Button == 0 && ev.Clicks == 2 &&
			a.referenceOpen.Peek() && f.State == a.referencePreview.Peek() {
			a.openReferenceSelection()
			return true
		}
		if ev.Kind == editor.InputKeyDown && ev.Key == ui.KeyEscape &&
			a.referenceOpen.Peek() && f.State == a.referencePreview.Peek() {
			a.closeReferences()
			return true
		}
		if ev.Kind == editor.InputKeyDown && ev.Key == ui.KeyF12 && ev.Mods == ui.Shift {
			a.languageServers.references(f, key, f.State.Cursor())
			return true
		}
		// Save the caret line when it changes, not on every keystroke, after
		// the editor has applied the event.
		if ev.Kind == editor.InputKeyDown || ev.Kind == editor.InputPointerDown ||
			ev.Kind == editor.InputText && strings.Contains(ev.Text, "\n") {
			a.post(func() { a.saveEditorLine(f) })
		}
		return false
	}
	f.State.ContextMenu = func(m *ui.Menu) {
		m.Item("Find References").Shortcut(ui.Shift, ui.KeyF12).OnClick(func() {
			a.languageServers.references(f, key, f.State.Cursor())
		})
	}
	return f
}

// openEditorFile shows path in the editor pane the user viewed or edited
// last, as a new tag when it is not open there yet, and as the one chosen
// when it is. The place the pane leaves is kept in its history, for going
// back to.
func (a *app) openEditorFile(path string) {
	key, ok := a.fileEditorKey()
	if !ok {
		return
	}
	p := a.editors.paneAt(key)
	tabs := p.Tabs.Peek()
	active := p.Active.Peek()
	for i, open := range tabs {
		if open.Path == path {
			if i != active {
				a.recordEditorNavigation(key)
			}
			a.editors.remember(key)
			if i != active {
				p.activate(i)
			} else {
				p.Active.Set(i)
			}
			a.saveOpened()
			return
		}
	}
	a.recordEditorNavigation(key)
	a.openEditorFileIn(key, path)
}

// openEditorFileIn shows path in key's editor pane without recording a
// navigation: a new tag when it is not open there yet, and the one chosen
// when it is.
func (a *app) openEditorFileIn(key editorKey, path string) *editorTab {
	a.editors.remember(key)
	p := a.editors.paneAt(key)
	tabs := p.Tabs.Peek()
	for i, open := range tabs {
		if open.Path == path {
			p.activate(i)
			return open
		}
	}
	f := a.newEditorTab(key, path)
	next := make([]*editorTab, 0, len(tabs)+1)
	next = append(next, tabs...)
	next = append(next, f)
	p.Tabs.Set(next)
	p.activate(len(next) - 1)
	a.saveOpened()
	// The base its gutter marks changes against is read with the file: the
	// last read asked for is the one that applies, as it reads HEAD later.
	f.baseRead++
	go a.loadEditorFile(f, f.baseRead)
	return f
}

// closeEditorFile closes tag i of an editor pane, choosing the file after
// it, or the one before when it was the last.
func (a *app) closeEditorFile(key editorKey, i int) {
	p := a.editors.pane(key)
	if p == nil {
		return
	}
	tabs := p.Tabs.Peek()
	if i < 0 || i >= len(tabs) {
		return
	}
	f := tabs[i]
	active := p.Active.Peek()
	oldActive := p.activeTab()
	next := make([]*editorTab, 0, len(tabs)-1)
	next = append(next, tabs[:i]...)
	next = append(next, tabs[i+1:]...)
	p.Tabs.Set(next)
	switch {
	case len(next) == 0:
		active = -1
	case active > i:
		active--
	case active == i && active >= len(next):
		active = len(next) - 1
	}
	if len(next) > 0 && active >= 0 && active < len(next) && next[active] != oldActive {
		p.activate(active)
	} else {
		p.Active.Set(active)
	}
	a.saveOpened()
	// The file the tag showed goes with it: no editor shows it any more,
	// so its language server closes the document.
	if len(a.editors.tabsAt(f.Path)) == 0 {
		a.languageServers.closeDocument(f)
	}
}

// showEditorDiff shows the changes against HEAD at the line clicked in an
// editor's gutter: the editor pane's diff, scrolled to the change that line
// is in. A click on a line without a change selects it, as a gutter click
// does.
func (a *app) showEditorDiff(key editorKey, f *editorTab, line int) {
	if f.State.DiffBase == nil {
		selectEditorLine(f, line)
		a.saveOpened()
		return
	}
	d := &editor.DiffState{Old: f.State.DiffBase, New: f.State.Buffer, Layout: editor.DiffUnified, ExpandUnchanged: true}
	i := editorHunkAt(d.Hunks(), line, f.State.Buffer.LineCount())
	if i < 0 {
		selectEditorLine(f, line)
		return
	}
	d.GoToHunk(i)
	a.diffState = d
	a.diffTab = f
	a.diffKey = key
	a.diffOpen.Set(true)
}

// editorHunkAt returns the change holding new line, as the editor's gutter
// marks it, or -1: the lines a change deletes after the text's last line go
// with that last line, as they do in the gutter.
func editorHunkAt(hunks []editor.DiffHunk, line, lines int) int {
	for i, h := range hunks {
		if h.NewStart <= line && line < h.NewEnd || h.NewStart == h.NewEnd && h.NewStart == line {
			return i
		}
	}
	if k := len(hunks) - 1; k >= 0 && line == lines-1 {
		if h := hunks[k]; h.NewStart == h.NewEnd && h.NewStart >= lines {
			return k
		}
	}
	return -1
}

// selectEditorLine selects the line of an editor's gutter that was clicked,
// as the editor's own gutter click does when no diff takes the click.
func selectEditorLine(f *editorTab, line int) {
	b := f.State.Buffer
	if line < 0 || line >= b.LineCount() {
		return
	}
	start := b.Offset(editor.Pos{Line: line})
	end := b.Len()
	if line+1 < b.LineCount() {
		end = b.Offset(editor.Pos{Line: line + 1})
	}
	f.State.Select(start, end)
}

// saveEditorLine writes opened.json when f's caret moved to another line.
func (a *app) saveEditorLine(f *editorTab) {
	if f.pendingLine > 0 || f.State == nil {
		return
	}
	line := f.State.CursorPos().Line + 1
	if line == f.savedLine {
		return
	}
	a.saveOpened()
}

// loadEditorFile reads a file off the main thread into its editor, with the
// read of its base marked read, whose text its gutter marks changes against.
func (a *app) loadEditorFile(f *editorTab, read int) {
	info, err := a.backend.Stat(f.Path)
	if err != nil {
		a.post(func() { a.failEditorFile(f, err.Error()) })
		return
	}
	if info.Dir {
		a.post(func() { a.failEditorFile(f, "That is a folder, not a file.") })
		return
	}

	data, err := a.backend.ReadFile(f.Path)
	if err != nil {
		a.post(func() { a.failEditorFile(f, err.Error()) })
		return
	}
	truncated := len(data) > editorReadLimit
	text := string(data)
	if truncated {
		text = string(data[:editorReadLimit]) + "\n…"
	}
	// The changes the gutter marks are against HEAD, as Git's: the working
	// tree may be dirty already, and saving leaves the marks until the
	// change is committed. A truncated copy cannot tell them, having lost
	// what follows the cut.
	base, hasBase := "", false
	if !truncated {
		base, hasBase = a.backend.GitHeadText(f.Path)
	}
	a.post(func() {
		f.State.ReadOnly = truncated
		f.State.Placeholder = "Empty file."
		f.State.Buffer.Reset(text)
		f.State.Buffer.SetLanguage(editor.LanguageFor(f.Path))
		if f.baseRead == read {
			setEditorBase(f, base, hasBase)
		} else {
			// A base read asked for later read HEAD after this one did, and
			// is the one the gutter marks against.
			f.State.Refresh()
		}
		f.Truncated.Set(truncated)
		f.Modified.Set(false)
		f.loaded = true
		a.languageServers.syncDocument(f)
		if f.pendingLine > 0 {
			line := max(min(f.pendingLine-1, f.State.Buffer.LineCount()-1), 0)
			at := f.State.Buffer.Offset(editor.Pos{Line: line})
			f.State.Select(at, at)
			f.pendingLine = 0
		}
		if target, ok := a.pendingReveal[f.Path]; ok {
			delete(a.pendingReveal, f.Path)
			a.applyRevealTarget(f, target)
		}
		a.saveOpened()
	})
}

// setEditorBase sets the text the editor's gutter marks its changes
// against, HEAD's, as Git's do: an empty one for a file HEAD does not have,
// and none for a path outside a work tree.
func setEditorBase(f *editorTab, base string, hasBase bool) {
	if hasBase {
		f.State.DiffBase = editor.NewBuffer(base)
	} else {
		f.State.DiffBase = nil
	}
	f.State.Refresh()
}

// reloadEditorBase reads HEAD's text of the file again, the base its gutter
// marks its changes against, keeping the buffer as it is: a commit moves
// HEAD while the file open stays as the user's.
func (a *app) reloadEditorBase(f *editorTab) {
	if f.Truncated.Peek() {
		// A truncated copy lost what follows its cut, and cannot tell them.
		return
	}
	f.baseRead++
	read := f.baseRead
	path := f.Path
	go func() {
		base, hasBase := a.backend.GitHeadText(path)
		a.post(func() {
			// A base read asked for later reads HEAD no earlier than this
			// one, and is the base that applies.
			if f.baseRead != read {
				return
			}
			setEditorBase(f, base, hasBase)
		})
	}()
}

// failEditorFile shows why a file could not be read.
func (a *app) failEditorFile(f *editorTab, msg string) {
	f.Err.Set(msg)
	f.State.Placeholder = "Cannot show this file."
	f.State.Refresh()
}

// saveActiveEditor saves the file of the editor pane, as ⌘S does, or the
// file the references preview is editing while its layer shows.
func (a *app) saveActiveEditor() {
	f := a.activeEditorTab()
	if a.referenceOpen.Peek() && a.referencePreviewTab != nil {
		f = a.referencePreviewTab
	}
	if f == nil || !f.State.Buffer.Modified() {
		return
	}
	if err := a.saveEditorFile(f); err != nil {
		a.toast(fmt.Sprintf("Cannot save %s: %v", f.Name, err))
		return
	}
	a.toast("Saved " + f.Name)
}

// saveEditorFile writes the editor's text back to its file, as it was
// read, with each line's ending, and marks the editor saved.
func (a *app) saveEditorFile(f *editorTab) error {
	if f.State.ReadOnly {
		return fmt.Errorf("%s is read-only", f.Name)
	}
	var data bytes.Buffer
	if _, err := f.State.Buffer.WriteTo(&data); err != nil {
		return err
	}
	if err := a.backend.WriteFileAtomic(f.Path, data.Bytes()); err != nil {
		return err
	}
	f.State.Buffer.MarkSaved()
	f.Modified.Set(false)
	// Saving a file that went recreates it, so its tag stops showing it gone.
	if f.Deleted.Peek() {
		a.setEditorDeleted(f, false)
	}
	a.languageServers.saveDocument(f)
	// The saved text is the working tree's now: the tree marks what differs
	// from HEAD, which a save does not change.
	a.refreshGitStatus()
	a.saveOpened()
	return nil
}

// editorTabIndex finds the tag of an open file in an editor pane.
func (a *app) editorTabIndex(key editorKey, f *editorTab) int {
	for i, open := range a.editors.tags(key) {
		if open == f {
			return i
		}
	}
	return -1
}

// askCloseEditorFile closes a tag, asking first when its file has unsaved
// changes.
func (a *app) askCloseEditorFile(key editorKey, i int) {
	tabs := a.editors.tags(key)
	if i < 0 || i >= len(tabs) {
		return
	}
	a.askCloseEditorFiles(key, []*editorTab{tabs[i]})
}

// askCloseOtherEditorFiles closes every tag of an editor pane except f.
func (a *app) askCloseOtherEditorFiles(key editorKey, f *editorTab) {
	tabs := a.editors.tags(key)
	targets := make([]*editorTab, 0, len(tabs))
	for _, t := range tabs {
		if t != f {
			targets = append(targets, t)
		}
	}
	a.askCloseEditorFiles(key, targets)
}

// askCloseEditorFilesToRight closes the tags of an editor pane after f.
func (a *app) askCloseEditorFilesToRight(key editorKey, f *editorTab) {
	i := a.editorTabIndex(key, f)
	if i < 0 {
		return
	}
	tabs := a.editors.tags(key)
	a.askCloseEditorFiles(key, append([]*editorTab(nil), tabs[i+1:]...))
}

// askCloseAllEditorFiles closes every tag of an editor pane.
func (a *app) askCloseAllEditorFiles(key editorKey) {
	tabs := a.editors.tags(key)
	a.askCloseEditorFiles(key, append([]*editorTab(nil), tabs...))
}

// askCloseEditorFiles closes the files of an editor pane, asking first about
// each one with unsaved changes and closing none of them until those are
// answered. The clean files go last, so canceling a confirmation leaves them
// open.
func (a *app) askCloseEditorFiles(key editorKey, targets []*editorTab) {
	if len(targets) == 0 {
		return
	}
	a.pendingCloseKey = key
	a.pendingCloseFile = nil
	a.pendingCloseTargets = append([]*editorTab(nil), targets...)
	a.pendingCloseDirty = nil
	for _, f := range targets {
		if a.editorTabIndex(key, f) >= 0 && f.State.Buffer.Modified() {
			a.pendingCloseDirty = append(a.pendingCloseDirty, f)
		}
	}
	a.continueCloseEditorFiles()
}

// continueCloseEditorFiles asks about the next edited file, or closes the
// pane's requested files once every edited one is answered.
func (a *app) continueCloseEditorFiles() {
	key := a.pendingCloseKey
	for len(a.pendingCloseDirty) > 0 {
		f := a.pendingCloseDirty[0]
		a.pendingCloseDirty = a.pendingCloseDirty[1:]
		if a.editorTabIndex(key, f) < 0 || !f.State.Buffer.Modified() {
			continue
		}
		a.pendingCloseFile = f
		a.closeFileTitle.Set("Close " + f.Name + "?")
		a.closeFileMessage.Set(f.Path + "\nIt has unsaved changes.")
		a.closeFileOpen.Set(true)
		return
	}
	a.pendingCloseFile = nil
	targets := a.pendingCloseTargets
	a.pendingCloseTargets = nil
	for _, f := range targets {
		if i := a.editorTabIndex(key, f); i >= 0 {
			a.closeEditorFile(key, i)
		}
	}
	a.pendingCloseKey = editorKey{}
}

// cancelPendingEditorClose forgets the files a close confirmation would have
// closed, keeping every one of them open.
func (a *app) cancelPendingEditorClose() {
	a.pendingCloseFile = nil
	a.pendingCloseDirty = nil
	a.pendingCloseTargets = nil
	a.pendingCloseKey = editorKey{}
}

// discardPendingEditorFile closes the tag whose file has unsaved changes,
// throwing them away, and continues closing the files that asked for it.
func (a *app) discardPendingEditorFile() {
	f := a.pendingCloseFile
	key := a.pendingCloseKey
	a.pendingCloseFile = nil
	if f == nil {
		return
	}
	if i := a.editorTabIndex(key, f); i >= 0 {
		a.closeEditorFile(key, i)
	}
	a.continueCloseEditorFiles()
}

// savePendingEditorFile saves the file of the close confirmation, then
// closes its tag and continues closing the files that asked for it.
func (a *app) savePendingEditorFile() {
	f := a.pendingCloseFile
	key := a.pendingCloseKey
	a.pendingCloseFile = nil
	if f == nil {
		return
	}
	if err := a.saveEditorFile(f); err != nil {
		a.toast(fmt.Sprintf("Cannot save %s: %v", f.Name, err))
		a.pendingCloseDirty = nil
		a.pendingCloseTargets = nil
		a.pendingCloseKey = editorKey{}
		return
	}
	if i := a.editorTabIndex(key, f); i >= 0 {
		a.closeEditorFile(key, i)
	}
	a.continueCloseEditorFiles()
}
