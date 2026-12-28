package tree

import (
	"errors"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// openRename turns an entry's row into an input holding its current name.
func (m *Model) openRename(path string) {
	m.renameDraft.Set(filepath.Base(path))
	m.renamePath.Set(path)
}

// abortRename ends an inline rename without renaming anything.
func (m *Model) abortRename(path string) {
	if m.renamePath.Peek() == path {
		m.renamePath.Set("")
	}
}

// renameField is the input an entry's row shows while it is being renamed:
// focused with the current name selected, submitting on Enter, aborting on
// Escape or as the focus leaves it.
func (m *Model) renameField(path string) {
	name := filepath.Base(path)
	field := ui.TextInput(m.renameDraft).Placeholder(name)
	field.Label("Rename " + name)
	field.OnSubmit(func() { m.commitRename(path) })
	field.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEscape && k.Mods == 0 {
			m.abortRename(path)
			return true
		}
		return false
	})
	field.OnFocusLeave(func() { m.abortRename(path) })
	field.Style(treeRenameInput)
	field.AutoFocus()
	if text := m.renameDraft.Peek(); text != "" {
		field.SetTextSelection(0, len(text))
	}
}

// validateRenameName checks that name can be a file or folder name.
func validateRenameName(name string) error {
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

// commitRename renames the entry being edited to the typed name, off the
// main thread, and applies the change to the tree and open editors when it
// succeeds.
func (m *Model) commitRename(path string) {
	if m.renamePath.Peek() != path {
		return
	}
	newName := strings.TrimSpace(m.renameDraft.Peek())
	if err := validateRenameName(newName); err != nil {
		m.toast(err.Error())
		return
	}
	if newName == filepath.Base(path) {
		m.renamePath.Set("")
		return
	}
	newPath := filepath.Join(filepath.Dir(path), newName)
	m.renamePath.Set("")
	go func() {
		info, statErr := m.backend.Stat(path)
		if err := m.backend.Rename(path, newPath); err != nil {
			m.post(func() { m.toast("Cannot rename: " + err.Error()) })
			return
		}
		isDir := statErr == nil && info.Dir
		m.post(func() { m.finishRename(path, newPath, isDir) })
	}()
}

// renamedPath returns path moved the way oldPath was renamed to newPath, and
// whether path was oldPath or under it.
func renamedPath(path, oldPath, newPath string) (string, bool) {
	if !within(path, oldPath) {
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

// finishRename applies a completed rename on the main thread: expanded
// folders and the selection follow the new paths, the old and new parents
// list again, searches run again, and the application callback follows the
// rename in its editors and saved state.
func (m *Model) finishRename(oldPath, newPath string, isDir bool) {
	for _, key := range m.Expanded.PeekKeys() {
		if next, ok := renamedPath(key, oldPath, newPath); ok {
			m.Expanded.Delete(key)
			m.Expanded.Add(next)
		}
	}
	if sel := m.Selected.Peek(); sel != "" {
		if next, ok := renamedPath(sel, oldPath, newPath); ok {
			m.Selected.Set(next)
		}
	}
	m.refreshDirPath(filepath.Dir(oldPath))
	m.refreshDirPath(filepath.Dir(newPath))
	m.notifyListChanged()
	m.rerunSearches()
	m.RefreshGitStatus()
	if m.opts.Renamed != nil {
		m.opts.Renamed(oldPath, newPath, isDir)
	}
}

// pathMenu is the context menu of a tree entry: copying its absolute path or
// its path relative to the workspace root, renaming it, and moving it to the
// trash.
func (m *Model) pathMenu(path, rel string, canRename bool) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		menu.Style(s.Radius(0))
		menu.Item("Copy Path").OnClick(func() { m.copyText(path) })
		menu.Item("Copy Relative Path").OnClick(func() { m.copyText(rel) })
		if canRename {
			menu.Separator()
			menu.Item("Rename").OnClick(func() { m.openRename(path) })
			menu.Item("Delete").OnClick(func() { m.confirmDelete(path) })
		}
	}
}

// confirmDelete asks before moving a tree entry to the trash.
func (m *Model) confirmDelete(path string) {
	m.pendingDelete = path
	m.deleteTitle.Set("Delete " + filepath.Base(path) + "?")
	m.deleteMessage.Set("It will be moved to the trash.")
	m.deleteOpen.Set(true)
}

// deleteDialog confirms moving a tree entry to the trash.
func (m *Model) deleteDialog() {
	alertDialog(m.deleteOpen, m.deleteTitle, m.deleteMessage,
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: m.deletePendingEntry},
	)
}

// deletePendingEntry moves the entry the confirmation named to the trash.
func (m *Model) deletePendingEntry() {
	path := m.pendingDelete
	if path == "" {
		return
	}
	m.pendingDelete = ""
	go func() {
		info, statErr := m.backend.Stat(path)
		if err := m.backend.Trash(path); err != nil {
			m.post(func() { m.toast("Cannot delete: " + err.Error()) })
			return
		}
		isDir := statErr == nil && info.Dir
		m.post(func() { m.finishDelete(path, isDir) })
	}()
}

// finishDelete applies a completed move to the trash on the main thread: the
// entry's parent lists again, open editors are marked deleted through the
// application callback, language servers are told, and searches run again.
func (m *Model) finishDelete(path string, isDir bool) {
	if m.renamePath.Peek() == path {
		m.renamePath.Set("")
	}
	m.refreshDirPath(filepath.Dir(path))
	m.notifyListChanged()
	m.rerunSearches()
	m.RefreshGitStatus()
	if m.opts.Deleted != nil {
		m.opts.Deleted(path, isDir)
	}
}
