package tree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Entry is one entry of a folder listing.
type Entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

// Stat is what the tree needs of a file's stat: whether it is a folder and
// how large it is.
type Stat struct {
	Dir  bool  `json:"dir"`
	Size int64 `json:"size"`
}

// Backend is where the tree views get their files, git state, search results
// and file operations from. A window on the local machine can use Local; a
// window connected to a remote server can implement it over its connection.
type Backend interface {
	ReadDir(dir string) ([]Entry, error)
	Stat(path string) (Stat, error)
	Rename(oldPath, newPath string) error
	Trash(path string) error
	GitStatus(root string) map[string]Change
	ListWorkspaceFiles(roots []string) []File
	SearchWorkspace(ctx context.Context, roots []string, query string, opts SearchOptions) ([]Match, int, error)
	ReplaceWorkspace(roots []string, query, replacement string, opts SearchOptions) ([]ReplacedFile, int, int, error)
}

// Local runs every tree operation on this machine.
type Local struct{}

// ReadDir lists dir as the tree shows it: hidden entries included, folders
// first then files, both by name and case-insensitively, with a symlink to a
// folder counted as a folder.
func (Local) ReadDir(dir string) ([]Entry, error) {
	return ReadDirEntries(dir)
}

func (Local) Stat(path string) (Stat, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Stat{}, err
	}
	return Stat{Dir: info.IsDir(), Size: info.Size()}, nil
}

func (Local) Rename(oldPath, newPath string) error {
	return renamePath(oldPath, newPath)
}

func (Local) Trash(path string) error {
	return trashPath(path)
}

func (Local) GitStatus(root string) map[string]Change {
	return localStatus(root)
}

func (Local) ListWorkspaceFiles(roots []string) []File {
	return listFiles(roots)
}

func (Local) SearchWorkspace(ctx context.Context, roots []string, query string, opts SearchOptions) ([]Match, int, error) {
	return searchContext(ctx, roots, query, opts)
}

func (Local) ReplaceWorkspace(roots []string, query, replacement string, opts SearchOptions) ([]ReplacedFile, int, int, error) {
	return replaceFiles(roots, query, replacement, opts)
}

// ReadDirEntries lists dir as the tree shows it: hidden entries included,
// folders first then files, both by name and case-insensitively, with a
// symlink to a folder counted as a folder.
func ReadDirEntries(dir string) ([]Entry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []Entry{}, err
	}
	dirs := make([]Entry, 0, len(entries))
	files := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(dir, name)
		isDir := entry.IsDir()
		if !isDir && entry.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				isDir = true
			}
		}
		e := Entry{Name: name, Dir: isDir}
		if isDir {
			dirs = append(dirs, e)
		} else {
			files = append(files, e)
		}
	}
	sortEntries(dirs)
	sortEntries(files)
	return append(dirs, files...), nil
}

// sortEntries puts entries by name, case-insensitively.
func sortEntries(entries []Entry) {
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if la != lb {
			return la < lb
		}
		return a.Name < b.Name
	})
}

// renamePath renames oldPath to newPath, refusing to replace an existing
// file or folder. A case-only rename of the same file is allowed.
func renamePath(oldPath, newPath string) error {
	if oldPath == newPath {
		return nil
	}
	if info, err := os.Lstat(newPath); err == nil {
		if oldInfo, err := os.Lstat(oldPath); err != nil || !os.SameFile(info, oldInfo) {
			return fmt.Errorf("%s already exists", newPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(oldPath, newPath)
}
