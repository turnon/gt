package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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

// ensureWorkspace adds a workspace with the default layout when it is not
// in the configuration, and checks that the folder exists.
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
	ws := workspace{Path: path, Layout: defaultLayout()}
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
	a.editorPath = ui.NewSignal("")
	a.editorText = ui.NewSignal("")
	a.editorErr = ui.NewSignal("")
}

// watchSelectedFile loads the file the tree chooses into the editor pane.
func (a *app) watchSelectedFile() {
	ui.Watch(func() string { return a.fileSel.Get() }, func(path, prev string) {
		if path == prev {
			return
		}
		a.loadEditor(path)
	})
}

// editorReadLimit is how much of a file the editor pane reads; larger files
// are shown cut short.
const editorReadLimit = 512 * 1024

// loadEditor reads path off the main thread and shows it in the editor
// pane. A load that finishes after another started is dropped.
func (a *app) loadEditor(path string) {
	a.editorLoad++
	load := a.editorLoad
	a.editorPath.Set(path)
	a.editorText.Set("")
	a.editorErr.Set("")
	if path == "" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		a.editorErr.Set(err.Error())
		return
	}
	if info.IsDir() {
		a.editorErr.Set("That is a folder, not a file.")
		return
	}

	go func() {
		data, err := os.ReadFile(path)
		text := string(data)
		if len(data) > editorReadLimit {
			text = string(data[:editorReadLimit]) + "\n…"
		}
		a.post(func() {
			if load != a.editorLoad {
				return
			}
			if err != nil {
				a.editorErr.Set(err.Error())
				return
			}
			a.editorText.Set(text)
		})
	}()
}
