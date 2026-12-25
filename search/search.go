// Package search finds and replaces text in the files of a workspace.
package search

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Ignored skips what the tree hides and the folders that hold more than a
// walk should follow: hidden entries, as .git, and node_modules.
func Ignored(path string, isDir bool) bool {
	name := filepath.Base(filepath.FromSlash(path))
	if strings.HasPrefix(name, ".") {
		return true
	}
	return isDir && name == "node_modules"
}

// Match is one occurrence of the query in a workspace file: its path, line
// (from 0), byte column and length, and the line shown in the results.
type Match struct {
	Path      string
	Rel       string
	Line      int
	Col       int
	Length    int
	Text      string
	Query     string
	MatchCase bool
	Regex     bool
}

// Key is the match's key in the results list.
func (m Match) Key() string {
	return fmt.Sprintf("%s:%d:%d", m.Path, m.Line, m.Col)
}

// Group is one file's matches in the results, in the order the files were
// searched.
type Group struct {
	Path    string
	Rel     string
	Matches []Match
}

// GroupMatches groups matches by file, keeping their order.
func GroupMatches(matches []Match) []Group {
	var groups []Group
	at := map[string]int{}
	for _, m := range matches {
		i, ok := at[m.Path]
		if !ok {
			i = len(groups)
			at[m.Path] = i
			groups = append(groups, Group{Path: m.Path, Rel: m.Rel})
		}
		groups[i].Matches = append(groups[i].Matches, m)
	}
	return groups
}

// Options are how a search matches: case sensitively, and the query as a
// regular expression.
type Options struct {
	MatchCase bool
	Regex     bool
}

// Compile turns query into the expression it searches with.
func (o Options) Compile(query string) (*regexp.Regexp, error) {
	pattern := query
	if !o.Regex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if !o.MatchCase {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern)
}

// Search finds query in the files under roots, skipping hidden entries,
// node_modules, binaries and files too large to search. It returns the
// matches and how many files hold them.
func Search(roots []string, query string, opts Options) ([]Match, int, error) {
	if query == "" {
		return nil, 0, nil
	}
	re, err := opts.Compile(query)
	if err != nil {
		return nil, 0, err
	}
	var matches []Match
	files := 0
	walkWorkspaceFiles(roots, func(path, rel string, data []byte) bool {
		content := string(data)
		locs := re.FindAllStringIndex(content, treeSearchLimit-len(matches))
		if len(locs) == 0 {
			return true
		}
		files++
		line, lineStart, scan := 0, 0, 0
		for _, loc := range locs {
			if len(matches) >= treeSearchLimit {
				break
			}
			at, end := loc[0], loc[1]
			seg := content[scan:at]
			line += strings.Count(seg, "\n")
			if nl := strings.LastIndexByte(seg, '\n'); nl >= 0 {
				lineStart = scan + nl + 1
			}
			scan = at
			lineEnd := len(content)
			if nl := strings.IndexByte(content[at:], '\n'); nl >= 0 {
				lineEnd = at + nl
			}
			text := strings.TrimRight(strings.TrimSpace(content[lineStart:lineEnd]), "\r")
			matches = append(matches, Match{
				Path:      path,
				Rel:       filepath.ToSlash(rel),
				Line:      line,
				Col:       at - lineStart,
				Length:    end - at,
				Text:      TruncateRunes(text, 160),
				Query:     query,
				MatchCase: opts.MatchCase,
				Regex:     opts.Regex,
			})
		}
		return len(matches) < treeSearchLimit
	})
	return matches, files, nil
}

// ReplacedFile is a file search and replace rewrote, with its new text so
// the editors showing it follow.
type ReplacedFile struct {
	Path string
	Text string
}

// Replace replaces every occurrence of query with replacement in the files
// under roots, returning the rewritten files, how many matches and files
// changed, and the first write error.
func Replace(roots []string, query, replacement string, opts Options) ([]ReplacedFile, int, int, error) {
	if query == "" || query == replacement {
		return nil, 0, 0, nil
	}
	re, err := opts.Compile(query)
	if err != nil {
		return nil, 0, 0, err
	}
	var changed []ReplacedFile
	matches, files := 0, 0
	var firstErr error
	replaced := map[string]bool{}
	walkWorkspaceFiles(roots, func(path, rel string, data []byte) bool {
		// The same file may be reached through more than one linked folder;
		// rewrite it once, so a replacement holding the query cannot stack.
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			real = path
		}
		if replaced[real] {
			return true
		}
		replaced[real] = true
		content := string(data)
		count := len(re.FindAllStringIndex(content, -1))
		if count == 0 {
			return true
		}
		var next string
		switch {
		case opts.Regex:
			next = re.ReplaceAllString(content, replacement)
		case opts.MatchCase:
			next = strings.ReplaceAll(content, query, replacement)
		default:
			next = re.ReplaceAllStringFunc(content, func(string) string { return replacement })
		}
		info, err := os.Stat(path)
		if err == nil {
			err = os.WriteFile(path, []byte(next), info.Mode().Perm())
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return true
		}
		matches += count
		files++
		changed = append(changed, ReplacedFile{Path: path, Text: next})
		return true
	})
	return changed, matches, files, firstErr
}

const (
	// treeSearchLimit bounds the matches a search keeps.
	treeSearchLimit = 500
	// treeSearchFileLimit skips files too large to search.
	treeSearchFileLimit = 2 << 20
)

// walkWorkspaceFiles reads the regular files under roots for search and
// replace, skipping what the tree hides and files that are binary or too
// large. It follows symlinks to folders and files, as the tree lists them,
// and keeps to the folders on the walk's path so a link back up the tree
// cannot loop while a folder linked under another name is walked too.
// fn returns false to stop walking.
func walkWorkspaceFiles(roots []string, fn func(path, rel string, data []byte) bool) {
	stop := false
	for _, root := range roots {
		if stop {
			break
		}
		ancestors := map[string]bool{}
		walkWorkspaceDir(root, root, ancestors, &stop, fn)
	}
}

// walkWorkspaceDir walks one folder of a workspace root, following links to
// folders and tracking the folders on the walk's path by what they resolve
// to.
func walkWorkspaceDir(root, dir string, ancestors map[string]bool, stop *bool, fn func(path, rel string, data []byte) bool) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || ancestors[real] {
		return
	}
	ancestors[real] = true
	defer delete(ancestors, real)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if *stop {
			return
		}
		path := filepath.Join(dir, entry.Name())
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			rel = path
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			info, err = os.Stat(path)
			if err != nil {
				continue
			}
		}
		if Ignored(filepath.ToSlash(rel), info.IsDir()) {
			continue
		}
		if info.IsDir() {
			walkWorkspaceDir(root, path, ancestors, stop, fn)
			continue
		}
		if !info.Mode().IsRegular() || info.Size() > treeSearchFileLimit {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil || IsBinaryFile(data) {
			continue
		}
		if !fn(path, rel, data) {
			*stop = true
			return
		}
	}
}

// File is one file under a workspace root: its absolute path and its path
// relative to the root, slashed.
type File struct {
	Path string `json:"path"`
	Rel  string `json:"rel"`
}

// ListFiles lists the regular files under roots by name, skipping hidden
// entries and node_modules like Search does. It follows symlinks to folders
// and files, keeping to the folders on the walk's path so a link back up the
// tree cannot loop while a folder linked under another name is listed too,
// and sorts the files by relative path, case-insensitively.
func ListFiles(roots []string) []File {
	files := []File{}
	for _, root := range roots {
		ancestors := map[string]bool{}
		walkWorkspaceNames(root, root, ancestors, func(path, rel string) {
			files = append(files, File{Path: path, Rel: filepath.ToSlash(rel)})
		})
	}
	sort.SliceStable(files, func(i, j int) bool {
		a, b := strings.ToLower(files[i].Rel), strings.ToLower(files[j].Rel)
		if a != b {
			return a < b
		}
		if files[i].Rel != files[j].Rel {
			return files[i].Rel < files[j].Rel
		}
		return files[i].Path < files[j].Path
	})
	return files
}

// walkWorkspaceNames walks one folder of a workspace root, following links
// to folders and tracking the folders on the walk's path by what they resolve
// to.
func walkWorkspaceNames(root, dir string, ancestors map[string]bool, fn func(path, rel string)) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || ancestors[real] {
		return
	}
	ancestors[real] = true
	defer delete(ancestors, real)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			rel = path
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			info, err = os.Stat(path)
			if err != nil {
				continue
			}
		}
		if Ignored(filepath.ToSlash(rel), info.IsDir()) {
			continue
		}
		if info.IsDir() {
			walkWorkspaceNames(root, path, ancestors, fn)
			continue
		}
		if info.Mode().IsRegular() {
			fn(path, rel)
		}
	}
}

// IsBinaryFile reports whether data looks binary, having a NUL byte near its
// start.
func IsBinaryFile(data []byte) bool {
	n := min(len(data), 8192)
	for _, b := range data[:n] {
		if b == 0 {
			return true
		}
	}
	return false
}

// TruncateRunes cuts s to at most n runes, marking the cut with an ellipsis.
func TruncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
