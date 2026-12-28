package tree

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// localGitStatusTimeout bounds one git command, so a repository on a stalled
// disk cannot leave the tree's marks behind forever.
const localGitStatusTimeout = 5 * time.Second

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

// Status reads the files of the work tree at root that differ from HEAD,
// keyed by the paths the tree knows them by: under root, which may be a
// folder of the repository rather than its top, and under the paths through
// symlinked folders leading to other repositories or other folders of it. It
// returns nil when root and what it links to are outside work trees, or git
// fails.
func localStatus(root string) map[string]Change {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		resolved = root
	}
	changes, inRepo := collectLocalStatus(root, resolved, map[string]bool{})
	if !inRepo {
		return nil
	}
	return changes
}

// collectStatus reads the changes under root, then adds those under the
// folders symlinked from it, mapped through the link. ancestors keeps a link
// back up the walk from looping, and inRepo reports whether any work tree was
// read.
func collectLocalStatus(root, resolved string, ancestors map[string]bool) (map[string]Change, bool) {
	changes, inRepo := statusRoot(root, resolved)
	if ancestors[resolved] {
		return changes, inRepo
	}
	ancestors[resolved] = true
	defer delete(ancestors, resolved)
	sep := string(filepath.Separator)
	for aliasRel, d := range scanSymlinks(root) {
		if ancestors[d.Target] {
			continue
		}
		sub, subRepo := collectLocalStatus(d.Target, d.Target, ancestors)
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
	ctx, cancel := context.WithTimeout(context.Background(), localGitStatusTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return changes, false
	}
	top := strings.TrimSpace(string(out))
	if resolvedTop, err := filepath.EvalSymlinks(top); err == nil {
		top = resolvedTop
	}
	out, err = exec.CommandContext(ctx, "git", "-C", root, "status", "--porcelain=v1", "-z", "--untracked-files=all").Output()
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
func changeRank(c Change) int {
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
