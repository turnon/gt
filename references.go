package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/turnon/gt/lsp"
)

// referenceFileLimit is how large a referenced file may be to load into the
// references preview.
const referenceFileLimit = 4 << 20

// referenceHit is one reference to a symbol: where it is, the line it is on,
// and the line's text.
type referenceHit struct {
	Key   string
	Path  string
	Rel   string
	Range lsp.Range
	Enc   lsp.PositionEncoding
	Text  string
}

// referenceNode is a row of the references tree: a file grouping its
// references, or one reference of that file.
type referenceNode struct {
	Key      string
	Path     string
	Rel      string
	Hit      *referenceHit
	Children []*referenceNode
}

// referenceResult is a references lookup: the tree of files and their
// references, the hits by tree key, the text of every referenced file, and
// the summary the layer's header shows.
type referenceResult struct {
	Roots   []*referenceNode
	Hits    map[string]*referenceHit
	Texts   map[string]string
	Enc     lsp.PositionEncoding
	Summary string
}

// beginReference starts a references lookup on the main thread and returns
// its generation, so an earlier lookup that finishes later is dropped.
func (a *app) beginReference() int {
	a.referenceGen++
	return a.referenceGen
}

// referenceHitKey names one reference in the tree.
func referenceHitKey(path string, pos lsp.Position) string {
	return path + "\x00" + strconv.Itoa(pos.Line) + ":" + strconv.Itoa(pos.Character)
}

// relativeReferencePath is path relative to root when it is inside it, else
// the path itself.
func relativeReferencePath(path, root string) string {
	if root != "" {
		if rel, err := filepath.Rel(root, path); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return path
}

// readReferenceFile reads a file small enough for the preview, returning
// false for folders, binary files, huge files, and read errors.
func readReferenceFile(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > referenceFileLimit {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil || isBinaryFile(data) {
		return "", false
	}
	return string(data), true
}

// referenceLineSnippet is the trimmed text of one line of a file, cut to a
// readable length.
func referenceLineSnippet(lines []string, line int) string {
	if line < 0 || line >= len(lines) {
		return ""
	}
	text := strings.TrimSpace(strings.TrimRight(lines[line], "\r"))
	return truncateRunes(text, 160)
}

// buildReferences turns a server's reference locations into the tree the
// references layer shows, reading the referenced files off the main thread.
func buildReferences(root string, locs []lsp.Location, enc lsp.PositionEncoding) *referenceResult {
	return buildReferencesWith(root, locs, enc, readReferenceFile)
}

// buildReferencesWith is buildReferences with the reader the files come from,
// so a remote window reads them on its server.
func buildReferencesWith(root string, locs []lsp.Location, enc lsp.PositionEncoding, readFile func(string) (string, bool)) *referenceResult {
	res := &referenceResult{
		Hits:  map[string]*referenceHit{},
		Texts: map[string]string{},
		Enc:   enc,
	}
	sorted := append([]lsp.Location(nil), locs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		pa, pb := lsp.URIToPath(a.URI), lsp.URIToPath(b.URI)
		if pa != pb {
			return pa < pb
		}
		if a.Range.Start.Line != b.Range.Start.Line {
			return a.Range.Start.Line < b.Range.Start.Line
		}
		return a.Range.Start.Character < b.Range.Start.Character
	})
	byPath := map[string][]*referenceHit{}
	var paths []string
	for _, loc := range sorted {
		path := lsp.URIToPath(loc.URI)
		if path == "" {
			continue
		}
		key := referenceHitKey(path, loc.Range.Start)
		if _, dup := res.Hits[key]; dup {
			continue
		}
		hit := &referenceHit{
			Key:   key,
			Path:  path,
			Rel:   relativeReferencePath(path, root),
			Range: loc.Range,
			Enc:   enc,
		}
		res.Hits[key] = hit
		if _, ok := byPath[path]; !ok {
			paths = append(paths, path)
		}
		byPath[path] = append(byPath[path], hit)
	}

	// Read each referenced file once: the preview asks for its text, and
	// the tree for each reference's line.
	for _, path := range paths {
		text, ok := readFile(path)
		if !ok {
			continue
		}
		res.Texts[path] = text
		lines := strings.Split(text, "\n")
		for _, hit := range byPath[path] {
			hit.Text = referenceLineSnippet(lines, hit.Range.Start.Line)
		}
	}

	sort.SliceStable(paths, func(i, j int) bool {
		ri, rj := relativeReferencePath(paths[i], root), relativeReferencePath(paths[j], root)
		if ri != rj {
			return ri < rj
		}
		return paths[i] < paths[j]
	})
	total := 0
	for _, path := range paths {
		rel := relativeReferencePath(path, root)
		group := &referenceNode{Key: path, Path: path, Rel: rel}
		for _, hit := range byPath[path] {
			group.Children = append(group.Children, &referenceNode{
				Key:  hit.Key,
				Path: path,
				Rel:  rel,
				Hit:  hit,
			})
			total++
		}
		res.Roots = append(res.Roots, group)
	}
	res.Summary = fmt.Sprintf("%s in %s",
		pluralCount(total, "reference", "references"),
		pluralCount(len(res.Roots), "file", "files"))
	return res
}

// firstReferenceKey is the tree key of the first reference in the result.
func firstReferenceKey(roots []*referenceNode) string {
	for _, group := range roots {
		for _, child := range group.Children {
			if child.Hit != nil {
				return child.Key
			}
		}
	}
	return ""
}

// openEditorText returns the text of the file as an open, loaded editor has
// it, if one does, so the references preview follows unsaved edits.
func (a *app) openEditorText(path string) (string, bool) {
	for _, f := range a.editors.tabsAt(path) {
		if f.loaded && !f.Truncated.Peek() {
			return f.State.Buffer.String(), true
		}
	}
	return "", false
}

// applyOpenReferenceTexts refreshes the result's texts and line snippets
// from open editors, so the preview shows what the editor shows.
func (a *app) applyOpenReferenceTexts(res *referenceResult) {
	for _, group := range res.Roots {
		text, ok := a.openEditorText(group.Path)
		if !ok {
			continue
		}
		res.Texts[group.Path] = text
		lines := strings.Split(text, "\n")
		for _, child := range group.Children {
			if child.Hit != nil {
				child.Hit.Text = referenceLineSnippet(lines, child.Hit.Range.Start.Line)
			}
		}
	}
}

// loadedEditorTab returns a loaded, editable editor tab showing path, if the
// app has one open.
func (a *app) loadedEditorTab(path string) *editorTab {
	for _, f := range a.editors.tabsAt(path) {
		if f.loaded && !f.Truncated.Peek() {
			return f
		}
	}
	return nil
}

// referenceTabForPath returns the editor tab the references preview shows
// for path. It is always a tab of its own, never an open editor's: one
// editor State has one view, and showing it in the layer as well would
// leave the editor under the layer blank. Its edits are folded into an
// open editor of the same file, or become a tag, when the layer closes.
func (a *app) referenceTabForPath(key editorKey, path string) *editorTab {
	if f := a.referenceTabs[path]; f != nil {
		return f
	}
	f := a.newEditorTab(key, path)
	if text, ok := a.referenceFiles[path]; ok {
		f.State.ReadOnly = false
		f.State.Placeholder = "Empty file."
		f.State.Buffer.Reset(text)
		f.State.Buffer.SetLanguage(editor.LanguageFor(path))
	} else {
		f.State.ReadOnly = true
		f.State.Placeholder = "Cannot show this file."
	}
	f.loaded = true
	f.Modified.Set(false)
	f.Truncated.Set(false)
	a.referenceTabs[path] = f
	a.referenceInitial[path] = f.State.Buffer.Version()
	return f
}

// commitReferenceTabs keeps the edits made in preview tabs: an edited
// preview updates an open editor of the same file, and an unsaved preview
// of a file not open becomes a real tag of the pane the layer covered.
func (a *app) commitReferenceTabs() {
	if len(a.referenceTabs) == 0 {
		a.referencePreviewTab = nil
		return
	}
	key := a.referenceKey.Peek()
	p := a.editors.pane(key)
	for path, tab := range a.referenceTabs {
		tab.Modified.Set(tab.State.Buffer.Modified())
		edited := a.referenceEdited[path] || tab.State.Buffer.Modified()
		if existing := a.loadedEditorTab(path); existing != nil && existing != tab {
			if edited {
				existing.State.ReadOnly = false
				existing.State.Buffer.Set(tab.State.Buffer.String())
				if !tab.State.Buffer.Modified() {
					existing.State.Buffer.MarkSaved()
				}
				existing.Modified.Set(existing.State.Buffer.Modified())
				a.languageServers.syncDocument(existing)
			}
			delete(a.referenceTabs, path)
			delete(a.referenceEdited, path)
			delete(a.referenceInitial, path)
			continue
		}
		if tab.State.Buffer.Modified() {
			if p == nil {
				p = a.editors.paneAt(key)
			}
			tabs := p.Tabs.Peek()
			next := make([]*editorTab, 0, len(tabs)+1)
			next = append(next, tabs...)
			next = append(next, tab)
			p.Tabs.Set(next)
			a.languageServers.syncDocument(tab)
		}
		delete(a.referenceTabs, path)
		delete(a.referenceEdited, path)
		delete(a.referenceInitial, path)
	}
	a.referenceTabs = map[string]*editorTab{}
	a.referenceEdited = map[string]bool{}
	a.referenceInitial = map[string]uint64{}
	a.referencePreviewTab = nil
}

// closeReferences closes the references layer, keeping any unsaved edits
// made in its preview as tags of the editor pane.
func (a *app) closeReferences() {
	a.commitReferenceTabs()
	a.referenceOpen.Set(false)
}

// showReferences opens the references layer over the editor pane key,
// listing the result grouped by file and previewing the selected caller.
func (a *app) showReferences(key editorKey, source *editorTab, res *referenceResult) {
	if res == nil || len(res.Roots) == 0 {
		a.toast("No references found")
		return
	}
	// One caller needs no chooser: jump straight to it.
	if len(res.Hits) == 1 {
		a.closeReferences()
		for _, hit := range res.Hits {
			a.editors.remember(key)
			a.revealDefinition(hit.Path, hit.Range.Start, hit.Enc)
		}
		return
	}
	a.commitReferenceTabs()
	a.applyOpenReferenceTexts(res)
	a.referenceHits = res.Hits
	a.referenceFiles = res.Texts
	a.referenceKey.Set(key)
	a.referenceSource.Set(source)
	a.referenceExpanded.Clear()
	for _, group := range res.Roots {
		a.referenceExpanded.Add(group.Key)
	}
	a.referenceRoots.Set(res.Roots)
	a.referenceSummary.Set(res.Summary)
	first := firstReferenceKey(res.Roots)
	if first == "" {
		return
	}
	a.referencePreviewKey = ""
	a.referenceSel.Set(first)
	a.setReferencePreview(first)
	a.referenceOpen.Set(true)
}

// setReferencePreview shows the file of the reference named by key in an
// editable editor tab, with the caller selected and scrolled into view, and
// publishes it for the left side of the layer.
func (a *app) setReferencePreview(key string) {
	hit := a.referenceHits[key]
	if hit == nil || key == a.referencePreviewKey {
		return
	}
	a.referencePreviewKey = key
	tab := a.referenceTabForPath(a.referenceKey.Peek(), hit.Path)
	text := tab.State.Buffer.String()
	start := lsp.OffsetAt(text, hit.Enc, hit.Range.Start)
	end := lsp.OffsetAt(text, hit.Enc, hit.Range.End)
	if end < start {
		end = start
	}
	tab.State.Select(min(start, len(text)), min(end, len(text)))
	a.referencePreviewTab = tab
	a.referencePreviewLabel.Set(fmt.Sprintf("%s:%d", hit.Rel, hit.Range.Start.Line+1))
	a.referencePreview.Set(tab.State)
}

// openReferenceSelection opens the selected reference's caller in the
// editor pane the layer covers, closing the layer.
func (a *app) openReferenceSelection() {
	a.openReferenceKey(a.referenceSel.Peek())
}

// openReferenceKey opens the reference with this tree key as a caller in the
// editor.
func (a *app) openReferenceKey(key string) {
	hit := a.referenceHits[key]
	if hit == nil {
		return
	}
	ek := a.referenceKey.Peek()
	a.closeReferences()
	a.editors.remember(ek)
	a.revealDefinition(hit.Path, hit.Range.Start, hit.Enc)
}

// editorReferencesLayer shows the go-to-references layer over an editor
// sub-window: an editable preview of the file and caller selected on the
// left, and the callers grouped by file on the right, beside a draggable
// divider. Escape closes it, as does the pane showing another file;
// double-clicking the preview or a caller line opens it in the editor.
func (a *app) editorReferencesLayer(key paneKey) {
	ek := a.editorKeyAt(key)
	shown := func() bool {
		return a.referenceOpen.Get() && a.referenceKey.Get() == ek &&
			a.editors.paneAt(ek).activeTab() == a.referenceSource.Get()
	}
	ui.Watch(shown, func(on, _ bool) {
		if on || !a.referenceOpen.Peek() {
			return
		}
		// Another file shows where the layer was: it goes.
		if a.referenceKey.Peek() == ek && a.editors.paneAt(ek).activeTab() != a.referenceSource.Peek() {
			a.closeReferences()
		}
	})
	ui.Show(shown, func() {
		panel := ui.Column().Style(referencesLayer, s.Height(a.referenceHeight)).Label("Go to references")
		panel.OnShortcut(0, ui.KeyEscape, a.closeReferences)
		panel.OnShortcut(0, ui.KeyEnter, a.openReferenceSelection)
		panel.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 10)).Children(func() {
				ui.Text("References").Style(s.FontSize(13), s.FontWeight(s.Bold))
				ui.Text(a.referenceSummary).Style(small)
				ui.Spacer()
				ui.Button("×").Style(tabClose).Label("Close references").Tooltip("Close references").
					OnClick(a.closeReferences)
			})
			ui.SplitPercent(a.referenceSplit, func() {
				// Left: the selected caller's file, in an editable mygo editor.
				ui.Column().Style(referencePane).Children(func() {
					ui.Text(a.referencePreviewLabel).Style(small, s.MaxLines(1), s.Padding(2, 8))
					ui.Dynamic(func() {
						if st := a.referencePreview.Get(); st != nil {
							editor.View(st).Style(editorBox)
						} else {
							ui.Text("Select a caller line.").Style(small, s.Padding(2, 8))
						}
					})
				})
			}, func() {
				// Right: the callers grouped by file.
				ui.Column().Style(referencePane).Children(func() {
					ui.Text("Callers by file").Style(small, s.MaxLines(1), s.Padding(2, 8))
					ui.Tree(a.referenceRoots,
						func(n *referenceNode) string { return n.Key },
						func(n *referenceNode) []*referenceNode {
							if n.Hit != nil {
								return nil
							}
							return n.Children
						},
						func(n *referenceNode, r ui.TreeRow) {
							if n.Hit == nil {
								ui.Row().Style(s.Width(s.Fill), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.MinWidth(0)).Children(func() {
									ui.Text(n.Rel).Style(s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0.01), s.MaxLines(1)).Tooltip(n.Path)
									ui.Text(strconv.Itoa(len(n.Children))).Style(small, s.NoShrink(true))
								})
								return
							}
							line := fmt.Sprintf("%d  %s", n.Hit.Range.Start.Line+1, n.Hit.Text)
							ui.Text(line).Style(s.Font("monospace"), s.FontSize(11), s.MaxLines(1)).
								Tooltip(n.Path + ":" + strconv.Itoa(n.Hit.Range.Start.Line+1))
						}).
						Select(a.referenceSel).
						Expanded(a.referenceExpanded).
						OnActivate(func(n *referenceNode) {
							if n.Hit != nil {
								a.openReferenceKey(n.Key)
							}
						}).
						Style(referenceList).
						Label("Callers by file")
				})
			}).Reset(62).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0))
			a.layerResizeHandle(a.referenceHeight, "Resize references")
		})
		ui.Watch(func() string { return a.referenceSel.Get() }, func(key, _ string) { a.setReferencePreview(key) })
		ui.Watch(func() uint64 {
			if st := a.referencePreview.Get(); st != nil {
				return st.Version()
			}
			return 0
		}, func(_, _ uint64) {
			if f := a.referencePreviewTab; f != nil && f.State == a.referencePreview.Peek() {
				f.Modified.Set(f.State.Buffer.Modified())
				if init, ok := a.referenceInitial[f.Path]; ok && f.State.Buffer.Version() != init {
					a.referenceEdited[f.Path] = true
				}
			}
		})
		panel.Focusable().Focus()
	})
}
