package main

import (
	"context"

	"github.com/turnon/gt/backend"
	"github.com/turnon/gt/git"
	"github.com/turnon/gt/search"
	"github.com/turnon/gt/tree"
)

// treeBackend adapts the window's backend to the tree package's smaller
// backend interface and its own value types.
type treeBackend struct{ b backend.Backend }

func newTreeBackend(b backend.Backend) treeBackend { return treeBackend{b: b} }

func (t treeBackend) ReadDir(dir string) ([]tree.Entry, error) {
	entries, err := t.b.ReadDir(dir)
	out := make([]tree.Entry, len(entries))
	for i, e := range entries {
		out[i] = tree.Entry{Name: e.Name, Dir: e.Dir}
	}
	return out, err
}

func (t treeBackend) Stat(path string) (tree.Stat, error) {
	st, err := t.b.Stat(path)
	return tree.Stat{Dir: st.Dir, Size: st.Size}, err
}

func (t treeBackend) Rename(oldPath, newPath string) error { return t.b.Rename(oldPath, newPath) }

func (t treeBackend) Trash(path string) error { return t.b.Trash(path) }

func (t treeBackend) GitStatus(root string) map[string]tree.Change {
	changes := t.b.GitStatus(root)
	if changes == nil {
		return nil
	}
	out := make(map[string]tree.Change, len(changes))
	for path, c := range changes {
		out[path] = gitToTreeChange(c)
	}
	return out
}

func (t treeBackend) ListWorkspaceFiles(roots []string) []tree.File {
	files := t.b.ListWorkspaceFiles(roots)
	out := make([]tree.File, len(files))
	for i, f := range files {
		out[i] = tree.File{Path: f.Path, Rel: f.Rel}
	}
	return out
}

func (t treeBackend) SearchWorkspace(ctx context.Context, roots []string, query string, opts tree.SearchOptions) ([]tree.Match, int, error) {
	matches, files, err := t.b.SearchWorkspace(ctx, roots, query, treeToSearchOptions(opts))
	if err != nil {
		return nil, files, err
	}
	out := make([]tree.Match, len(matches))
	for i, m := range matches {
		out[i] = tree.Match{
			Path:      m.Path,
			Rel:       m.Rel,
			Line:      m.Line,
			Col:       m.Col,
			Length:    m.Length,
			Text:      m.Text,
			Query:     m.Query,
			MatchCase: m.MatchCase,
			Regex:     m.Regex,
		}
	}
	return out, files, nil
}

func (t treeBackend) ReplaceWorkspace(roots []string, query, replacement string, opts tree.SearchOptions) ([]tree.ReplacedFile, int, int, error) {
	changed, matches, files, err := t.b.ReplaceWorkspace(roots, query, replacement, treeToSearchOptions(opts))
	out := make([]tree.ReplacedFile, len(changed))
	for i, ch := range changed {
		out[i] = tree.ReplacedFile{Path: ch.Path, Text: ch.Text}
	}
	return out, matches, files, err
}

func treeToSearchOptions(opts tree.SearchOptions) search.Options {
	return search.Options{MatchCase: opts.MatchCase, Regex: opts.Regex}
}

func gitToTreeChange(c git.Change) tree.Change {
	switch c {
	case git.Modified:
		return tree.Modified
	case git.Added:
		return tree.Added
	case git.Untracked:
		return tree.Untracked
	case git.Renamed:
		return tree.Renamed
	case git.Deleted:
		return tree.Deleted
	case git.Conflicted:
		return tree.Conflicted
	default:
		return tree.Clean
	}
}

func treeToGitChange(c tree.Change) git.Change {
	switch c {
	case tree.Modified:
		return git.Modified
	case tree.Added:
		return git.Added
	case tree.Untracked:
		return git.Untracked
	case tree.Renamed:
		return git.Renamed
	case tree.Deleted:
		return git.Deleted
	case tree.Conflicted:
		return git.Conflicted
	default:
		return git.Clean
	}
}
