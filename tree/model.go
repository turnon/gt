// Package tree provides three reusable MyGo view structs for browsing a
// workspace: TreeView draws the folder and file tree, FileListView searches
// the workspace's files by name, and ContentSearchView searches and replaces
// across file contents. The views share a Model that holds the workspace
// roots, selection, expanded folders, git marks and file operations. The
// package draws only the views themselves; pane headers, tabs and icons are
// left to the application.
package tree

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Key names one pane's view state: a tab and a cell in its workspace.
type Key struct {
	Tab  int
	Cell string
}

// What a tree pane shows.
const (
	ModeFiles = iota
	ModeList
	ModeSearch
)

// Options configures a Model and connects the views to their window.
type Options struct {
	// Backend reads folders and files, renames and trashes entries, runs
	// searches and replaces, and reads git status. It defaults to Local{},
	// which works on the local machine.
	Backend Backend

	// ActiveRootPaths returns the root paths the views show, such as the
	// active tab's workspace. It is read inside bindings, so it may follow
	// UI signals. Returning an empty list shows none; when the option is nil,
	// every root shows.
	ActiveRootPaths func() []string

	// ActiveRootPathsPeek is ActiveRootPaths outside bindings, for callbacks
	// and menus. When nil, ActiveRootPaths is called.
	ActiveRootPathsPeek func() []string

	// PaneWorkspace returns the workspace ID a pane key belongs to, so a
	// workspace with more than one tree pane can keep its state per pane. It
	// defaults to the single root when the model has one.
	PaneWorkspace func(Key) string

	// FindTreePane locates the tree pane key to reveal a file in for a
	// workspace, preferring lastCell when that pane still exists. Optional;
	// without it Reveal uses a pane already seen in the workspace, or none.
	FindTreePane func(workspace, lastCell string) (Key, bool)

	// WorkspaceLabel names a workspace root row. It defaults to the folder's
	// base name, or "~" for the home directory.
	WorkspaceLabel func(id string) string

	// Post hands a callback to the UI main thread. It defaults to calling fn
	// directly.
	Post func(fn func())

	// Toast shows a transient message over the window. Optional.
	Toast func(msg string)

	// CopyText copies text to the clipboard when the user picks Copy Path or
	// Copy Relative Path. It defaults to the current window's clipboard.
	CopyText func(text string)

	// OnOpenFile is emitted when the user opens a file from the tree or the
	// file list, such as with a click. The application can open the file in an
	// editor, a preview, or anywhere else. Optional.
	OnOpenFile func(path string)

	// OnOpenSelection is emitted when the user clicks a content search
	// match, carrying the match's line, byte column and length so the
	// application can open the file and select it. Optional.
	OnOpenSelection func(path string, line, col, length int)

	// ReplacedFile receives a rewritten file's path and new text after
	// Replace all, on the main thread, so open editors can stay in line with
	// the file on disk. Optional.
	ReplacedFile func(path, text string)

	// Renamed runs on the main thread after a file or folder was renamed, so
	// open editors, language servers and saved state can follow it. The views
	// have already updated their own paths and reloaded the folders. Optional.
	Renamed func(oldPath, newPath string, isDir bool)

	// Deleted runs on the main thread after a file or folder was moved to
	// the trash, so open editors, language servers and saved state can follow
	// it. The views have already updated their listings. Optional.
	Deleted func(path string, isDir bool)
}

// Model is the shared state of the tree views: the workspace roots, the
// expanded folders, the selected row, the file and content views' per-pane
// state, and the git marks painted onto rows.
type Model struct {
	opts    Options
	backend Backend

	// Roots are the configured workspaces' tree roots, one per workspace.
	// Expanded holds the folders the tree has open, and Selected the row the
	// user chose.
	Roots    *ui.Signal[[]*Node]
	Expanded *ui.Set[string]
	Selected *ui.Signal[string]

	// Changes are the ways the workspaces' files differ from HEAD, by
	// absolute path, as git status reports them.
	Changes *ui.Signal[map[string]Change]

	// lastTree is the tree pane each workspace touched last, by layout cell
	// id: a workspace may have more than one tree, and an editor tag reveals
	// its file in that one.
	lastTree map[string]string
	// skipSelOpen is a selection reveal made for an editor tag, which the
	// selection watcher must not open again.
	skipSelOpen string

	gitGen int

	reveals   map[Key]*revealState
	fileLists map[Key]*FileListState
	searches  map[Key]*SearchState

	listChanged  []func()
	searchReruns []func()

	renamePath  *ui.Signal[string]
	renameDraft *ui.Signal[string]

	deleteOpen    *ui.Signal[bool]
	deleteTitle   *ui.Signal[string]
	deleteMessage *ui.Signal[string]
	pendingDelete string
}

// New makes a model with these options.
func New(opts Options) *Model {
	if opts.Backend == nil {
		opts.Backend = Local{}
	}
	if opts.Post == nil {
		opts.Post = func(fn func()) { fn() }
	}
	return &Model{
		opts:          opts,
		backend:       opts.Backend,
		Roots:         ui.NewSignalFunc[[]*Node](nil, nil),
		Expanded:      ui.NewSet[string](),
		Selected:      ui.NewSignal(""),
		Changes:       ui.NewSignalFunc[map[string]Change](map[string]Change{}, nil),
		lastTree:      map[string]string{},
		reveals:       map[Key]*revealState{},
		fileLists:     map[Key]*FileListState{},
		searches:      map[Key]*SearchState{},
		renamePath:    ui.NewSignal(""),
		renameDraft:   ui.NewSignal(""),
		deleteOpen:    ui.NewSignal(false),
		deleteTitle:   ui.NewSignal(""),
		deleteMessage: ui.NewSignal(""),
	}
}

// SetBackend replaces the filesystem and git backend, as when a window
// switches to a remote server.
func (m *Model) SetBackend(b Backend) {
	if b == nil {
		b = Local{}
	}
	m.backend = b
}

// SetRoots sets the model's workspace roots to these folder paths, keeping
// the loaded nodes of workspaces that were already listed.
func (m *Model) SetRoots(paths []string) {
	old := make(map[string]*Node, len(paths))
	for _, node := range m.Roots.Peek() {
		old[node.Path] = node
	}
	roots := make([]*Node, 0, len(paths))
	for _, path := range paths {
		root := old[path]
		if root == nil {
			root = NewNode(path, m.workspaceLabel(path), true, true)
		}
		roots = append(roots, root)
		m.Expanded.Add(root.Path)
	}
	m.Roots.Set(roots)
}

// Mount installs the shared bindings in the current view: choosing a file
// opens it. Call it once while the window's view is being made.
func (m *Model) Mount() {
	ui.Watch(func() string { return m.Selected.Get() }, func(path, prev string) {
		if path == prev || path == "" {
			return
		}
		// A reveal made for an editor tag chose its row: the tag is open
		// already, so it must not be opened again, possibly through another
		// path spelling as a symlink is.
		if m.skipSelOpen == path {
			m.skipSelOpen = ""
			return
		}
		m.skipSelOpen = ""
		if info, err := m.backend.Stat(path); err == nil && info.Dir {
			return
		}
		if m.opts.OnOpenFile != nil {
			m.opts.OnOpenFile(path)
		}
	})
}

// Dialogs draws the model's dialogs, currently the delete confirmation.
// Call it in the window's view beside the other dialogs.
func (m *Model) Dialogs() { m.deleteDialog() }

// ClosePane forgets the state of one layout cell's views in a workspace, as
// when the pane closes.
func (m *Model) ClosePane(key Key, workspace string) {
	for k := range m.reveals {
		if k.Cell == key.Cell && m.paneWorkspace(k) == workspace {
			delete(m.reveals, k)
		}
	}
	for k, st := range m.searches {
		if k.Cell == key.Cell && m.paneWorkspace(k) == workspace {
			st.cancelSearch()
			delete(m.searches, k)
		}
	}
	for k := range m.fileLists {
		if k.Cell == key.Cell && m.paneWorkspace(k) == workspace {
			delete(m.fileLists, k)
		}
	}
	if m.lastTree[workspace] == key.Cell {
		delete(m.lastTree, workspace)
	}
}

// CloseTab forgets the state of a closing tab's views.
func (m *Model) CloseTab(id int) {
	for k := range m.reveals {
		if k.Tab == id {
			delete(m.reveals, k)
		}
	}
	for k, st := range m.searches {
		if k.Tab == id {
			st.cancelSearch()
			delete(m.searches, k)
		}
	}
	for k := range m.fileLists {
		if k.Tab == id {
			delete(m.fileLists, k)
		}
	}
}

// RelativePath is path relative to the workspace root that holds it, slashed
// as the file list and search results show their paths.
func (m *Model) RelativePath(path string) string {
	bestLen := -1
	best := ""
	for _, root := range m.activeRootsPeek() {
		rel, err := filepath.Rel(root.Path, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if len(root.Path) > bestLen {
			bestLen = len(root.Path)
			best = filepath.ToSlash(rel)
		}
	}
	if bestLen < 0 {
		return filepath.ToSlash(path)
	}
	return best
}

// ActiveItems returns the rows the active tab's tree shows, without a row
// for a single workspace root.
func (m *Model) ActiveItems() []*Node {
	roots := m.activeRoots()
	if len(roots) != 1 {
		return roots
	}
	return roots[0].children()
}

// activeRoots is the root paths the views show, or every root when no
// active-root callback is configured.
func (m *Model) activeRoots() []*Node {
	if m.opts.ActiveRootPaths == nil {
		return m.Roots.Get()
	}
	return rootsForPaths(m.opts.ActiveRootPaths(), m.Roots.Get())
}

// activeRootsPeek is activeRoots without subscribing the caller to its
// signals, for callbacks and menus outside the view's bindings.
func (m *Model) activeRootsPeek() []*Node {
	if m.opts.ActiveRootPathsPeek == nil && m.opts.ActiveRootPaths == nil {
		return m.Roots.Peek()
	}
	fn := m.opts.ActiveRootPathsPeek
	if fn == nil {
		fn = m.opts.ActiveRootPaths
	}
	return rootsForPaths(fn(), m.Roots.Peek())
}

func rootsForPaths(paths []string, roots []*Node) []*Node {
	want := make(map[string]bool, len(paths))
	for _, path := range paths {
		want[path] = true
	}
	var out []*Node
	for _, root := range roots {
		if want[root.Path] {
			out = append(out, root)
		}
	}
	return out
}

// activeRootPaths lists the active tree roots' paths.
func (m *Model) activeRootPaths() []string {
	roots := m.activeRootsPeek()
	paths := make([]string, len(roots))
	for i, root := range roots {
		paths[i] = root.Path
	}
	return paths
}

// rootsKey identifies the active roots, so a list or search runs again when
// the workspace changes.
func (m *Model) rootsKey() string {
	roots := m.activeRoots()
	var b strings.Builder
	for i, root := range roots {
		if i > 0 {
			b.WriteByte(0)
		}
		b.WriteString(root.Path)
	}
	return b.String()
}

// workspaceRootFor finds the configured workspace root holding path, the
// innermost when workspaces nest.
func (m *Model) workspaceRootFor(path string) (string, bool) {
	best := ""
	for _, root := range m.Roots.Peek() {
		if within(path, root.Path) && len(root.Path) > len(best) {
			best = root.Path
		}
	}
	return best, best != ""
}

func (m *Model) paneWorkspace(key Key) string {
	if m.opts.PaneWorkspace != nil {
		return m.opts.PaneWorkspace(key)
	}
	roots := m.Roots.Peek()
	if len(roots) == 1 {
		return roots[0].Path
	}
	return ""
}

// Touch notes that the user hovered or focused the tree pane at key, where
// editor reveals go.
func (m *Model) Touch(key Key) { m.touchTree(key) }

func (m *Model) touchTree(key Key) {
	workspace := m.paneWorkspace(key)
	if workspace == "" || key.Cell == "" {
		return
	}
	if m.lastTree == nil {
		m.lastTree = map[string]string{}
	}
	m.lastTree[workspace] = key.Cell
}

func (m *Model) workspaceLabel(id string) string {
	if m.opts.WorkspaceLabel != nil {
		return m.opts.WorkspaceLabel(id)
	}
	if home, err := os.UserHomeDir(); err == nil && id == home {
		return "~"
	}
	name := filepath.Base(id)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return id
	}
	return name
}

func (m *Model) post(fn func()) {
	if m.opts.Post != nil {
		m.opts.Post(fn)
		return
	}
	fn()
}

func (m *Model) toast(msg string) {
	if m.opts.Toast != nil {
		m.opts.Toast(msg)
	}
}

func (m *Model) copyText(text string) {
	if m.opts.CopyText != nil {
		m.opts.CopyText(text)
		return
	}
	ui.Current().WriteClipboard(text)
}

func (m *Model) openFile(path string) {
	if m.opts.OnOpenFile != nil {
		m.opts.OnOpenFile(path)
	}
}

func (m *Model) openSelection(path string, line, col, length int) {
	if m.opts.OnOpenSelection != nil {
		m.opts.OnOpenSelection(path, line, col, length)
	}
}

func (m *Model) notifyListChanged() {
	for _, fn := range m.listChanged {
		fn()
	}
}

func (m *Model) rerunSearches() {
	for _, fn := range m.searchReruns {
		fn()
	}
}

// within reports whether path is root or under it.
func within(path, root string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
