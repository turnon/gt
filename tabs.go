package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// tab is one open tab: a workspace path shown in the header.
type tab struct {
	ID   int
	Path string
}

// editorTab is one file open in an editor pane, with the editor state it
// keeps across switches: its text, carets, folds, and scroll.
type editorTab struct {
	Path      string
	Name      string
	State     *editor.State
	Err       *ui.Signal[string]
	Modified  *ui.Signal[bool]
	Truncated *ui.Signal[bool]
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

// newWorkspaceSignals makes the tab, workspace, and editor state of an
// app.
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
	a.editorTabs = ui.NewSignalFunc[[]*editorTab](nil, nil)
	a.editorActive = ui.NewSignal(-1)
	a.editorTagScroll = ui.NewScrollState()
}

// activeEditorTab returns the file showing in the editor panes, nil when
// none is open. It follows editorTabs and editorActive.
func (a *app) activeEditorTab() *editorTab {
	tabs := a.editorTabs.Get()
	i := a.editorActive.Get()
	if i < 0 || i >= len(tabs) {
		return nil
	}
	return tabs[i]
}

// watchSelectedFile opens the file the tree chooses in an editor pane.
func (a *app) watchSelectedFile() {
	ui.Watch(func() string { return a.fileSel.Get() }, func(path, prev string) {
		if path == prev || path == "" {
			return
		}
		a.openEditorFile(path)
	})
}

// editorReadLimit is how much of a file an editor reads; larger files are
// shown cut short.
const editorReadLimit = 512 * 1024

// openEditorFile shows path in an editor pane, as a new tag when it is not
// open yet, and as the one chosen when it is.
func (a *app) openEditorFile(path string) {
	tabs := a.editorTabs.Peek()
	for i, open := range tabs {
		if open.Path == path {
			a.editorActive.Set(i)
			return
		}
	}

	name := filepath.Base(path)
	f := &editorTab{
		Path:      path,
		Name:      name,
		Err:       ui.NewSignal(""),
		Modified:  ui.NewSignal(false),
		Truncated: ui.NewSignal(false),
		State: &editor.State{
			Buffer:      editor.NewBuffer(""),
			ReadOnly:    true, // until the file is read
			LineNumbers: editor.LineNumbersOn,
			Placeholder: "Loading…",
			Label:       name,
		},
	}
	next := make([]*editorTab, 0, len(tabs)+1)
	next = append(next, tabs...)
	next = append(next, f)
	a.editorTabs.Set(next)
	a.editorActive.Set(len(next) - 1)
	a.editorTagScroll.ScrollTo(math.MaxFloat32, 0)
	go a.loadEditorFile(f)
}

// closeEditorFile closes tab i, choosing the file after it, or the one
// before when it was the last.
func (a *app) closeEditorFile(i int) {
	tabs := a.editorTabs.Peek()
	if i < 0 || i >= len(tabs) {
		return
	}
	active := a.editorActive.Peek()
	next := make([]*editorTab, 0, len(tabs)-1)
	next = append(next, tabs[:i]...)
	next = append(next, tabs[i+1:]...)
	a.editorTabs.Set(next)
	switch {
	case len(next) == 0:
		active = -1
	case active > i:
		active--
	case active == i && active >= len(next):
		active = len(next) - 1
	}
	a.editorActive.Set(active)
}

// loadEditorFile reads a file off the main thread into its editor.
func (a *app) loadEditorFile(f *editorTab) {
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
	a.post(func() {
		f.State.ReadOnly = truncated
		f.State.Placeholder = "Empty file."
		f.State.Buffer.Reset(text)
		f.State.Buffer.SetLanguage(editor.LanguageFor(f.Path))
		f.State.Refresh()
		f.Truncated.Set(truncated)
		f.Modified.Set(false)
	})
}

// failEditorFile shows why a file could not be read.
func (a *app) failEditorFile(f *editorTab, msg string) {
	f.Err.Set(msg)
	f.State.Placeholder = "Cannot show this file."
	f.State.Refresh()
}

// saveActiveEditor saves the file of the editor pane, as ⌘S does.
func (a *app) saveActiveEditor() {
	f := a.activeEditorTab()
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
	return nil
}

// editorTabIndex finds the tag of an open file.
func (a *app) editorTabIndex(f *editorTab) int {
	for i, open := range a.editorTabs.Peek() {
		if open == f {
			return i
		}
	}
	return -1
}

// askCloseEditorFile closes a tag, asking first when its file has unsaved
// changes.
func (a *app) askCloseEditorFile(i int) {
	tabs := a.editorTabs.Peek()
	if i < 0 || i >= len(tabs) {
		return
	}
	f := tabs[i]
	if !f.State.Buffer.Modified() {
		a.closeEditorFile(i)
		return
	}
	a.pendingCloseFile = f
	a.closeFileTitle.Set("Close " + f.Name + "?")
	a.closeFileMessage.Set(f.Path + "\nIt has unsaved changes.")
	a.closeFileOpen.Set(true)
}

// discardPendingEditorFile closes the tag whose file has unsaved changes,
// throwing them away.
func (a *app) discardPendingEditorFile() {
	f := a.pendingCloseFile
	a.pendingCloseFile = nil
	if f == nil {
		return
	}
	if i := a.editorTabIndex(f); i >= 0 {
		a.closeEditorFile(i)
	}
}

// savePendingEditorFile saves the file of the close confirmation, then
// closes its tag.
func (a *app) savePendingEditorFile() {
	f := a.pendingCloseFile
	a.pendingCloseFile = nil
	if f == nil {
		return
	}
	if err := a.saveEditorFile(f); err != nil {
		a.toast(fmt.Sprintf("Cannot save %s: %v", f.Name, err))
		return
	}
	if i := a.editorTabIndex(f); i >= 0 {
		a.closeEditorFile(i)
	}
}
