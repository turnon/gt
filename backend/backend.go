// Package backend is where the app gets its files, git state and search
// from: the local machine, or (in remote mode) the remote package's client.
package backend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/turnon/gt/git"
	"github.com/turnon/gt/search"
)

// Entry is one entry of a folder listing sent to a remote client.
type Entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

// Stat is what the app needs of a file's stat: whether it is a folder and how
// large it is.
type Stat struct {
	Dir  bool  `json:"dir"`
	Size int64 `json:"size"`
}

// Backend is where the app gets its files, git state and search from. The
// local backend reads the machine the window runs on; the remote backend asks
// the server over its WebSocket. Everything that changes the server's files
// goes through one of these methods, so a client never touches the
// workspace's files itself.
type Backend interface {
	ResolveWorkspace(input string) (string, error)
	ReadDir(dir string) ([]Entry, error)
	Stat(path string) (Stat, error)
	ReadFile(path string) ([]byte, error)
	WriteFileAtomic(path string, data []byte) error
	Rename(oldPath, newPath string) error
	Trash(path string) error
	GitStatus(root string) map[string]git.Change
	GitHeadCommit(root string) string
	GitHeadState(root string) string
	GitHeadText(path string) (string, bool)
	ListWorkspaceFiles(roots []string) []search.File
	SearchWorkspace(ctx context.Context, roots []string, query string, opts search.Options) ([]search.Match, int, error)
	ReplaceWorkspace(roots []string, query, replacement string, opts search.Options) ([]search.ReplacedFile, int, int, error)
	ReadReferenceFile(path string) (string, bool)
}

// Local runs every operation on this machine, as gt did before remote mode
// existed.
type Local struct{}

func (Local) ResolveWorkspace(input string) (string, error) {
	return ResolveWorkspace(input)
}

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

func (Local) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func (Local) WriteFileAtomic(path string, data []byte) error {
	return WriteFileAtomic(path, data)
}

func (Local) Rename(oldPath, newPath string) error {
	return RenamePath(oldPath, newPath)
}

func (Local) Trash(path string) error {
	return TrashPath(path)
}

func (Local) GitStatus(root string) map[string]git.Change {
	return git.Status(root)
}

func (Local) GitHeadCommit(root string) string {
	return git.HeadCommit(root)
}

func (Local) GitHeadState(root string) string {
	return git.HeadState(root)
}

func (Local) GitHeadText(path string) (string, bool) {
	return git.HeadText(path)
}

func (Local) ListWorkspaceFiles(roots []string) []search.File {
	return search.ListFiles(roots)
}

func (Local) SearchWorkspace(ctx context.Context, roots []string, query string, opts search.Options) ([]search.Match, int, error) {
	return search.SearchContext(ctx, roots, query, opts)
}

func (Local) ReplaceWorkspace(roots []string, query, replacement string, opts search.Options) ([]search.ReplacedFile, int, int, error) {
	return search.Replace(roots, query, replacement, opts)
}

func (Local) ReadReferenceFile(path string) (string, bool) {
	return ReadReferenceFile(path)
}

// ReadDirEntries lists dir as the tree shows it: hidden entries included,
// folders first then files, both by name and case-insensitively, with a
// symlink to a folder counted as a folder.
func ReadDirEntries(dir string) ([]Entry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return noEntries, err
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

// noEntries is what an unreadable folder's listing is: non-nil, so callers
// can append without a nil check.
var noEntries = []Entry{}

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

// RenamePath renames oldPath to newPath, refusing to replace an existing
// file or folder. A case-only rename of the same file is allowed.
func RenamePath(oldPath, newPath string) error {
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

// WriteFileAtomic writes data to path through a temporary file and a rename,
// following a symlink to the file it points at and keeping the file's mode,
// as an editor save does.
func WriteFileAtomic(target string, data []byte) error {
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

// ExpandUserPath expands a leading ~ to the home directory.
func ExpandUserPath(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

// NormalizeWorkspacePath expands ~, makes a path absolute, and trims it. gt
// uses the folder path as its workspace ID.
func NormalizeWorkspacePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = ExpandUserPath(path)
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return path
}

// ResolveWorkspace turns the folder typed in gt's new-tab panel into a
// workspace ID: its normalized, existing folder path.
func ResolveWorkspace(input string) (string, error) {
	path := NormalizeWorkspacePath(input)
	if path == "" {
		return "", fmt.Errorf("Choose a folder for the workspace.")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("cannot use %s: %v", path, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", path)
	}
	return path, nil
}

// referenceFileLimit is how large a referenced file may be to load into the
// references preview.
const referenceFileLimit = 4 << 20

// ReadReferenceFile reads a file small enough for the preview, returning
// false for folders, binary files, huge files, and read errors.
func ReadReferenceFile(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > referenceFileLimit {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil || search.IsBinaryFile(data) {
		return "", false
	}
	return string(data), true
}
