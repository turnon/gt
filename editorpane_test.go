package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestEditorPaneHasHeaderViewsFilesColumnAndEditor(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setWorkspaces([]workspace{{ID: dir}})

	tt := ui.NewTester(a.view, 980, 760)
	if !waitFrames(t, tt, func() bool { return tt.HasText("main.go") }) {
		t.Fatalf("the editor's file tree did not show main.go: %q", tt.Texts())
	}

	// The header has the three view tags in a row by default.
	labels := []string{"File system tree", "File list", "Search and replace"}
	at := make([]ui.Rect, len(labels))
	for i, label := range labels {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("editor header missing %q: %q", label, tt.Texts())
		}
		at[i] = r
	}
	for i := 1; i < len(at); i++ {
		if at[i].X <= at[i-1].X {
			t.Errorf("editor header tags are not left to right: %v", at)
		}
		if at[i].Y != at[0].Y {
			t.Errorf("editor header tags do not share a row: %v", at)
		}
	}
	file, ok := tt.Find("main.go")
	if !ok {
		t.Fatalf("no file row in the files column: %q", tt.Texts())
	}
	editorPrompt, ok := tt.Find("Select a file in the tree.")
	if !ok {
		t.Fatalf("no editor column: %q", tt.Texts())
	}
	if at[0].Y >= file.Y || at[0].Y >= editorPrompt.Y {
		t.Errorf("view tags are not in the header: tags %v, file %v, editor %v", at[0], file, editorPrompt)
	}
	if !(file.X < editorPrompt.X) {
		t.Errorf("columns are not files, editor left to right: files %v, editor %v", file, editorPrompt)
	}
	if _, ok := tt.AccessByRole(ui.RoleTab, "Open main.go"); ok {
		t.Fatalf("a file tag exists before a file opens: %q", tt.Texts())
	}

	// Choosing a header tag shows its view in the first column.
	if err := tt.Click("File list"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Search files") || tt.HasText("main.go") {
		t.Fatalf("the file list view did not replace the tree: %q", tt.Texts())
	}
	if err := tt.Focus("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Type("main")
	if !waitFrames(t, tt, func() bool { return tt.HasText("main.go") }) {
		t.Fatalf("the file list did not find main.go: %q", tt.Texts())
	}
	if err := tt.Click("Search and replace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Replace all") {
		t.Fatalf("the content search view is missing: %q", tt.Texts())
	}
	if err := tt.Click("File system tree"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !waitFrames(t, tt, func() bool { return tt.HasText("main.go") }) {
		t.Fatalf("the file tree did not come back: %q", tt.Texts())
	}

	// Opening a file adds its tag to the header, starting at column 2.
	if err := tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !waitFrames(t, tt, func() bool {
		_, ok := tt.AccessByRole(ui.RoleTab, "Open main.go")
		return ok
	}) {
		t.Fatalf("opening main.go added no header tag: %q", tt.Texts())
	}
	files, ok := tt.AccessByRole(ui.RoleGroup, "Files")
	if !ok {
		t.Fatalf("no files column in %q", tt.Texts())
	}
	fileTag, _ := tt.AccessByRole(ui.RoleTab, "Open main.go")
	dividerAt := files.Bounds.X + files.Bounds.W
	if d := fileTag.Bounds.X - (dividerAt + 1); d < -2 || d > 2 {
		t.Errorf("file tag starts at %v, not just right of the divider at %v", fileTag.Bounds.X, dividerAt)
	}
	if fileTag.Bounds.Y >= files.Bounds.Y {
		t.Errorf("file tag %v is not in the header above the columns at %v", fileTag.Bounds, files.Bounds)
	}

	// Dragging the divider widens the files column, and the header space
	// after the three view tags follows it reactively.
	beforeTags := make([]ui.Rect, len(labels))
	for i, label := range labels {
		beforeTags[i], _ = tt.Find(label)
	}
	divider, ok := tt.AccessByRole(ui.RoleSplitter, "Divider")
	if !ok {
		t.Fatalf("no divider in %q", tt.Texts())
	}
	from := divider.Bounds.Center()
	tt.Drag(from, ui.Point{X: from.X + 70, Y: from.Y})
	tt.Frame()
	resized, ok := tt.AccessByRole(ui.RoleGroup, "Files")
	if !ok {
		t.Fatalf("no files column after dragging: %q", tt.Texts())
	}
	if resized.Bounds.W <= files.Bounds.W {
		t.Errorf("dragging did not widen the files column: before %v, after %v", files.Bounds, resized.Bounds)
	}
	waitFrames(t, tt, func() bool {
		tag, ok := tt.AccessByRole(ui.RoleTab, "Open main.go")
		if !ok {
			return false
		}
		want := resized.Bounds.X + resized.Bounds.W + 1
		return tag.Bounds.X >= want-2 && tag.Bounds.X <= want+2
	})
	movedTag, _ := tt.AccessByRole(ui.RoleTab, "Open main.go")
	wantX := resized.Bounds.X + resized.Bounds.W + 1
	if d := movedTag.Bounds.X - wantX; d < -2 || d > 2 {
		t.Errorf("after dragging, file tag starts at %v, not just right of the divider at %v", movedTag.Bounds.X, wantX)
	}
	for i, label := range labels {
		after, _ := tt.Find(label)
		if after.X != beforeTags[i].X || after.W != beforeTags[i].W {
			t.Errorf("view tag %q moved or resized: before %v, after %v", label, beforeTags[i], after)
		}
	}
}

func TestEditorPaneFilesColumnWidthIsSavedAndRestored(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneEditor},
				{Type: paneConversation},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	files, ok := tt.AccessByRole(ui.RoleGroup, "Files")
	if !ok {
		t.Fatalf("no files column in %q", tt.Texts())
	}
	divider, ok := tt.AccessByRole(ui.RoleSplitter, "Divider")
	if !ok {
		t.Fatalf("no divider in %q", tt.Texts())
	}
	from := divider.Bounds.Center()
	tt.Drag(from, ui.Point{X: from.X + 70, Y: from.Y})
	tt.Frame()
	resized, _ := tt.AccessByRole(ui.RoleGroup, "Files")
	if resized.Bounds.W <= files.Bounds.W {
		t.Fatalf("dragging did not widen the files column: before %v, after %v", files.Bounds, resized.Bounds)
	}

	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	b := newTestApp()
	b.setConfig(cfg)
	tt2 := ui.NewTester(b.view, 980, 760)
	tt2.Frame()
	restored, ok := tt2.AccessByRole(ui.RoleGroup, "Files")
	if !ok {
		t.Fatalf("restored app has no files column: %q", tt2.Texts())
	}
	if d := restored.Bounds.W - resized.Bounds.W; d < -2 || d > 2 {
		t.Errorf("restored files column width = %v, want %v", restored.Bounds.W, resized.Bounds.W)
	}
}
