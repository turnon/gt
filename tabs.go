package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// tab is one open tab: a workspace path shown in the header.
type tab struct {
	ID   int
	Path string
}

// tabTitle is the label of a tab: the workspace folder's name.
func tabTitle(t tab) string { return workspaceLabel(t.Path) }

// activeWorkspacePeek returns the workspace the active tab shows, without
// subscribing the caller.
func (a *app) activeWorkspacePeek() *workspace {
	tabs := a.tabs.Peek()
	i := a.activeTab.Peek()
	if i < 0 || i >= len(tabs) {
		return nil
	}
	return workspaceByPath(a.workspaces.Peek(), tabs[i].Path)
}

// tabByID finds an open tab.
func (a *app) tabByID(id int) *tab {
	tabs := a.tabs.Peek()
	for i := range tabs {
		if tabs[i].ID == id {
			return &tabs[i]
		}
	}
	return nil
}

// workspaceByPath finds a workspace entry.
func workspaceByPath(list []workspace, path string) *workspace {
	for i := range list {
		if list[i].Path == path {
			return &list[i]
		}
	}
	return nil
}

// showAddTab opens the panel that chooses an existing workspace or makes a
// new one from a folder.
func (a *app) showAddTab() {
	a.addTabErr.Set("")
	if strings.TrimSpace(a.addTabPath.Peek()) == "" {
		if ws := a.activeWorkspacePeek(); ws != nil {
			a.addTabPath.Set(ws.Path)
		} else if cwd, err := os.Getwd(); err == nil {
			a.addTabPath.Set(cwd)
		}
	}
	a.addTabOpen.Set(true)
}

// addTabForPath opens a tab for a workspace, adding the workspace first
// when the config does not list it.
func (a *app) addTabForPath(path string) {
	path = normalizeWorkspacePath(path)
	if path == "" {
		a.addTabErr.Set("Choose a folder for the workspace.")
		return
	}
	ws, err := a.ensureWorkspace(path)
	if err != nil {
		a.addTabErr.Set(err.Error())
		return
	}

	a.nextTabID++
	tabs := append(append([]tab(nil), a.tabs.Peek()...), tab{ID: a.nextTabID, Path: ws.Path})
	a.tabs.Set(tabs)
	a.activeTab.Set(len(tabs) - 1)
	a.filesExpanded.Add(ws.Path)
	a.addTabOpen.Set(false)
	a.addTabErr.Set("")
	a.persistConfig()
}

// createWorkspaceTab makes a workspace from the folder typed in the new-tab
// panel and opens it.
func (a *app) createWorkspaceTab() {
	path := strings.TrimSpace(a.addTabPath.Peek())
	if path == "" {
		a.addTabErr.Set("Choose a folder for the workspace.")
		return
	}
	a.addTabForPath(path)
}

// ensureWorkspace adds a workspace when it is not in the configuration,
// and checks that the folder exists. A new workspace holds one sub-window
// that lists the kinds it can become, so the user picks what it opens
// with.
func (a *app) ensureWorkspace(path string) (workspace, error) {
	info, err := os.Stat(path)
	if err != nil {
		return workspace{}, fmt.Errorf("cannot use %s: %v", path, err)
	}
	if !info.IsDir() {
		return workspace{}, fmt.Errorf("%s is not a folder", path)
	}

	list := append([]workspace(nil), a.workspaces.Peek()...)
	if existing := workspaceByPath(list, path); existing != nil {
		return *existing, nil
	}
	ws := workspace{Path: path, Layout: newWorkspaceLayout()}
	list = append(list, ws)
	a.workspaces.Set(list)
	a.rebuildRoots(list)
	return ws, nil
}

// browseWorkspace asks the system for a folder and puts it in the new-tab
// panel's path field.
func (a *app) browseWorkspace() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      a.win,
		Title:       "Choose workspace folder",
		ButtonLabel: "Choose",
		Directory:   true,
	})
	if err != nil {
		a.post(func() { a.addTabErr.Set(err.Error()) })
		return
	}
	if len(paths) > 0 {
		path := paths[0]
		a.post(func() { a.addTabPath.Set(path) })
	}
}

// askCloseTab asks before closing a tab. The workspace stays in the
// configuration.
func (a *app) askCloseTab(id int) {
	tabs := a.tabs.Peek()
	for _, t := range tabs {
		if t.ID != id {
			continue
		}
		a.pendingCloseID = id
		a.closeTabTitle.Set(fmt.Sprintf("Close tab %q?", tabTitle(t)))
		a.closeTabMessage.Set(t.Path + "\nThe workspace stays in ~/.gt97.json.")
		a.closeTabOpen.Set(true)
		return
	}
}

// closePendingTab closes the tab the confirmation dialog named.
func (a *app) closePendingTab() {
	id := a.pendingCloseID
	tabs := append([]tab(nil), a.tabs.Peek()...)
	at := -1
	for i, t := range tabs {
		if t.ID == id {
			at = i
			break
		}
	}
	if at < 0 {
		return
	}

	active := a.activeTab.Peek()
	tabs = append(tabs[:at], tabs[at+1:]...)
	switch {
	case len(tabs) == 0:
		active = 0
	case at < active:
		active--
	case at == active && active >= len(tabs):
		active = len(tabs) - 1
	}
	a.tabs.Set(tabs)
	a.activeTab.Set(active)
	a.closeTabProcesses(id)
	a.persistConfig()
}

// persistConfig writes the open tabs and workspaces to ~/.gt97.json.
func (a *app) persistConfig() {
	path := a.configPath
	if path == "" {
		path = gtConfigPath()
	}
	if path == "" {
		return
	}
	tabs := a.tabs.Peek()
	cfg := workspaceConfig{
		Tabs:       make([]string, 0, len(tabs)),
		Workspaces: a.workspaces.Peek(),
	}
	for _, t := range tabs {
		cfg.Tabs = append(cfg.Tabs, t.Path)
	}
	if err := writeConfig(path, cfg); err != nil {
		a.toast(fmt.Sprintf("Cannot save %s: %v", path, err))
	}
}

// newWorkspaceSignals makes the tab and workspace state of an app.
func (a *app) newWorkspaceSignals() {
	a.tabs = ui.NewSignalFunc[[]tab](nil, nil)
	a.activeTab = ui.NewSignal(0)
	a.workspaces = ui.NewSignalFunc[[]workspace](nil, nil)
	a.addTabOpen = ui.NewSignal(false)
	a.addTabPath = ui.NewSignal("")
	a.addTabErr = ui.NewSignal("")
	a.closeTabOpen = ui.NewSignal(false)
	a.closeTabTitle = ui.NewSignal("")
	a.closeTabMessage = ui.NewSignal("")
}

// editorKeyAt names the editor pane a layout pane is.
func (a *app) editorKeyAt(key paneKey) editorKey {
	return editorKey{path: a.panePath(key), cell: key.cell}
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
// the one the active tab's workspace remembers, else the first editor of an
// open tab.
func (a *app) fileEditorKey() (editorKey, bool) {
	tabs := a.tabs.Peek()
	if len(tabs) == 0 {
		return editorKey{}, false
	}
	i := a.activeTab.Peek()
	if i < 0 || i >= len(tabs) {
		i = 0
	}
	active := tabs[i]
	if key, ok := a.rememberedEditor(active.Path); ok {
		return key, true
	}
	for _, t := range tabs {
		if t.Path == active.Path {
			continue
		}
		if key, ok := a.rememberedEditor(t.Path); ok {
			return key, true
		}
	}
	return editorKey{}, false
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
		// A folder opens in the tree, not in the editor.
		if info, err := os.Stat(path); err == nil && info.IsDir() {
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
	// A click on a line's change in the gutter shows its diff against HEAD,
	// as Git's gutter marks it.
	f.State.OnGutterClick = func(line int) { a.showEditorDiff(key, f, line) }
	// The language server of the file, when it has one, answers what the
	// editor asks of it: completions, hovers, definitions and references.
	f.State.OnCompletion = func(req editor.CompletionRequest) { a.languageServers.complete(f, req) }
	f.State.OnHover = func(req editor.HoverRequest) { a.languageServers.hover(f, req) }
	f.State.OnDefinition = func(offset int) { a.languageServers.definition(f, key, offset) }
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
// when it is.
func (a *app) openEditorFile(path string) {
	key, ok := a.fileEditorKey()
	if !ok {
		return
	}
	a.editors.remember(key)
	p := a.editors.paneAt(key)
	tabs := p.Tabs.Peek()
	for i, open := range tabs {
		if open.Path == path {
			p.Active.Set(i)
			return
		}
	}
	f := a.newEditorTab(key, path)
	next := make([]*editorTab, 0, len(tabs)+1)
	next = append(next, tabs...)
	next = append(next, f)
	p.Tabs.Set(next)
	p.Active.Set(len(next) - 1)
	p.TagScroll.ScrollTo(math.MaxFloat32, 0)
	// The base its gutter marks changes against is read with the file: the
	// last read asked for is the one that applies, as it reads HEAD later.
	f.baseRead++
	go a.loadEditorFile(f, f.baseRead)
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
	p.Active.Set(active)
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

// loadEditorFile reads a file off the main thread into its editor, with the
// read of its base marked read, whose text its gutter marks changes against.
func (a *app) loadEditorFile(f *editorTab, read int) {
	info, err := os.Stat(f.Path)
	if err != nil {
		a.post(func() { a.failEditorFile(f, err.Error()) })
		return
	}
	if info.IsDir() {
		a.post(func() { a.failEditorFile(f, "That is a folder, not a file.") })
		return
	}

	data, err := os.ReadFile(f.Path)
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
		base, hasBase = gitHeadText(f.Path)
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
		if target, ok := a.pendingReveal[f.Path]; ok {
			delete(a.pendingReveal, f.Path)
			a.revealEditorPosition(f, target.pos, target.enc)
		}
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
		base, hasBase := gitHeadText(path)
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

// gitHeadText returns HEAD's text of the file at path, the base its editor's
// gutter marks changes against. A file HEAD does not have — an untracked or
// staged-new file, or any file of a repo without commits — is of an empty
// text, as all of it is added. A path outside a Git work tree has no base.
func gitHeadText(path string) (string, bool) {
	dir := filepath.Dir(path)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--is-inside-work-tree").Output()
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		return "", false
	}
	out, err = exec.CommandContext(ctx, "git", "-C", dir, "show", "HEAD:./"+filepath.Base(path)).Output()
	if err != nil {
		return "", true
	}
	return string(out), true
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
	target := f.Path
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".*-tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := f.State.Buffer.WriteTo(tmp); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if info, err := os.Stat(target); err == nil {
		_ = os.Chmod(name, info.Mode().Perm())
	}
	if err := os.Rename(name, target); err != nil {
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
	f := tabs[i]
	if !f.State.Buffer.Modified() {
		a.closeEditorFile(key, i)
		return
	}
	a.pendingCloseFile = f
	a.pendingCloseKey = key
	a.closeFileTitle.Set("Close " + f.Name + "?")
	a.closeFileMessage.Set(f.Path + "\nIt has unsaved changes.")
	a.closeFileOpen.Set(true)
}

// discardPendingEditorFile closes the tag whose file has unsaved changes,
// throwing them away.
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
}

// savePendingEditorFile saves the file of the close confirmation, then
// closes its tag.
func (a *app) savePendingEditorFile() {
	f := a.pendingCloseFile
	key := a.pendingCloseKey
	a.pendingCloseFile = nil
	if f == nil {
		return
	}
	if err := a.saveEditorFile(f); err != nil {
		a.toast(fmt.Sprintf("Cannot save %s: %v", f.Name, err))
		return
	}
	if i := a.editorTabIndex(key, f); i >= 0 {
		a.closeEditorFile(key, i)
	}
}
