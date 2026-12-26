package main

import (
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// confirmTreeDelete asks before moving a tree entry to the trash.
func (a *app) confirmTreeDelete(path string) {
	a.pendingDelete = path
	a.deleteTitle.Set("Delete " + filepath.Base(path) + "?")
	a.deleteMessage.Set("It will be moved to the trash.")
	a.deleteOpen.Set(true)
}

// deleteDialog confirms moving a tree entry to the trash.
func (a *app) deleteDialog() {
	a.alertDialog(a.deleteOpen, a.deleteTitle, a.deleteMessage,
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: a.deletePendingTreeEntry},
	)
}

// deletePendingTreeEntry moves the entry the confirmation named to the trash.
func (a *app) deletePendingTreeEntry() {
	path := a.pendingDelete
	if path == "" {
		return
	}
	a.pendingDelete = ""
	go func() {
		info, statErr := a.backend.Stat(path)
		if err := a.backend.Trash(path); err != nil {
			a.post(func() { a.toast("Cannot delete: " + err.Error()) })
			return
		}
		isDir := statErr == nil && info.Dir
		a.post(func() { a.finishTreeDelete(path, isDir) })
	}()
}

// finishTreeDelete applies a completed move to the trash on the main thread:
// the tree lists the entry's parent again, open editors are marked deleted,
// language servers are told, and searches run again.
func (a *app) finishTreeDelete(path string, isDir bool) {
	if a.renamePath.Peek() == path {
		a.renamePath.Set("")
	}
	if root, ok := a.workspaceRootFor(path); ok {
		rel, err := filepath.Rel(root, path)
		if err == nil {
			a.handleFileEvents(root, []mygo.FileEvent{{
				Op:    mygo.FileRemove,
				Path:  filepath.ToSlash(rel),
				IsDir: isDir,
			}})
		}
	}
	for _, st := range a.treePanes {
		if st.query.Peek() != "" {
			a.runTreeSearch(st)
		}
	}
}
