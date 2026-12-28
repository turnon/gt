package tree

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SearchState is one pane's content search and replace state: the fields,
// the switches, and the results grouped by file.
type SearchState struct {
	Query       *ui.Signal[string]
	Replacement *ui.Signal[string]
	Results     *ui.Signal[[]Group]
	Status      *ui.Signal[string]
	Searching   *ui.Signal[bool]
	MatchCase   *ui.Signal[bool]
	Regex       *ui.Signal[bool]
	Collapsed   *ui.Set[string]

	gen          int
	searchCancel context.CancelFunc
}

// cancelSearch stops the pane's running search, if any.
func (st *SearchState) cancelSearch() {
	if st.searchCancel != nil {
		st.searchCancel()
		st.searchCancel = nil
	}
}

// ContentSearchView draws the content search and replace view: fields for
// the query and replacement, match-case and regular-expression switches, a
// Replace all button, and the matches grouped by file.
type ContentSearchView struct {
	m     *Model
	panes map[Key]*SearchState
}

// NewContentSearchView makes a content search view over a shared model. It
// registers itself to run searches again when a file is renamed or deleted.
func NewContentSearchView(m *Model) *ContentSearchView {
	v := &ContentSearchView{m: m, panes: m.searches}
	m.searchReruns = append(m.searchReruns, v.Rerun)
	return v
}

// Pane returns one tree pane's search state, making it on first use.
func (v *ContentSearchView) Pane(key Key) *SearchState {
	if st := v.panes[key]; st != nil {
		return st
	}
	st := &SearchState{
		Query:       ui.NewSignal(""),
		Replacement: ui.NewSignal(""),
		Results:     ui.NewSignalFunc[[]Group](nil, nil),
		Status:      ui.NewSignal(""),
		Searching:   ui.NewSignal(false),
		MatchCase:   ui.NewSignal(false),
		Regex:       ui.NewSignal(false),
		Collapsed:   ui.NewSet[string](),
	}
	v.panes[key] = st
	return st
}

// RunSearch runs the pane's search again on the main thread.
func (v *ContentSearchView) RunSearch(key Key) {
	v.runSearch(v.Pane(key))
}

// RunSearchPane runs a pane state's search again, for callers that already
// hold its state.
func (v *ContentSearchView) RunSearchPane(st *SearchState) {
	v.runSearch(st)
}

// Rerun runs the search of every pane that has a query.
func (v *ContentSearchView) Rerun() {
	for _, st := range v.panes {
		if st.Query.Peek() != "" {
			v.runSearch(st)
		}
	}
}

// Body draws the content search view's body into the current parent.
func (v *ContentSearchView) Body(key Key) {
	m := v.m
	st := v.Pane(key)
	ui.OnCleanup(st.cancelSearch)
	ui.Watch(func() string {
		return fmt.Sprintf("%s\x00%t\x00%t\x00%s", st.Query.Get(), st.MatchCase.Get(), st.Regex.Get(), m.rootsKey())
	}, func(string, string) {
		v.runSearch(st)
	})
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Gap(6), s.Padding(6, 8)).OnHover(func(in bool) {
		if in {
			m.touchTree(key)
		}
	}).Children(func() {
		queryField := ui.TextInput(st.Query).Search()
		queryField.Label("Search")
		queryField.Placeholder("Search")
		queryField.Style(sheetInput, s.Background(s.Transparent), s.Width(s.Fill), s.Padding(7, 54, 7, 10))
		queryField.OnSubmit(func() { v.runSearch(st) })
		queryField.Children(func() {
			ui.Row().Style(
				s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(4),
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(0),
			).Children(func() {
				ui.ToggleBase(st.MatchCase).Style(searchToggle).Label("Match case").Tooltip("Match case").Children(func() {
					ui.Text("Aa").Style(s.FontSize(12))
				})
				ui.ToggleBase(st.Regex).Style(searchToggle).Label("Use regular expression").Tooltip("Use regular expression").Children(func() {
					ui.Text(".*").Style(s.FontSize(12))
				})
			})
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			replace := ui.TextInput(st.Replacement)
			replace.Label("Replace with")
			replace.Placeholder("Replace with")
			replace.Style(sheetInput, s.Background(s.Transparent), s.Grow(1), s.MinWidth(0.01))
			replace.OnSubmit(func() { v.replaceAll(st) })
			ui.Button("Replace all").Label("Replace all").Tooltip("Replace all").
				OnClick(func() { v.replaceAll(st) })
		})
		ui.Show(func() bool { return st.Searching.Get() }, func() {
			ui.Text("Searching…").Style(small)
		})
		ui.Show(func() bool { return !st.Searching.Get() && st.Status.Get() != "" }, func() {
			ui.Text(st.Status).Style(small)
		})
		ui.Show(func() bool { return st.Query.Get() == "" && len(st.Results.Get()) == 0 }, func() {
			ui.Text("Search the workspace, and replace every match.").Style(small)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.For(st.Results, func(g Group) string { return g.Path }, func(g Group) {
					ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
						ui.Row().Style(
							s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Width(s.Fill), s.Padding(2, 4),
							s.Position(s.Sticky), s.Top(0), s.Background(s.Palette.Background),
						).Children(func() {
							ui.ButtonBase().Style(treeGroupToggle).Label(func() string {
								if st.Collapsed.Has(g.Path) {
									return "Expand " + g.Rel
								}
								return "Collapse " + g.Rel
							}).OnClick(func() {
								st.Collapsed.Toggle(g.Path)
							}).Children(func() {
								ui.Text(func() string {
									if st.Collapsed.Has(g.Path) {
										return "▸"
									}
									return "▾"
								}).Style(s.FontSize(11))
							})
							ui.Show(func() bool { return m.renamePath.Get() == g.Path }, func() {
								m.renameField(g.Path)
							}, func() {
								ui.Text(g.Rel).Style(s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0.01), s.MaxLines(1)).
									PopoverMenu(m.pathMenu(g.Path, g.Rel, true))
							})
							ui.Text(strconv.Itoa(len(g.Matches))).Style(small, s.NoShrink(true))
						})
						ui.Show(func() bool { return !st.Collapsed.Has(g.Path) }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
								ui.For(g.Matches, func(match Match) string { return match.Key() }, func(match Match) {
									label := g.Rel + ":" + strconv.Itoa(match.Line+1)
									ui.Button("").Style(pickRow, s.Padding(3, 6, 3, 26)).Label(label).Children(func() {
										ui.Spans(highlightSpans(match.Text, match.Query, SearchOptions{MatchCase: match.MatchCase, Regex: match.Regex})).Style(
											s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted),
											s.Grow(1), s.MinWidth(0.01), s.MaxLines(1),
										)
									}).OnClick(func() {
										m.openSelection(match.Path, match.Line, match.Col, match.Length)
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

// runSearch searches the workspace for the pane's query off the main thread,
// canceling the search of an earlier query and dropping its results if they
// arrive anyway.
func (v *ContentSearchView) runSearch(st *SearchState) {
	m := v.m
	st.cancelSearch()
	st.gen++
	gen := st.gen
	query := st.Query.Peek()
	if query == "" {
		st.Searching.Set(false)
		st.Results.Set(nil)
		st.Status.Set("")
		return
	}
	roots := m.activeRootPaths()
	st.Results.Set(nil)
	st.Searching.Set(true)
	st.Status.Set("")
	opts := SearchOptions{MatchCase: st.MatchCase.Peek(), Regex: st.Regex.Peek()}
	ctx, cancel := context.WithCancel(context.Background())
	st.searchCancel = cancel
	go func() {
		defer cancel()
		matches, files, err := m.backend.SearchWorkspace(ctx, roots, query, opts)
		m.post(func() {
			if st.gen != gen {
				return
			}
			st.searchCancel = nil
			st.Searching.Set(false)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				st.Results.Set(nil)
				st.Status.Set("Invalid regular expression: " + err.Error())
				return
			}
			st.Results.Set(GroupMatches(matches))
			if len(matches) == 0 {
				st.Status.Set("No results")
				return
			}
			st.Status.Set(fmt.Sprintf("%s in %s", pluralCount(len(matches), "match", "matches"), pluralCount(files, "file", "files")))
		})
	}()
}

// replaceAll replaces every query match in the workspace with the
// replacement, off the main thread, then refreshes the search.
func (v *ContentSearchView) replaceAll(st *SearchState) {
	m := v.m
	query := st.Query.Peek()
	if query == "" {
		st.Status.Set("Enter a search query.")
		return
	}
	replacement := st.Replacement.Peek()
	if query == replacement {
		st.Status.Set("The search and replacement are the same.")
		return
	}
	roots := m.activeRootPaths()
	st.cancelSearch()
	st.gen++
	gen := st.gen
	st.Searching.Set(true)
	st.Status.Set("")
	opts := SearchOptions{MatchCase: st.MatchCase.Peek(), Regex: st.Regex.Peek()}
	go func() {
		changed, matches, files, err := m.backend.ReplaceWorkspace(roots, query, replacement, opts)
		m.post(func() {
			if st.gen != gen {
				return
			}
			if m.opts.ReplacedFile != nil {
				for _, ch := range changed {
					m.opts.ReplacedFile(ch.Path, ch.Text)
				}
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
			st.Status.Set(msg)
			m.toast(msg)
			m.RefreshGitStatus()
			v.runSearch(st)
		})
	}()
}

// HighlightSpans splits text into runs, marking each match of query with
// the accent background.
func HighlightSpans(text, query string, opts SearchOptions) []ui.Span {
	return highlightSpans(text, query, opts)
}

// highlightSpans splits text into runs, marking each match of query with
// the accent background.
func highlightSpans(text, query string, opts SearchOptions) []ui.Span {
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

// pluralCount formats n with one or many, as "1 match" or "2 matches".
func pluralCount(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
