package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestClosePaneWarnsOfUnsavedFiles checks that the confirmation says what the
// files of a closed editor pane cost, as closing it discards them.
func TestClosePaneWarnsOfUnsavedFiles(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	path := filepath.Join(dir, "one.go")
	if err := os.WriteFile(path, []byte("package one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})
	tabID := a.Tabs.Peek()[0].ID
	cell := editorPanes(a.workspaceLayout(dir))[0].ID
	key := editorKey{path: dir, cell: cell}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.editors.remember(key)
	a.openEditorFile(path)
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

	a.ClosePendingPane()
	tt.Frame()
	if p := a.editors.pane(key); p != nil {
		t.Errorf("the pane the confirmation closed still holds %d tags", len(p.Tabs.Peek()))
	}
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
