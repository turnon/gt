package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/turnon/gt/git"

	"github.com/turnon/gt/search"
	"github.com/turnon/gt/tree"
)

// watchApp makes an app showing dir's tree beside an editor, as the watch
// tests refresh it.
func watchApp(t *testing.T, dir string) (*app, *ui.Tester) {
	t.Helper()
	a := newTestApp()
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
	runGit := gitRepo(t, dir)
	write(t, filepath.Join(dir, "keep.go"), "package keep\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")
	a, tt := watchApp(t, dir)
	if !waitFrames(t, tt, func() bool { return tt.HasText("keep.go") }) {
		t.Fatalf("the tree did not show the file: %q", tt.Texts())
	}

	write(t, filepath.Join(dir, "new.go"), "package new\n")
	a.handleFileEvents(dir, []mygo.FileEvent{{Op: mygo.FileCreate, Path: "new.go"}})
	path := filepath.Join(dir, "new.go")
	if !waitFrames(t, tt, func() bool { return a.gitStatus.Peek()[path] == tree.Untracked }) {
		t.Errorf("the new file = %v, want %v: %v", a.gitStatus.Peek()[path], tree.Untracked, a.gitStatus.Peek())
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
		for _, n := range a.workspaceRoots.Peek()[0].Children() {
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
		if got := search.Ignored(c.path, c.isDir); got != c.want {
			t.Errorf("search.Ignored(%q, %v) = %v, want %v", c.path, c.isDir, got, c.want)
		}
	}
}

// The watches gt starts itself are what refresh the marks a write changes,
// and what a commit moves: the repository's watch sees HEAD move, where no
// file of the work tree changed, and the editors' gutter stops marking the
// changes the commit took.
func TestWatchesFollowWriteAndCommit(t *testing.T) {
	dir := t.TempDir()
	runGit := gitRepo(t, dir)
	path := filepath.Join(dir, "one.txt")
	write(t, path, "one\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")
	a, tt := watchApp(t, dir)
	a.syncWatches()
	defer a.stopWatches()
	skipWithoutFileWatch(t, a, tt, dir)

	write(t, path, "two\n")
	if !waitWatches(t, tt, func() bool { return a.changeAt(path) == git.Modified }) {
		t.Fatalf("the write did not reach the tree's marks: %v", a.gitStatus.Peek())
	}
	tab := openWatchedEditor(t, a, tt, path, "one\n")
	waitGitWatch(t, a, tt, runGit, dir)
	if !tab.State.Run(editor.NextHunk) {
		t.Fatal("the dirty file shows no change to go to")
	}
	if !waitWatches(t, tt, func() bool { return tab.State.Buffer.String() == "two\n" }) {
		t.Fatalf("the write did not reach the editor: %q", tab.State.Buffer.String())
	}
	runGit("add", "-A")
	runGit("commit", "-qm", "two")
	if !waitWatches(t, tt, func() bool { return a.changeAt(path) == git.Clean }) {
		t.Fatalf("the commit did not clear the tree's marks: %v", a.gitStatus.Peek())
	}
	if !waitWatches(t, tt, func() bool {
		base := tab.State.DiffBase
		return base != nil && base.String() == "two\n"
	}) {
		t.Fatalf("the commit did not clear the gutter's marks: %v", tab.State.DiffBase)
	}
	if tab.State.Run(editor.NextHunk) {
		t.Error("the commit left the gutter's marks")
	}
	if got := tab.State.Buffer.String(); got != "two\n" {
		t.Errorf("the commit changed the open text: %q", got)
	}
}

// A folder reached through a symlink is watched too: changes in its target
// arrive under the path through the link, which is how the tree and an editor
// opened on it know the file.
func TestWatchesFollowSymlinkedFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(target, "one.go")
	write(t, targetFile, "package one\n")

	a, tt := watchApp(t, dir)
	a.syncWatches()
	defer a.stopWatches()
	skipWithoutFileWatch(t, a, tt, dir)
	links := a.watches[dir].links
	if !waitWatches(t, tt, func() bool { return len(links.activeAliases()) == 1 }) {
		t.Fatal("the symlinked folder was not watched")
	}
	path := filepath.Join(dir, "link", "one.go")
	a.openEditorFile(path)
	if !waitWatches(t, tt, func() bool {
		tab := a.activeEditorTab()
		return tab != nil && tab.State.Buffer.String() == "package one\n"
	}) {
		t.Fatal("the file through the link did not open in an editor")
	}
	tab := a.activeEditorTab()

	write(t, targetFile, "package two\n")
	if !waitWatches(t, tt, func() bool { return tab.State.Buffer.String() == "package two\n" }) {
		t.Fatalf("the change in the symlink target did not reach the editor: %q", tab.State.Buffer.String())
	}
}

// A symlink made after the watch starts is followed too.
func TestWatchesFollowNewSymlinkedFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(target, "one.go")
	write(t, targetFile, "package one\n")

	a, tt := watchApp(t, dir)
	a.syncWatches()
	defer a.stopWatches()
	skipWithoutFileWatch(t, a, tt, dir)
	links := a.watches[dir].links
	if err := os.Symlink(target, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if !waitWatches(t, tt, func() bool { return len(links.activeAliases()) == 1 }) {
		t.Fatal("the new symlinked folder was not watched")
	}
	path := filepath.Join(dir, "link", "one.go")
	a.openEditorFile(path)
	if !waitWatches(t, tt, func() bool {
		tab := a.activeEditorTab()
		return tab != nil && tab.State.Buffer.String() == "package one\n"
	}) {
		t.Fatal("the file through the link did not open in an editor")
	}
	tab := a.activeEditorTab()

	write(t, targetFile, "package two\n")
	if !waitWatches(t, tt, func() bool { return tab.State.Buffer.String() == "package two\n" }) {
		t.Fatalf("the change in the new symlink target did not reach the editor: %q", tab.State.Buffer.String())
	}
}

// A linked worktree keeps its refs outside its own git dir: the repository's
// watch follows them there too, or a commit leaves the marks it took.
func TestWatchesFollowCommitInLinkedWorktree(t *testing.T) {
	dir := t.TempDir()
	runGit := gitRepo(t, dir)
	write(t, filepath.Join(dir, "one.txt"), "one\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")
	tree := filepath.Join(t.TempDir(), "tree")
	runGit("worktree", "add", "-q", tree)
	path := filepath.Join(tree, "one.txt")
	write(t, path, "two\n")

	a, tt := watchApp(t, tree)
	a.syncWatches()
	defer a.stopWatches()
	skipWithoutFileWatch(t, a, tt, tree)
	tab := openWatchedEditor(t, a, tt, path, "one\n")
	gitTree := gitIn(t, tree)
	waitGitWatch(t, a, tt, gitTree, tree)
	if !tab.State.Run(editor.NextHunk) {
		t.Fatal("the dirty file shows no change to go to")
	}
	gitTree("add", "-A")
	gitTree("commit", "-qm", "two")
	if !waitWatches(t, tt, func() bool { return a.changeAt(path) == git.Clean }) {
		t.Fatalf("the commit did not clear the tree's marks: %v", a.gitStatus.Peek())
	}
	if !waitWatches(t, tt, func() bool {
		base := tab.State.DiffBase
		return base != nil && base.String() == "two\n"
	}) {
		t.Fatalf("the commit did not clear the gutter's marks: %v", tab.State.DiffBase)
	}
}

// skipWithoutFileWatch skips the test when root's watch stopped at once, as
// a machine whose system cannot watch files, a browser's, follows none.
func skipWithoutFileWatch(t *testing.T, a *app, tt *ui.Tester, root string) {
	t.Helper()
	for i := 0; i < 50 && a.watches[root] != nil; i++ {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if a.watches[root] == nil {
		t.Skip("the system cannot watch files here")
	}
}

// openWatchedEditor opens path in the app's editor, and waits until the base
// its gutter marks changes against is head.
func openWatchedEditor(t *testing.T, a *app, tt *ui.Tester, path, head string) *editorTab {
	t.Helper()
	a.openEditorFile(path)
	if !waitWatches(t, tt, func() bool { return a.activeEditorTab() != nil }) {
		t.Fatal("the file did not open in an editor")
	}
	tab := a.activeEditorTab()
	if !waitWatches(t, tt, func() bool {
		base := tab.State.DiffBase
		return base != nil && base.String() == head
	}) {
		t.Fatalf("the editor's base = %v, want %q", tab.State.DiffBase, head)
	}
	return tab
}

// waitGitWatch waits until the repository's watch of root runs: a ref no file
// of the work tree names moves nothing else, and only that watch sees it.
func waitGitWatch(t *testing.T, a *app, tt *ui.Tester, runGit func(...string), root string) {
	t.Helper()
	for i := 0; i < 6; i++ {
		runGit("update-ref", "refs/gt/probe", "HEAD")
		for j := 0; j < 100 && a.heads[root] == nil; j++ {
			tt.Frame()
			time.Sleep(5 * time.Millisecond)
		}
		if a.heads[root] != nil {
			return
		}
	}
	t.Skip("the system cannot watch files here")
}

// waitWatches frames until done, or the wait runs out: longer than
// waitFrames, as a watch debounces its batch and runs git after it.
func waitWatches(t *testing.T, tt *ui.Tester, done func() bool) bool {
	t.Helper()
	for i := 0; i < 600 && !done(); i++ {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	return done()
}
