package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/lsp"
)

// navigationApp is a workspace with a tree pane and one editor pane holding
// the files written for the test.
func navigationApp(t *testing.T, files map[string]string) (*app, *ui.Tester, string, editorKey) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{ID: "tree", Type: paneTree},
				{ID: "editor", Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	return a, tt, dir, editorKey{path: dir, cell: "editor"}
}

// waitEditorFile waits for an editor pane's file to load and returns it.
func waitEditorFile(t *testing.T, tt *ui.Tester, a *app, key editorKey, path string) *editorTab {
	t.Helper()
	for i := 0; i < 200; i++ {
		if f := a.editors.activeTab(key); f != nil && f.Path == path && f.loaded {
			return f
		}
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the editor did not load %s", path)
	return nil
}

// A jump to a definition, another file or a search match keeps the place
// the editor left; Ctrl+- goes back to it and Ctrl+Shift+- forward again.
func TestEditorNavigationBackAndForward(t *testing.T) {
	aText := "package x\n\nfunc a() {\n\tone()\n}\n"
	bText := "package x\n\nfunc b() {\n\ttwo()\n}\n"
	a, tt, dir, key := navigationApp(t, map[string]string{"a.go": aText, "b.go": bText})
	aPath, bPath := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")

	a.openEditorFile(aPath)
	tab := waitEditorFile(t, tt, a, key, aPath)
	// A selection inside a.go is the place to return to.
	at := strings.Index(aText, "one()")
	tab.State.Select(at, at+3)

	// Jumping to a definition in b.go keeps a.go's selection for going back.
	pos := lsp.Position{Line: 3, Character: 1}
	a.revealDefinition(bPath, pos, lsp.UTF8)
	bTab := waitEditorFile(t, tt, a, key, bPath)
	if got := bTab.State.Cursor(); got != strings.Index(bText, "two()") {
		t.Fatalf("definition cursor = %d, want %d", got, strings.Index(bText, "two()"))
	}

	// Back goes to a.go with the selection it had.
	tt.Key(ui.Ctrl, ui.KeyMinus)
	tt.Frame()
	if got := a.editors.activeTab(key); got == nil || got.Path != aPath {
		t.Fatalf("after back = %+v, want a.go", got)
	}
	if got := a.editors.activeTab(key).State.SelectedText(); got != "one" {
		t.Fatalf("after back selection = %q, want one", got)
	}

	// Forward returns to the definition in b.go.
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyMinus)
	tt.Frame()
	got := a.editors.activeTab(key)
	if got == nil || got.Path != bPath {
		t.Fatalf("after forward = %+v, want b.go", got)
	}
	if got := got.State.Cursor(); got != strings.Index(bText, "two()") {
		t.Fatalf("forward cursor = %d, want %d", got, strings.Index(bText, "two()"))
	}

	// A new jump after going back clears the places forward went to.
	tt.Key(ui.Ctrl, ui.KeyMinus)
	tt.Frame()
	a.openEditorSelection(filepath.Join(dir, "b.go"), 3, 1, 3)
	bTab = waitEditorFile(t, tt, a, key, bPath)
	if got := bTab.State.SelectedText(); got != "two" {
		t.Fatalf("search selection = %q, want two", got)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyMinus)
	tt.Frame()
	if got := a.editors.activeTab(key); got == nil || got.Path != bPath || got.Path != bTab.Path {
		t.Fatalf("a new jump left forward history: %+v", got)
	}
	if got := a.editors.activeTab(key).State.SelectedText(); got != "two" {
		t.Errorf("forward after a new jump went somewhere else: %q", got)
	}
}

// Opening a file from the tree is navigation too: back returns to the file
// that showed before it, at its cursor.
func TestEditorNavigationTracksOpenedFiles(t *testing.T) {
	aText := "package a\n\n// alpha\nalpha()\n"
	bText := "package b\n\nbeta()\n"
	a, tt, dir, key := navigationApp(t, map[string]string{"a.go": aText, "b.go": bText})
	aPath, bPath := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")

	a.openEditorFile(aPath)
	tab := waitEditorFile(t, tt, a, key, aPath)
	at := strings.Index(aText, "alpha()")
	tab.State.Select(at, at)

	a.openEditorFile(bPath)
	waitEditorFile(t, tt, a, key, bPath)

	tt.Key(ui.Ctrl, ui.KeyMinus)
	tt.Frame()
	got := a.editors.activeTab(key)
	if got == nil || got.Path != aPath {
		t.Fatalf("after back = %+v, want a.go", got)
	}
	if got.State.Cursor() != at {
		t.Errorf("after back cursor = %d, want %d", got.State.Cursor(), at)
	}
}

// Each editor pane keeps its own history: going back in the active pane
// leaves another pane where it was.
func TestEditorNavigationIsPerPane(t *testing.T) {
	oneText := "package one\n\none()\n"
	twoText := "package two\n\ntwo()\n"
	a := newTestApp()
	dir := t.TempDir()
	for name, body := range map[string]string{"one.go": oneText, "two.go": twoText} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{ID: "tree", Type: paneTree},
				{ID: "left", Type: paneEditor},
				{ID: "right", Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	left := editorKey{path: dir, cell: "left"}
	right := editorKey{path: dir, cell: "right"}
	one, two := filepath.Join(dir, "one.go"), filepath.Join(dir, "two.go")

	a.editors.remember(left)
	a.openEditorFile(one)
	oneTab := waitEditorFile(t, tt, a, left, one)
	oneTab.State.Select(0, 0)
	a.openEditorFile(two)
	waitEditorFile(t, tt, a, left, two)

	// The right pane has its own history: one.go, then back to a position.
	a.editors.remember(right)
	a.openEditorFile(one)
	rightOne := waitEditorFile(t, tt, a, right, one)
	at := strings.Index(oneText, "one()")
	rightOne.State.Select(at, at)

	// Back in the left pane leaves the right pane alone.
	a.editors.remember(left)
	tt.Key(ui.Ctrl, ui.KeyMinus)
	tt.Frame()
	if got := a.editors.activeTab(left); got == nil || got.Path != one {
		t.Fatalf("left pane after back = %+v, want one.go", got)
	}
	if got := a.editors.activeTab(right); got == nil || got.Path != one {
		t.Fatalf("right pane moved: %+v", got)
	}
	if got := a.editors.activeTab(right).State.Cursor(); got != at {
		t.Errorf("right pane cursor moved to %d, want %d", got, at)
	}
}
