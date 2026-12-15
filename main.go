package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/turnon/gt/pi"
)

// config is everything the command line decides.
type config struct {
	piBin             string
	piArgs            []string
	cwd               string
	verbose           bool
	streamingBehavior string
}

// app is the window: the tabs and workspaces it shows, the dialogs over
// them, and one pi agent per conversation pane.
type app struct {
	cfg        config
	win        *mygo.Window
	c          *ui.Context
	md         markdown.Options
	cornersSet bool

	// defaultPath is the folder gt was started in, which the conversation
	// falls back to when no tab is open.
	defaultPath string

	// agents are the conversation panes' pi processes, made when a pane is
	// first drawn and stopped when the pane or its tab closes. splitSizes
	// are the dividers of the layout splits, by tab and node.
	agents     map[paneKey]*pi.Agent
	splitSizes map[paneKey]*ui.Signal[float32]

	// lists and composers are the conversation views of each agent: the
	// transcript list commands scroll, and the field shortcuts focus.
	lists     map[*pi.Agent]*ui.ListElement[*pi.Entry, int]
	composers map[*pi.Agent]*ui.TextAreaElement

	// terms are the terminal panes' shells, made when a pane is first drawn
	// and closed with the pane, its tab, or the window. termErrs is why a
	// pane has no terminal, kept so a failed start is not retried on every
	// frame, and newTerminal starts one, which tests replace.
	terms       map[paneKey]*terminal.Terminal
	termErrs    map[paneKey]string
	newTerminal func(dir string) (*terminal.Terminal, error)

	// sheetAgent is the pane whose header raised the model, thinking, or
	// session menu; dialogAgent falls back to the active tab's first
	// conversation.
	sheetAgent *pi.Agent

	// sheets are the menus of each conversation pane, raised from its
	// header: the model menu and its filter, the thinking levels, and the
	// session panel.
	sheets map[paneKey]*paneSheets

	// treePanes are the tree panes' state: whether each shows the file tree
	// or search and replace, and the search fields and results.
	treePanes map[paneKey]*treePane

	// configPath is ~/.gt97.json. configured says the file has been read,
	// so an empty tab list shows the empty state rather than the test and
	// first-run conversation view.
	configPath string
	configured bool

	// tabs are the open tabs, and activeTab the one showing. workspaces are
	// the configured workspaces, each with its layout. workspaceRoots is the
	// file tree of those workspaces; filesExpanded holds the folders the tree
	// has open, and fileSel the row the user chose. workspaceErr says why the
	// workspace file could not be read.
	tabs           *ui.Signal[[]tab]
	activeTab      *ui.Signal[int]
	workspaces     *ui.Signal[[]workspace]
	workspaceRoots *ui.Signal[[]*fileNode]
	filesExpanded  *ui.Set[string]
	fileSel        *ui.Signal[string]
	workspaceErr   string
	nextTabID      int

	// gitStatus is the changes the tree marks: how the workspaces' files
	// differ from HEAD, by absolute path, as git status reports them, read
	// off the main thread. gitGen tells a refresh's changes from a newer
	// refresh's, which those would put back. heads is, per workspace root,
	// the HEAD the editors open under it last read the base their gutter
	// marks changes against: a commit moves it, and their base with it.
	gitStatus *ui.Signal[map[string]fileChange]
	gitGen    int
	heads     map[string]*headAt

	// watches follow the workspaces' files and refresh the tree and the
	// editors open on them, by root: canceling one stops its watch.
	watches map[string]*workspaceWatch

	// addTabOpen, addTabPath and addTabErr are the new-tab panel. closeTab*
	// is the confirmation that closing a tab raises; pendingCloseID names
	// the tab it closes.
	addTabOpen      *ui.Signal[bool]
	addTabPath      *ui.Signal[string]
	addTabErr       *ui.Signal[string]
	closeTabOpen    *ui.Signal[bool]
	closeTabTitle   *ui.Signal[string]
	closeTabMessage *ui.Signal[string]
	pendingCloseID  int

	// The editor panes show the files opened from the tree: editors keeps,
	// per editor pane of a workspace, the files open there, the one showing,
	// and where their tags scroll, with the pane the user viewed or edited
	// last. syncEditors drops the panes the workspaces no longer place.
	editors editorModel

	// languageServers runs the language servers of the open editor files,
	// one per Go module for gopls, and pendingReveal holds the definition a
	// file opened for before its text loaded.
	languageServers *languageServers
	pendingReveal   map[string]revealTarget

	// modelsConfigPath and configuredModels put the models models.json
	// declares at the front of the model list.
	modelsConfigPath string
	configuredModels []string

	autoStart bool
	closing   bool

	// Overlays.
	infoOpen  *ui.Signal[bool]
	infoTitle *ui.Signal[string]
	infoBody  *ui.Signal[string]
	nameOpen  *ui.Signal[bool]
	nameDraft *ui.Signal[string]

	// picker is the model/thinking chooser opened from the composer.
	pickOpen  *ui.Signal[bool]
	pickTitle *ui.Signal[string]
	pickItems *ui.Signal[[]pi.PickItem]

	// closePane* is the confirmation closing a sub-window raises; pendingPane
	// names the pane and workspace it closes.
	closePaneOpen    *ui.Signal[bool]
	closePaneTitle   *ui.Signal[string]
	closePaneMessage *ui.Signal[string]
	pendingPane      *paneRef

	// pendingSwap names the sub-window that chose Swap, waiting for a second
	// sub-window of the same workspace to swap places with.
	pendingSwap paneKey

	// focusedPane is the sub-window raised over the rest of its workspace,
	// or the zero key when none is. The workspace's layout stays as it is,
	// so Restore puts the pane back where it was.
	focusedPane *ui.Signal[paneKey]

	// closeFile* is the confirmation closing an edited file raises;
	// pendingCloseFile is the file it closes, in the editor pane pendingCloseKey
	// names.
	closeFileOpen    *ui.Signal[bool]
	closeFileTitle   *ui.Signal[string]
	closeFileMessage *ui.Signal[string]
	pendingCloseFile *editorTab
	pendingCloseKey  editorKey

	// diffOpen shows the diff of an editor's file against HEAD, raised by a
	// click on a line's change in its gutter; diffState is the diff it shows,
	// diffTab the file it shows, and diffKey the editor pane it shows over.
	diffOpen   *ui.Signal[bool]
	diffState  *editor.DiffState
	diffTab    *editorTab
	diffKey    editorKey
	diffHeight *ui.Signal[float32]

	// referenceOpen shows the references layer over the editor pane
	// referenceKey names, for the file referenceSource: referenceRoots is
	// the callers grouped by file, referenceSel the selected caller,
	// referenceExpanded the files open in its tree, referencePreview the
	// read-only editor of the selected caller, and referenceSummary and
	// referencePreviewLabel the texts its header shows. referenceGen tells
	// a newer lookup from one that finished after it.
	referenceOpen         *ui.Signal[bool]
	referenceKey          *ui.Signal[editorKey]
	referenceSource       *ui.Signal[*editorTab]
	referenceRoots        *ui.Signal[[]*referenceNode]
	referenceSel          *ui.Signal[string]
	referenceExpanded     *ui.Set[string]
	referencePreview      *ui.Signal[*editor.State]
	referencePreviewTab   *editorTab
	referenceTabs         map[string]*editorTab
	referenceEdited       map[string]bool
	referenceInitial      map[string]uint64
	referenceSummary      *ui.Signal[string]
	referencePreviewLabel *ui.Signal[string]
	referenceHits         map[string]*referenceHit
	referenceFiles        map[string]string
	referencePreviewKey   string
	referenceSplit        *ui.Signal[float32]
	referenceHeight       *ui.Signal[float32]
	referenceGen          int

	// pending is the extension dialog showing, and uiQueue the ones waiting
	// their turn, each tied to the agent that asked.
	pending *ui.Signal[*uiAsk]
	uiQueue []*uiAsk
}

// paneSheets are the menus of one conversation sub-window, raised from its
// header.
type paneSheets struct {
	model    *ui.Signal[bool]
	query    *ui.Signal[string]
	thinking *ui.Signal[bool]
	session  *ui.Signal[bool]
}

// paneKey names one sub-window with a process of its own: a tab and a
// layout node of that tab's workspace. Each conversation pane has its own
// agent, and each terminal pane its own shell, so two panes in one
// workspace talk to two pi processes, or run two shells.
type paneKey struct {
	tab  int
	cell string
}

// defaultPaneKey is the conversation of a window with no tabs: the folder
// gt was started in.
var defaultPaneKey = paneKey{tab: 0, cell: "conversation"}

// paneRef is one pane's place, kept while its closure is confirmed.
type paneRef struct {
	key  paneKey
	path string
}

// uiAsk is one extension dialog, with the agent whose extension asked, so
// the answer goes back to the right pi process.
type uiAsk struct {
	ag  *pi.Agent
	req pi.ExtensionUIRequest
}

func newApp(cfg config) *app {
	a := &app{
		cfg:                   cfg,
		autoStart:             true,
		md:                    markdown.Options{Reveal: &markdown.Reveal{Unit: markdown.ByWord}},
		agents:                map[paneKey]*pi.Agent{},
		lists:                 map[*pi.Agent]*ui.ListElement[*pi.Entry, int]{},
		composers:             map[*pi.Agent]*ui.TextAreaElement{},
		splitSizes:            map[paneKey]*ui.Signal[float32]{},
		infoOpen:              ui.NewSignal(false),
		infoTitle:             ui.NewSignal(""),
		infoBody:              ui.NewSignal(""),
		nameOpen:              ui.NewSignal(false),
		nameDraft:             ui.NewSignal(""),
		pickOpen:              ui.NewSignal(false),
		pickTitle:             ui.NewSignal(""),
		pickItems:             ui.NewSignalFunc[[]pi.PickItem](nil, nil),
		sheets:                map[paneKey]*paneSheets{},
		treePanes:             map[paneKey]*treePane{},
		closePaneOpen:         ui.NewSignal(false),
		closePaneTitle:        ui.NewSignal(""),
		closePaneMessage:      ui.NewSignal(""),
		closeFileOpen:         ui.NewSignal(false),
		closeFileTitle:        ui.NewSignal(""),
		closeFileMessage:      ui.NewSignal(""),
		diffOpen:              ui.NewSignal(false),
		diffHeight:            ui.NewSignal(float32(diffPeekHeight)),
		referenceOpen:         ui.NewSignal(false),
		referenceKey:          ui.NewSignal(editorKey{}),
		referenceSource:       ui.NewSignal[*editorTab](nil),
		referenceRoots:        ui.NewSignalFunc[[]*referenceNode](nil, nil),
		referenceSel:          ui.NewSignal(""),
		referenceExpanded:     ui.NewSet[string](),
		referencePreview:      ui.NewSignal[*editor.State](nil),
		referenceTabs:         map[string]*editorTab{},
		referenceEdited:       map[string]bool{},
		referenceInitial:      map[string]uint64{},
		referenceSummary:      ui.NewSignal(""),
		referencePreviewLabel: ui.NewSignal(""),
		referenceSplit:        ui.NewSignal(float32(62)),
		referenceHeight:       ui.NewSignal(float32(diffPeekHeight)),
		workspaceRoots:        ui.NewSignalFunc[[]*fileNode](nil, nil),
		filesExpanded:         ui.NewSet[string](),
		fileSel:               ui.NewSignal(""),
		gitStatus:             ui.NewSignalFunc[map[string]fileChange](map[string]fileChange{}, nil),
		watches:               map[string]*workspaceWatch{},
		pending:               ui.NewSignal[*uiAsk](nil),
	}
	a.newWorkspaceSignals()
	a.initTerminals()
	a.languageServers = newLanguageServers(a)
	a.pendingReveal = map[string]revealTarget{}
	a.configPath = gtConfigPath()
	a.modelsConfigPath = pi.ModelsConfigPath()
	a.configuredModels = pi.ConfiguredModelsFrom(a.modelsConfigPath)
	if cwd, err := os.Getwd(); err == nil {
		a.defaultPath = cwd
	}
	return a
}

// agentAt returns the agent of one conversation pane, making it on first
// use. A tab of 0 is the window without tabs, which talks in the folder gt
// was started in.
func (a *app) agentAt(key paneKey) *pi.Agent {
	if g := a.agents[key]; g != nil {
		return g
	}
	path := a.defaultPath
	if key.tab != 0 {
		if t := a.tabByID(key.tab); t != nil {
			path = t.Path
		}
	}
	g := pi.NewAgent(a, path)
	a.agents[key] = g
	return g
}

// primaryAgent returns the conversation the window's shortcuts act on: the
// active tab's first conversation pane, or the folder gt was started in
// when no tab is open. There is none while a configured window has no tabs.
func (a *app) primaryAgent() *pi.Agent {
	tabs := a.tabs.Peek()
	if len(tabs) == 0 {
		if a.configured {
			return nil
		}
		return a.agentAt(defaultPaneKey)
	}
	i := a.activeTab.Peek()
	if i < 0 || i >= len(tabs) {
		i = 0
	}
	t := tabs[i]
	for _, node := range conversationPanes(a.workspaceLayout(t.Path)) {
		if node.ID == "" {
			continue
		}
		return a.agentAt(paneKey{tab: t.ID, cell: node.ID})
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
	sh := &paneSheets{
		model:    ui.NewSignal(false),
		query:    ui.NewSignal(""),
		thinking: ui.NewSignal(false),
		session:  ui.NewSignal(false),
	}
	a.sheets[key] = sh
	return sh
}

// paneOf finds the conversation pane an agent speaks for.
func (a *app) paneOf(g *pi.Agent) (paneKey, bool) {
	for key, ag := range a.agents {
		if ag == g {
			return key, true
		}
	}
	return paneKey{}, false
}

// sheetKind names one of a conversation header's menus.
type sheetKind int

const (
	sheetModel sheetKind = iota
	sheetThinking
	sheetSession
)

// openSheet raises one of a conversation header's menus, and closes the
// others, so that one shows at a time.
func (a *app) openSheet(g *pi.Agent, kind sheetKind) {
	key, ok := a.paneOf(g)
	if !ok {
		return
	}
	sh := a.sheetsAt(key)
	sh.model.Set(kind == sheetModel)
	sh.thinking.Set(kind == sheetThinking)
	sh.session.Set(kind == sheetSession)
	if kind == sheetModel {
		sh.query.Set("")
	}
}

// withAgent runs fn on the primary agent, if there is one.
func (a *app) withAgent(fn func(*pi.Agent)) {
	if g := a.primaryAgent(); g != nil {
		fn(g)
	}
}

// panePath is the workspace folder a pane belongs to.
func (a *app) panePath(key paneKey) string {
	if key.tab == 0 {
		return a.defaultPath
	}
	if t := a.tabByID(key.tab); t != nil {
		return t.Path
	}
	return ""
}

// askClosePane asks before closing one sub-window.
func (a *app) askClosePane(key paneKey, kind string) {
	path := a.panePath(key)
	a.pendingPane = &paneRef{key: key, path: path}
	a.closePaneTitle.Set(fmt.Sprintf("Close %s pane?", kind))
	message := path + "\nThe sub-window is removed from the workspace layout."
	switch kind {
	case paneConversation:
		message = path + "\nThe sub-window is removed, and its pi agent stops."
	case paneTerminal:
		message = path + "\nThe sub-window is removed, and its shell hangs up."
	}
	// The pane takes its files with it, unsaved changes too: the confirmation
	// says so.
	if n := a.editors.dirty(editorKey{path: path, cell: key.cell}); n == 1 {
		message += "\nThe file open in it has unsaved changes, which are lost."
	} else if n > 1 {
		message += fmt.Sprintf("\nThe %d files open in it have unsaved changes, which are lost.", n)
	}
	a.closePaneMessage.Set(message)
	a.closePaneOpen.Set(true)
}

// closePendingPane closes the sub-window the confirmation dialog named.
func (a *app) closePendingPane() {
	ref := a.pendingPane
	a.pendingPane = nil
	if ref == nil {
		return
	}
	a.closePane(ref.key, ref.path)
}

// closePane removes a pane from its workspace's layout, saves the change,
// and stops the agents that pane owned in every tab showing the workspace.
func (a *app) closePane(key paneKey, path string) {
	if a.pendingSwap == key {
		a.pendingSwap = paneKey{}
	}
	if a.focusedPane.Peek() == key {
		a.focusedPane.Set(paneKey{})
	}
	list := append([]workspace(nil), a.workspaces.Peek()...)
	for i := range list {
		if list[i].Path != path {
			continue
		}
		root := *defaultLayout()
		if list[i].Layout != nil {
			root = *list[i].Layout
		}
		root = removeLayoutNode(root, key.cell)
		resetLayoutSizes(&root)
		list[i].Layout = &root
		break
	}
	a.resetSplitSizes(path)
	a.workspaces.Set(list)
	// The pane is gone from the layout: it is no editor pane of the
	// workspace any more, so the files it showed go with it.
	a.syncEditors()
	a.persistConfig()

	for k, g := range a.agents {
		if k.cell != key.cell || a.panePath(k) != path {
			continue
		}
		a.stopAgent(k, g)
	}
	a.stopTerminals(func(k paneKey) bool {
		return k.cell == key.cell && a.panePath(k) == path
	})
	for k := range a.treePanes {
		if k.cell == key.cell && a.panePath(k) == path {
			delete(a.treePanes, k)
		}
	}
}

// resetSplitSizes forgets the divider positions of the tabs showing a
// workspace, so that after a pane closes the panes left share their room
// anew instead of keeping the shares the closing pane left behind.
func (a *app) resetSplitSizes(path string) {
	for key := range a.splitSizes {
		if key.tab == 0 {
			continue
		}
		if t := a.tabByID(key.tab); t != nil && t.Path == path {
			delete(a.splitSizes, key)
		}
	}
}

// splitPane wraps one pane in a new split, placing a new pane on side of
// it, and saves the layout. The new pane lists what it can become.
func (a *app) splitPane(key paneKey, side splitDirection) {
	if key.tab == 0 || key.cell == "" {
		return
	}
	t := a.tabByID(key.tab)
	if t == nil {
		return
	}

	list := append([]workspace(nil), a.workspaces.Peek()...)
	for i := range list {
		if list[i].Path != t.Path {
			continue
		}
		root := *defaultLayout()
		if list[i].Layout != nil {
			root = *list[i].Layout
		}
		next, ok := splitLayoutNode(root, key.cell, paneNew, side)
		if !ok {
			return
		}
		list[i].Layout = &next
		a.workspaces.Set(list)
		a.persistConfig()
		return
	}
}

// swapPane handles the pane menu's Swap: the first pane waits for a second
// pane of the same workspace, and the two then exchange positions; choosing
// the same pane again cancels.
// focusPane raises one sub-window over the others, enlarged, with the rest
// of the workspace blurred beneath it.
func (a *app) focusPane(key paneKey) {
	if key.tab == 0 || key.cell == "" {
		return
	}
	a.focusedPane.Set(key)
}

// restorePane puts the focused sub-window back in its place in the layout.
func (a *app) restorePane(key paneKey) {
	if a.focusedPane.Peek() == key {
		a.focusedPane.Set(paneKey{})
	}
}

func (a *app) swapPane(key paneKey) {
	if key.tab == 0 || key.cell == "" {
		return
	}
	t := a.tabByID(key.tab)
	if t == nil {
		return
	}
	if a.pendingSwap == key {
		a.pendingSwap = paneKey{}
		a.toast("Swap cancelled")
		return
	}
	if a.pendingSwap == (paneKey{}) {
		a.pendingSwap = key
		a.toast("Choose another sub-window to swap with")
		return
	}
	first := a.pendingSwap
	if a.panePath(first) != t.Path {
		a.toast("Swap needs two sub-windows in the same workspace")
		return
	}

	list := append([]workspace(nil), a.workspaces.Peek()...)
	for i := range list {
		if list[i].Path != t.Path {
			continue
		}
		root := *defaultLayout()
		if list[i].Layout != nil {
			root = *list[i].Layout
		}
		next, ok := swapLayoutPanes(root, first.cell, key.cell)
		if !ok {
			a.pendingSwap = paneKey{}
			a.toast("Choose two sub-windows in the same workspace")
			return
		}
		list[i].Layout = &next
		a.pendingSwap = paneKey{}
		a.resetSplitSizes(t.Path)
		a.workspaces.Set(list)
		a.persistConfig()
		return
	}
	a.pendingSwap = paneKey{}
}

// openPane puts the first pane in an empty layout, as a tab whose panes
// were all closed has, and saves the layout. The chooser offers the kinds.
func (a *app) openPane(tabID int, kind string) {
	if tabID == 0 {
		return
	}
	kind = normalizePaneType(kind)
	if kind == "" || kind == paneNew {
		return
	}
	t := a.tabByID(tabID)
	if t == nil {
		return
	}

	list := append([]workspace(nil), a.workspaces.Peek()...)
	for i := range list {
		if list[i].Path != t.Path {
			continue
		}
		if list[i].Layout != nil && hasLayoutPanes(*list[i].Layout) {
			return
		}
		ids := &layoutIDs{used: make(map[string]bool)}
		pane := layoutNode{ID: ids.take("root", "c"), Type: kind}
		list[i].Layout = &pane
		a.workspaces.Set(list)
		a.persistConfig()
		return
	}
}

// choosePaneType turns a freshly split pane into the kind the user picked
// from its centered list, and saves the layout.
func (a *app) choosePaneType(key paneKey, kind string) {
	if key.tab == 0 || key.cell == "" {
		return
	}
	kind = normalizePaneType(kind)
	if kind == "" || kind == paneNew {
		return
	}
	t := a.tabByID(key.tab)
	if t == nil {
		return
	}

	list := append([]workspace(nil), a.workspaces.Peek()...)
	for i := range list {
		if list[i].Path != t.Path {
			continue
		}
		root := *defaultLayout()
		if list[i].Layout != nil {
			root = *list[i].Layout
		}
		pane, ok := findLayoutNode(root, key.cell)
		if !ok || pane.Type != paneNew {
			return
		}
		pane.Type = kind
		next, ok := replaceLayoutNode(root, key.cell, pane)
		if !ok {
			return
		}
		list[i].Layout = &next
		a.workspaces.Set(list)
		a.persistConfig()
		return
	}
}

// stopAgent forgets an agent and closes its pi process off the main thread.
func (a *app) stopAgent(key paneKey, g *pi.Agent) {
	delete(a.agents, key)
	delete(a.lists, g)
	delete(a.composers, g)
	delete(a.sheets, key)
	if a.sheetAgent == g {
		a.sheetAgent = nil
	}
	g.Closing = true
	go g.Shutdown()
}

// closeTabProcesses stops the agents and terminals of a tab that is
// closing, and forgets its split sizes.
func (a *app) closeTabProcesses(id int) {
	if a.pendingSwap.tab == id {
		a.pendingSwap = paneKey{}
	}
	if a.focusedPane.Peek().tab == id {
		a.focusedPane.Set(paneKey{})
	}
	for k, g := range a.agents {
		if k.tab != id {
			continue
		}
		a.stopAgent(k, g)
	}
	a.stopTerminals(func(k paneKey) bool { return k.tab == id })
	for k := range a.splitSizes {
		if k.tab == id {
			delete(a.splitSizes, k)
		}
	}
	for k := range a.treePanes {
		if k.tab == id {
			delete(a.treePanes, k)
		}
	}
}

// post hands fn to the main thread.
func (a *app) post(fn func()) {
	if a.c == nil {
		return
	}
	a.c.Post(fn)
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

	bin := fs.String("pi", envOr("GT_PI", envOr("GI_PI", "pi2")), "pi executable to run in RPC mode")
	cwd := fs.String("dir", "", "working directory for pi (default: current directory)")
	provider := fs.String("provider", "", "provider passed to pi")
	model := fs.String("model", "", "model passed to pi")
	name := fs.String("name", "", "session display name passed to pi")
	noSession := fs.Bool("no-session", false, "pass --no-session to pi for an ephemeral session")
	verbose := fs.Bool("verbose", false, "show raw events and full tool output")
	behavior := fs.String("streaming-behavior", "steer", `how to queue input sent while pi is running: "steer" or "followUp"`)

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
	}, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run(cfg config) error {
	if cfg.cwd != "" {
		if err := os.Chdir(cfg.cwd); err != nil {
			return fmt.Errorf("chdir %s: %w", cfg.cwd, err)
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("working directory: %w", err)
	}
	configPath := gtConfigPath()
	wsCfg, workspaceErr := loadConfig(configPath, cwd)

	a := newApp(cfg)
	a.defaultPath = cwd
	a.configPath = configPath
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
			go a.shutdown()
		})
	})
	return mygo.App.Run()
}

// shutdown closes every agent's pi process, every terminal, and the
// language servers, waiting for the agents together.
func (a *app) shutdown() {
	a.languageServers.closeAll()
	a.stopTerminals(func(paneKey) bool { return true })
	list := make([]*pi.Agent, 0, len(a.agents))
	for _, g := range a.agents {
		g.Closing = true
		list = append(list, g)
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
