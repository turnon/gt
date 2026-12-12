package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// gitRepo makes a Git repository in dir and returns a helper that runs git
// there, failing the test when it does.
func gitRepo(t *testing.T, dir string) func(args ...string) {
	t.Helper()
	git := gitIn(t, dir)
	git("init", "-q")
	return git
}

// gitIn returns a helper that runs git in dir, failing the test when it
// does.
func gitIn(t *testing.T, dir string) func(args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	return func(args ...string) {
		t.Helper()
		all := append([]string{"-C", dir, "-c", "user.email=gt@example.com", "-c", "user.name=gt", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", all...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
}

// write makes a file of a test's folder, with its folders.
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGitStatusReadsChanges(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	write(t, filepath.Join(dir, "keep.txt"), "keep\n")
	write(t, filepath.Join(dir, "docs", "doc.txt"), "doc\n")
	git("add", "-A")
	git("commit", "-qm", "one")

	write(t, filepath.Join(dir, "keep.txt"), "changed\n")
	write(t, filepath.Join(dir, "new.txt"), "new\n")
	git("add", "new.txt")
	write(t, filepath.Join(dir, "untracked.txt"), "untracked\n")
	git("mv", filepath.Join("docs", "doc.txt"), filepath.Join("docs", "renamed.txt"))

	changes := gitStatus(dir)
	want := map[string]fileChange{
		filepath.Join(dir, "keep.txt"):            changeModified,
		filepath.Join(dir, "new.txt"):             changeAdded,
		filepath.Join(dir, "untracked.txt"):       changeUntracked,
		filepath.Join(dir, "docs", "renamed.txt"): changeRenamed,
	}
	for path, kind := range want {
		if got := changes[path]; got != kind {
			t.Errorf("%s = %v, want %v", path, got, kind)
		}
	}
	if len(changes) != len(want) {
		t.Errorf("changes = %v, want %v", changes, want)
	}

	// A workspace inside the repository marks only the files under it.
	sub := gitStatus(filepath.Join(dir, "docs"))
	if got := sub[filepath.Join(dir, "docs", "renamed.txt")]; got != changeRenamed {
		t.Errorf("the subfolder's renamed file = %v, want %v", got, changeRenamed)
	}
	if _, ok := sub[filepath.Join(dir, "keep.txt")]; ok {
		t.Errorf("the subfolder marks a file outside it: %v", sub)
	}

	// A folder outside a work tree has no changes to read.
	if got := gitStatus(t.TempDir()); got != nil {
		t.Errorf("a plain folder's changes = %v, want none", got)
	}
}

// The tree marks the files that differ from HEAD, and the folders above
// them, as the app reads the changes and follows them.
func TestTreeMarksChangesAgainstHead(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	readme := filepath.Join(dir, "README.md")
	write(t, readme, "one\n")
	write(t, filepath.Join(dir, "docs", "doc.txt"), "doc\n")
	git("add", "-A")
	git("commit", "-qm", "one")
	write(t, readme, "one\ntwo\n")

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
	waitForStatus := func() map[string]fileChange {
		t.Helper()
		for i := 0; i < 200 && len(a.gitStatus.Peek()) == 0; i++ {
			tt.Frame()
			time.Sleep(time.Millisecond)
		}
		return a.gitStatus.Peek()
	}
	changes := waitForStatus()
	if got := changes[readme]; got != changeModified {
		t.Fatalf("README.md = %v, want %v: %v", got, changeModified, changes)
	}
	// The folder above a change shows it, so a closed folder tells.
	if got := changes[filepath.Join(dir, "docs")]; got != changeClean {
		t.Errorf("the docs folder = %v, want no change of its own", got)
	}
	if _, ok := changes[filepath.Join(dir, "README.md")]; !ok {
		t.Fatalf("README.md is not marked: %v", changes)
	}

	// A refresh follows a file the app did not write itself.
	fresh := filepath.Join(dir, "docs", "fresh.txt")
	write(t, fresh, "fresh\n")
	a.refreshGitStatus()
	for i := 0; i < 200 && a.gitStatus.Peek()[fresh] != changeUntracked; i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if got := a.gitStatus.Peek()[fresh]; got != changeUntracked {
		t.Errorf("fresh.txt = %v, want %v: %v", got, changeUntracked, a.gitStatus.Peek())
	}
	// docs has a change inside now: its folder row takes its mark.
	if got := a.gitStatus.Peek()[filepath.Join(dir, "docs")]; got != changeUntracked {
		t.Errorf("the docs folder = %v, want %v", got, changeUntracked)
	}

	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Errorf("signals read once at %v", untracked)
	}
}

// A workspace opened inside another keeps its own marks: the folder around
// it does not clear them, as its repository may know changes the outer one
// does not.
func TestGitStatusKeepsNestedWorkspaceMarks(t *testing.T) {
	a := newTestApp()
	outer := t.TempDir()
	inner := filepath.Join(outer, "inner")
	a.workspaceRoots.Set([]*fileNode{
		newFileNode(outer, "outer", true, true),
		newFileNode(inner, "inner", true, true),
	})
	inside := filepath.Join(inner, "x.txt")
	a.gitStatus.Set(map[string]fileChange{inside: changeModified})

	a.setGitStatus(outer, map[string]fileChange{filepath.Join(outer, "y.txt"): changeAdded})

	if got := a.changeAt(inside); got != changeModified {
		t.Errorf("the inner workspace's file = %v, want %v", got, changeModified)
	}
	if got := a.changeAt(filepath.Join(outer, "y.txt")); got != changeAdded {
		t.Errorf("the outer file = %v, want %v", got, changeAdded)
	}
}

// A repository's watch follows what moves HEAD, as a commit, a checkout or
// a reset does, and not the objects a commit writes nor the index, which
// git status itself writes: following those would set the refresh off
// again.
func TestGitWatchFollowsHeadAndRefs(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	write(t, filepath.Join(dir, "one.txt"), "one\n")
	git("add", "-A")
	git("commit", "-qm", "one")

	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(resolved, ".git")}
	if got := gitDirs(dir); !slices.Equal(got, want) {
		t.Errorf("the work tree's git dirs = %q, want %q", got, want)
	}
	if got := gitDirs(t.TempDir()); len(got) != 0 {
		t.Errorf("a folder outside a work tree has git dirs %q", got)
	}
	for _, p := range []string{"HEAD", "packed-refs", "refs", "refs/heads", "refs/heads/main"} {
		if gitWatchIgnored(p, true) || gitWatchIgnored(p, false) {
			t.Errorf("the repository's watch ignores %s", p)
		}
	}
	for _, p := range []string{"index", "config", "COMMIT_EDITMSG", "objects", "objects/ab", "logs", "logs/HEAD"} {
		if !gitWatchIgnored(p, true) || !gitWatchIgnored(p, false) {
			t.Errorf("the repository's watch follows %s", p)
		}
	}
}

// A linked worktree keeps the refs its HEAD names in the repository's common
// dir, which a commit moves, and its own git dir, which a commit leaves: its
// watch follows both, or the commit there leaves the marks it took.
func TestGitDirsFollowLinkedWorktree(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	write(t, filepath.Join(dir, "one.txt"), "one\n")
	git("add", "-A")
	git("commit", "-qm", "one")
	tree := filepath.Join(t.TempDir(), "tree")
	git("worktree", "add", "-q", tree)

	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	resolvedTree, err := filepath.EvalSymlinks(tree)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(resolved, ".git", "worktrees", filepath.Base(resolvedTree)),
		filepath.Join(resolved, ".git"),
	}
	if got := gitDirs(tree); !slices.Equal(got, want) {
		t.Errorf("the linked worktree's git dirs = %q, want %q", got, want)
	}
}
