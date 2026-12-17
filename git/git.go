// Package git reads the changes of a work tree against HEAD and where HEAD
// lives, as git tells them.
package git

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// gitStatusTimeout bounds one git command, so a repository on a stalled disk
// cannot leave the tree's marks behind forever.
const gitStatusTimeout = 5 * time.Second

// Change is how a file differs from HEAD, as git status tells it, and the
// tree marks it. Clean is no change.
type Change int

const (
	Clean Change = iota
	Modified
	Added
	Untracked
	Renamed
	Deleted
	Conflicted
)

// HeadCommit is the commit HEAD is at in the work tree holding root, or ""
// when root is outside a work tree or its repository has no commit yet.
func HeadCommit(root string) string {
	ctx, cancel := context.WithTimeout(context.Background(), gitStatusTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Dirs are the folders holding the repository's HEAD and the refs it names,
// for the work tree at root: the work tree's own git dir, and the common dir
// a linked worktree, as `git worktree add` makes one, keeps its refs in. None
// when root is outside a work tree.
func Dirs(root string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), gitStatusTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--absolute-git-dir", "--git-common-dir").Output()
	if err != nil {
		return nil
	}
	var dirs []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		dir := strings.TrimSpace(line)
		if dir == "" {
			continue
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		// Both are one folder for a work tree of the repository's own, and
		// only --absolute-git-dir resolves the symlinks the other may not.
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			dir = resolved
		}
		if slices.Contains(dirs, dir) {
			continue
		}
		dirs = append(dirs, dir)
	}
	return dirs
}

// Status reads the files of the work tree at root that differ from HEAD,
// keyed by the paths the tree knows them by: under root, which may be a
// folder of the repository rather than its top. It returns nil when root is
// not in a work tree, or git fails.
func Status(root string) map[string]Change {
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
	changes := map[string]Change{}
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
func changeOf(x, y byte) Change {
	switch {
	case x == '?' && y == '?':
		return Untracked
	case x == 'U' || y == 'U' || x == 'A' && y == 'A' || x == 'D' && y == 'D':
		return Conflicted
	case x == 'R' || y == 'R':
		return Renamed
	case x == 'A' || y == 'A' || x == 'C' || y == 'C':
		return Added
	case x == 'D' || y == 'D':
		return Deleted
	default:
		return Modified
	}
}

// Rank orders the changes a folder can show, the one that concerns it most
// first, so that a folder with a conflict, a change and an addition shows its
// conflict.
func Rank(c Change) int {
	switch c {
	case Conflicted:
		return 4
	case Modified, Renamed:
		return 3
	case Deleted:
		return 2
	case Added, Untracked:
		return 1
	}
	return 0
}

// HeadText returns HEAD's text of the file at path, the base its editor's
// gutter marks changes against, and whether path is in a Git work tree. has
// is true with an empty text for a file HEAD does not have yet.
func HeadText(path string) (string, bool) {
	dir := filepath.Dir(path)
	ctx, cancel := context.WithTimeout(context.Background(), gitStatusTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--is-inside-work-tree").Output()
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		return "", false
	}
	out, err = exec.CommandContext(ctx, "git", "-C", dir, "show", "HEAD:./"+filepath.Base(path)).Output()
	if err != nil {
		return "", true
	}
	return string(out), true
}
