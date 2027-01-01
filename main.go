package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/turnon/editor/lib"
	"github.com/turnon/editor/lib/backend"
	"github.com/turnon/editor/lib/shellenv"
	"github.com/turnon/editor/lib/tree"
	"github.com/turnon/gt/pi"
	"github.com/turnon/gt/remote"
	layout "github.com/turnon/layout/lib"
)

// config is everything the command line decides.
type config struct {
	piBin             string
	piArgs            []string
	cwd               string
	verbose           bool
	streamingBehavior string
	serve             string
	connect           string
	token             string
	configPath        string
	clientLayoutID    string
}

// app is the window: the tabs and workspaces it shows, the dialogs over
// them, and one pi agent per conversation pane.
type app struct {
	*layout.Layout

	cfg        config
	win        *mygo.Window
	c          *ui.Context
	md         markdown.Options
	cornersSet bool

	// backend reads files, git state and search results, locally or on the
	// server this window is connected to. remote is the connection in remote
	// mode, nil for a local window.
	backend backend.Backend
	remote  *remote.Client

	// defaultPath is the folder gt was started in, which the conversation
	// falls back to when no tab is open.
	defaultPath string

	// agents are the active pi agents of the conversation panes, made when
	// a pane is first drawn and stopped when the pane or its tab closes.
	agents map[paneKey]*pi.Agent
	// convs are the conversation panes' tags: each tag owns one of the
	// agents, and switching a tag switches which agent its pane shows.
	convs map[paneKey]*conversation
	// retiring are agents whose tags closed while a run was in progress:
	// they keep running until the run settles, then pi shuts down. Their
	// session info stays listed in the session menu with its status dot.
	retiring map[*pi.Agent]pi.SessionInfo

	// lists and composers are the conversation views of each agent: the
	// transcript list commands scroll, and the field shortcuts focus.
	lists     map[*pi.Agent]*ui.ListElement[int, int]
	composers map[*pi.Agent]*ui.TextAreaElement

	// terms and termErrs mirror each terminal pane's active tag: its shell,
	// and why it has none, kept so a failed start is not retried on every
	// frame. termPanes hold every tag of each terminal pane. newTerminal
	// starts one, which tests replace; termSink and termStatusSink receive the
	// directory and shell status of the terminal being created by the default
	// factory.
	terms          map[paneKey]*terminal.Terminal
	termErrs       map[paneKey]string
	termPanes      map[paneKey]*terminalPane
	newTerminal    func(dir string) (*terminal.Terminal, error)
	termSink       func(dir string)
	termStatusSink func(status terminal.ShellStatus)

	// sheetAgent is the pane whose header raised the model, thinking, or
	// session menu; dialogAgent falls back to the active tab's first
	// conversation.
	sheetAgent *pi.Agent

	// sheets are the menus of each conversation pane, raised from its
	// header: the model menu and its filter, the thinking levels, and the
	// session panel. robotSheets are the same menus for the session shown in
	// the robot page's dialog, and robotAgent is the session that dialog
	// shows, nil while it is closed.
	sheets      map[paneKey]*paneSheets
	robotAgent  *ui.Signal[*pi.Agent]
	robotOpen   *ui.Signal[bool]
	robotSheets *paneSheets

	// lib owns the extracted file tree, editor panes, git marks, language
	// servers, references and watches.
	lib *lib.Model
	// Compatibility aliases into lib for gt's older helpers and tests.
	tree              *tree.Model
	treeView          *tree.TreeView
	fileListView      *tree.FileListView
	contentSearchView *tree.ContentSearchView
	workspaceRoots    *ui.Signal[[]*fileNode]
	filesExpanded     *ui.Set[string]
	fileSel           *ui.Signal[string]
	workspaceErr      string

	// openedEntries is what opened.json held at startup, keyed by sub-window
	// id, kept while new tabs restore their panes from it. openedRestoring
	// keeps saves from overwriting it before restoration finishes.
	openedEntries      map[string]openedEntry
	openedRestoring    bool
	openedSessionCache map[string]map[string]pi.SessionInfo

	// pendingPosts are callbacks posted before the view made the UI
	// context, held until the first frame can run them.
	postsMu      sync.Mutex
	pendingPosts []func()

	// gitStatus is the tree model's changes signal, aliased here for the
	// window's git refresh helpers.
	gitStatus *ui.Signal[map[string]tree.Change]

	// The editor panes show the files opened from the tree: editors keeps,
	// per editor pane of a workspace, the files open there, the one showing,
	// and where their tags scroll, with the pane the user viewed or edited
	// last. syncEditors drops the panes the workspaces no longer place.
	editors editorModel
	// editorSplits keeps the width of each editor sub-window's files column,
	// dragged at the divider between its files column and its editor.
	editorSplits map[editorKey]*ui.Signal[float32]
	// editorColumnWidths measures each editor sub-window's files column, so
	// its header keeps the file tags aligned with the editor column.
	editorColumnWidths map[paneKey]*ui.Signal[float32]

	// languageServers runs the language servers of the open editor files.
	languageServers *languageServers

	// Compatibility signal aliases to lib's editor overlays and dialogs.
	closeFileOpen         *ui.Signal[bool]
	closeFileTitle        *ui.Signal[string]
	closeFileMessage      *ui.Signal[string]
	diffOpen              *ui.Signal[bool]
	diffState             *editor.DiffState
	diffHeight            *ui.Signal[float32]
	referenceOpen         *ui.Signal[bool]
	referencePreview      *ui.Signal[*editor.State]
	referencePreviewLabel *ui.Signal[string]
	referenceSel          *ui.Signal[string]

	// modelsConfigPath and configuredModels put the models models.json
	// declares at the front of the model list.
	modelsConfigPath string
	configuredModels []string

	autoStart bool
	closing   bool

	// sidebarSection is the left sidebar's selected view, folder or settings.
	// shellDrafts and systemPromptDrafts hold the settings page's fields,
	// keyed by workspace ID, so typing keeps its signal across redraws.
	// settingsOpen holds each workspace section's open state.
	sidebarSection     *ui.Signal[string]
	shellDrafts        map[string]*ui.Signal[string]
	systemPromptDrafts map[string]*ui.Signal[string]
	settingsOpen       map[string]*ui.Signal[bool]

	// settingsFile is ~/.gt97/settings.json, settings its contents, and
	// settingsErr why they could not be read.
	settingsFile string
	settings     settingsConfig
	settingsErr  string

	// Overlays.
	infoOpen  *ui.Signal[bool]
	infoTitle *ui.Signal[string]
	infoBody  *ui.Signal[string]
	nameOpen  *ui.Signal[bool]
	nameDraft *ui.Signal[string]

	// settingsDelete asks before removing a workspace from the settings page.
	settingsDeleteOpen    *ui.Signal[bool]
	settingsDeleteTitle   *ui.Signal[string]
	settingsDeleteMessage *ui.Signal[string]
	settingsDeleteID      string

	// picker is the model/thinking chooser opened from the composer.
	pickOpen  *ui.Signal[bool]
	pickTitle *ui.Signal[string]
	pickItems *ui.Signal[[]pi.PickItem]

	// pending is the extension dialog showing, and uiQueue the ones waiting
	// their turn, each tied to the agent that asked.
	pending *ui.Signal[*uiAsk]
	uiQueue []*uiAsk

	// systemNotify shows a desktop notification when a run settles; tests
	// replace it to capture what would show.
	systemNotify func(mygo.NotificationOptions, func())
}

// paneSheets are the menus of one conversation sub-window, raised from its
// header.
type paneSheets struct {
	model         *ui.Signal[bool]
	query         *ui.Signal[string]
	thinking      *ui.Signal[bool]
	session       *ui.Signal[bool]
	sessionSearch *sessionSearchState
	prompts       *ui.Signal[bool]
	promptFork    *ui.Signal[bool]
}

// defaultPaneKey is the conversation of a window with no tabs: the folder
// gt was started in.
var defaultPaneKey = paneKey{Tab: 0, Cell: "conversation"}

// uiAsk is one extension dialog, with the agent whose extension asked, so
// the answer goes back to the right pi process.
type uiAsk struct {
	ag  *pi.Agent
	req pi.ExtensionUIRequest
}

func newApp(cfg config) *app {
	configPath := cfg.configFile()
	settingsFile := gtSettingsPath()
	settings, settingsErr := loadSettings(settingsFile)
	a := &app{
		cfg:                   cfg,
		backend:               backend.Local{},
		autoStart:             true,
		md:                    markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}},
		agents:                map[paneKey]*pi.Agent{},
		convs:                 map[paneKey]*conversation{},
		retiring:              map[*pi.Agent]pi.SessionInfo{},
		lists:                 map[*pi.Agent]*ui.ListElement[int, int]{},
		composers:             map[*pi.Agent]*ui.TextAreaElement{},
		sidebarSection:        ui.NewSignal(sidebarFolder),
		shellDrafts:           map[string]*ui.Signal[string]{},
		systemPromptDrafts:    map[string]*ui.Signal[string]{},
		settingsOpen:          map[string]*ui.Signal[bool]{},
		settingsFile:          settingsFile,
		settings:              settings,
		infoOpen:              ui.NewSignal(false),
		infoTitle:             ui.NewSignal(""),
		infoBody:              ui.NewSignal(""),
		nameOpen:              ui.NewSignal(false),
		nameDraft:             ui.NewSignal(""),
		settingsDeleteOpen:    ui.NewSignal(false),
		settingsDeleteTitle:   ui.NewSignal(""),
		settingsDeleteMessage: ui.NewSignal(""),
		pickOpen:              ui.NewSignal(false),
		pickTitle:             ui.NewSignal(""),
		pickItems:             ui.NewSignalFunc[[]pi.PickItem](nil, nil),
		sheets:                map[paneKey]*paneSheets{},
		editorSplits:          map[editorKey]*ui.Signal[float32]{},
		editorColumnWidths:    map[paneKey]*ui.Signal[float32]{},
		robotAgent:            ui.NewSignal[*pi.Agent](nil),
		robotOpen:             ui.NewSignal(false),
		robotSheets:           newPaneSheets(),
		pending:               ui.NewSignal[*uiAsk](nil),
		systemNotify:          showSystemNotification,
	}
	if settingsErr != nil {
		a.settingsErr = settingsErr.Error()
	}
	if cwd, err := os.Getwd(); err == nil {
		a.defaultPath = cwd
	}
	a.lib = lib.New(lib.Options{
		Backend:         a.backend,
		Post:            a.post,
		Toast:           a.toast,
		CopyText:        a.copyText,
		WorkspaceShell:  a.workspaceShell,
		ActiveRootPaths: func() []string { return activeRootPathsOf(a.Tabs.Get(), a.ActiveTab.Get(), a.lib.Tree.Roots.Get()) },
		ActiveRootPathsPeek: func() []string {
			return activeRootPathsOf(a.Tabs.Peek(), a.ActiveTab.Peek(), a.lib.Tree.Roots.Peek())
		},
		PaneWorkspace: func(key tree.Key) string {
			return a.PaneWorkspace(layout.Key{Tab: key.Tab, Cell: key.Cell})
		},
		FindTreePane:   a.treePaneFor,
		WorkspaceLabel: workspaceLabel,
		ActiveWorkspace: func() (string, bool) {
			tabs := a.Tabs.Peek()
			if len(tabs) == 0 {
				return "", false
			}
			i := a.ActiveTab.Peek()
			if i < 0 || i >= len(tabs) {
				i = 0
			}
			return tabs[i].Workspace, true
		},
		EditorPanes: func(workspace string) []lib.Key {
			var keys []lib.Key
			for _, node := range editorPanes(a.workspaceLayout(workspace)) {
				if node.ID == "" {
					continue
				}
				keys = append(keys, lib.Key{Path: workspace, Cell: node.ID})
			}
			return keys
		},
		LiveEditors:    func() map[lib.Key]bool { return a.liveEditorsLib() },
		OnOpenedChange: func() { a.saveOpened() },
	})
	a.tree = a.lib.Tree
	a.treeView = a.lib.TreeView
	a.fileListView = a.lib.FileListView
	a.contentSearchView = a.lib.ContentSearchView
	a.workspaceRoots = a.lib.Tree.Roots
	a.filesExpanded = a.lib.Tree.Expanded
	a.fileSel = a.lib.Tree.Selected
	a.gitStatus = a.lib.Tree.Changes
	a.editors = editorModel{a.lib.Editors}
	a.languageServers = a.lib.LanguageServers
	a.closeFileOpen = a.lib.CloseFileOpen
	a.closeFileTitle = a.lib.CloseFileTitle
	a.closeFileMessage = a.lib.CloseFileMessage
	a.diffOpen = a.lib.DiffOpen
	a.diffHeight = a.lib.DiffHeight
	a.referenceOpen = a.lib.ReferenceOpen
	a.referencePreview = a.lib.ReferencePreview
	a.referencePreviewLabel = a.lib.ReferencePreviewLabel
	a.referenceSel = a.lib.ReferenceSel
	a.Layout = layout.New(layout.Options{
		ConfigPath:                configPath,
		ConfigLabel:               cfg.configLabel(),
		DefaultWorkspace:          a.defaultPath,
		DefaultLayout:             defaultLayout,
		NewLayout:                 newWorkspaceLayout,
		WorkspaceLabel:            workspaceLabel,
		ResolveWorkspace:          a.resolveWorkspace,
		NewWorkspaceHint:          "Choose a workspace, or create one from a folder.",
		WorkspaceInputLabel:       "Workspace folder",
		WorkspaceInputPlaceholder: "/path/to/folder",
		Kinds:                     a.paneKinds(),
		OnConfigSaved: func(*layout.Layout) {
			a.saveOpened()
		},
		EmptyTabs: func(s *layout.Layout) {
			if !s.Configured {
				s.Pane(0, layout.Node{ID: defaultPaneKey.Cell, Type: paneConversation})
				return
			}
			ui.Column().Style(mainEmpty).Children(func() {
				ui.Text("No tabs open").Style(emptyHead)
				ui.Text("Press + to open a workspace in a tab.").Style(emptySub)
			})
		},
		PaneCloseMessage: func(s *layout.Layout, key layout.Key, kind, workspace string) string {
			return a.paneCloseMessage(key, kind, workspace)
		},
		OnPaneClosed: func(s *layout.Layout, key layout.Key, workspace string) {
			a.onPaneClosed(key, workspace)
		},
		OnTabClosed: func(s *layout.Layout, id int) {
			a.closeTabProcesses(id)
		},
		OnWorkspacesChanged: func(s *layout.Layout, list []layout.Workspace) {
			a.rebuildRoots(list)
		},
		PickWorkspace: func() (string, error) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:      a.win,
				Title:       "Choose workspace folder",
				ButtonLabel: "Choose",
				Directory:   true,
			})
			if err != nil {
				return "", err
			}
			if len(paths) == 0 {
				return "", nil
			}
			return paths[0], nil
		},
		Post:  a.post,
		Toast: a.toast,
	})
	a.initTerminals()
	a.modelsConfigPath = pi.ModelsConfigPath()
	a.configuredModels = pi.ConfiguredModelsFrom(a.modelsConfigPath)
	return a
}

// startPi opens the conversation of a workspace folder: a local pi child
// process, or an agent on the remote server.
func (a *app) startPi(dir string) (pi.RPCConn, error) {
	shell := a.workspaceShell(dir)
	prompt := a.workspaceSystemPrompt(dir)
	if a.remote != nil {
		return a.remote.StartPiWithSystemPrompt(dir, shell, prompt)
	}
	env, err := shellenv.Run(dir, shell)
	if err != nil {
		return nil, err
	}
	if env == nil {
		if _, lookErr := exec.LookPath(a.cfg.piBin); lookErr != nil {
			// The window may have been started outside a shell, with a bare
			// PATH: look for pi on the PATH the user's shell startup files set.
			base, envErr := shellenv.Environment(dir)
			if envErr != nil {
				return nil, envErr
			}
			env = base
		}
	}
	args := pi.WithSystemPrompt(a.cfg.piArgs, prompt)
	return pi.StartRPCEnv(a.cfg.piBin, args, dir, env)
}

// workspaceShell returns the shell setup commands configured for a
// workspace folder.
func (a *app) workspaceShell(dir string) string {
	return a.settings.shell(dir)
}

// workspaceSystemPrompt returns the system prompt appended when pi starts in
// a workspace folder.
func (a *app) workspaceSystemPrompt(dir string) string {
	return a.settings.systemPrompt(dir)
}

// convAt returns the conversation of one conversation pane, making it on
// first use. A tab of 0 is the window without tabs, which talks in the folder
// gt was started in.
func (a *app) convAt(key paneKey) *conversation {
	if c := a.convs[key]; c != nil {
		return c
	}
	path := a.defaultPath
	if key.Tab != 0 {
		if t := a.TabByID(key.Tab); t != nil {
			path = t.Workspace
		}
	}
	c := newConversation(a, key, path)
	a.restoreConversationSessions(c)
	a.convs[key] = c
	a.agents[key] = c.CurrentAgent()
	return c
}

// agentAt returns the active agent of one conversation pane, making the pane
// and its first tag on first use.
func (a *app) agentAt(key paneKey) *pi.Agent {
	return a.convAt(key).CurrentAgent()
}

// primaryConversation returns the conversation the window shortcuts act on:
// the active tab's first conversation pane, or the folder gt was started in
// when no tab is open. There is none while a configured window has no tabs.
func (a *app) primaryConversation() *conversation {
	tabs := a.Tabs.Peek()
	if len(tabs) == 0 {
		if a.Configured {
			return nil
		}
		return a.convAt(defaultPaneKey)
	}
	i := a.ActiveTab.Peek()
	if i < 0 || i >= len(tabs) {
		i = 0
	}
	t := tabs[i]
	for _, node := range conversationPanes(a.workspaceLayout(t.Workspace)) {
		if node.ID == "" {
			continue
		}
		return a.convAt(paneKey{Tab: t.ID, Cell: node.ID})
	}
	return nil
}

// primaryAgent returns the conversation the window's shortcuts act on: the
// active tab's first conversation pane, or the folder gt was started in
// when no tab is open. There is none while a configured window has no tabs.
func (a *app) primaryAgent() *pi.Agent {
	if c := a.primaryConversation(); c != nil {
		return c.CurrentAgent()
	}
	return nil
}

// dialogAgent returns the agent a model, thinking, or session menu speaks
// for: the pane that raised it, else the primary conversation.
func (a *app) dialogAgent() *pi.Agent {
	if a.sheetAgent != nil {
		return a.sheetAgent
	}
	return a.primaryAgent()
}

// sheetsAt returns the menus of one conversation pane, making them on first
// use.
func (a *app) sheetsAt(key paneKey) *paneSheets {
	if sh := a.sheets[key]; sh != nil {
		return sh
	}
	sh := newPaneSheets()
	a.sheets[key] = sh
	return sh
}

func newPaneSheets() *paneSheets {
	return &paneSheets{
		model:         ui.NewSignal(false),
		query:         ui.NewSignal(""),
		thinking:      ui.NewSignal(false),
		session:       ui.NewSignal(false),
		sessionSearch: newSessionSearchState(),
		prompts:       ui.NewSignal(false),
		promptFork:    ui.NewSignal(false),
	}
}

// paneOf finds the conversation pane an agent speaks for, whether or not its
// tag is the one currently shown.
func (a *app) paneOf(g *pi.Agent) (paneKey, bool) {
	for key, c := range a.convs {
		if c.hasAgent(g) {
			return key, true
		}
	}
	for key, ag := range a.agents {
		if ag == g {
			return key, true
		}
	}
	return paneKey{}, false
}

// sheetKind names one of a conversation pane's menus.
type sheetKind int

const (
	sheetModel sheetKind = iota
	sheetThinking
	sheetSession
	sheetPrompts
)

// openSheet raises one of a conversation pane's menus, and closes the
// others, so that one shows at a time.
func (a *app) openSheet(g *pi.Agent, kind sheetKind) {
	var sh *paneSheets
	if a.robotAgent != nil && a.robotAgent.Peek() == g && a.robotSheets != nil {
		sh = a.robotSheets
	} else {
		key, ok := a.paneOf(g)
		if !ok {
			return
		}
		sh = a.sheetsAt(key)
	}
	sh.model.Set(kind == sheetModel)
	sh.thinking.Set(kind == sheetThinking)
	sh.session.Set(kind == sheetSession)
	sh.prompts.Set(kind == sheetPrompts)
	if kind == sheetModel {
		sh.query.Set("")
	}
	if kind == sheetSession && sh.sessionSearch != nil {
		sh.sessionSearch.reset()
	}
	if kind == sheetPrompts {
		sh.promptFork.Set(false)
	}
}

// withAgent runs fn on the primary agent, if there is one.
func (a *app) withAgent(fn func(*pi.Agent)) {
	if g := a.primaryAgent(); g != nil {
		fn(g)
	}
}

// withConversation runs fn on the primary conversation, if there is one.
func (a *app) withConversation(fn func(*conversation)) {
	if c := a.primaryConversation(); c != nil {
		fn(c)
	}
}

// paneKinds lists the pane kinds a new sub-window can become. The editor
// carries its own file tree, list, and search views, so the chooser offers
// just editor, conversation, and terminal.
func (a *app) paneKinds() []layout.Kind {
	return []layout.Kind{
		{
			Name:  paneEditor,
			Label: "Editor",
			Header: func(s *layout.Layout, key layout.Key) {
				a.editorPaneHeader(key)
			},
			Body: func(s *layout.Layout, key layout.Key, pane ui.Element) {
				a.editorPaneBody(key)
			},
		},
		{
			Name:  paneConversation,
			Label: "Conversation",
			Header: func(s *layout.Layout, key layout.Key) {
				a.conversationHeader(key)
			},
			Decorate: func(s *layout.Layout, key layout.Key, bar, paneEl ui.Element) {
				c := a.convAt(key)
				g := c.ShownAgent()
				sh := a.sheetsAt(key)
				a.sessionSheet(c, g, bar, paneEl, sh)
			},
			Body: func(s *layout.Layout, key layout.Key, pane ui.Element) {
				a.conversationBody(key, pane)
			},
		},
		{
			Name:  paneTerminal,
			Label: "Terminal",
			Header: func(s *layout.Layout, key layout.Key) {
				a.terminalHeader(key)
			},
			Body: func(s *layout.Layout, key layout.Key, pane ui.Element) {
				a.terminalBody(key)
			},
		},
	}
}

// paneCloseMessage is the text confirming the closing of one sub-window:
// a conversation's agent stops with it, a terminal's shell hangs up, and an
// editor's unsaved files are lost.
func (a *app) paneCloseMessage(key paneKey, kind, workspace string) string {
	message := workspace + "\nThe sub-window is removed from the workspace layout."
	switch kind {
	case paneConversation:
		message = workspace + "\nThe sub-window is removed, and its pi agents stop."
	case paneTerminal:
		message = workspace + "\nThe sub-window is removed, and its shells hang up."
	}
	// The pane takes its files with it, unsaved changes too: the confirmation
	// says so.
	if n := a.editors.dirty(editorKey{path: workspace, cell: key.Cell}); n == 1 {
		message += "\nThe file open in it has unsaved changes, which are lost."
	} else if n > 1 {
		message += fmt.Sprintf("\nThe %d files open in it have unsaved changes, which are lost.", n)
	}
	return message
}

// onPaneClosed drops the editor panes the closed pane held, and stops the
// agents and terminals that pane owned in every tab showing the workspace.
func (a *app) onPaneClosed(key paneKey, workspace string) {
	// The pane is gone from the layout: it is no editor pane of the
	// workspace any more, so the files it showed go with it.
	a.syncEditors()
	for k := range a.agents {
		if k.Cell != key.Cell || a.PaneWorkspace(k) != workspace {
			continue
		}
		a.stopAgent(k)
	}
	sel := func(k paneKey) bool {
		return k.Cell == key.Cell && a.PaneWorkspace(k) == workspace
	}
	a.deleteTerminalHistories(sel)
	a.stopTerminals(sel)
	delete(a.editorSplits, a.editorKeyAt(key))
	delete(a.editorColumnWidths, key)
	a.lib.ClosePane(lib.PaneKey{Tab: key.Tab, Cell: key.Cell}, workspace)
}

// resolveWorkspace turns the folder typed in gt's new-tab panel into a
// workspace ID: its normalized, existing folder path. A remote window asks
// the server, whose folders those are.
func (a *app) resolveWorkspace(input string) (string, error) {
	return a.backend.ResolveWorkspace(input)
}

// stopAgent forgets a conversation pane and closes every tag's pi process
// off the main thread.
func (a *app) stopAgent(key paneKey) {
	c := a.convs[key]
	g := a.agents[key]
	delete(a.convs, key)
	delete(a.agents, key)
	delete(a.sheets, key)
	if c != nil {
		for _, t := range c.order {
			a.releaseAgent(t.agent, c.tagInfo(t))
		}
		return
	}
	if g != nil {
		a.releaseAgent(g, g.TagInfoPeek())
	}
}

// reclaimAgent returns a retiring agent still running session s, cancelling
// its deferred close so a reopened tag gets its live stream and transcript
// back instead of starting a second pi on the same session.
func (a *app) reclaimAgent(s pi.SessionInfo) *pi.Agent {
	for g, info := range a.retiring {
		if !pi.SameSession(info, s) {
			continue
		}
		if g.Reopen() {
			delete(a.retiring, g)
			return g
		}
		delete(a.retiring, g)
	}
	return nil
}

// releaseAgent forgets one tag's agent and closes its pi process off the
// main thread, leaving the pane and its other tags running. A run in
// progress finishes and settles before pi is closed, so its reply and the
// session write are not cut short.
func (a *app) releaseAgent(g *pi.Agent, info pi.SessionInfo) {
	delete(a.lists, g)
	delete(a.composers, g)
	if a.sheetAgent == g {
		a.sheetAgent = nil
	}
	if g.ShutdownWhenSettled() {
		a.retiring[g] = info
	}
}

// closeTabProcesses stops the agents, terminals, and tree panes of a tab
// that is closing.
func (a *app) closeTabProcesses(id int) {
	for k := range a.agents {
		if k.Tab != id {
			continue
		}
		a.stopAgent(k)
	}
	sel := func(k paneKey) bool { return k.Tab == id }
	a.deleteTerminalHistories(sel)
	a.stopTerminals(sel)
	for k := range a.editorColumnWidths {
		if k.Tab == id {
			delete(a.editorColumnWidths, k)
		}
	}
	a.lib.CloseTab(id)
}

func (a *app) SetBackend(b backend.Backend) {
	a.backend = b
	if a.lib != nil {
		a.lib.SetBackend(b)
	}
}

// post hands fn to the main thread, holding it until the first frame when
// the view has not made the UI context yet.
func (a *app) post(fn func()) {
	a.postsMu.Lock()
	c := a.c
	if c == nil {
		a.pendingPosts = append(a.pendingPosts, fn)
		a.postsMu.Unlock()
		return
	}
	a.postsMu.Unlock()
	c.Post(fn)
}

// flushPendingPosts hands the callbacks posted before the view was ready to
// the UI context.
func (a *app) flushPendingPosts() {
	a.postsMu.Lock()
	fns := a.pendingPosts
	a.pendingPosts = nil
	c := a.c
	a.postsMu.Unlock()
	if c == nil {
		return
	}
	for _, fn := range fns {
		c.Post(fn)
	}
}

// toast shows a transient message over the window.
func (a *app) toast(msg string) {
	if a.c != nil {
		a.c.Toast(msg)
	}
}

// The methods below implement pi.Host: what an agent needs from the window.

func (a *app) Post(fn func())                { a.post(fn) }
func (a *app) AutoStart() bool               { return a.autoStart }
func (a *app) ClosingApp() bool              { return a.closing }
func (a *app) Verbose() bool                 { return a.cfg.verbose }
func (a *app) StreamingBehavior() string     { return a.cfg.streamingBehavior }
func (a *app) WorkspaceError() string        { return a.workspaceErr }
func (a *app) ConfiguredModels() []string    { return a.configuredModels }
func (a *app) PiCommand() (string, []string) { return a.cfg.piBin, a.cfg.piArgs }

// ListSessions lists the saved sessions of a workspace, on the server for a
// remote window.
// SessionsChanged saves opened.json after an agent's session changed.
func (a *app) SessionsChanged() { a.saveOpened() }
func (a *app) AgentSettled(g *pi.Agent) {
	delete(a.retiring, g)
	a.notifySettled(g)
}

func (a *app) ListSessions(cwd string) []pi.SessionInfo {
	if a.remote != nil {
		return a.remote.ListSessions(cwd)
	}
	return pi.ListSessions(pi.SessionsDirForCwd(cwd))
}

func (a *app) Toast(message string) { a.toast(message) }

func (a *app) Notify(kind, message string) {
	if a.c != nil {
		a.c.AddToast(ui.Toast{Title: message, Type: kind})
	}
}

func (a *app) SetWindowTitle(title string) {
	if a.win != nil {
		a.win.SetTitle(title)
	}
}

func (a *app) ShowInfo(title, body string) {
	a.infoTitle.Set(title)
	a.infoBody.Set(body)
	a.infoOpen.Set(true)
}

func (a *app) Quit() {
	if a.win != nil {
		a.win.Close()
	}
}

func (a *app) CloseNameDialog() { a.nameOpen.Set(false) }

func (a *app) RefreshGitStatus() { a.refreshGitStatus() }

func (a *app) OpenPicker(title string, items []pi.PickItem) {
	a.pickTitle.Set(title)
	a.pickItems.Set(items)
	a.pickOpen.Set(true)
}

func (a *app) SetSheetAgent(g *pi.Agent) { a.sheetAgent = g }

func (a *app) OpenModelSheet(g *pi.Agent) {
	a.sheetAgent = g
	a.openSheet(g, sheetModel)
}

func (a *app) OpenThinkingSheet(g *pi.Agent) {
	a.sheetAgent = g
	a.openSheet(g, sheetThinking)
}

func (a *app) OpenSessionSheet(g *pi.Agent) {
	a.sheetAgent = g
	a.openSheet(g, sheetSession)
}

func (a *app) AskUI(g *pi.Agent, req pi.ExtensionUIRequest) { a.askUI(g, req) }

func main() {
	cfg, err := parseFlags(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintf(os.Stderr, "gt: %v\n", err)
		os.Exit(2)
	}
	if err := run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "gt: %v\n", err)
		os.Exit(1)
	}
}

func parseFlags(args []string) (config, error) {
	fs := flag.NewFlagSet("gt", flag.ContinueOnError)
	fs.Usage = func() {
		out := fs.Output()
		fmt.Fprintln(out, "gt — a window for pi's RPC mode")
		fmt.Fprintln(out, "")
		fmt.Fprintln(out, "Usage: gt [flags] [-- extra pi args]")
		fmt.Fprintln(out, "")
		fs.PrintDefaults()
	}

	bin := fs.String("pi", envOr("GT_PI", "pi"), "pi executable to run in RPC mode")
	cwd := fs.String("dir", "", "working directory for pi (default: current directory)")
	provider := fs.String("provider", "", "provider passed to pi")
	model := fs.String("model", "", "model passed to pi")
	name := fs.String("name", "", "session display name passed to pi")
	noSession := fs.Bool("no-session", false, "pass --no-session to pi for an ephemeral session")
	verbose := fs.Bool("verbose", false, "show raw events and full tool output")
	behavior := fs.String("streaming-behavior", "steer", `how to queue input sent while pi is running: "steer" or "followUp"`)
	serve := fs.String("serve", "", "run headless as a remote server on this address, as :7777")
	connect := fs.String("connect", "", "connect the window to a remote server, as ws://host:7777")
	token := fs.String("token", envOr("GT_TOKEN", ""), "token the remote server requires, or the client sends")
	configPath := fs.String("config", "", "configuration file (default ~/.gt97/layout.json, or ~/.gt97/layout_<id>.json with -connect)")

	if err := fs.Parse(args); err != nil {
		return config{}, err
	}

	behaviorValue := *behavior
	if behaviorValue != "steer" && behaviorValue != "followUp" {
		return config{}, fmt.Errorf(`invalid --streaming-behavior %q (want "steer" or "followUp")`, behaviorValue)
	}

	piArgs := []string{"--mode", "rpc"}
	if *noSession {
		piArgs = append(piArgs, "--no-session")
	}
	if *provider != "" {
		if *model == "" {
			return config{}, errors.New("--provider requires --model")
		}
		piArgs = append(piArgs, "--provider", *provider)
	}
	if *model != "" {
		piArgs = append(piArgs, "--model", *model)
	}
	if *name != "" {
		piArgs = append(piArgs, "--name", *name)
	}
	piArgs = append(piArgs, fs.Args()...)

	return config{
		piBin:             *bin,
		piArgs:            piArgs,
		cwd:               *cwd,
		verbose:           *verbose,
		streamingBehavior: behaviorValue,
		serve:             *serve,
		connect:           *connect,
		token:             *token,
		configPath:        *configPath,
	}, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run(cfg config) error {
	if cfg.serve != "" {
		return runServer(cfg)
	}
	if cfg.connect != "" {
		return runRemoteClient(cfg)
	}
	if cfg.cwd != "" {
		if err := os.Chdir(cfg.cwd); err != nil {
			return fmt.Errorf("chdir %s: %w", cfg.cwd, err)
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("working directory: %w", err)
	}
	configPath := cfg.configFile()
	wsCfg, workspaceErr := loadConfig(configPath, cwd)

	a := newApp(cfg)
	a.defaultPath = cwd
	a.Layout.DefaultWorkspace = cwd
	a.ConfigPath = configPath
	if workspaceErr != nil {
		a.workspaceErr = workspaceErr.Error()
	}
	a.setConfig(wsCfg)
	if workspaceErr == nil && configPath != "" {
		// Save the normalized file, so an old workspaces-only file gains
		// its tabs and layouts.
		if err := writeConfig(configPath, wsCfg); err != nil && a.workspaceErr == "" {
			a.workspaceErr = err.Error()
		}
	}
	setupSystemNotifications()
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "gt",
			Width:     980,
			Height:    760,
			MinWidth:  560,
			MinHeight: 420,
			StateKey:  "main",
			Content:   ui.View(a.view),
		})
		a.win.OnClosed(func() {
			a.closing = true
			// The watches write the app's map of them, as syncWatches does:
			// they stop here, on the main thread, before the goroutine.
			a.stopWatches()
			a.PersistConfig()
			a.saveOpened()
			go a.shutdown()
		})
	})
	return mygo.App.Run()
}

// shutdown closes every agent's pi process, every terminal, and the
// language servers, waiting for the agents together.
func (a *app) shutdown() {
	a.saveOpened()
	a.languageServers.CloseAll()
	a.stopTerminals(func(paneKey) bool { return true })
	list := make([]*pi.Agent, 0, len(a.agents))
	seen := map[*pi.Agent]bool{}
	for _, g := range a.agents {
		if g != nil && !seen[g] {
			seen[g] = true
			g.Closing = true
			list = append(list, g)
		}
	}
	for _, c := range a.convs {
		for _, t := range c.order {
			if t.agent != nil && !seen[t.agent] {
				seen[t.agent] = true
				t.agent.Closing = true
				list = append(list, t.agent)
			}
		}
	}
	for g := range a.retiring {
		if g != nil && !seen[g] {
			seen[g] = true
			g.Closing = true
			list = append(list, g)
		}
	}
	var wg sync.WaitGroup
	for _, g := range list {
		wg.Add(1)
		go func(g *pi.Agent) {
			defer wg.Done()
			g.Shutdown()
		}(g)
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
	}
}
