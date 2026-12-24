// Package symlinkdir finds the folders reached through a symlink under a
// folder, as the tree and search follow them.
package symlinkdir

import (
	"os"
	"path/filepath"

	"github.com/turnon/gt/search"
)

// Dir is one folder reached through a symlink.
type Dir struct {
	// Target is the resolved absolute path of the folder the link points at.
	Target string
	// Link is the link's own text, so a link that still names the same target
	// keeps its watch while the target is missing for a while.
	Link string
}

// Scan finds the folders under root reached through a symlink, by their path
// relative to root separated by slashes. It skips hidden entries,
// node_modules and files, and stops at a folder already on the walk's path
// so a link back up the tree cannot loop.
func Scan(root string) map[string]Dir {
	out := map[string]Dir{}
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return out
	}
	ancestors := map[string]bool{}
	var walk func(realDir, rel string)
	walk = func(realDir, rel string) {
		if ancestors[realDir] {
			return
		}
		ancestors[realDir] = true
		defer delete(ancestors, realDir)
		entries, err := os.ReadDir(realDir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			full := filepath.Join(realDir, name)
			isLink := entry.Type()&os.ModeSymlink != 0
			info, err := entry.Info()
			if isLink {
				info, err = os.Stat(full)
			}
			if err != nil {
				continue
			}
			isDir := info.IsDir()
			if search.Ignored(childRel, isDir) {
				continue
			}
			if !isDir {
				continue
			}
			if isLink {
				resolved, err := filepath.EvalSymlinks(full)
				if err != nil {
					continue
				}
				link, _ := os.Readlink(full)
				out[childRel] = Dir{Target: resolved, Link: link}
				if !ancestors[resolved] {
					walk(resolved, childRel)
				}
				continue
			}
			if !ancestors[full] {
				walk(full, childRel)
			}
		}
	}
	walk(rootReal, "")
	return out
}
