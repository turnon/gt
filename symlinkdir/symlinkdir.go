// Package symlinkdir finds the folders reached through a symlink under a
// folder, as the tree and search follow them.
package symlinkdir

import (
	"os"
	"path/filepath"
	"strings"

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

// Alias returns the path through a symlink under root that reaches path,
// when there is one. root itself may be a symlink. Otherwise it returns
// path unchanged, so a server that reports canonical paths, as jdtls does,
// can be mapped back to the tree's paths through the links.
func Alias(root, path string) string {
	if root == "" || path == "" {
		return path
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return path
	}
	pathAbs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		rootReal = rootAbs
	}
	if _, ok := relWithin(pathAbs, rootAbs); ok {
		return path
	}
	pathReal, err := filepath.EvalSymlinks(pathAbs)
	if err != nil {
		pathReal = pathAbs
	}
	if rel, ok := relWithin(pathReal, rootReal); ok {
		if rootAbs != rootReal {
			return filepath.Join(rootAbs, rel)
		}
		return path
	}
	if alias := aliasUnder(rootAbs, pathReal); alias != "" {
		return alias
	}
	return path
}

func aliasUnder(dir, pathReal string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	// Check links in this folder first so a direct link wins over a nested
	// one and a large folder of ordinary files is not walked needlessly.
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		target, err := filepath.EvalSymlinks(full)
		if err != nil {
			continue
		}
		if rel, ok := relWithin(pathReal, target); ok {
			return filepath.Join(full, rel)
		}
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		full := filepath.Join(dir, name)
		info, err := entry.Info()
		if err != nil || !info.IsDir() {
			continue
		}
		if search.Ignored(name, true) {
			continue
		}
		if alias := aliasUnder(full, pathReal); alias != "" {
			return alias
		}
	}
	return ""
}

func relWithin(path, root string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." && path != root {
		return "", false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}
