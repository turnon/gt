package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/git"
)

// watchGitStatus keeps the tree's marks with the workspace showing, which a
// switch of tabs changes: the agent and the user's saves refresh them as the
// files they write change.
func (a *app) watchGitStatus() {
	ui.Watch(func() int { return a.ActiveTab.Get() }, func(cur, prev int) {
		if cur != prev {
			a.refreshGitStatus()
		}
	})
}

// refreshGitStatus reads the workspaces' changes against HEAD off the main
// thread, replacing those the tree shows as they arrive. The agent and the
// user's saves call it as files change, and the active tab's switch covers
// edits made elsewhere. A file's write moves no HEAD, so the editors' base
// is not of it: onGitEvent covers what moves HEAD.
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
			changes := a.backend.GitStatus(root.Path)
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

// onGitEvent shows what HEAD moving changed, as a commit, a checkout or a
// reset moves it: the tree's marks, which a commit leaves no file of the
// work tree to change, and the base the editors open under root mark their
// changes against, which is HEAD's text.
func (a *app) onGitEvent(root string) {
	a.refreshGitStatus()
	a.reloadEditorBases(root)
}

// headAt is a workspace root's HEAD as the editors open under it last read
// the base their gutter marks changes against: the commit, and the read the
// editors are to apply, which is the last one asked for, as it reads HEAD
// no earlier than those before it.
type headAt struct {
	commit string
	read   int
}

// reloadEditorBases reads again the base the editors open under root mark
// their changes against, HEAD's text, as HEAD moved: a commit takes the
// changes the gutter marked into HEAD, leaving it nothing to mark.
func (a *app) reloadEditorBases(root string) {
	tabs := a.editors.tabsWithin(root)
	if len(tabs) == 0 {
		return
	}
	if a.heads == nil {
		a.heads = map[string]*headAt{}
	}
	at := a.heads[root]
	if at == nil {
		at = &headAt{}
		a.heads[root] = at
	}
	at.read++
	read := at.read
	go func() {
		commit := a.backend.GitHeadCommit(root)
		a.post(func() {
			// A read asked for later reads HEAD no earlier than this one,
			// and is the base that applies: this one would put the marks the
			// newer HEAD left nothing to mark back.
			if at.read != read || at.commit == commit {
				return
			}
			at.commit = commit
			for _, f := range tabs {
				a.reloadEditorBase(f)
			}
		})
	}()
}

// setGitStatus replaces the changes shown for the files of root, keeping
// those of the other workspaces, and of the workspaces inside root, whose
// own repositories may mark different files. The folders above a change
// take its mark too, so a closed folder shows the changes inside it.
func (a *app) setGitStatus(root string, changes map[string]git.Change) {
	cur := a.gitStatus.Peek()
	next := make(map[string]git.Change, len(cur)+len(changes))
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
			if git.Rank(c) > git.Rank(next[dir]) {
				next[dir] = c
			}
		}
	}
	a.gitStatus.Set(next)
}

// changeAt returns how path differs from HEAD, reading the signal the tree
// follows, or git.Clean outside a Git work tree.
func (a *app) changeAt(path string) git.Change {
	return a.gitStatus.Get()[path]
}
