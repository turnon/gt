package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/turnon/editor/lib"
	"github.com/turnon/editor/lib/git"
	"github.com/turnon/editor/lib/lsp"
	"github.com/turnon/editor/lib/tree"
)

// editorKey and editorTab are the window's aliases for the library's editor
// pane key and tab, keeping gt's older helper spellings working.
type editorKey struct {
	path string
	cell string
}

func (k editorKey) libKey() lib.Key { return lib.Key{Path: k.path, Cell: k.cell} }

func editorKeyFromLib(k lib.Key) editorKey { return editorKey{path: k.Path, cell: k.Cell} }

type editorTab = lib.Tab
type languageServers = lib.LanguageServers
type editorPane = lib.Pane

// editorModel wraps the library's editor model with gt's older pane helpers.
type editorModel struct{ *lib.EditorModel }

func (m editorModel) pane(k editorKey) *editorPane        { return m.Pane(k.libKey()) }
func (m editorModel) paneAt(k editorKey) *editorPane      { return m.PaneAt(k.libKey()) }
func (m editorModel) tags(k editorKey) []*editorTab       { return m.Tags(k.libKey()) }
func (m editorModel) activeTab(k editorKey) *editorTab    { return m.ActiveTab(k.libKey()) }
func (m editorModel) dirty(k editorKey) int               { return m.Dirty(k.libKey()) }
func (m editorModel) remember(k editorKey)                { m.Remember(k.libKey()) }
func (m editorModel) tabsAt(path string) []*editorTab     { return m.TabsAt(path) }
func (m editorModel) tabsWithin(path string) []*editorTab { return m.TabsWithin(path) }

func (m editorModel) recall(path string, live []editorKey) (editorKey, bool) {
	keys := make([]lib.Key, len(live))
	for i, k := range live {
		keys[i] = k.libKey()
	}
	got, ok := m.Recall(path, keys)
	return editorKeyFromLib(got), ok
}

func (a *app) openEditorFile(path string) { a.lib.OpenEditorFile(path) }

func (a *app) openEditorFileIn(key editorKey, path string) *editorTab {
	return a.lib.OpenEditorFileIn(key.libKey(), path)
}

func (a *app) closeEditorFile(key editorKey, i int) {
	a.lib.CloseEditorFile(key.libKey(), i)
}

func (a *app) showEditorDiff(key editorKey, f *editorTab, line int) {
	a.lib.ShowEditorDiff(key.libKey(), f, line)
	a.diffState = a.lib.DiffState
}

func (a *app) saveEditorFile(f *editorTab) error { return a.lib.SaveEditorFile(f) }

func (a *app) saveActiveEditor() { a.lib.SaveActiveEditor() }

func (a *app) editorKeyAt(key paneKey) editorKey {
	return editorKeyFromLib(a.lib.EditorKeyAt(lib.PaneKey{Tab: key.Tab, Cell: key.Cell}))
}

func (a *app) editorPaneKeys(path string) []editorKey {
	keys := a.lib.EditorPaneKeys(path)
	out := make([]editorKey, len(keys))
	for i, k := range keys {
		out[i] = editorKeyFromLib(k)
	}
	return out
}

func (a *app) rememberedEditor(path string) (editorKey, bool) {
	k, ok := a.lib.RememberedEditor(path)
	return editorKeyFromLib(k), ok
}

func (a *app) fileEditorKey() (editorKey, bool) {
	k, ok := a.lib.FileEditorKey()
	return editorKeyFromLib(k), ok
}

func (a *app) activeEditorTab() *editorTab { return a.lib.ActiveEditorTab() }

func (a *app) editorTabIndex(key editorKey, f *editorTab) int {
	return a.lib.EditorTabIndex(key.libKey(), f)
}

func (a *app) askCloseEditorFile(key editorKey, i int) {
	a.lib.AskCloseEditorFile(key.libKey(), i)
}

func (a *app) askCloseOtherEditorFiles(key editorKey, f *editorTab) {
	a.lib.AskCloseOtherEditorFiles(key.libKey(), f)
}

func (a *app) askCloseEditorFilesToRight(key editorKey, f *editorTab) {
	a.lib.AskCloseEditorFilesToRight(key.libKey(), f)
}

func (a *app) askCloseAllEditorFiles(key editorKey) {
	a.lib.AskCloseAllEditorFiles(key.libKey())
}

func (a *app) recordEditorNavigation(key editorKey) {
	a.lib.RecordEditorNavigation(key.libKey())
}

func (a *app) editorBack()    { a.lib.EditorBack() }
func (a *app) editorForward() { a.lib.EditorForward() }

func (a *app) editorNavigationShortcuts() { a.lib.EditorNavigationShortcuts() }

func (a *app) revealDefinition(path string, pos lsp.Position, enc lsp.PositionEncoding) {
	a.lib.RevealDefinition(path, pos, enc)
}

func (a *app) openEditorSelection(path string, line, col, length int) {
	a.lib.OpenEditorSelection(path, line, col, length)
}

func (a *app) applyLanguageDiagnostics(path string, revision uint64, ds []lsp.Diagnostic) {
	a.lib.ApplyLanguageDiagnostics(path, revision, ds)
}

// liveEditors lists the editor panes the configured workspaces place.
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

func (a *app) liveEditorsLib() map[lib.Key]bool {
	out := map[lib.Key]bool{}
	for k, v := range a.liveEditors() {
		out[k.libKey()] = v
	}
	return out
}

func (a *app) syncEditors() { a.lib.SyncEditors() }

// Tree UI wrappers.
func (a *app) treeModeAt(key paneKey) *ui.Signal[int] {
	return a.lib.TreeModeAt(lib.PaneKey{Tab: key.Tab, Cell: key.Cell})
}

func (a *app) treePaneBody(key paneKey) {
	a.lib.TreePaneBody(lib.PaneKey{Tab: key.Tab, Cell: key.Cell})
}

func (a *app) editorBody(key paneKey) {
	a.lib.EditorBody(lib.PaneKey{Tab: key.Tab, Cell: key.Cell})
}

func (a *app) editorDiffLayer(key paneKey) {
	a.lib.EditorDiffLayer(lib.PaneKey{Tab: key.Tab, Cell: key.Cell})
}

func (a *app) editorReferencesLayer(key paneKey) {
	a.lib.EditorReferencesLayer(lib.PaneKey{Tab: key.Tab, Cell: key.Cell})
}

func (a *app) closeFileDialog() { a.lib.CloseFileDialog() }

func (a *app) activeTreeItems() []*tree.Node { return a.lib.ActiveTreeItems() }

// Git and watch wrappers.
func (a *app) refreshGitStatus() { a.lib.RefreshGitStatus() }

func (a *app) setGitStatus(root string, changes map[string]git.Change) {
	a.lib.SetGitStatus(root, changes)
}

func (a *app) changeAt(path string) git.Change { return a.lib.ChangeAt(path) }

func (a *app) onGitEvent(root string) { a.lib.OnGitEvent(root) }

func (a *app) watchGitStatus() { a.lib.WatchGitStatus(a.ActiveTab) }

func (a *app) syncWatches() { a.lib.SyncWatches() }

func (a *app) stopWatches() { a.lib.StopWatches() }

func (a *app) handleFileEvents(root string, events []mygo.FileEvent) {
	a.lib.HandleFileEvents(root, events)
}

func gitWatchIgnored(path string, isDir bool) bool { return lib.GitWatchIgnored(path, isDir) }

// References and LSP helper wrappers.
func buildReferences(root string, locs []lsp.Location, enc lsp.PositionEncoding) *lib.ReferenceResult {
	return lib.BuildReferences(root, locs, enc)
}

func buildReferencesWith(root string, locs []lsp.Location, enc lsp.PositionEncoding, readFile func(string) (string, bool)) *lib.ReferenceResult {
	return lib.BuildReferencesWith(root, locs, enc, readFile)
}

func buildReferencesAndImplementationsWith(root string, refs, impls []lsp.Location, enc lsp.PositionEncoding, readFile func(string) (string, bool)) *lib.ReferenceResult {
	return lib.BuildReferencesAndImplementationsWith(root, refs, impls, enc, readFile)
}

func (a *app) showReferences(key editorKey, source *editorTab, res *lib.ReferenceResult) {
	a.lib.ShowReferences(key.libKey(), source, res)
}

func (a *app) closeReferences() { a.lib.CloseReferences() }

func (a *app) beginReference() int { return a.lib.BeginReference() }

func editorCompletion(item lsp.CompletionItem) editor.Completion {
	return lib.EditorCompletion(item)
}

func editorSeverity(sev lsp.DiagnosticSeverity) editor.Severity { return lib.EditorSeverity(sev) }

func aliasLocations(root string, locs []lsp.Location) []lsp.Location {
	return lib.AliasLocations(root, locs)
}

// Tree state wrapper used by gt's tests and older helpers.
type appTreeState struct {
	mode        *ui.Signal[int]
	query       *ui.Signal[string]
	replacement *ui.Signal[string]
	matchCase   *ui.Signal[bool]
	search      *tree.SearchState
}

func (a *app) treeStateAt(key paneKey) appTreeState {
	st := a.lib.TreeStateAt(lib.PaneKey{Tab: key.Tab, Cell: key.Cell})
	return appTreeState{
		mode:        st.Mode,
		query:       st.Query,
		replacement: st.Replacement,
		matchCase:   st.MatchCase,
		search:      st.Search,
	}
}

func (a *app) runTreeSearch(st appTreeState) {
	a.lib.RunTreeSearch(lib.TreeState{
		Mode: st.mode, Query: st.query, Replacement: st.replacement,
		MatchCase: st.matchCase, Search: st.search,
	})
}
