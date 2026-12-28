package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Activating an editor tag opens its folders in the tree, selects its row,
// and scrolls it into view.
func TestEditorTagRevealsFileInTree(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		name := filepath.Join(dir, fmt.Sprintf("f%02d.txt", i))
		if err := os.WriteFile(name, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	one := filepath.Join(dir, "f00.txt")
	two := filepath.Join(dir, "a", "b", "deep.txt")
	if err := os.WriteFile(two, []byte("deep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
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
	tt := ui.NewTester(a.view, 980, 420)
	for i := 0; i < 200 && !tt.HasText("f00.txt"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	a.openEditorFile(one)
	a.openEditorFile(two)
	waitForAccessText(t, tt, "deep")
	// Collapse the folders and scroll the tree away.
	a.filesExpanded.Delete(filepath.Join(dir, "a"))
	a.filesExpanded.Delete(filepath.Join(dir, "a", "b"))
	tree, ok := tt.AccessByRole(ui.RoleTree, "Workspaces")
	if !ok {
		t.Fatal("no tree")
	}
	tt.Scroll(tree.Bounds.Center(), 0, -600)
	tt.Frame()
	// Click the tag of deep.txt: the folders open and the row comes into view.
	if err := tt.Click("Open deep.txt"); err != nil {
		t.Fatal(err)
	}
	if !waitFrames(t, tt, func() bool { return tt.HasText("deep.txt") }) {
		t.Fatalf("deep.txt did not show: %q", tt.Texts())
	}
	for i := 0; i < 200; i++ {
		if r, ok := tt.Find("deep.txt"); ok && r.Y >= 0 && r.Y+r.H <= 420 && r.H > 0 {
			break
		}
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if got := a.fileSel.Peek(); got != two {
		t.Errorf("selection = %q, want %q", got, two)
	}
	if !a.filesExpanded.PeekHas(filepath.Join(dir, "a")) || !a.filesExpanded.PeekHas(filepath.Join(dir, "a", "b")) {
		t.Error("folders above the file are not open")
	}
	if r, ok := tt.Find("deep.txt"); !ok || r.Y < 0 || r.Y+r.H > 420+1 {
		t.Fatalf("deep.txt not in view: %v, %v", r, ok)
	}
}

// A symlinked folder and the files in it reveal through the link's path,
// even when the editor opened the canonical target path.
func TestEditorTagRevealsSymlinkedFileInTree(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real", "project")
	if err := os.MkdirAll(filepath.Join(real, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(real, "src", "Main.java")
	if err := os.WriteFile(file, []byte("class Main {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(real, filepath.Join(dir, "project")); err != nil {
		t.Skip("symlinks need privileges on Windows")
	}
	t.Setenv("HOME", t.TempDir())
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
	tt := ui.NewTester(a.view, 980, 520)
	for i := 0; i < 200 && !tt.HasText("project"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	// Open the canonical target path and activate its tag.
	a.openEditorFile(file)
	waitForAccessText(t, tt, "class Main")
	if err := tt.Click("Open Main.java"); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "project", "src", "Main.java")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && a.fileSel.Peek() != want {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if got := a.fileSel.Peek(); got != want {
		t.Fatalf("selection = %q, want %q", got, want)
	}
	if !waitFrames(t, tt, func() bool { return tt.HasText("Main.java") }) {
		t.Fatalf("Main.java did not show: %q", tt.Texts())
	}
}

// With two tree panes in one workspace, editor tags reveal in the tree the
// user touched last.
func TestEditorTagRevealsInLastTouchedTree(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	dir := t.TempDir()
	for i := 0; i < 60; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%02d.txt", i)), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{ID: "tree1", Type: paneTree},
				{ID: "tree2", Type: paneTree},
				{ID: "editor", Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(a.view, 1200, 420)
	for i := 0; i < 200 && !tt.HasText("f00.txt"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	a.openEditorFile(filepath.Join(dir, "f00.txt"))
	a.openEditorFile(filepath.Join(dir, "f59.txt"))
	waitForAccessText(t, tt, "x")
	trees := 0
	var bounds []ui.Rect
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleTree && node.Name == "Workspaces" {
			trees++
			bounds = append(bounds, node.Bounds)
		}
	}
	if trees != 2 {
		t.Fatalf("trees = %d", trees)
	}
	// Touch the second tree, then reveal f00 by activating its tag.
	tt.MoveTo(bounds[1].Center())
	tt.Frame()
	if err := tt.Click("Open f00.txt"); err != nil {
		t.Fatal(err)
	}
	if !waitFrames(t, tt, func() bool { return a.fileSel.Peek() == filepath.Join(dir, "f00.txt") }) {
		t.Fatal("f00 not selected")
	}
	// Its row is in view in the touched tree.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		r, ok := tt.Find("f00.txt")
		if ok && r.X >= bounds[1].X && r.X < bounds[1].X+bounds[1].W && r.Y >= 0 && r.Y+r.H <= 420 {
			return
		}
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	r, ok := tt.Find("f00.txt")
	t.Fatalf("f00 not in touched tree view: %v, %v, tree %v", r, ok, bounds[1])
}

// A symlink to a file reveals the link's row in the tree when the editor
// opened the canonical file.
func TestEditorTagRevealsSymlinkToFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	base := t.TempDir()
	target := filepath.Join(base, "real", "Target.go")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("package target\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "linked.go")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks need privileges on Windows")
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
	tt := ui.NewTester(a.view, 980, 520)
	for i := 0; i < 200 && !tt.HasText("linked.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	a.openEditorFile(target)
	waitForAccessText(t, tt, "package target")
	if err := tt.Click("Open Target.go"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && a.fileSel.Peek() != link {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if got := a.fileSel.Peek(); got != link {
		t.Fatalf("selection = %q, want %q", got, link)
	}
}
