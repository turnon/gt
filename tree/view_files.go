package tree

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FileListState is one pane's file list view state: the filter by name, its
// regular-expression switch, the workspace's files and the loading flag.
type FileListState struct {
	Query   *ui.Signal[string]
	Regex   *ui.Signal[bool]
	Files   *ui.Signal[[]File]
	Listing *ui.Signal[bool]
	ListRev *ui.Signal[int]

	filesKey string
	filesGen int
}

// FileListView draws the file list view: a field searching the workspace's
// files by name, and the files found, each showing its relative path.
type FileListView struct {
	m     *Model
	panes map[Key]*FileListState
}

// NewFileListView makes a file list view over a shared model. It registers
// itself to reload when watched folders change.
func NewFileListView(m *Model) *FileListView {
	v := &FileListView{m: m, panes: m.fileLists}
	m.listChanged = append(m.listChanged, v.ListChanged)
	return v
}

// Pane returns one tree pane's file list state, making it on first use.
func (v *FileListView) Pane(key Key) *FileListState {
	if st := v.panes[key]; st != nil {
		return st
	}
	st := &FileListState{
		Query:   ui.NewSignal(""),
		Regex:   ui.NewSignal(false),
		Files:   ui.NewSignalFunc[[]File](nil, nil),
		Listing: ui.NewSignal(false),
		ListRev: ui.NewSignal(0),
	}
	v.panes[key] = st
	return st
}

// ListChanged makes every file list pane reload its files.
func (v *FileListView) ListChanged() {
	for _, st := range v.panes {
		st.ListRev.Set(st.ListRev.Peek() + 1)
	}
}

// Body draws the file list view's body into the current parent.
func (v *FileListView) Body(key Key) {
	m := v.m
	st := v.Pane(key)
	ui.Watch(func() string {
		return fmt.Sprintf("%s\x00%d", m.rootsKey(), st.ListRev.Get())
	}, func(string, string) {
		v.load(st)
	})
	filter := ui.NewMemoFunc(func() treeFileFilter {
		files, err := filterTreeFiles(st.Files.Get(), st.Query.Get(), SearchOptions{Regex: st.Regex.Get()})
		if err != nil {
			return treeFileFilter{err: err.Error()}
		}
		return treeFileFilter{files: files}
	}, func(x, y treeFileFilter) bool {
		return x.err == y.err && slices.Equal(x.files, y.files)
	})
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(6), s.Padding(6, 8)).OnHover(func(in bool) {
		if in {
			m.touchTree(key)
		}
	}).Children(func() {
		field := ui.TextInput(st.Query).Search()
		field.Label("Search files")
		field.Placeholder("Search files by name")
		field.Style(sheetInput, s.Background(s.Transparent), s.Width(s.Fill), s.Padding(7, 34, 7, 10))
		field.Children(func() {
			ui.Row().Style(
				s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(4),
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(0),
			).Children(func() {
				ui.ToggleBase(st.Regex).Style(searchToggle).Label("Use regular expression").Tooltip("Use regular expression").Children(func() {
					ui.Text(".*").Style(s.FontSize(12))
				})
			})
		})
		ui.Show(func() bool { return st.Listing.Get() && len(st.Files.Get()) == 0 }, func() {
			ui.Text("Loading files…").Style(small)
		})
		ui.Show(func() bool { return !st.Listing.Get() && filter.Get().err != "" }, func() {
			ui.Text(func() string { return "Invalid regular expression: " + filter.Get().err }).Style(small)
		})
		ui.Show(func() bool {
			return !st.Listing.Get() && filter.Get().err == "" && st.Query.Get() != "" && len(filter.Get().files) == 0
		}, func() {
			ui.Text("No matching files").Style(small)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
				ui.For(func() []File { return filter.Get().files }, func(f File) string { return f.Path }, func(f File) {
					ui.Show(func() bool { return m.renamePath.Get() == f.Path }, func() {
						ui.Row().Style(pickRow, s.Padding(3, 6), s.Align(s.Center)).Children(func() {
							m.renameField(f.Path)
						})
					}, func() {
						ui.Button("").Style(pickRow, s.Padding(3, 6)).Label(f.Rel).
							PopoverMenu(m.pathMenu(f.Path, f.Rel, true)).Children(func() {
							ui.Spans(func() []ui.Span {
								return highlightFileSpans(f, st.Query.Get(), SearchOptions{Regex: st.Regex.Get()})
							}).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0.01), s.MaxLines(1))
						}).OnClick(func() {
							m.openFile(f.Path)
						})
					})
				})
			})
		})
	})
}

// highlightFileSpans highlights the matches of query in a file's name,
// leaving the folders before the relative path unmarked.
func highlightFileSpans(f File, query string, opts SearchOptions) []ui.Span {
	base := filepath.Base(f.Path)
	prefix := strings.TrimSuffix(f.Rel, base)
	spans := highlightSpans(base, query, opts)
	if prefix == "" {
		return spans
	}
	return append([]ui.Span{{Text: prefix}}, spans...)
}

// treeFileFilter is the files a file list search found, or why its regular
// expression is invalid.
type treeFileFilter struct {
	files []File
	err   string
}

// filterTreeFiles keeps the files whose name matches query, ignoring case
// unless query is a regular expression. A blank query matches nothing.
func filterTreeFiles(files []File, query string, opts SearchOptions) ([]File, error) {
	if query == "" {
		return nil, nil
	}
	re, err := opts.Compile(query)
	if err != nil {
		return nil, err
	}
	var out []File
	for _, f := range files {
		if re.MatchString(filepath.Base(f.Path)) {
			out = append(out, f)
		}
	}
	return out, nil
}

// load lists the active workspace's files by name off the main thread,
// dropping the results of an earlier listing that finish later.
func (v *FileListView) load(st *FileListState) {
	m := v.m
	roots := m.activeRootPaths()
	key := strings.Join(roots, "\x00")
	st.filesGen++
	gen := st.filesGen
	if st.filesKey != key {
		st.filesKey = key
		st.Files.Set(nil)
	}
	if len(roots) == 0 {
		st.Listing.Set(false)
		return
	}
	st.Listing.Set(true)
	go func() {
		files := m.backend.ListWorkspaceFiles(roots)
		m.post(func() {
			if st.filesGen != gen {
				return
			}
			st.Files.Set(files)
			st.Listing.Set(false)
		})
	}()
}
