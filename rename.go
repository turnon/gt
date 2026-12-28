package main

import (
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/editor"

	"github.com/turnon/gt/lsp"
)

// renamedPath returns path moved the way oldPath was renamed to newPath, and
// whether path was oldPath or under it.
func renamedPath(path, oldPath, newPath string) (string, bool) {
	if !pathWithin(path, oldPath) {
		return path, false
	}
	rel, err := filepath.Rel(oldPath, path)
	if err != nil {
		return path, false
	}
	if rel == "." {
		return newPath, true
	}
	return filepath.Join(newPath, rel), true
}

// onTreeRename applies a completed rename from the tree: open editors and
// history follow the new path, pending reveals move with it, language
// servers hear of the moved document, and opened state is saved.
func (a *app) onTreeRename(oldPath, newPath string, isDir bool) {
	a.renameEditorPaths(oldPath, newPath)
	if len(a.pendingReveal) > 0 {
		reveals := make(map[string]revealTarget, len(a.pendingReveal))
		for path, target := range a.pendingReveal {
			if next, ok := renamedPath(path, oldPath, newPath); ok {
				path = next
			}
			reveals[path] = target
		}
		a.pendingReveal = reveals
	}
	a.fileEvent(newPath, oldPath, mygo.FileRename, isDir)
	if !isDir {
		a.languageServers.filesChanged([]watchedFile{
			{path: oldPath, kind: lsp.FileDeleted},
			{path: newPath, kind: lsp.FileCreated},
		})
	}
	a.saveOpened()
}

// onTreeDelete applies a completed move to the trash from the tree: open
// editors under it are marked deleted and language servers are told.
func (a *app) onTreeDelete(path string, isDir bool) {
	a.fileEvent(path, "", mygo.FileRemove, isDir)
	if !isDir {
		a.languageServers.filesChanged([]watchedFile{{path: path, kind: lsp.FileDeleted}})
	}
}

// renameEditorPaths moves the open editor tabs at or under oldPath to their
// new paths, keeping their buffers, selections and history, and telling
// their language servers that the documents moved.
func (a *app) renameEditorPaths(oldPath, newPath string) {
	for _, p := range a.editors.panes {
		tabs := p.Tabs.Peek()
		changed := false
		for _, f := range tabs {
			next, ok := renamedPath(f.Path, oldPath, newPath)
			if !ok {
				continue
			}
			a.languageServers.closeDocument(f)
			f.Path = next
			f.Name = filepath.Base(next)
			f.State.Label = f.Name
			f.State.Buffer.SetLanguage(editor.LanguageFor(next))
			a.setEditorDeleted(f, false)
			f.State.Refresh()
			a.languageServers.syncDocument(f)
			a.reloadEditorBase(f)
			changed = true
		}
		if changed {
			// The tags key their rows by path, so a path change needs the
			// list to be set again for the rows to rebuild with the new name.
			p.Tabs.Set(append([]*editorTab(nil), tabs...))
		}
		for i := range p.back {
			if next, ok := renamedPath(p.back[i].Path, oldPath, newPath); ok {
				p.back[i].Path = next
			}
		}
		for i := range p.forward {
			if next, ok := renamedPath(p.forward[i].Path, oldPath, newPath); ok {
				p.forward[i].Path = next
			}
		}
	}
}
