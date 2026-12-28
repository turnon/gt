package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/lsp"
)

func TestBuildReferencesGroupsByFile(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.go")
	b := filepath.Join(dir, "b.go")
	if err := os.WriteFile(a, []byte("package x\n\nfunc a() {\n\tcall()\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("package x\n\nfunc b() {\n  call()\n  call()\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	locs := []lsp.Location{
		{URI: lsp.PathToURI(b), Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 2}, End: lsp.Position{Line: 3, Character: 6}}},
		{URI: lsp.PathToURI(a), Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 1}, End: lsp.Position{Line: 3, Character: 5}}},
		{URI: lsp.PathToURI(b), Range: lsp.Range{Start: lsp.Position{Line: 4, Character: 2}, End: lsp.Position{Line: 4, Character: 6}}},
		// A duplicate location is listed once.
		{URI: lsp.PathToURI(b), Range: lsp.Range{Start: lsp.Position{Line: 4, Character: 2}, End: lsp.Position{Line: 4, Character: 6}}},
	}
	res := buildReferences(dir, locs, lsp.UTF8)
	if len(res.Roots) != 2 {
		t.Fatalf("groups = %d, want 2", len(res.Roots))
	}
	if got := res.Roots[0].Rel; got != "a.go" {
		t.Errorf("first group = %q, want a.go", got)
	}
	if got := len(res.Roots[1].Children); got != 2 {
		t.Errorf("b.go references = %d, want 2", got)
	}
	if got := res.Roots[0].Children[0].Hit.Text; got != "call()" {
		t.Errorf("snippet = %q, want call()", got)
	}
	if got, want := res.Summary, "3 references in 2 files"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
	if _, ok := res.Texts[a]; !ok {
		t.Error("a.go's text was not read for the preview")
	}
}

func TestReferencesLayerShowsCallersAndPreview(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.go")
	bPath := filepath.Join(dir, "b.go")
	aText := "package x\n\nfunc a() {\n\tprint(call())\n}\n"
	bText := "package x\n\nfunc b() {\n\tprintln(call())\n}\n"
	if err := os.WriteFile(aPath, []byte(aText), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte(bText), 0o644); err != nil {
		t.Fatal(err)
	}

	app := newTestApp()
	app.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(app.view, 980, 760)
	tt.Frame()
	app.openEditorFile(aPath)
	waitForAccessText(t, tt, "call()")
	tab := app.activeEditorTab()
	if tab == nil {
		t.Fatal("a.go did not open")
	}
	key, ok := app.fileEditorKey()
	if !ok {
		t.Fatal("no editor pane")
	}

	locs := []lsp.Location{
		{URI: lsp.PathToURI(aPath), Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 7}, End: lsp.Position{Line: 3, Character: 11}}},
		{URI: lsp.PathToURI(bPath), Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 9}, End: lsp.Position{Line: 3, Character: 13}}},
	}
	res := buildReferences(dir, locs, lsp.UTF8)
	app.showReferences(key, tab, res)
	tt.Frame()
	tt.Frame()

	if !app.referenceOpen.Peek() {
		t.Fatal("the references layer did not open")
	}
	if _, ok := tt.Find("Go to references"); !ok {
		t.Fatal("the references layer is not shown")
	}
	if !tt.HasText("2 references in 2 files") {
		t.Fatalf("summary missing: %q", tt.Texts())
	}
	tt.Frame()
	tt.Frame()
	layer, ok := tt.Find("Go to references")
	if !ok {
		t.Fatal("the references layer is not shown")
	}
	pane, ok := tt.Find("editor")
	if !ok {
		t.Fatal("the window shows no editor sub-window")
	}
	if layer.H != diffPeekHeight {
		t.Errorf("the layer is %g high, want the diff layer's %g", layer.H, float32(diffPeekHeight))
	}
	if center, want := layer.Y+layer.H/2, pane.Y+pane.H/2; center < want-1 || center > want+1 {
		t.Errorf("the layer's middle is at %g, want the sub-window's at %g", center, want)
	}
	if !tt.HasText("a.go") || !tt.HasText("b.go") {
		t.Fatalf("file groups missing: %q", tt.Texts())
	}
	if !tt.HasText("4  print(call())") || !tt.HasText("4  println(call())") {
		t.Fatalf("caller rows missing: %q", tt.Texts())
	}

	// The left side previews the first caller's file and selects the call.
	preview := app.referencePreview.Get()
	if preview == nil {
		t.Fatal("no preview editor")
	}
	if got := preview.Buffer.String(); got != aText {
		t.Errorf("preview text = %q, want a.go", got)
	}
	if got := preview.SelectedText(); got != "call" {
		t.Errorf("preview selection = %q, want call", got)
	}
	if got := app.referencePreviewLabel.Peek(); got != "a.go:4" {
		t.Errorf("preview label = %q, want a.go:4", got)
	}
	// Choosing another caller previews its file at its call.
	app.referenceSel.Set(res.Roots[1].Children[0].Key)
	tt.Frame()
	tt.Frame()
	preview = app.referencePreview.Get()
	if preview == nil || preview.Buffer.String() != bText {
		t.Fatalf("preview did not switch to b.go: %+v", preview)
	}
	if got := preview.SelectedText(); got != "call" {
		t.Errorf("b.go preview selection = %q, want call", got)
	}
	if got := app.referencePreviewLabel.Peek(); got != "b.go:4" {
		t.Errorf("preview label = %q, want b.go:4", got)
	}
	waitForAccessText(t, tt, "func b()")

	// Escape closes the layer.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.referenceOpen.Peek() {
		t.Error("Escape did not close the references layer")
	}
	if _, ok := tt.Find("Go to references"); ok {
		t.Error("the references layer still shows after Escape")
	}

	// Double-clicking a caller line closes the layer and reveals the call in
	// the editor.
	app.showReferences(key, tab, res)
	tt.Frame()
	app.referenceSel.Set(res.Roots[1].Children[0].Key)
	tt.Frame()
	row, ok := tt.Find("4  println(call())")
	if !ok {
		t.Fatal("the caller row does not show")
	}
	tt.ClickCount(row.Center(), 2)
	waitForAccessText(t, tt, bText)
	if app.referenceOpen.Peek() {
		t.Error("opening a caller left the references layer open")
	}
	active := app.activeEditorTab()
	if active == nil || active.Path != bPath {
		t.Fatalf("active file = %+v, want b.go", active)
	}
	if got, want := active.State.Cursor(), strings.Index(bText, "call"); got != want {
		t.Errorf("caller cursor = %d, want %d", got, want)
	}

	// Dragging the bottom border resizes the layer, keeping its middle in
	// the sub-window's.
	if key, ok = app.fileEditorKey(); !ok {
		t.Fatal("b.go's editor pane is not known")
	}
	tab = app.activeEditorTab()
	app.showReferences(key, tab, res)
	tt.Frame()
	tt.Frame()
	if layer, ok = tt.Find("Go to references"); !ok {
		t.Fatal("the references layer is not shown")
	}
	from := ui.Point{X: layer.Center().X, Y: layer.Y + layer.H - 2}
	tt.Drag(from, ui.Point{X: from.X, Y: from.Y + 20})
	tt.Frame()
	tt.Frame()
	if layer, ok = tt.Find("Go to references"); !ok {
		t.Fatal("the references layer went away while resizing")
	}
	if got, want := layer.H, float32(diffPeekHeight+40); got < want-2 || got > want+2 {
		t.Errorf("dragging the bottom border made the layer %g high, want %g", got, want)
	}
	if center, want := layer.Y+layer.H/2, pane.Y+pane.H/2; center < want-1 || center > want+1 {
		t.Errorf("the resized layer's middle is at %g, want the sub-window's at %g", center, want)
	}
	app.closeReferences()
	tt.Frame()

	// Switching files in the covered pane closes the layer.
	app.showReferences(key, tab, res)
	tt.Frame()
	if !app.referenceOpen.Peek() {
		t.Fatal("references layer did not reopen")
	}
	cPath := filepath.Join(dir, "c.go")
	if err := os.WriteFile(cPath, []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.openEditorFile(cPath)
	tt.Frame()
	tt.Frame()
	if app.referenceOpen.Peek() {
		t.Error("switching files left the references layer open")
	}
	for i := 0; i < 200 && !tt.HasText("a.go") && !tt.HasText("b.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
}

func TestSingleReferenceJumpsDirectly(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.go")
	bPath := filepath.Join(dir, "b.go")
	aText := "package x\n\nfunc a() { call() }\n"
	bText := "package x\n\nfunc call() {}\n\nfunc b() {\n\tcall()\n}\n"
	if err := os.WriteFile(aPath, []byte(aText), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte(bText), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newTestApp()
	app.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(app.view, 980, 760)
	tt.Frame()
	app.openEditorFile(aPath)
	waitForAccessText(t, tt, "func a()")
	tab := app.activeEditorTab()
	key, ok := app.fileEditorKey()
	if !ok || tab == nil {
		t.Fatal("a.go did not open")
	}
	callAt := strings.LastIndex(bText, "call()")
	locs := []lsp.Location{{
		URI:   lsp.PathToURI(bPath),
		Range: lsp.Range{Start: lsp.Position{Line: 5, Character: 1}, End: lsp.Position{Line: 5, Character: 5}},
	}}
	app.showReferences(key, tab, buildReferences(dir, locs, lsp.UTF8))
	waitForAccessText(t, tt, "func b()")
	if app.referenceOpen.Peek() {
		t.Error("a single caller opened the references layer")
	}
	active := app.activeEditorTab()
	if active == nil || active.Path != bPath {
		t.Fatalf("active file = %+v, want b.go", active)
	}
	if got := active.State.Cursor(); got != callAt {
		t.Errorf("caller cursor = %d, want %d", got, callAt)
	}
}

func TestReferencesPreviewIsEditableAndDoubleClickOpens(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.go")
	bPath := filepath.Join(dir, "b.go")
	aText := "package x\n\nfunc a() {\n\tprint(call())\n}\n"
	bText := "package x\n\nfunc b() {\n\tprintln(call())\n}\n"
	if err := os.WriteFile(aPath, []byte(aText), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte(bText), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newTestApp()
	app.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(app.view, 980, 760)
	tt.Frame()
	app.openEditorFile(aPath)
	waitForAccessText(t, tt, "func a()")
	tab := app.activeEditorTab()
	key, ok := app.fileEditorKey()
	if !ok || tab == nil {
		t.Fatal("a.go did not open")
	}
	locs := []lsp.Location{
		{URI: lsp.PathToURI(aPath), Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 7}, End: lsp.Position{Line: 3, Character: 11}}},
		{URI: lsp.PathToURI(bPath), Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 9}, End: lsp.Position{Line: 3, Character: 13}}},
	}
	app.showReferences(key, tab, buildReferences(dir, locs, lsp.UTF8))
	tt.Frame()
	app.referenceSel.Set(buildReferences(dir, locs, lsp.UTF8).Roots[1].Children[0].Key)
	tt.Frame()
	preview := app.referencePreview.Get()
	if preview == nil {
		t.Fatal("no preview editor")
	}
	if preview.ReadOnly {
		t.Fatal("the preview editor is read-only")
	}
	label, ok := tt.Find("b.go:4")
	if !ok {
		t.Fatal("the preview label is missing")
	}
	at := ui.Point{X: label.X + 60, Y: label.Y + 80}
	tt.ClickAt(at)
	tt.Type("X")
	tt.Frame()
	if !preview.Buffer.Modified() || !strings.Contains(preview.Buffer.String(), "X") {
		t.Fatalf("typing did not edit the preview: %q", preview.Buffer.String())
	}

	// Cmd+S saves the preview file while the layer is open.
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	data, err := os.ReadFile(bPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "X") {
		t.Fatalf("Cmd+S did not save the preview: %q", data)
	}

	// Double-clicking the preview editor goes to the caller in the main
	// editor, keeping later unsaved edits as a real tag.
	tt.Type("Y")
	tt.Frame()
	if !preview.Buffer.Modified() {
		t.Fatal("the second edit did not mark the preview modified")
	}
	tt.ClickCount(at, 2)
	tt.Frame()
	if app.referenceOpen.Peek() {
		t.Error("double-clicking the preview left the references layer open")
	}
	active := app.activeEditorTab()
	if active == nil || active.Path != bPath {
		t.Fatalf("active file = %+v, want b.go", active)
	}
	if active.State.Buffer.String() != preview.Buffer.String() {
		t.Errorf("the edited preview did not become the editor's tab: %q vs %q", active.State.Buffer.String(), preview.Buffer.String())
	}
	if len(app.editors.tabsAt(bPath)) != 1 {
		t.Errorf("b.go tabs = %d, want 1", len(app.editors.tabsAt(bPath)))
	}
}

func TestReferencesLayerWheelScrollsUnderlyingEditor(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.go")
	bPath := filepath.Join(dir, "b.go")
	long := strings.Repeat("// filler\n", 200) + "func a() {\n\tcall()\n}\n"
	if err := os.WriteFile(aPath, []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bPath, []byte("package x\n\nfunc b() {\n\tcall()\n\tcall()\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newTestApp()
	app.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(app.view, 980, 760)
	tt.Frame()
	app.openEditorFile(aPath)
	waitForAccessText(t, tt, "call()")
	tab := app.activeEditorTab()
	key, ok := app.fileEditorKey()
	if !ok || tab == nil {
		t.Fatal("a.go did not open")
	}
	locs := []lsp.Location{
		{URI: lsp.PathToURI(bPath), Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 1}, End: lsp.Position{Line: 3, Character: 5}}},
		{URI: lsp.PathToURI(bPath), Range: lsp.Range{Start: lsp.Position{Line: 4, Character: 1}, End: lsp.Position{Line: 4, Character: 5}}},
	}
	app.showReferences(key, tab, buildReferences(dir, locs, lsp.UTF8))
	tt.Frame()
	tt.Frame()
	layer, ok := tt.Find("Go to references")
	if !ok {
		t.Fatal("the references layer is not shown")
	}
	// Scrolling outside the layer scrolls the editor under it.
	pane, ok := tt.Find("editor")
	if !ok {
		t.Fatal("the editor pane is missing")
	}
	outside := ui.Point{X: pane.Center().X, Y: layer.Y - 30}
	before := tab.State.ScrollY()
	tt.Scroll(outside, 0, 200)
	tt.Frame()
	if got := tab.State.ScrollY(); got <= before {
		t.Errorf("scrolling outside the layer did not scroll the editor: %g -> %g", before, got)
	}
	// Scrolling over the layer does not scroll the editor under it.
	before = tab.State.ScrollY()
	tt.Scroll(layer.Center(), 0, 200)
	tt.Frame()
	if got := tab.State.ScrollY(); got != before {
		t.Errorf("scrolling over the layer scrolled the editor under it: %g -> %g", before, got)
	}
}

func TestReferencesPreviewOfOpenFileDoesNotShareState(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.go")
	long := strings.Repeat("// filler\n", 200) + "func a() {\n\tcall()\n\tcall()\n}\n"
	if err := os.WriteFile(aPath, []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newTestApp()
	app.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(app.view, 980, 760)
	tt.Frame()
	app.openEditorFile(aPath)
	waitForAccessText(t, tt, "call()")
	tab := app.activeEditorTab()
	key, ok := app.fileEditorKey()
	if !ok || tab == nil {
		t.Fatal("a.go did not open")
	}
	locs := []lsp.Location{
		{URI: lsp.PathToURI(aPath), Range: lsp.Range{Start: lsp.Position{Line: 201, Character: 1}, End: lsp.Position{Line: 201, Character: 5}}},
		{URI: lsp.PathToURI(aPath), Range: lsp.Range{Start: lsp.Position{Line: 202, Character: 1}, End: lsp.Position{Line: 202, Character: 5}}},
	}
	app.showReferences(key, tab, buildReferences(dir, locs, lsp.UTF8))
	tt.Frame()
	tt.Frame()
	preview := app.referencePreview.Get()
	if preview == nil {
		t.Fatal("no preview editor")
	}
	if preview == tab.State {
		t.Fatal("the preview shares the open editor's state, which blanks the editor under the layer")
	}

	// The editor under the layer still scrolls with the pointer outside it.
	layer, ok := tt.Find("Go to references")
	if !ok {
		t.Fatal("the references layer is not shown")
	}
	pane, ok := tt.Find("editor")
	if !ok {
		t.Fatal("the editor pane is missing")
	}
	outside := ui.Point{X: pane.Center().X, Y: layer.Y - 30}
	before := tab.State.ScrollY()
	tt.Scroll(outside, 0, 200)
	tt.Frame()
	if got := tab.State.ScrollY(); got <= before {
		t.Errorf("scrolling outside the layer did not scroll the editor: %g -> %g", before, got)
	}

	// Edits in the preview are folded into the open editor when the layer
	// closes.
	edited := long + "// edited\n"
	preview.Buffer.Set(edited)
	tt.Frame()
	tt.Frame()
	app.closeReferences()
	tt.Frame()
	if got := tab.State.Buffer.String(); got != edited {
		t.Errorf("preview edits were not folded into the open editor")
	}
	if !tab.State.Buffer.Modified() {
		t.Error("the edited open editor is not marked modified")
	}
}

func TestBuildReferencesIncludesImplementations(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.go")
	b := filepath.Join(dir, "b.go")
	c := filepath.Join(dir, "c.go")
	files := map[string]string{
		a: "package x\n\ntype Doer interface {\n\tDo()\n}\n",
		b: "package x\n\nfunc use(d Doer) {\n\td.Do()\n}\n",
		c: "package x\n\ntype Impl struct{}\n\nfunc (Impl) Do() {}\n",
	}
	for path, text := range files {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	refs := []lsp.Location{{
		URI:   lsp.PathToURI(b),
		Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 3}, End: lsp.Position{Line: 3, Character: 8}},
	}}
	impls := []lsp.Location{{
		URI:   lsp.PathToURI(c),
		Range: lsp.Range{Start: lsp.Position{Line: 4, Character: 12}, End: lsp.Position{Line: 4, Character: 14}},
	}}
	readFile := func(path string) (string, bool) {
		text, ok := files[path]
		return text, ok
	}
	res := buildReferencesAndImplementationsWith(dir, refs, impls, lsp.UTF8, readFile)
	if got, want := res.Summary, "1 reference in 1 file"; got != want {
		t.Errorf("references summary = %q, want %q", got, want)
	}
	if res.Implements == nil {
		t.Fatal("no implementations section")
	}
	if got, want := res.Implements.Kind, "implements"; got != want {
		t.Errorf("implementations kind = %q, want %q", got, want)
	}
	if got, want := res.Implements.Summary, "1 implementation in 1 file"; got != want {
		t.Errorf("implementations summary = %q, want %q", got, want)
	}
	if len(res.Implements.Roots) != 1 || len(res.Implements.Roots[0].Children) != 1 {
		t.Fatalf("implementations roots = %+v", res.Implements.Roots)
	}
	if got := res.Implements.Roots[0].Children[0].Hit.Text; got != "func (Impl) Do() {}" {
		t.Errorf("implementation snippet = %q", got)
	}
	if _, ok := res.Texts[c]; !ok {
		t.Error("c.go's text was not read for the preview")
	}
}

func TestReferencesLayerShowsImplementsTag(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.go")
	bPath := filepath.Join(dir, "b.go")
	cPath := filepath.Join(dir, "c.go")
	files := map[string]string{
		aPath: "package x\n\ntype Doer interface {\n\tDo()\n}\n",
		bPath: "package x\n\nfunc use(d Doer) {\n\td.Do()\n\td.Do()\n}\n",
		cPath: "package x\n\ntype Impl struct{}\n\nfunc (Impl) Do() {}\n",
	}
	for path, text := range files {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := newTestApp()
	app.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(app.view, 980, 760)
	tt.Frame()
	app.openEditorFile(aPath)
	waitForAccessText(t, tt, "type Doer interface")
	tab := app.activeEditorTab()
	key, ok := app.fileEditorKey()
	if !ok || tab == nil {
		t.Fatal("a.go did not open")
	}
	refs := []lsp.Location{
		{URI: lsp.PathToURI(bPath), Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 3}, End: lsp.Position{Line: 3, Character: 8}}},
		{URI: lsp.PathToURI(bPath), Range: lsp.Range{Start: lsp.Position{Line: 4, Character: 3}, End: lsp.Position{Line: 4, Character: 8}}},
	}
	impls := []lsp.Location{{
		URI:   lsp.PathToURI(cPath),
		Range: lsp.Range{Start: lsp.Position{Line: 4, Character: 12}, End: lsp.Position{Line: 4, Character: 14}},
	}}
	readFile := func(path string) (string, bool) {
		text, ok := files[path]
		return text, ok
	}
	res := buildReferencesAndImplementationsWith(dir, refs, impls, lsp.UTF8, readFile)
	app.showReferences(key, tab, res)
	tt.Frame()
	tt.Frame()

	if !tt.HasExactText("Usages") || !tt.HasExactText("References") || !tt.HasExactText("Implements") {
		t.Fatalf("tags missing: %q", tt.Texts())
	}
	if !tt.HasText("2 references in 1 file") {
		t.Fatalf("references summary missing: %q", tt.Texts())
	}
	if !tt.HasText("4  d.Do()") || tt.HasText("5  func (Impl) Do() {}") {
		t.Fatalf("references tree wrong: %q", tt.Texts())
	}

	if err := tt.Click("Implements"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if app.referenceActive != 1 {
		t.Fatalf("active tag = %d, want implements", app.referenceActive)
	}
	if !tt.HasText("1 implementation in 1 file") {
		t.Fatalf("implementations summary missing: %q", tt.Texts())
	}
	if !tt.HasText("5  func (Impl) Do() {}") {
		t.Fatalf("implementations tree missing: %q", tt.Texts())
	}
	if got := app.referencePreviewLabel.Peek(); got != "c.go:5" {
		t.Errorf("preview label = %q, want c.go:5", got)
	}
	preview := app.referencePreview.Get()
	if preview == nil {
		t.Fatal("no implementation preview")
	}
	if got := preview.SelectedText(); got != "Do" {
		t.Errorf("preview selection = %q, want Do", got)
	}

	if err := tt.Click("References"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if app.referenceActive != 0 {
		t.Fatalf("active tag = %d, want references", app.referenceActive)
	}
	if !tt.HasText("2 references in 1 file") {
		t.Fatalf("references summary did not return: %q", tt.Texts())
	}
}
