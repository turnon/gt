package main

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/search"
)

// What a tree pane shows: the workspace's file tree, or search and replace.
const (
	treeModeFiles = iota
	treeModeSearch
)

// treePane is one tree pane's state: which view it shows, and the fields and
// results of its search and replace view.
type treePane struct {
	mode        *ui.Signal[int]
	query       *ui.Signal[string]
	replacement *ui.Signal[string]
	results     *ui.Signal[[]search.Group]
	status      *ui.Signal[string]
	searching   *ui.Signal[bool]
	matchCase   *ui.Signal[bool]
	regex       *ui.Signal[bool]
	collapsed   *ui.Set[string]
	gen         int
}

// treeStateAt returns one tree pane's state, making it on first use.
func (a *app) treeStateAt(key paneKey) *treePane {
	if st := a.treePanes[key]; st != nil {
		return st
	}
	if a.treePanes == nil {
		a.treePanes = map[paneKey]*treePane{}
	}
	st := &treePane{
		mode:        ui.NewSignal(treeModeFiles),
		query:       ui.NewSignal(""),
		replacement: ui.NewSignal(""),
		results:     ui.NewSignalFunc[[]search.Group](nil, nil),
		status:      ui.NewSignal(""),
		searching:   ui.NewSignal(false),
		matchCase:   ui.NewSignal(false),
		regex:       ui.NewSignal(false),
		collapsed:   ui.NewSet[string](),
	}
	a.treePanes[key] = st
	return st
}

// highlightSpans splits text into runs, marking each match of query with
// the accent background.
func highlightSpans(text, query string, opts search.Options) []ui.Span {
	if query == "" {
		return []ui.Span{{Text: text}}
	}
	re, err := opts.Compile(query)
	if err != nil {
		return []ui.Span{{Text: text}}
	}
	locs := re.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return []ui.Span{{Text: text}}
	}
	var spans []ui.Span
	cut := s.Of(s.Background(s.Palette.Accent.Alpha(0.35)), s.TextColor(s.Palette.Text))
	from := 0
	for _, loc := range locs {
		at, end := loc[0], loc[1]
		if at == end {
			continue
		}
		if at > from {
			spans = append(spans, ui.Span{Text: text[from:at]})
		}
		spans = append(spans, ui.Span{Text: text[at:end], Style: cut})
		from = end
	}
	if from < len(text) {
		spans = append(spans, ui.Span{Text: text[from:]})
	}
	if len(spans) == 0 {
		return []ui.Span{{Text: text}}
	}
	return spans
}

// treeSearchRootsKey identifies the active tree roots, so a search runs
// again when the workspace changes.
func (a *app) treeSearchRootsKey() string {
	roots := a.activeTreeRoots()
	var b strings.Builder
	for i, root := range roots {
		if i > 0 {
			b.WriteByte(0)
		}
		b.WriteString(root.Path)
	}
	return b.String()
}

// activeTreeRootPaths lists the active tree roots' paths.
func (a *app) activeTreeRootPaths() []string {
	roots := a.activeTreeRoots()
	paths := make([]string, len(roots))
	for i, root := range roots {
		paths[i] = root.Path
	}
	return paths
}

// treePaneBody shows the file tree or search and replace, as the pane's
// header tags choose.
func (a *app) treePaneBody(key paneKey) {
	st := a.treeStateAt(key)
	ui.Show(func() bool { return st.mode.Get() == treeModeFiles }, func() {
		a.workspaceTree()
	}, func() {
		a.treeSearchBody(key, st)
	})
}

// treeSearchBody is the search and replace view of a tree pane: fields for
// the query and replacement, a button replacing every match in the
// workspace, and the matches found, each opening its file at the match when
// clicked.
func (a *app) treeSearchBody(key paneKey, st *treePane) {
	ui.Watch(func() string {
		return fmt.Sprintf("%s\x00%t\x00%t\x00%s", st.query.Get(), st.matchCase.Get(), st.regex.Get(), a.treeSearchRootsKey())
	}, func(string, string) {
		a.runTreeSearch(st)
	})
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(6), s.Padding(6, 8)).Children(func() {
		queryField := ui.TextInput(st.query).Search()
		queryField.Label("Search")
		queryField.Placeholder("Search")
		queryField.Style(sheetInput, s.Background(s.Transparent), s.Width(s.Fill), s.Padding(7, 54, 7, 10))
		queryField.OnSubmit(func() { a.runTreeSearch(st) })
		queryField.Children(func() {
			ui.Row().Style(
				s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(4),
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(0),
			).Children(func() {
				ui.ToggleBase(st.matchCase).Style(searchToggle).Label("Match case").Tooltip("Match case").Children(func() {
					ui.Text("Aa").Style(s.FontSize(12))
				})
				ui.ToggleBase(st.regex).Style(searchToggle).Label("Use regular expression").Tooltip("Use regular expression").Children(func() {
					ui.Text(".*").Style(s.FontSize(12))
				})
			})
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			replace := ui.TextInput(st.replacement)
			replace.Label("Replace with")
			replace.Placeholder("Replace with")
			replace.Style(sheetInput, s.Background(s.Transparent), s.Grow(1), s.MinWidth(0.01))
			replace.OnSubmit(func() { a.replaceInTreePane(st) })
			ui.ButtonBase().Style(replaceAllButton).Label("Replace all").Tooltip("Replace all").
				OnClick(func() { a.replaceInTreePane(st) }).Children(func() {
				ui.Icon(replaceAllIcon).Style(s.Width(14), s.Height(14))
			})
		})
		ui.Show(func() bool { return st.searching.Get() }, func() {
			ui.Text("Searching…").Style(small)
		})
		ui.Show(func() bool { return !st.searching.Get() && st.status.Get() != "" }, func() {
			ui.Text(st.status).Style(small)
		})
		ui.Show(func() bool { return st.query.Get() == "" && len(st.results.Get()) == 0 }, func() {
			ui.Text("Search the workspace, and replace every match.").Style(small)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.For(st.results, func(g search.Group) string { return g.Path }, func(g search.Group) {
					ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
						ui.Row().Style(
							s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Width(s.Fill), s.Padding(2, 4),
							s.Position(s.Sticky), s.Top(0), s.Background(s.Palette.Background),
						).Children(func() {
							ui.ButtonBase().Style(treeGroupToggle).Label(func() string {
								if st.collapsed.Has(g.Path) {
									return "Expand " + g.Rel
								}
								return "Collapse " + g.Rel
							}).OnClick(func() {
								st.collapsed.Toggle(g.Path)
							}).Children(func() {
								ui.Icon(func() *ui.SVG {
									if st.collapsed.Has(g.Path) {
										return chevronRightIcon
									}
									return chevronDownIcon
								}).Style(s.Width(12), s.Height(12))
							})
							ui.Text(g.Rel).Style(s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0.01), s.MaxLines(1)).Tooltip(g.Path)
							ui.Text(strconv.Itoa(len(g.Matches))).Style(small, s.NoShrink(true))
						})
						ui.Show(func() bool { return !st.collapsed.Has(g.Path) }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
								ui.For(g.Matches, func(m search.Match) string { return m.Key() }, func(m search.Match) {
									label := g.Rel + ":" + strconv.Itoa(m.Line+1)
									ui.Button("").Style(pickRow, s.Padding(3, 6, 3, 26)).Label(label).Children(func() {
										ui.Spans(highlightSpans(m.Text, m.Query, search.Options{MatchCase: m.MatchCase, Regex: m.Regex})).Style(
											s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted),
											s.Grow(1), s.MinWidth(0.01), s.MaxLines(1),
										)
									}).OnClick(func() {
										a.openEditorSelection(m.Path, m.Line, m.Col, m.Length)
									})
								})
							})
						})
					})
				})
			})
		})
	})
}

// runTreeSearch searches the workspace for the pane's query off the main
// thread, dropping the results of an earlier query that finish later.
func (a *app) runTreeSearch(st *treePane) {
	st.gen++
	gen := st.gen
	query := st.query.Peek()
	if query == "" {
		st.searching.Set(false)
		st.results.Set(nil)
		st.status.Set("")
		return
	}
	roots := a.activeTreeRootPaths()
	st.results.Set(nil)
	st.searching.Set(true)
	st.status.Set("")
	opts := search.Options{MatchCase: st.matchCase.Peek(), Regex: st.regex.Peek()}
	go func() {
		matches, files, err := a.backend.SearchWorkspace(roots, query, opts)
		a.post(func() {
			if st.gen != gen {
				return
			}
			st.searching.Set(false)
			if err != nil {
				st.results.Set(nil)
				st.status.Set("Invalid regular expression: " + err.Error())
				return
			}
			st.results.Set(search.GroupMatches(matches))
			if len(matches) == 0 {
				st.status.Set("No results")
				return
			}
			st.status.Set(fmt.Sprintf("%s in %s", pluralCount(len(matches), "match", "matches"), pluralCount(files, "file", "files")))
		})
	}()
}

// replaceInTreePane replaces every query match in the workspace with the
// replacement, off the main thread, then refreshes the search.
func (a *app) replaceInTreePane(st *treePane) {
	query := st.query.Peek()
	if query == "" {
		st.status.Set("Enter a search query.")
		return
	}
	replacement := st.replacement.Peek()
	if query == replacement {
		st.status.Set("The search and replacement are the same.")
		return
	}
	roots := a.activeTreeRootPaths()
	st.gen++
	gen := st.gen
	st.searching.Set(true)
	st.status.Set("")
	opts := search.Options{MatchCase: st.matchCase.Peek(), Regex: st.regex.Peek()}
	go func() {
		changed, matches, files, err := a.backend.ReplaceWorkspace(roots, query, replacement, opts)
		a.post(func() {
			if st.gen != gen {
				return
			}
			for _, ch := range changed {
				a.applyReplacedFile(ch)
			}
			var msg string
			switch {
			case err != nil:
				msg = fmt.Sprintf("Replaced %s, then failed: %v", pluralCount(matches, "match", "matches"), err)
			case matches == 0:
				msg = "No matches to replace"
			default:
				msg = fmt.Sprintf("Replaced %s in %s", pluralCount(matches, "match", "matches"), pluralCount(files, "file", "files"))
			}
			st.status.Set(msg)
			a.toast(msg)
			a.refreshGitStatus()
			a.runTreeSearch(st)
		})
	}()
}

// applyReplacedFile brings an open editor of a rewritten file in line with
// its new text, unless the editor has unsaved changes of its own.
func (a *app) applyReplacedFile(ch search.ReplacedFile) {
	for _, f := range a.editors.tabsAt(ch.Path) {
		if !f.loaded || f.State.Buffer.Modified() || len(ch.Text) > editorReadLimit {
			continue
		}
		f.State.Buffer.Reset(ch.Text)
		f.State.ReadOnly = false
		f.Truncated.Set(false)
		f.Modified.Set(false)
		f.State.Refresh()
		a.languageServers.syncDocument(f)
	}
}

// pluralCount formats n with one or many, as "1 match" or "2 matches".
func pluralCount(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
