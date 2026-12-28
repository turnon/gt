package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/git"
	"github.com/turnon/gt/tree"
)

// gitRepo makes a Git repository in dir and returns a helper that runs git
// there, failing the test when it does.
func gitRepo(t *testing.T, dir string) func(args ...string) {
	t.Helper()
	runGit := gitIn(t, dir)
	runGit("init", "-q")
	return runGit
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

// A tracked file reachable through a symlinked folder is marked under the
// path through the link too, as the tree shows it there, whether the link's
// folder is inside the workspace or elsewhere in the repository.
func TestGitStatusFollowsSymlinkedFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	runGit := gitRepo(t, dir)
	write(t, filepath.Join(dir, "sub", "one.txt"), "one\n")
	write(t, filepath.Join(dir, "libs", "two.txt"), "two\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")
	if err := os.Symlink("sub", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(dir, "app")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "libs"), filepath.Join(workspace, "lib")); err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(dir, "sub", "one.txt"), "changed\n")
	write(t, filepath.Join(dir, "libs", "two.txt"), "changed\n")

	changes := git.Status(dir)
	if got := changes[filepath.Join(dir, "link", "one.txt")]; got != git.Modified {
		t.Errorf("path through link = %v, want %v", got, git.Modified)
	}
	inside := git.Status(workspace)
	if got := inside[filepath.Join(workspace, "lib", "two.txt")]; got != git.Modified {
		t.Errorf("path through link outside workspace = %v, want %v", got, git.Modified)
	}
}

// A workspace that is not itself a repository still marks the changes of a
// repository reached through a symlinked folder, under the path through the
// link, and follows its HEAD.
func TestGitStatusFollowsSymlinkedRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	repo := t.TempDir()
	runGit := gitRepo(t, repo)
	write(t, filepath.Join(repo, "one.txt"), "one\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")
	workspace := t.TempDir()
	if err := os.Symlink(repo, filepath.Join(workspace, "link")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "one.txt"), "changed\n")
	write(t, filepath.Join(repo, "new.txt"), "new\n")

	changes := git.Status(workspace)
	if got := changes[filepath.Join(workspace, "link", "one.txt")]; got != git.Modified {
		t.Errorf("modified file through link = %v, want %v", got, git.Modified)
	}
	if got := changes[filepath.Join(workspace, "link", "new.txt")]; got != git.Untracked {
		t.Errorf("new file through link = %v, want %v", got, git.Untracked)
	}
	if got := git.Dirs(workspace); len(got) == 0 {
		t.Error("the linked repository's git dirs are not followed")
	}
	before := git.HeadState(workspace)
	runGit("add", "-A")
	runGit("commit", "-qm", "two")
	if after := git.HeadState(workspace); after == before {
		t.Errorf("the linked repository's HEAD moving is not seen: %q", after)
	}
}

func TestGitStatusReadsChanges(t *testing.T) {
	dir := t.TempDir()
	runGit := gitRepo(t, dir)
	write(t, filepath.Join(dir, "keep.txt"), "keep\n")
	write(t, filepath.Join(dir, "docs", "doc.txt"), "doc\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")

	write(t, filepath.Join(dir, "keep.txt"), "changed\n")
	write(t, filepath.Join(dir, "new.txt"), "new\n")
	runGit("add", "new.txt")
	write(t, filepath.Join(dir, "untracked.txt"), "untracked\n")
	runGit("mv", filepath.Join("docs", "doc.txt"), filepath.Join("docs", "renamed.txt"))

	changes := git.Status(dir)
	want := map[string]git.Change{
		filepath.Join(dir, "keep.txt"):            git.Modified,
		filepath.Join(dir, "new.txt"):             git.Added,
		filepath.Join(dir, "untracked.txt"):       git.Untracked,
		filepath.Join(dir, "docs", "renamed.txt"): git.Renamed,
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
	sub := git.Status(filepath.Join(dir, "docs"))
	if got := sub[filepath.Join(dir, "docs", "renamed.txt")]; got != git.Renamed {
		t.Errorf("the subfolder's renamed file = %v, want %v", got, git.Renamed)
	}
	if _, ok := sub[filepath.Join(dir, "keep.txt")]; ok {
		t.Errorf("the subfolder marks a file outside it: %v", sub)
	}

	// A folder outside a work tree has no changes to read.
	if got := git.Status(t.TempDir()); got != nil {
		t.Errorf("a plain folder's changes = %v, want none", got)
	}
}

// The tree marks the files that differ from HEAD, and the folders above
// them, as the app reads the changes and follows them.
func TestTreeMarksChangesAgainstHead(t *testing.T) {
	dir := t.TempDir()
	runGit := gitRepo(t, dir)
	readme := filepath.Join(dir, "README.md")
	write(t, readme, "one\n")
	write(t, filepath.Join(dir, "docs", "doc.txt"), "doc\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")
	write(t, readme, "one\ntwo\n")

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
	waitForStatus := func() map[string]tree.Change {
		t.Helper()
		for i := 0; i < 200 && len(a.gitStatus.Peek()) == 0; i++ {
			tt.Frame()
			time.Sleep(time.Millisecond)
		}
		return a.gitStatus.Peek()
	}
	changes := waitForStatus()
	if got := changes[readme]; got != tree.Modified {
		t.Fatalf("README.md = %v, want %v: %v", got, tree.Modified, changes)
	}
	// The folder above a change shows it, so a closed folder tells.
	if got := changes[filepath.Join(dir, "docs")]; got != tree.Clean {
		t.Errorf("the docs folder = %v, want no change of its own", got)
	}
	if _, ok := changes[filepath.Join(dir, "README.md")]; !ok {
		t.Fatalf("README.md is not marked: %v", changes)
	}

	// A refresh follows a file the app did not write itself.
	fresh := filepath.Join(dir, "docs", "fresh.txt")
	write(t, fresh, "fresh\n")
	a.refreshGitStatus()
	for i := 0; i < 200 && a.gitStatus.Peek()[fresh] != tree.Untracked; i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if got := a.gitStatus.Peek()[fresh]; got != tree.Untracked {
		t.Errorf("fresh.txt = %v, want %v: %v", got, tree.Untracked, a.gitStatus.Peek())
	}
	// docs has a change inside now: its folder row takes its mark.
	if got := a.gitStatus.Peek()[filepath.Join(dir, "docs")]; got != tree.Untracked {
		t.Errorf("the docs folder = %v, want %v", got, tree.Untracked)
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
	a.gitStatus.Set(map[string]tree.Change{inside: tree.Modified})

	a.setGitStatus(outer, map[string]git.Change{filepath.Join(outer, "y.txt"): git.Added})

	if got := a.changeAt(inside); got != git.Modified {
		t.Errorf("the inner workspace's file = %v, want %v", got, git.Modified)
	}
	if got := a.changeAt(filepath.Join(outer, "y.txt")); got != git.Added {
		t.Errorf("the outer file = %v, want %v", got, git.Added)
	}
}

// A repository's watch follows what moves HEAD, as a commit, a checkout or
// a reset does, and not the objects a commit writes nor the index, which
// git status itself writes: following those would set the refresh off
// again.
func TestGitWatchFollowsHeadAndRefs(t *testing.T) {
	dir := t.TempDir()
	runGit := gitRepo(t, dir)
	write(t, filepath.Join(dir, "one.txt"), "one\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")

	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(resolved, ".git")}
	if got := git.Dirs(dir); !slices.Equal(got, want) {
		t.Errorf("the work tree's git dirs = %q, want %q", got, want)
	}
	if got := git.Dirs(t.TempDir()); len(got) != 0 {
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
	runGit := gitRepo(t, dir)
	write(t, filepath.Join(dir, "one.txt"), "one\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")
	tree := filepath.Join(t.TempDir(), "tree")
	runGit("worktree", "add", "-q", tree)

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
	if got := git.Dirs(tree); !slices.Equal(got, want) {
		t.Errorf("the linked worktree's git dirs = %q, want %q", got, want)
	}
}

// Status reads the work tree without taking the index's lock, so it works
// while another git command holds it and never leaves .git/index.lock behind
// when the read times out.
func TestGitStatusLeavesIndexLockAlone(t *testing.T) {
	dir := t.TempDir()
	runGit := gitRepo(t, dir)
	write(t, filepath.Join(dir, "one.txt"), "one\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "one")
	write(t, filepath.Join(dir, "one.txt"), "changed\n")

	lock := filepath.Join(dir, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	changes := git.Status(dir)
	if changes[filepath.Join(dir, "one.txt")] != git.Modified {
		t.Fatalf("Status = %v, want one.txt modified", changes)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("Status changed the held lock: %v", err)
	}
}
