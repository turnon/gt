// Package git reads the changes of a work tree against HEAD and where HEAD
// lives, as git tells them.
package git

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/turnon/gt/symlinkdir"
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

// gitCommand runs git in dir without optional locks: status would otherwise
// refresh the index and take index.lock to write it back, racing the user's
// git commands and, killed at the timeout while holding it, leaving the lock
// behind for every git command that follows.
func gitCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	all := append([]string{"--no-optional-locks", "-C", dir}, args...)
	return exec.CommandContext(ctx, "git", all...)
}

// HeadCommit is the commit HEAD is at in the work tree holding root, or ""
// when root is outside a work tree or its repository has no commit yet.
func HeadCommit(root string) string {
	ctx, cancel := context.WithTimeout(context.Background(), gitStatusTimeout)
	defer cancel()
	out, err := gitCommand(ctx, root, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// HeadState says where the HEADs of the repositories under root point, the
// work tree at root and the repositories reached through symlinked folders:
// the same text while none of them moves, and another once one commits,
// checks out or resets.
func HeadState(root string) string {
	var lines []string
	seen := map[string]bool{}
	var add func(dir string)
	add = func(dir string) {
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			resolved = filepath.Clean(dir)
		}
		if seen[resolved] {
			return
		}
		seen[resolved] = true
		if commit := HeadCommit(resolved); commit != "" {
			lines = append(lines, resolved+"\x00"+commit)
		}
		for _, d := range symlinkdir.Scan(resolved) {
			add(d.Target)
		}
	}
	add(root)
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// Dirs are the folders holding the repository's HEAD and the refs it names,
// for the work tree at root: the work tree's own git dir, and the common dir
// a linked worktree, as `git worktree add` makes one, keeps its refs in, and
// those of repositories reached through symlinked folders under root. None
// when root and what it links to are outside work trees.
func Dirs(root string) []string {
	var dirs []string
	seen := map[string]bool{}
	var add func(dir string)
	add = func(dir string) {
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			resolved = filepath.Clean(dir)
		}
		if seen[resolved] {
			return
		}
		seen[resolved] = true
		for _, d := range dirsOf(dir) {
			if !slices.Contains(dirs, d) {
				dirs = append(dirs, d)
			}
		}
		for _, d := range symlinkdir.Scan(resolved) {
			add(d.Target)
		}
	}
	add(root)
	return dirs
}

// dirsOf returns the git dirs of the work tree holding root, or none.
func dirsOf(root string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), gitStatusTimeout)
	defer cancel()
	out, err := gitCommand(ctx, root, "rev-parse", "--absolute-git-dir", "--git-common-dir").Output()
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
// folder of the repository rather than its top, and under the paths through
// symlinked folders leading to other repositories or other folders of it. It
// returns nil when root and what it links to are outside work trees, or git
// fails.
func Status(root string) map[string]Change {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		resolved = root
	}
	changes, inRepo := collectStatus(root, resolved, map[string]bool{})
	if !inRepo {
		return nil
	}
	return changes
}

// collectStatus reads the changes under root, then adds those under the
// folders symlinked from it, mapped through the link. ancestors keeps a link
// back up the walk from looping, and inRepo reports whether any work tree was
// read.
func collectStatus(root, resolved string, ancestors map[string]bool) (map[string]Change, bool) {
	changes, inRepo := statusRoot(root, resolved)
	if ancestors[resolved] {
		return changes, inRepo
	}
	ancestors[resolved] = true
	defer delete(ancestors, resolved)
	sep := string(filepath.Separator)
	for aliasRel, d := range symlinkdir.Scan(root) {
		if ancestors[d.Target] {
			continue
		}
		sub, subRepo := collectStatus(d.Target, d.Target, ancestors)
		inRepo = inRepo || subRepo
		for abs, c := range sub {
			rel, err := filepath.Rel(d.Target, abs)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+sep) {
				continue
			}
			changes[filepath.Join(root, filepath.FromSlash(aliasRel), rel)] = c
		}
	}
	return changes, inRepo
}

// statusRoot reads the changes of the one work tree holding root, under
// root's own path spelling.
func statusRoot(root, resolved string) (map[string]Change, bool) {
	changes := map[string]Change{}
	ctx, cancel := context.WithTimeout(context.Background(), gitStatusTimeout)
	defer cancel()
	out, err := gitCommand(ctx, root, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return changes, false
	}
	top := strings.TrimSpace(string(out))
	if resolvedTop, err := filepath.EvalSymlinks(top); err == nil {
		top = resolvedTop
	}
	out, err = gitCommand(ctx, root, "status", "--porcelain=v1", "-z", "--untracked-files=all").Output()
	if err != nil {
		return changes, true
	}
	raw := map[string]Change{}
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
		raw[filepath.Join(top, filepath.FromSlash(name))] = changeOf(x, y)
	}
	sep := string(filepath.Separator)
	for abs, c := range raw {
		rel, err := filepath.Rel(resolved, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+sep) {
			continue
		}
		changes[filepath.Join(root, rel)] = c
	}
	return changes, true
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
	out, err := gitCommand(ctx, dir, "rev-parse", "--is-inside-work-tree").Output()
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		return "", false
	}
	out, err = gitCommand(ctx, dir, "show", "HEAD:./"+filepath.Base(path)).Output()
	if err != nil {
		return "", true
	}
	return string(out), true
}
