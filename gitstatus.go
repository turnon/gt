package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// fileChange is how a file differs from HEAD, as git status tells it, and
// the tree marks it. changeClean is no change.
type fileChange int

const (
	changeClean fileChange = iota
	changeModified
	changeAdded
	changeUntracked
	changeRenamed
	changeDeleted
	changeConflicted
)

// watchGitStatus keeps the tree's marks with the workspace showing, which a
// switch of tabs changes: the agent and the user's saves refresh them as the
// files they write change.
func (a *app) watchGitStatus() {
	ui.Watch(func() int { return a.activeTab.Get() }, func(cur, prev int) {
		if cur != prev {
			a.refreshGitStatus()
		}
	})
}

// gitStatusTimeout bounds one git command, so a repository on a stalled disk
// cannot leave the tree's marks behind forever.
const gitStatusTimeout = 5 * time.Second

// refreshGitStatus reads the workspaces' changes against HEAD off the main
// thread, replacing those the tree shows as they arrive. The agent and the
// user's saves call it as files change, and the active tab's switch covers
// edits made elsewhere.
func (a *app) refreshGitStatus() {
	roots := a.workspaceRoots.Peek()
	if len(roots) == 0 {
		return
	}
	a.gitGen++
	gen := a.gitGen
	for _, root := range roots {
		root := root
		go func() {
			changes := gitStatus(root.Path)
			a.post(func() {
				// A newer refresh has its own changes to show, read later
				// than these: these would put old marks back.
				if gen != a.gitGen {
					return
				}
				a.setGitStatus(root.Path, changes)
			})
		}()
	}
}

// setGitStatus replaces the changes shown for the files of root, keeping
// those of the other workspaces, and of the workspaces inside root, whose
// own repositories may mark different files. The folders above a change
// take its mark too, so a closed folder shows the changes inside it.
func (a *app) setGitStatus(root string, changes map[string]fileChange) {
	cur := a.gitStatus.Peek()
	next := make(map[string]fileChange, len(cur)+len(changes))
	prefix := root + string(filepath.Separator)
	// A workspace opened inside this one reads its own changes: root's
	// work tree does not know them, and clearing them here would lose the
	// marks of a repository within a repository.
	inner := func(path string) bool {
		for _, r := range a.workspaceRoots.Peek() {
			if len(r.Path) > len(root) && strings.HasPrefix(path, r.Path+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}
	for path, c := range cur {
		if !strings.HasPrefix(path, prefix) || inner(path) {
			next[path] = c
		}
	}
	for path, c := range changes {
		next[path] = c
		for dir := filepath.Dir(path); dir != root && strings.HasPrefix(dir, prefix); dir = filepath.Dir(dir) {
			if changeRank(c) > changeRank(next[dir]) {
				next[dir] = c
			}
		}
	}
	a.gitStatus.Set(next)
}

// gitStatus reads the files of the work tree at root that differ from HEAD,
// keyed by the paths the tree knows them by: under root, which may be a
// folder of the repository rather than its top. It returns nil when root is
// not in a work tree, or git fails.
func gitStatus(root string) map[string]fileChange {
	ctx, cancel := context.WithTimeout(context.Background(), gitStatusTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return nil
	}
	top := strings.TrimSpace(string(out))
	out, err = exec.CommandContext(ctx, "git", "-C", root, "status", "--porcelain=v1", "-z", "--untracked-files=all").Output()
	if err != nil {
		return nil
	}
	// git resolves the paths it prints, and the tree's come from the folder
	// gt opened, which may be a symlink: the change of a path, not its
	// spelling, is what the tree marks.
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		resolved = root
	}
	changes := map[string]fileChange{}
	fields := strings.Split(string(out), "\x00")
	for i := 0; i < len(fields); i++ {
		entry := fields[i]
		if len(entry) < 4 {
			continue
		}
		x, y, name := entry[0], entry[1], entry[3:]
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			// The path the file had follows, which the tree does not show.
			i++
		}
		abs := filepath.Join(top, name)
		rel, err := filepath.Rel(resolved, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		changes[filepath.Join(root, rel)] = changeOf(x, y)
	}
	return changes
}

// changeOf is how git status's two letters say a file differs from HEAD: its
// index's and its work tree's, as porcelain v1 prints them.
func changeOf(x, y byte) fileChange {
	switch {
	case x == '?' && y == '?':
		return changeUntracked
	case x == 'U' || y == 'U' || x == 'A' && y == 'A' || x == 'D' && y == 'D':
		return changeConflicted
	case x == 'R' || y == 'R':
		return changeRenamed
	case x == 'A' || y == 'A' || x == 'C' || y == 'C':
		return changeAdded
	case x == 'D' || y == 'D':
		return changeDeleted
	default:
		return changeModified
	}
}

// changeRank orders the changes a folder can show, the one that concerns it
// most first, so that a folder with a conflict, a change and an addition
// shows its conflict.
func changeRank(c fileChange) int {
	switch c {
	case changeConflicted:
		return 4
	case changeModified, changeRenamed:
		return 3
	case changeDeleted:
		return 2
	case changeAdded, changeUntracked:
		return 1
	}
	return 0
}

// changeAt returns how path differs from HEAD, reading the signal the tree
// follows, or changeClean outside a Git work tree.
func (a *app) changeAt(path string) fileChange {
	return a.gitStatus.Get()[path]
}
