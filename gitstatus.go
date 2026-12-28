package main

import (
	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/git"
	"github.com/turnon/gt/tree"
)

// refreshGitStatus asks the tree model to read the workspaces' changes
// against HEAD off the main thread, replacing the marks it paints on tree
// rows as they arrive.
func (a *app) refreshGitStatus() {
	if a.tree != nil {
		a.tree.RefreshGitStatus()
	}
}

// setGitStatus replaces the tree's marks for one root; the tree package
// keeps the nested-workspace rules.
func (a *app) setGitStatus(root string, changes map[string]git.Change) {
	if a.tree == nil {
		return
	}
	converted := make(map[string]tree.Change, len(changes))
	for path, c := range changes {
		converted[path] = gitToTreeChange(c)
	}
	a.tree.SetGitStatus(root, converted)
}

// changeAt returns how path differs from HEAD, as the tree marks it.
func (a *app) changeAt(path string) git.Change {
	if a.tree == nil {
		return git.Clean
	}
	return treeToGitChange(a.tree.ChangeAt(path))
}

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
		commit := a.backend.GitHeadState(root)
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
