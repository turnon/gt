package layout

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Key names one pane in a layout: a tab and a layout node of that tab's
// workspace.
type Key struct {
	Tab  int
	Cell string
}

// Tab is one open tab: one workspace shown in the header.
type Tab struct {
	ID        int
	Workspace string
}

// PaneRef is one pane's place, kept while its closure is confirmed.
type PaneRef struct {
	Key       Key
	Workspace string
}

// Kind describes one kind of pane an application can place in a layout. The
// layout draws the pane's column and chrome, then calls Header while the
// pane's header bar is current, Decorate after the bar is made, and Body
// with the pane's column while it is current.
type Kind struct {
	Name     string
	Label    string
	Header   func(s *Layout, key Key)
	Decorate func(s *Layout, key Key, bar, pane ui.Element)
	Body     func(s *Layout, key Key, pane ui.Element)
}

// Options configures a Layout: where its configuration lives, the layouts it
// uses, the pane kinds it shows, and the hooks into the application.
type Options struct {
	// ConfigPath is where the layout saves tabs and workspaces.
	ConfigPath string
	// ConfigLabel names the configuration file in dialogs.
	ConfigLabel string
	// DefaultWorkspace is the workspace panes of tab 0 belong to, for a
	// window without tabs.
	DefaultWorkspace string
	// DefaultLayout makes the layout a workspace missing one gets.
	DefaultLayout func() *Node
	// NewLayout makes the layout a freshly created workspace gets.
	NewLayout func() *Node
	// Kinds are the pane kinds the layout offers, in the order the pane
	// chooser lists them.
	Kinds []Kind
	// EmptyTabs draws the body when no tab is open.
	EmptyTabs func(s *Layout)
	// PaneCloseMessage makes the message of a pane's close confirmation.
	PaneCloseMessage func(s *Layout, key Key, kind, workspace string) string
	// OnPaneClosed runs after a pane is removed from the layout.
	OnPaneClosed func(s *Layout, key Key, workspace string)
	// OnTabClosed runs after a tab is removed.
	OnTabClosed func(s *Layout, id int)
	// OnWorkspacesChanged runs after the layout adds a workspace.
	OnWorkspacesChanged func(s *Layout, list []Workspace)
	// WorkspaceLabel names a workspace in the tab bar and dialogs. Nil shows
	// the workspace ID itself.
	WorkspaceLabel func(id string) string
	// ResolveWorkspace turns the text typed in the new-tab panel into a
	// workspace ID. Nil trims it.
	ResolveWorkspace func(input string) (string, error)
	// PickWorkspace asks the application for a workspace input, such as a
	// folder. Nil leaves the browse button out.
	PickWorkspace func() (string, error)
	// NewWorkspaceHint, WorkspaceInputLabel, and WorkspaceInputPlaceholder
	// label the new-tab panel's create-workspace field.
	NewWorkspaceHint          string
	WorkspaceInputLabel       string
	WorkspaceInputPlaceholder string
	// Post hands fn to the UI's main thread.
	Post func(fn func())
	// Toast shows a transient message over the window.
	Toast func(msg string)
	// OnConfigSaved runs after the configuration is written.
	OnConfigSaved func(s *Layout)
}

// Layout is a window's workspaces, tabs, and pane layout: the state that
// says what is open and where, and the views and operations that change it.
type Layout struct {
	Tabs       *ui.Signal[[]Tab]
	ActiveTab  *ui.Signal[int]
	Workspaces *ui.Signal[[]Workspace]

	FocusedPane *ui.Signal[Key]
	SplitSizes  map[Key]*ui.Signal[float32]
	PendingSwap Key
	PendingPane *PaneRef

	PendingCloseID   int
	AddTabOpen       *ui.Signal[bool]
	AddTabInput      *ui.Signal[string]
	AddTabErr        *ui.Signal[string]
	CloseTabOpen     *ui.Signal[bool]
	CloseTabTitle    *ui.Signal[string]
	CloseTabMessage  *ui.Signal[string]
	ClosePaneOpen    *ui.Signal[bool]
	ClosePaneTitle   *ui.Signal[string]
	ClosePaneMessage *ui.Signal[string]

	// Configured says the configuration has been read, so an empty tab list
	// shows the empty state rather than an unconfigured window's fallback.
	Configured bool
	// ConfigPath is where the layout saves tabs and workspaces.
	ConfigPath string
	// ConfigID is the configuration's stable ID, preserved across saves.
	ConfigID string
	// savedActiveTab is the active tab index last loaded or written, so a
	// change of ActiveTab can be saved without writing the file again when
	// the index did not move.
	savedActiveTab int
	// DefaultWorkspace is the workspace panes of tab 0 belong to.
	DefaultWorkspace string

	opts      Options
	kinds     map[string]Kind
	kindOrder []Kind
	nextTabID int
}

// New makes a layout with these options.
func New(opts Options) *Layout {
	s := &Layout{
		Tabs:             ui.NewSignalFunc[[]Tab](nil, nil),
		ActiveTab:        ui.NewSignal(0),
		Workspaces:       ui.NewSignalFunc[[]Workspace](nil, nil),
		FocusedPane:      ui.NewSignal(Key{}),
		SplitSizes:       map[Key]*ui.Signal[float32]{},
		AddTabOpen:       ui.NewSignal(false),
		AddTabInput:      ui.NewSignal(""),
		AddTabErr:        ui.NewSignal(""),
		CloseTabOpen:     ui.NewSignal(false),
		CloseTabTitle:    ui.NewSignal(""),
		CloseTabMessage:  ui.NewSignal(""),
		ClosePaneOpen:    ui.NewSignal(false),
		ClosePaneTitle:   ui.NewSignal(""),
		ClosePaneMessage: ui.NewSignal(""),
		Configured:       false,
		ConfigPath:       opts.ConfigPath,
		DefaultWorkspace: opts.DefaultWorkspace,
		opts:             opts,
		kinds:            map[string]Kind{},
	}
	for _, kind := range opts.Kinds {
		name := NormalizePaneType(kind.Name)
		if name == "" {
			continue
		}
		kind.Name = name
		if kind.Label == "" {
			kind.Label = kind.Name
		}
		s.kinds[name] = kind
		s.kindOrder = append(s.kindOrder, kind)
	}
	return s
}

// Kind returns the pane kind with this name.
func (s *Layout) Kind(name string) (Kind, bool) {
	k, ok := s.kinds[NormalizePaneType(name)]
	return k, ok
}

// Kinds lists the pane kinds in the order the chooser shows them.
func (s *Layout) Kinds() []Kind { return s.kindOrder }

func (s *Layout) defaultLayout() *Node {
	if s.opts.DefaultLayout != nil {
		return s.opts.DefaultLayout()
	}
	return s.newLayout()
}

func (s *Layout) newLayout() *Node {
	if s.opts.NewLayout != nil {
		return s.opts.NewLayout()
	}
	return NewPaneLayout()
}

func (s *Layout) workspaceLabel(id string) string {
	if s.opts.WorkspaceLabel != nil {
		return s.opts.WorkspaceLabel(id)
	}
	return id
}

func (s *Layout) resolveWorkspace(input string) (string, error) {
	if s.opts.ResolveWorkspace != nil {
		return s.opts.ResolveWorkspace(input)
	}
	id := strings.TrimSpace(input)
	if id == "" {
		return "", fmt.Errorf("Choose a workspace.")
	}
	return id, nil
}

func (s *Layout) configLabel() string {
	if s.opts.ConfigLabel != "" {
		return s.opts.ConfigLabel
	}
	return "the configuration file"
}

func (s *Layout) toast(msg string) {
	if s.opts.Toast != nil {
		s.opts.Toast(msg)
	}
}

func (s *Layout) post(fn func()) {
	if s.opts.Post != nil {
		s.opts.Post(fn)
		return
	}
	fn()
}

// SetConfig loads a configuration into the layout: its workspaces and the
// tabs open over them.
func (s *Layout) SetConfig(cfg Config) {
	cfg = NormalizeConfig(cfg, s.configOptions())
	s.ConfigID = cfg.ID
	s.Configured = true
	s.FocusedPane.Set(Key{})
	s.Workspaces.Set(cfg.Workspaces)
	tabs := make([]Tab, 0, len(cfg.Active))
	for _, id := range cfg.Active {
		s.nextTabID++
		tabs = append(tabs, Tab{ID: s.nextTabID, Workspace: id})
	}
	s.Tabs.Set(tabs)
	s.ActiveTab.Set(cfg.ActiveTab)
	s.savedActiveTab = cfg.ActiveTab
}

// watchActiveTab saves the configuration when the user switches tabs, so the
// next launch opens the tab that was active. It belongs to the view that
// draws the header, and skips the first run and any index already saved.
func (s *Layout) watchActiveTab() {
	ui.Watch(func() int { return s.ActiveTab.Get() }, func(i, _ int) {
		if !s.Configured || i == s.savedActiveTab {
			return
		}
		s.PersistConfig()
	})
}

// SetWorkspaces loads workspaces as tabs, one tab each, for callers that
// only know the workspace IDs.
func (s *Layout) SetWorkspaces(list []Workspace) {
	list = NormalizeWorkspaces(list, s.configOptions())
	s.SetConfig(Config{Active: WorkspaceIDs(list), Workspaces: list})
}

func (s *Layout) configOptions() ConfigOptions {
	return ConfigOptions{DefaultLayout: s.defaultLayout}
}

// TabByID finds an open tab.
func (s *Layout) TabByID(id int) *Tab {
	tabs := s.Tabs.Peek()
	for i := range tabs {
		if tabs[i].ID == id {
			return &tabs[i]
		}
	}
	return nil
}

// ActiveWorkspacePeek returns the workspace the active tab shows, without
// subscribing the caller.
func (s *Layout) ActiveWorkspacePeek() *Workspace {
	tabs := s.Tabs.Peek()
	i := s.ActiveTab.Peek()
	if i < 0 || i >= len(tabs) {
		return nil
	}
	return WorkspaceByID(s.Workspaces.Peek(), tabs[i].Workspace)
}

// PaneWorkspace is the workspace ID a pane belongs to.
func (s *Layout) PaneWorkspace(key Key) string {
	if key.Tab == 0 {
		return s.DefaultWorkspace
	}
	if t := s.TabByID(key.Tab); t != nil {
		return t.Workspace
	}
	return ""
}

// WorkspaceLayout is a workspace's layout tree, or the default one when the
// workspace is not configured.
func (s *Layout) WorkspaceLayout(id string) Node {
	if ws := WorkspaceByID(s.Workspaces.Peek(), id); ws != nil && ws.Layout != nil {
		return *ws.Layout
	}
	return *s.defaultLayout()
}

// ShowAddTab opens the panel that chooses an existing workspace or creates a
// new one from the application's input.
func (s *Layout) ShowAddTab() {
	s.AddTabErr.Set("")
	if strings.TrimSpace(s.AddTabInput.Peek()) == "" {
		if ws := s.ActiveWorkspacePeek(); ws != nil {
			s.AddTabInput.Set(ws.ID)
		} else if s.DefaultWorkspace != "" {
			s.AddTabInput.Set(s.DefaultWorkspace)
		}
	}
	s.AddTabOpen.Set(true)
}

// AddTab opens a tab for a workspace, adding the workspace first when the
// config does not list it. The input is turned into a workspace ID by the
// application's ResolveWorkspace.
func (s *Layout) AddTab(input string) {
	id, err := s.resolveWorkspace(input)
	if err != nil {
		s.AddTabErr.Set(err.Error())
		return
	}
	if id == "" {
		s.AddTabErr.Set("Choose a workspace.")
		return
	}
	ws := s.EnsureWorkspace(id)

	s.nextTabID++
	tabs := append(append([]Tab(nil), s.Tabs.Peek()...), Tab{ID: s.nextTabID, Workspace: ws.ID})
	s.Tabs.Set(tabs)
	s.ActiveTab.Set(len(tabs) - 1)
	s.AddTabOpen.Set(false)
	s.AddTabErr.Set("")
	s.PersistConfig()
}

// CreateWorkspaceTab makes a workspace from the text typed in the new-tab
// panel and opens it.
func (s *Layout) CreateWorkspaceTab() {
	input := strings.TrimSpace(s.AddTabInput.Peek())
	if input == "" {
		s.AddTabErr.Set("Choose a workspace.")
		return
	}
	s.AddTab(input)
}

// EnsureWorkspace adds a workspace when it is not in the configuration. A
// new workspace holds one pane that lists the kinds it can become, so the
// user picks what it opens with.
func (s *Layout) EnsureWorkspace(id string) Workspace {
	list := append([]Workspace(nil), s.Workspaces.Peek()...)
	if existing := WorkspaceByID(list, id); existing != nil {
		return *existing
	}
	ws := Workspace{ID: id, Layout: s.newLayout()}
	list = append(list, ws)
	s.Workspaces.Set(list)
	if s.opts.OnWorkspacesChanged != nil {
		s.opts.OnWorkspacesChanged(s, list)
	}
	return ws
}

// BrowseWorkspace asks the application for a workspace input and puts it
// in the new-tab panel's field.
func (s *Layout) BrowseWorkspace() {
	if s.opts.PickWorkspace == nil {
		return
	}
	input, err := s.opts.PickWorkspace()
	if err != nil {
		s.post(func() { s.AddTabErr.Set(err.Error()) })
		return
	}
	if input != "" {
		s.post(func() { s.AddTabInput.Set(input) })
	}
}

// AskCloseTab asks before closing a tab. The workspace stays in the
// configuration.
func (s *Layout) AskCloseTab(id int) {
	tabs := s.Tabs.Peek()
	for _, t := range tabs {
		if t.ID != id {
			continue
		}
		s.PendingCloseID = id
		s.CloseTabTitle.Set(fmt.Sprintf("Close tab %q?", s.workspaceLabel(t.Workspace)))
		s.CloseTabMessage.Set(t.Workspace + "\nThe workspace stays in " + s.configLabel() + ".")
		s.CloseTabOpen.Set(true)
		return
	}
}

// ClosePendingTab closes the tab the confirmation dialog named.
func (s *Layout) ClosePendingTab() {
	id := s.PendingCloseID
	tabs := append([]Tab(nil), s.Tabs.Peek()...)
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

	active := s.ActiveTab.Peek()
	tabs = append(tabs[:at], tabs[at+1:]...)
	switch {
	case len(tabs) == 0:
		active = 0
	case at < active:
		active--
	case at == active && active >= len(tabs):
		active = len(tabs) - 1
	}
	s.Tabs.Set(tabs)
	s.ActiveTab.Set(active)
	s.closeTabState(id)
	if s.opts.OnTabClosed != nil {
		s.opts.OnTabClosed(s, id)
	}
	s.PersistConfig()
}

// closeTabState forgets the layout state a closing tab kept.
func (s *Layout) closeTabState(id int) {
	if s.PendingSwap.Tab == id {
		s.PendingSwap = Key{}
	}
	if s.FocusedPane.Peek().Tab == id {
		s.FocusedPane.Set(Key{})
	}
	for k := range s.SplitSizes {
		if k.Tab == id {
			delete(s.SplitSizes, k)
		}
	}
}

// PersistConfig writes the open tabs and workspaces to the configuration
// file.
func (s *Layout) PersistConfig() {
	path := s.ConfigPath
	if path == "" {
		path = s.opts.ConfigPath
	}
	if path == "" {
		return
	}
	tabs := s.Tabs.Peek()
	if s.ConfigID == "" {
		s.ConfigID = NewUUID7()
	}
	activeTab := activeTabIndex(s.ActiveTab.Peek(), len(tabs))
	cfg := Config{
		ID:         s.ConfigID,
		Active:     make([]string, 0, len(tabs)),
		ActiveTab:  activeTab,
		Workspaces: s.Workspaces.Peek(),
	}
	for _, t := range tabs {
		cfg.Active = append(cfg.Active, t.Workspace)
	}
	if err := WriteConfig(path, cfg, s.configOptions()); err != nil {
		s.toast(fmt.Sprintf("Cannot save %s: %v", path, err))
		return
	}
	s.savedActiveTab = activeTab
	if s.opts.OnConfigSaved != nil {
		s.opts.OnConfigSaved(s)
	}
}

// AskClosePane asks before closing one sub-window.
func (s *Layout) AskClosePane(key Key, kind string) {
	workspace := s.PaneWorkspace(key)
	s.PendingPane = &PaneRef{Key: key, Workspace: workspace}
	s.ClosePaneTitle.Set(fmt.Sprintf("Close %s pane?", kind))
	message := workspace + "\nThe sub-window is removed from the workspace layout."
	if s.opts.PaneCloseMessage != nil {
		message = s.opts.PaneCloseMessage(s, key, kind, workspace)
	}
	s.ClosePaneMessage.Set(message)
	s.ClosePaneOpen.Set(true)
}

// ClosePendingPane closes the sub-window the confirmation dialog named.
func (s *Layout) ClosePendingPane() {
	ref := s.PendingPane
	s.PendingPane = nil
	if ref == nil {
		return
	}
	s.ClosePane(ref.Key, ref.Workspace)
}

// ClosePane removes a pane from its workspace's layout, saves the change,
// and lets the application stop what the pane owned.
func (s *Layout) ClosePane(key Key, workspace string) {
	if s.PendingSwap == key {
		s.PendingSwap = Key{}
	}
	if s.FocusedPane.Peek() == key {
		s.FocusedPane.Set(Key{})
	}
	list := append([]Workspace(nil), s.Workspaces.Peek()...)
	var root Node
	closed := false
	for i := range list {
		if list[i].ID != workspace {
			continue
		}
		root = *s.defaultLayout()
		if list[i].Layout != nil {
			root = *list[i].Layout
		}
		root = Remove(root, key.Cell)
		list[i].Layout = &root
		closed = true
		break
	}
	if closed {
		s.pruneSplitSizes(workspace, root)
	}
	s.Workspaces.Set(list)
	if s.opts.OnPaneClosed != nil {
		s.opts.OnPaneClosed(s, key, workspace)
	}
	s.PersistConfig()
}

// ResetSplitSizes forgets the divider positions of the tabs showing a
// workspace, so that after a swap the panes share their room anew.
func (s *Layout) ResetSplitSizes(workspace string) {
	for key := range s.SplitSizes {
		if key.Tab == 0 {
			continue
		}
		if t := s.TabByID(key.Tab); t != nil && t.Workspace == workspace {
			delete(s.SplitSizes, key)
		}
	}
}

// pruneSplitSizes forgets the divider positions of splits that a closing
// pane removed, keeping the positions of every split that remains, so only
// the closing pane's sibling takes its room.
func (s *Layout) pruneSplitSizes(workspace string, root Node) {
	keys := make(map[string]bool)
	collectSplitKeys(root, keys)
	for key := range s.SplitSizes {
		if key.Tab == 0 {
			continue
		}
		t := s.TabByID(key.Tab)
		if t == nil || t.Workspace != workspace {
			continue
		}
		if !keys[key.Cell] {
			delete(s.SplitSizes, key)
		}
	}
}

// collectSplitKeys lists the cache keys renderLayoutChildren uses for the
// splits in a layout node.
func collectSplitKeys(n Node, keys map[string]bool) {
	if n.IsLeaf() || len(n.Children) == 0 {
		return
	}
	collectChildSplitKeys(n.ID, n.Children, keys)
}

func collectChildSplitKeys(key string, children []Node, keys map[string]bool) {
	if len(children) > 1 {
		keys[key] = true
		if len(children) > 2 {
			collectChildSplitKeys(key+"/"+children[0].ID, children[1:], keys)
		}
	}
	for _, child := range children {
		collectSplitKeys(child, keys)
	}
}

// SplitPane wraps one pane in a new split, placing a new pane on side of it,
// and saves the layout. The new pane lists what it can become.
func (s *Layout) SplitPane(key Key, side SplitDirection) {
	if key.Tab == 0 || key.Cell == "" {
		return
	}
	t := s.TabByID(key.Tab)
	if t == nil {
		return
	}

	list := append([]Workspace(nil), s.Workspaces.Peek()...)
	for i := range list {
		if list[i].ID != t.Workspace {
			continue
		}
		root := *s.defaultLayout()
		if list[i].Layout != nil {
			root = *list[i].Layout
		}
		next, ok := Split(root, key.Cell, PaneNew, side)
		if !ok {
			return
		}
		list[i].Layout = &next
		s.Workspaces.Set(list)
		s.PersistConfig()
		return
	}
}

// FocusPane raises one sub-window over the others, enlarged, with the rest
// of the workspace blurred beneath it.
func (s *Layout) FocusPane(key Key) {
	if key.Tab == 0 || key.Cell == "" {
		return
	}
	s.FocusedPane.Set(key)
}

// RestorePane puts the focused sub-window back in its place in the layout.
func (s *Layout) RestorePane(key Key) {
	if s.FocusedPane.Peek() == key {
		s.FocusedPane.Set(Key{})
	}
}

// SwapPane handles the pane menu's Swap: the first pane waits for a second
// pane of the same workspace, and the two then exchange positions; choosing
// the same pane again cancels.
func (s *Layout) SwapPane(key Key) {
	if key.Tab == 0 || key.Cell == "" {
		return
	}
	t := s.TabByID(key.Tab)
	if t == nil {
		return
	}
	if s.PendingSwap == key {
		s.PendingSwap = Key{}
		s.toast("Swap cancelled")
		return
	}
	if s.PendingSwap == (Key{}) {
		s.PendingSwap = key
		s.toast("Choose another sub-window to swap with")
		return
	}
	first := s.PendingSwap
	if s.PaneWorkspace(first) != t.Workspace {
		s.toast("Swap needs two sub-windows in the same workspace")
		return
	}

	list := append([]Workspace(nil), s.Workspaces.Peek()...)
	for i := range list {
		if list[i].ID != t.Workspace {
			continue
		}
		root := *s.defaultLayout()
		if list[i].Layout != nil {
			root = *list[i].Layout
		}
		next, ok := Swap(root, first.Cell, key.Cell)
		if !ok {
			s.PendingSwap = Key{}
			s.toast("Choose two sub-windows in the same workspace")
			return
		}
		list[i].Layout = &next
		s.PendingSwap = Key{}
		s.ResetSplitSizes(t.Workspace)
		s.Workspaces.Set(list)
		s.PersistConfig()
		return
	}
	s.PendingSwap = Key{}
}

// OpenPane puts the first pane in an empty layout, as a tab whose panes were
// all closed has, and saves the layout. The chooser offers the kinds.
func (s *Layout) OpenPane(tabID int, kind string) {
	if tabID == 0 {
		return
	}
	kind = NormalizePaneType(kind)
	if kind == "" || kind == PaneNew {
		return
	}
	t := s.TabByID(tabID)
	if t == nil {
		return
	}

	list := append([]Workspace(nil), s.Workspaces.Peek()...)
	for i := range list {
		if list[i].ID != t.Workspace {
			continue
		}
		if list[i].Layout != nil && HasPanes(*list[i].Layout) {
			return
		}
		pane := Node{ID: NewUUID7(), Type: kind}
		list[i].Layout = &pane
		s.Workspaces.Set(list)
		s.PersistConfig()
		return
	}
}

// ChoosePaneType turns a freshly split pane into the kind the user picked
// from its centered list, and saves the layout.
func (s *Layout) ChoosePaneType(key Key, kind string) {
	if key.Tab == 0 || key.Cell == "" {
		return
	}
	kind = NormalizePaneType(kind)
	if kind == "" || kind == PaneNew {
		return
	}
	t := s.TabByID(key.Tab)
	if t == nil {
		return
	}

	list := append([]Workspace(nil), s.Workspaces.Peek()...)
	for i := range list {
		if list[i].ID != t.Workspace {
			continue
		}
		root := *s.defaultLayout()
		if list[i].Layout != nil {
			root = *list[i].Layout
		}
		pane, ok := Find(root, key.Cell)
		if !ok || pane.Type != PaneNew {
			return
		}
		pane.Type = kind
		next, ok := Replace(root, key.Cell, pane)
		if !ok {
			return
		}
		list[i].Layout = &next
		s.Workspaces.Set(list)
		s.PersistConfig()
		return
	}
}
