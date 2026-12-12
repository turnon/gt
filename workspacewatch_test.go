package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// watchApp makes an app showing dir's tree beside an editor, as the watch
// tests refresh it.
func watchApp(t *testing.T, dir string) (*app, *ui.Tester) {
	t.Helper()
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Tabs: []string{dir},
		Workspaces: []workspace{{
			Path: dir,
			Layout: &layoutNode{Layout: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	return a, tt
}

// waitFrames frames until done, or the wait runs out.
func waitFrames(t *testing.T, tt *ui.Tester, done func() bool) bool {
	t.Helper()
	for i := 0; i < 200 && !done(); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	return done()
}

// A watch's batch lists the folder again: the files that came show in the
// tree and those gone drop out.
func TestWatchRefreshesTreeEntries(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "keep.go"), "package keep\n")
	a, tt := watchApp(t, dir)
	if !waitFrames(t, tt, func() bool { return tt.HasText("keep.go") }) {
		t.Fatalf("the tree did not show the file: %q", tt.Texts())
	}

	write(t, filepath.Join(dir, "new.go"), "package new\n")
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileCreate, Path: "new.go"}})
	if !waitFrames(t, tt, func() bool { return tt.HasText("new.go") }) {
		t.Fatalf("the tree did not show the new file: %q", tt.Texts())
	}

	if err := os.Remove(filepath.Join(dir, "new.go")); err != nil {
		t.Fatal(err)
	}
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileRemove, Path: "new.go"}})
	if !waitFrames(t, tt, func() bool { return !tt.HasText("new.go") }) {
		t.Errorf("the tree kept the removed file: %q", tt.Texts())
	}
}

// The marks of a new file follow the watch's batch, as git sees it.
func TestWatchMarksNewFile(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	write(t, filepath.Join(dir, "keep.go"), "package keep\n")
	git("add", "-A")
	git("commit", "-qm", "one")
	a, tt := watchApp(t, dir)
	if !waitFrames(t, tt, func() bool { return tt.HasText("keep.go") }) {
		t.Fatalf("the tree did not show the file: %q", tt.Texts())
	}

	write(t, filepath.Join(dir, "new.go"), "package new\n")
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileCreate, Path: "new.go"}})
	path := filepath.Join(dir, "new.go")
	if !waitFrames(t, tt, func() bool { return a.gitStatus.Peek()[path] == changeUntracked }) {
		t.Errorf("the new file = %v, want %v: %v", a.gitStatus.Peek()[path], changeUntracked, a.gitStatus.Peek())
	}
}

// A file written while it is open reads again into its editor, which keeps
// what the user typed when the buffer is modified.
func TestWatchReloadsEditorContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "one.go")
	write(t, path, "package one\n")
	a, tt := watchApp(t, dir)
	a.openEditorFile(path)
	waitForAccessText(t, tt, "package one")
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}

	write(t, path, "package two\n")
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileWrite, Path: "one.go"}})
	if !waitFrames(t, tt, func() bool { return tab.State.Buffer.String() == "package two\n" }) {
		t.Fatalf("the editor did not read the file again: %q", tab.State.Buffer.String())
	}
	if tab.State.Buffer.Modified() {
		t.Error("a reloaded file is marked modified")
	}

	// Unsaved changes stay: the user's text is what goes next time.
	tab.State.Buffer.Set("package mine\n")
	write(t, path, "package three\n")
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileWrite, Path: "one.go"}})
	for i := 0; i < 50; i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if got := tab.State.Buffer.String(); got != "package mine\n" {
		t.Errorf("the reload took unsaved changes away: %q", got)
	}
}

// A file the watch saw go marks its open editor as deleted, and comes back
// as it appears again.
func TestWatchMarksDeletedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "one.go")
	write(t, path, "package one\n")
	a, tt := watchApp(t, dir)
	a.openEditorFile(path)
	waitForAccessText(t, tt, "package one")
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileRemove, Path: "one.go"}})
	if !tab.Deleted.Peek() {
		t.Fatal("the deleted file is not marked")
	}
	if tab.State.Theme == nil || tab.State.Theme.LineNumber != s.Palette.Danger {
		t.Errorf("the gutter is not marked red: %+v", tab.State.Theme)
	}

	write(t, path, "package back\n")
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileCreate, Path: "one.go"}})
	if !waitFrames(t, tt, func() bool { return !tab.Deleted.Peek() && tab.State.Buffer.String() == "package back\n" }) {
		t.Fatalf("the file did not come back: deleted=%v text=%q", tab.Deleted.Peek(), tab.State.Buffer.String())
	}
	if tab.State.Theme != nil {
		t.Errorf("the gutter is still marked: %+v", tab.State.Theme)
	}
}

// A folder that goes away marks the files open under it deleted too.
func TestWatchMarksFilesUnderRemovedFolder(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "docs")
	write(t, filepath.Join(sub, "one.md"), "# one\n")
	a, tt := watchApp(t, dir)
	a.openEditorFile(filepath.Join(sub, "one.md"))
	waitForAccessText(t, tt, "# one")
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}

	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileRemove, Path: "docs", IsDir: true}})
	if !tab.Deleted.Peek() {
		t.Error("the file under the removed folder is not marked")
	}
}

// A rename takes the old file away: its open editor is marked deleted, and
// the tree lists the folder again with the new name.
func TestWatchRefreshesRenamedFile(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.go")
	write(t, old, "package old\n")
	a, tt := watchApp(t, dir)
	a.openEditorFile(old)
	waitForAccessText(t, tt, "package old")
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}

	if err := os.Rename(old, filepath.Join(dir, "new.go")); err != nil {
		t.Fatal(err)
	}
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileRename, Path: "new.go", OldPath: "old.go"}})
	// The editor tag keeps the old name, as the tab shows what it had; the
	// tree is the listing to ask.
	hasKid := func(name string) bool {
		for _, n := range a.workspaceRoots.Peek()[0].kids.Peek() {
			if n.Name == name {
				return true
			}
		}
		return false
	}
	if !waitFrames(t, tt, func() bool { return hasKid("new.go") && !hasKid("old.go") }) {
		t.Fatalf("the tree did not follow the rename: %q", tt.Texts())
	}
	if !tab.Deleted.Peek() {
		t.Error("the file at the old path is not marked deleted")
	}
}

// The watch leaves out what the tree hides, and node_modules.
func TestWatchIgnored(t *testing.T) {
	for _, c := range []struct {
		path  string
		isDir bool
		want  bool
	}{
		{".git", true, true},
		{".env", false, true},
		{"src/.cache", true, true},
		{"node_modules", true, true},
		{"node_modules/foo", false, false},
		{"src", true, false},
		{"main.go", false, false},
	} {
		if got := watchIgnored(c.path, c.isDir); got != c.want {
			t.Errorf("watchIgnored(%q, %v) = %v, want %v", c.path, c.isDir, got, c.want)
		}
	}
}
