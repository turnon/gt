package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// dirEntry is one entry of a folder listing sent to a remote client.
type dirEntry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

// fileStat is what the app needs of a file's stat: whether it is a folder and
// how large it is.
type fileStat struct {
	Dir  bool  `json:"dir"`
	Size int64 `json:"size"`
}

// backend is where the app gets its files, git state and search from. The
// local backend reads the machine the window runs on; the remote backend
// asks the server over its WebSocket. Everything that changes the server's
// files goes through one of these methods, so a client never touches the
// workspace's files itself.
type backend interface {
	ResolveWorkspace(input string) (string, error)
	ReadDir(dir string) ([]dirEntry, error)
	Stat(path string) (fileStat, error)
	ReadFile(path string) ([]byte, error)
	WriteFileAtomic(path string, data []byte) error
	GitStatus(root string) map[string]fileChange
	GitHeadCommit(root string) string
	GitHeadText(path string) (string, bool)
	SearchWorkspace(roots []string, query string, opts treeSearchOptions) ([]treeSearchMatch, int, error)
	ReplaceWorkspace(roots []string, query, replacement string, opts treeSearchOptions) ([]replacedFile, int, int, error)
	ReadReferenceFile(path string) (string, bool)
}

// localBackend runs every operation on this machine, as gt did before remote
// mode existed.
type localBackend struct{}

func (localBackend) ResolveWorkspace(input string) (string, error) {
	return resolveWorkspace(input)
}

func (localBackend) ReadDir(dir string) ([]dirEntry, error) {
	return readDirEntries(dir)
}

func (localBackend) Stat(path string) (fileStat, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileStat{}, err
	}
	return fileStat{Dir: info.IsDir(), Size: info.Size()}, nil
}

func (localBackend) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func (localBackend) WriteFileAtomic(path string, data []byte) error {
	return writeFileAtomic(path, data)
}

func (localBackend) GitStatus(root string) map[string]fileChange {
	return gitStatus(root)
}

func (localBackend) GitHeadCommit(root string) string {
	return gitHeadCommit(root)
}

func (localBackend) GitHeadText(path string) (string, bool) {
	return gitHeadText(path)
}

func (localBackend) SearchWorkspace(roots []string, query string, opts treeSearchOptions) ([]treeSearchMatch, int, error) {
	return searchWorkspace(roots, query, opts)
}

func (localBackend) ReplaceWorkspace(roots []string, query, replacement string, opts treeSearchOptions) ([]replacedFile, int, int, error) {
	return replaceWorkspace(roots, query, replacement, opts)
}

func (localBackend) ReadReferenceFile(path string) (string, bool) {
	return readReferenceFile(path)
}

// readDirEntries lists dir as the tree shows it: hidden entries left out,
// folders first then files, both by name and case-insensitively, with a
// symlink to a folder counted as a folder.
func readDirEntries(dir string) ([]dirEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return noEntries, err
	}
	dirs := make([]dirEntry, 0, len(entries))
	files := make([]dirEntry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		isDir := entry.IsDir()
		if !isDir && entry.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				isDir = true
			}
		}
		e := dirEntry{Name: name, Dir: isDir}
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

// noEntries is what an unreadable folder's listing is: non-nil, so callers
// can append without a nil check.
var noEntries = []dirEntry{}

// sortEntries puts entries by name, case-insensitively.
func sortEntries(entries []dirEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if la != lb {
			return la < lb
		}
		return a.Name < b.Name
	})
}

// fileNodesFromEntries makes tree rows for a folder's entries, as the local
// tree does.
func fileNodesFromEntries(dir string, entries []dirEntry) []*fileNode {
	nodes := make([]*fileNode, 0, len(entries))
	for _, e := range entries {
		nodes = append(nodes, newFileNode(filepath.Join(dir, e.Name), e.Name, e.Dir, false))
	}
	return nodes
}

// writeFileAtomic writes data to path through a temporary file and a rename,
// following a symlink to the file it points at and keeping the file's mode,
// as an editor save does.
func writeFileAtomic(target string, data []byte) error {
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".*-tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if info, err := os.Stat(target); err == nil {
		_ = os.Chmod(name, info.Mode().Perm())
	}
	return os.Rename(name, target)
}
