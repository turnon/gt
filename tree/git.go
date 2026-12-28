package tree

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
)

// RefreshGitStatus reads the workspaces' changes against HEAD off the main
// thread, replacing those the tree shows as they arrive. The application
// calls it as files change and when its active workspace changes.
func (m *Model) RefreshGitStatus() {
	roots := m.Roots.Peek()
	if len(roots) == 0 {
		return
	}
	m.gitGen++
	gen := m.gitGen
	for _, root := range roots {
		go func() {
			changes := m.backend.GitStatus(root.Path)
			m.post(func() {
				// A newer refresh has its own changes to show, read later
				// than these: these would put old marks back.
				if gen != m.gitGen {
					return
				}
				m.SetGitStatus(root.Path, changes)
			})
		}()
	}
}

// SetGitStatus replaces the changes shown for the files of root, keeping
// those of the other workspaces, and of the workspaces inside root, whose
// own repositories may mark different files. The folders above a change
// take its mark too, so a closed folder shows the changes inside it.
func (m *Model) SetGitStatus(root string, changes map[string]Change) {
	cur := m.Changes.Peek()
	next := make(map[string]Change, len(cur)+len(changes))
	prefix := root + string(filepath.Separator)
	// A workspace opened inside this one reads its own changes: root's
	// work tree does not know them, and clearing them here would lose the
	// marks of a repository within a repository.
	inner := func(path string) bool {
		for _, r := range m.Roots.Peek() {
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
	m.Changes.Set(next)
}

// ChangeAt returns how path differs from HEAD, reading the signal the tree
// follows, or git.Clean outside a Git work tree.
func (m *Model) ChangeAt(path string) Change {
	return m.Changes.Get()[path]
}

// treeChangeColor colors a tree row whose file, or folder with files inside,
// differs from HEAD: green for what HEAD does not have, amber for what it
// changed, red for what it lost, and none for a row without changes.
func (m *Model) treeChangeColor(path string, none s.Color) s.Attr {
	return s.TextColor(func() s.Color {
		if c := m.ChangeAt(path); c != Clean {
			return changeColor(c)
		}
		return none
	})
}

func changeColor(c Change) s.Color {
	switch c {
	case Added, Untracked:
		return s.Palette.Success
	case Deleted, Conflicted:
		return s.Palette.Danger
	case Renamed:
		return s.Palette.Accent
	default:
		return s.Palette.Warning
	}
}
