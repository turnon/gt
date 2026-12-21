package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// editorLayout is a workspace holding a tree pane and two editor panes, with
// the files written for the test.
func editorLayout(t *testing.T) (*app, string, []string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	for _, name := range []string{"one.go", "two.go"} {
		body := "package " + strings.TrimSuffix(name, ".go") + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
				{Type: paneEditor},
			}},
		}},
	})
	var cells []string
	for _, node := range editorPanes(a.workspaceLayout(dir)) {
		cells = append(cells, node.ID)
	}
	return a, dir, cells
}

// leafIDs lists the panes of a layout, by id and type.
func leafIDs(n layoutNode) map[string]string {
	out := map[string]string{}
	var walk func(layoutNode)
	walk = func(n layoutNode) {
		if n.IsLeaf() {
			out[n.ID] = n.Type
			return
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(n)
	return out
}

// TestClosedEditorPaneLeavesNothing is the leak closing a pane used to have:
// its files stayed in the model, where the file watch kept reading them again
// for a pane nothing showed.
func TestClosedEditorPaneLeavesNothing(t *testing.T) {
	a, dir, cells := editorLayout(t)
	key := editorKey{path: dir, cell: cells[0]}
	path := filepath.Join(dir, "one.go")

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.editors.remember(key)
	a.openEditorFile(path)
	if got := len(a.editors.tags(key)); got != 1 {
		t.Fatalf("the pane has %d tags, want 1", got)
	}

	a.ClosePane(paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: key.cell}, dir)
	tt.Frame()

	if p := a.editors.pane(key); p != nil {
		t.Errorf("the closed pane still holds %d tags", len(p.Tabs.Peek()))
	}
	if got := len(a.editors.tabsAt(path)); got != 0 {
		t.Errorf("the watch still sees %d tabs of the closed pane", got)
	}
	if got, ok := a.editors.last[dir]; ok && got == key.cell {
		t.Errorf("the workspace still remembers the closed pane %q", got)
	}
	if a.liveEditors()[key] {
		t.Error("the closed pane counts as live")
	}
}

// TestReopenedEditorPaneStartsEmpty guards the id the layout gives the next
// pane: UUID7 ids are not reused, and a new pane never inherits the state of
// a closed one.
func TestReopenedEditorPaneStartsEmpty(t *testing.T) {
	a, dir, cells := editorLayout(t)
	closed := editorKey{path: dir, cell: cells[0]}
	tabID := a.Tabs.Peek()[0].ID

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.editors.remember(closed)
	a.openEditorFile(filepath.Join(dir, "one.go"))
	waitForAccessText(t, tt, "package one")

	a.ClosePane(paneKey{Tab: tabID, Cell: closed.cell}, dir)
	tt.Frame()
	panes := leafIDs(a.workspaceLayout(dir))
	remaining := ""
	for id := range panes {
		remaining = id
		break
	}
	if remaining == "" {
		t.Fatal("no pane left to split")
	}
	a.SplitPane(paneKey{Tab: tabID, Cell: remaining}, splitRight)
	tt.Frame()

	panes = leafIDs(a.workspaceLayout(dir))
	fresh := ""
	for id, kind := range panes {
		if kind == paneNew {
			fresh = id
		}
	}
	if fresh == "" {
		t.Fatalf("the split made no pane to choose a kind for: %v", panes)
	}
	if fresh == closed.cell {
		t.Fatalf("the layout reused the closed pane's id %q", fresh)
	}

	a.ChoosePaneType(paneKey{Tab: tabID, Cell: fresh}, paneEditor)
	tt.Frame()

	key := editorKey{path: dir, cell: fresh}
	if got := len(a.editors.tags(key)); got != 0 {
		t.Errorf("the new pane %q came back with %d tags of the closed pane", fresh, got)
	}
	for _, text := range tt.Texts() {
		if strings.Contains(text, "Open one.go") {
			t.Fatalf("the new pane shows the closed pane's tag: %q", tt.Texts())
		}
	}
}

// TestClosePaneWarnsOfUnsavedFiles checks that the confirmation says what the
// files of a closed editor pane cost, as closing it discards them.
func TestClosePaneWarnsOfUnsavedFiles(t *testing.T) {
	a, dir, cells := editorLayout(t)
	key := editorKey{path: dir, cell: cells[0]}
	tabID := a.Tabs.Peek()[0].ID

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.editors.remember(key)
	a.openEditorFile(filepath.Join(dir, "one.go"))
	tab := a.editors.activeTab(key)
	if tab == nil {
		t.Fatal("the file did not open in its pane")
	}

	a.AskClosePane(paneKey{Tab: tabID, Cell: key.cell}, paneEditor)
	if got := a.ClosePaneMessage.Peek(); strings.Contains(got, "unsaved") {
		t.Errorf("a saved file is reported as unsaved: %q", got)
	}

	tab.State.Buffer.Set("package changed\n")
	a.AskClosePane(paneKey{Tab: tabID, Cell: key.cell}, paneEditor)
	if got := a.ClosePaneMessage.Peek(); !strings.Contains(got, "unsaved changes, which are lost") {
		t.Errorf("the confirmation does not say the unsaved file is lost: %q", got)
	}

	// Confirming it closes the pane and the file with it.
	a.ClosePendingPane()
	tt.Frame()
	if p := a.editors.pane(key); p != nil {
		t.Errorf("the pane the confirmation closed still holds %d tags", len(p.Tabs.Peek()))
	}
}

// TestRemovedWorkspaceForgetsEditors checks that a workspace taken out of the
// configuration takes its editor panes' files with it.
func TestRemovedWorkspaceForgetsEditors(t *testing.T) {
	a, dir, cells := editorLayout(t)
	key := editorKey{path: dir, cell: cells[0]}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.editors.remember(key)
	a.openEditorFile(filepath.Join(dir, "one.go"))
	if got := len(a.editors.tags(key)); got != 1 {
		t.Fatalf("the pane has %d tags, want 1", got)
	}

	other := t.TempDir()
	a.setConfig(workspaceConfig{Active: []string{other}, Workspaces: []workspace{{ID: other}}})
	if p := a.editors.pane(key); p != nil {
		t.Errorf("a removed workspace left its editor pane with %d tags", len(p.Tabs.Peek()))
	}
	if got := a.editors.last[dir]; got != "" {
		t.Errorf("a removed workspace is still remembered: %q", got)
	}
}

// TestFileDoesNotOpenInAnotherWorkspace guards that a file selected in a
// workspace with no editor pane stays out of the editors of other workspaces.
func TestFileDoesNotOpenInAnotherWorkspace(t *testing.T) {
	a, dir, cells := editorLayout(t)
	key := editorKey{path: dir, cell: cells[0]}
	other := t.TempDir()
	path := filepath.Join(other, "main.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{other, dir},
		Workspaces: []workspace{
			{ID: other, Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneConversation},
			}}},
			{ID: dir, Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
				{Type: paneEditor},
			}}},
		},
	})
	a.ActiveTab.Set(0)

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(path)
	for _, node := range editorPanes(a.workspaceLayout(dir)) {
		if got := len(a.editors.tags(editorKey{path: dir, cell: node.ID})); got != 0 {
			t.Errorf("the file opened in another workspace's editor pane: %d tags", got)
		}
	}
	if a.editors.pane(key) != nil {
		t.Error("another workspace's editor pane was created")
	}
	if _, ok := a.fileEditorKey(); ok {
		t.Error("the active workspace without an editor chose an editor pane")
	}
}

// TestClosedTabKeepsEditorFiles guards the other side of the reaper: editors
// follow their workspace, not the tab showing it, so closing a tab loses none
// of them.
func TestClosedTabKeepsEditorFiles(t *testing.T) {
	a, dir, cells := editorLayout(t)
	key := editorKey{path: dir, cell: cells[0]}
	tabID := a.Tabs.Peek()[0].ID

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.editors.remember(key)
	a.openEditorFile(filepath.Join(dir, "one.go"))
	if got := len(a.editors.tags(key)); got != 1 {
		t.Fatalf("the pane has %d tags, want 1", got)
	}

	a.AskCloseTab(tabID)
	a.ClosePendingTab()
	tt.Frame()

	if got := len(a.editors.tags(key)); got != 1 {
		t.Errorf("closing the tab lost the workspace's files: %d tags left", got)
	}
	if !a.liveEditors()[key] {
		t.Error("the workspace's editor pane no longer counts as live")
	}
}
