package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// openTreeRename turns a tree entry's row into an input holding its current
// name.
func (a *app) openTreeRename(path string) {
	a.renameDraft.Set(filepath.Base(path))
	a.renamePath.Set(path)
}

// abortTreeRename ends an inline rename without renaming anything.
func (a *app) abortTreeRename(path string) {
	if a.renamePath.Peek() == path {
		a.renamePath.Set("")
	}
}

// treeRenameField is the input an entry's row shows while it is being
// renamed: focused with the current name selected, submitting on Enter,
// aborting on Escape or as the focus leaves it.
func (a *app) treeRenameField(path string) {
	name := filepath.Base(path)
	field := ui.TextInput(a.renameDraft).Placeholder(name)
	field.Label("Rename " + name)
	field.OnSubmit(func() { a.commitTreeRename(path) })
	field.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEscape && k.Mods == 0 {
			a.abortTreeRename(path)
			return true
		}
		return false
	})
	field.OnFocusLeave(func() { a.abortTreeRename(path) })
	field.Style(treeRenameInput)
	field.AutoFocus()
	if text := a.renameDraft.Peek(); text != "" {
		field.SetTextSelection(0, len(text))
	}
}

// validateTreeRenameName checks that name can be a file or folder name.
func validateTreeRenameName(name string) error {
	switch {
	case name == "":
		return errors.New("Enter a name.")
	case name == "." || name == "..":
		return errors.New("That name is not allowed.")
	case strings.ContainsAny(name, `/\`):
		return errors.New("A name cannot contain a path separator.")
	}
	return nil
}

// commitTreeRename renames the entry being edited to the typed name, off the
// main thread, and applies the change to the tree and open editors when it
// succeeds.
func (a *app) commitTreeRename(path string) {
	if a.renamePath.Peek() != path {
		return
	}
	newName := strings.TrimSpace(a.renameDraft.Peek())
	if err := validateTreeRenameName(newName); err != nil {
		a.toast(err.Error())
		return
	}
	if newName == filepath.Base(path) {
		a.renamePath.Set("")
		return
	}
	newPath := filepath.Join(filepath.Dir(path), newName)
	a.renamePath.Set("")
	go func() {
		info, statErr := a.backend.Stat(path)
		if err := a.backend.Rename(path, newPath); err != nil {
			a.post(func() { a.toast("Cannot rename: " + err.Error()) })
			return
		}
		isDir := statErr == nil && info.Dir
		a.post(func() { a.finishTreeRename(path, newPath, isDir) })
	}()
}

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

// finishTreeRename applies a completed rename on the main thread: open
// editors and history follow the new path, the tree lists the old and new
// parents again, and searches run again for their new names.
func (a *app) finishTreeRename(oldPath, newPath string, isDir bool) {
	a.renameEditorPaths(oldPath, newPath)
	for _, key := range a.filesExpanded.PeekKeys() {
		if next, ok := renamedPath(key, oldPath, newPath); ok {
			a.filesExpanded.Delete(key)
			a.filesExpanded.Add(next)
		}
	}
	if sel := a.fileSel.Peek(); sel != "" {
		if next, ok := renamedPath(sel, oldPath, newPath); ok {
			a.fileSel.Set(next)
		}
	}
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
	if root, ok := a.workspaceRootFor(oldPath); ok {
		oldRel, oldErr := filepath.Rel(root, oldPath)
		newRel, newErr := filepath.Rel(root, newPath)
		if oldErr == nil && newErr == nil {
			a.handleFileEvents(root, []mygo.FileEvent{{
				Op:      mygo.FileRename,
				Path:    filepath.ToSlash(newRel),
				OldPath: filepath.ToSlash(oldRel),
				IsDir:   isDir,
			}})
		}
	}
	for _, st := range a.treePanes {
		if st.query.Peek() != "" {
			a.runTreeSearch(st)
		}
	}
	a.saveOpened()
}

// workspaceRootFor finds the configured workspace root holding path, the
// innermost when workspaces nest.
func (a *app) workspaceRootFor(path string) (string, bool) {
	best := ""
	for _, root := range a.workspaceRoots.Peek() {
		if pathWithin(path, root.Path) && len(root.Path) > len(best) {
			best = root.Path
		}
	}
	return best, best != ""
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
