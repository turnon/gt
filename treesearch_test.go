package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/backend"
	"github.com/turnon/gt/search"
)

// treeSearchApp makes a window with a workspace's tree beside an editor.
func treeSearchApp(t *testing.T, files map[string]string) (*app, *ui.Tester, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{ID: "tree", Type: paneTree},
				{ID: "editor", Type: paneEditor},
			}},
		}},
	})
	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	return a, tt, dir
}

// The tree pane's header has two icon-only tags: the file tree, and search
// and replace.
func TestTreeHeaderSwitchesBetweenTreeAndSearch(t *testing.T) {
	a, tt, _ := treeSearchApp(t, map[string]string{"main.go": "package main\n"})
	if !waitFrames(t, tt, func() bool { return tt.HasText("main.go") }) {
		t.Fatalf("the tree did not show main.go: %q", tt.Texts())
	}
	for _, label := range []string{"File system tree", "Search and replace"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("tree header missing %q", label)
		}
	}

	if err := tt.Click("Search and replace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Replace all") || !tt.HasText("Search the workspace, and replace every match.") {
		t.Fatalf("search pane missing: %q", tt.Texts())
	}

	if err := tt.Click("File system tree"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("main.go") {
		t.Fatalf("the file tree did not come back: %q", tt.Texts())
	}
	key := paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: "tree"}
	if got := a.treeStateAt(key).mode.Peek(); got != treeModeFiles {
		t.Errorf("pane mode = %d, want file tree", got)
	}
}

// Search lists the workspace's matches, clicking one opens its file at the
// match, and replace all rewrites the files and the open editor.
func TestTreeSearchAndReplace(t *testing.T) {
	a, tt, dir := treeSearchApp(t, map[string]string{
		"one.go":   "package one\n// needle here\n",
		"two.txt":  "needle\nneedle\n",
		".hidden":  "needle\n",
		"sub/note": "a needle in a note\n",
	})
	one := filepath.Join(dir, "one.go")
	a.openEditorFile(one)
	waitForAccessText(t, tt, "needle here")

	if err := tt.Click("Search and replace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	key := paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: "tree"}
	st := a.treeStateAt(key)
	st.query.Set("needle")
	if !waitFrames(t, tt, func() bool { return tt.HasText("4 matches in 3 files") }) {
		t.Fatalf("search results missing: %q", tt.Texts())
	}
	if tt.HasText(".hidden") {
		t.Errorf("search listed a hidden file: %q", tt.Texts())
	}

	if err := tt.Click("Collapse one.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("one.go:2"); ok {
		t.Errorf("collapsed file still shows its matches: %q", tt.Texts())
	}
	if err := tt.Click("Expand one.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if err := tt.Click("one.go:2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.activeEditorTab().State.SelectedText(); got != "needle" {
		t.Errorf("clicking a result selected %q, want needle", got)
	}

	st.replacement.Set("changed")
	tt.Frame()
	if err := tt.Click("Replace all"); err != nil {
		t.Fatal(err)
	}
	if !waitFrames(t, tt, func() bool {
		data, err := os.ReadFile(one)
		return err == nil && string(data) == "package one\n// changed here\n"
	}) {
		t.Fatalf("one.go was not replaced")
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "two.txt")); string(got) != "changed\nchanged\n" {
		t.Errorf("two.txt = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "sub", "note")); string(got) != "a changed in a note\n" {
		t.Errorf("sub/note = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, ".hidden")); string(got) != "needle\n" {
		t.Errorf("hidden file changed: %q", got)
	}
	if !waitFrames(t, tt, func() bool {
		return a.activeEditorTab().State.Buffer.String() == "package one\n// changed here\n"
	}) {
		t.Errorf("open editor = %q", a.activeEditorTab().State.Buffer.String())
	}
}

// Matches of the same file show under one file heading, in order.
func TestTreeSearchGroupsMatchesByFile(t *testing.T) {
	groups := search.GroupMatches([]search.Match{
		{Path: "/a.go", Rel: "a.go", Line: 0},
		{Path: "/b.go", Rel: "b.go", Line: 1},
		{Path: "/a.go", Rel: "a.go", Line: 4},
	})
	if len(groups) != 2 || groups[0].Rel != "a.go" || len(groups[0].Matches) != 2 || groups[1].Rel != "b.go" {
		t.Fatalf("groups = %+v", groups)
	}
	if groups[0].Matches[1].Line != 4 {
		t.Errorf("grouped matches out of order: %+v", groups[0].Matches)
	}
}

// Matched words are split into highlighted spans.
func TestHighlightSpansMarksMatches(t *testing.T) {
	spans := highlightSpans("a needle and needle", "needle", search.Options{MatchCase: true})
	if len(spans) != 4 || spans[1].Text != "needle" || spans[3].Text != "needle" {
		t.Fatalf("spans = %+v", spans)
	}
	if spans[0].Text != "a " || spans[2].Text != " and " {
		t.Errorf("unexpected spans: %+v", spans)
	}
}

// The search field has case and regular-expression toggles, and they change
// what matches.
func TestTreeSearchOptions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "one.txt"), []byte("Needle\nneedle\nabc123\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	matches, _, err := search.Search([]string{dir}, "needle", search.Options{})
	if err != nil || len(matches) != 2 {
		t.Fatalf("case-insensitive matches = %d, err %v, want 2", len(matches), err)
	}
	matches, _, err = search.Search([]string{dir}, "needle", search.Options{MatchCase: true})
	if err != nil || len(matches) != 1 {
		t.Fatalf("case-sensitive matches = %d, err %v, want 1", len(matches), err)
	}
	matches, _, err = search.Search([]string{dir}, `\d+`, search.Options{Regex: true})
	if err != nil || len(matches) != 1 {
		t.Fatalf("regex matches = %d, err %v, want 1", len(matches), err)
	}
	if _, _, err := search.Search([]string{dir}, "(", search.Options{Regex: true}); err == nil {
		t.Error("invalid regular expression did not fail")
	}

	a, tt, _ := treeSearchApp(t, map[string]string{"main.go": "package main\n"})
	if err := tt.Click("Search and replace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	field, ok := tt.Find("Search")
	if !ok {
		t.Fatal("search field missing")
	}
	for _, label := range []string{"Match case", "Use regular expression"} {
		icon, ok := tt.Find(label)
		if !ok {
			t.Fatalf("search field missing %q", label)
		}
		if icon.X < field.X || icon.X+icon.W > field.X+field.W || icon.Y < field.Y || icon.Y+icon.H > field.Y+field.H {
			t.Errorf("%q at %v is outside the search field %v", label, icon, field)
		}
	}
	if tt.Checked("Match case") || tt.Checked("Use regular expression") {
		t.Errorf("search toggles start checked")
	}
	if err := tt.Click("Match case"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Checked("Match case") {
		t.Errorf("clicking Match case did not check it")
	}
	key := paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: "tree"}
	if !a.treeStateAt(key).matchCase.Peek() {
		t.Errorf("Match case signal not set")
	}
}

// The file heading stays pinned at the top while its matches scroll.
func TestTreeSearchFileHeaderSticks(t *testing.T) {
	a, tt, _ := treeSearchApp(t, map[string]string{
		"one.txt": strings.Repeat("needle\n", 100),
	})
	if err := tt.Click("Search and replace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	key := paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: "tree"}
	st := a.treeStateAt(key)
	st.query.Set("needle")
	if !waitFrames(t, tt, func() bool { return tt.HasText("100 matches in 1 file") }) {
		t.Fatalf("search results missing: %q", tt.Texts())
	}
	head, ok := tt.Find("one.txt")
	if !ok {
		t.Fatal("file heading missing")
	}
	tt.Scroll(head.Center(), 0, 120)
	stuck, ok := tt.Find("one.txt")
	if !ok {
		t.Fatal("file heading gone after scrolling")
	}
	if stuck.Y < head.Y-1 || stuck.Y > head.Y+1 {
		t.Errorf("file heading moved from %v to %v after scrolling", head.Y, stuck.Y)
	}
}

// The file list tag sits between the tree and search tags, lists the
// workspace's files by relative path, filters them by name, and opens one in
// the editor when clicked.
func TestTreeFileListSearchesFilesByName(t *testing.T) {
	a, tt, dir := treeSearchApp(t, map[string]string{
		"main.go":     "package main\n",
		"sub/note.go": "package sub\n",
		"other.txt":   "text\n",
		".hidden.go":  "package hidden\n",
	})
	if !waitFrames(t, tt, func() bool { return tt.HasText("main.go") }) {
		t.Fatalf("the tree did not show main.go: %q", tt.Texts())
	}
	for _, label := range []string{"File system tree", "File list", "Search and replace"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("tree header missing %q", label)
		}
	}
	tree, _ := tt.Find("File system tree")
	list, _ := tt.Find("File list")
	search, _ := tt.Find("Search and replace")
	if !(tree.X < list.X && list.X < search.X) {
		t.Errorf("tree tags out of order: %v, %v, %v", tree.X, list.X, search.X)
	}

	if err := tt.Click("File list"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// A blank field lists nothing, and waits for a query.
	if tt.HasText("sub/note.go") || tt.HasText("other.txt") || tt.HasText("main.go") {
		t.Fatalf("blank file list showed files: %q", tt.Texts())
	}

	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Type("note")
	tt.Frame()
	if !tt.HasText("sub/note.go") || tt.HasText("other.txt") || tt.HasText("main.go") {
		t.Fatalf("file list filter = %q", tt.Texts())
	}
	if tt.HasText(".hidden.go") {
		t.Errorf("file list listed a hidden file: %q", tt.Texts())
	}

	// The regular-expression toggle sits in the field, and filters by name.
	field, ok := tt.Find("Search files")
	if !ok {
		t.Fatal("file list field missing")
	}
	toggle, ok := tt.Find("Use regular expression")
	if !ok {
		t.Fatal("file list regex toggle missing")
	}
	if toggle.X < field.X || toggle.X+toggle.W > field.X+field.W || toggle.Y < field.Y || toggle.Y+toggle.H > field.Y+field.H {
		t.Errorf("regex toggle at %v is outside the search field %v", toggle, field)
	}
	if err := tt.Click("Use regular expression"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type(`^note\.go$`)
	tt.Frame()
	if !tt.HasText("sub/note.go") || tt.HasText("other.txt") || tt.HasText("main.go") {
		t.Fatalf("regex file list filter = %q", tt.Texts())
	}

	if err := tt.Click("sub/note.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tab := a.activeEditorTab()
	if tab == nil || tab.Path != filepath.Join(dir, "sub", "note.go") {
		t.Fatalf("clicking a listed path did not open it: %+v", tab)
	}
	if !waitFrames(t, tt, func() bool { return tab.State.Buffer.String() == "package sub\n" }) {
		t.Errorf("editor buffer = %q", tab.State.Buffer.String())
	}
}

// Right-clicking an entry in the file tree, the file list, or the search
// results offers Copy Path and Copy Relative Path, and the two put the
// entry's absolute and workspace-relative paths on the clipboard.
func TestTreeEntryContextMenuCopiesPaths(t *testing.T) {
	a, tt, dir := treeSearchApp(t, map[string]string{
		"main.go":     "package main\n// needle\n",
		"sub/note.go": "package sub\n// needle\n",
	})
	if !waitFrames(t, tt, func() bool { return tt.HasText("main.go") && tt.HasText("sub") }) {
		t.Fatalf("the tree did not show the workspace: %q", tt.Texts())
	}

	copyFrom := func(target, item, want string) {
		t.Helper()
		if err := tt.RightClick(target); err != nil {
			t.Fatalf("right-click %q: %v", target, err)
		}
		settle(tt)
		if tt.SystemMenu() != nil || tt.Menu() != nil {
			t.Fatalf("%q menu is the system's, want one drawn in the window", target)
		}
		for _, label := range []string{"Copy Path", "Copy Relative Path"} {
			if !tt.HasExactText(label) {
				t.Fatalf("%q menu missing %q: %q", target, label, tt.Texts())
			}
		}
		if err := tt.Click(item); err != nil {
			t.Fatalf("choosing %q for %q: %v", item, target, err)
		}
		settle(tt)
		if got := tt.Clipboard(); got != want {
			t.Errorf("%q %s on %q = %q, want %q", target, item, target, got, want)
		}
	}

	// The folder tree: a folder, and a file inside it.
	copyFrom("sub", "Copy Path", filepath.Join(dir, "sub"))
	a.filesExpanded.Add(filepath.Join(dir, "sub"))
	tt.Frame()
	if !waitFrames(t, tt, func() bool { return tt.HasText("note.go") }) {
		t.Fatalf("the folder did not open: %q", tt.Texts())
	}
	copyFrom("note.go", "Copy Path", filepath.Join(dir, "sub", "note.go"))
	copyFrom("note.go", "Copy Relative Path", "sub/note.go")

	// The file list.
	if err := tt.Click("File list"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Type("note")
	if !waitFrames(t, tt, func() bool { return tt.HasText("sub/note.go") }) {
		t.Fatalf("file list results missing: %q", tt.Texts())
	}
	copyFrom("sub/note.go", "Copy Path", filepath.Join(dir, "sub", "note.go"))
	copyFrom("sub/note.go", "Copy Relative Path", "sub/note.go")

	// The search results, on a file's heading only, not on a match.
	if err := tt.Click("Search and replace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	key := paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: "tree"}
	a.treeStateAt(key).query.Set("needle")
	if !waitFrames(t, tt, func() bool { return tt.HasText("2 matches in 2 files") }) {
		t.Fatalf("search results missing: %q", tt.Texts())
	}
	copyFrom("sub/note.go", "Copy Relative Path", "sub/note.go")
	_ = tt.RightClick("sub/note.go:2")
	tt.Frame()
	if tt.HasExactText("Copy Path") || tt.HasExactText("Copy Relative Path") {
		t.Error("a matched line opened the path context menu")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

// The tree entry menu offers Rename under Copy Relative Path; choosing it
// turns the entry into an input that renames on Enter and aborts as another
// place is clicked, and open editors follow a rename.
func TestTreeEntryContextMenuRenamesEntry(t *testing.T) {
	a, tt, dir := treeSearchApp(t, map[string]string{
		"main.go":     "package main\n",
		"sub/note.go": "package sub\n",
	})
	if !waitFrames(t, tt, func() bool { return tt.HasText("main.go") && tt.HasText("sub") }) {
		t.Fatalf("the tree did not show the workspace: %q", tt.Texts())
	}
	old := filepath.Join(dir, "main.go")
	a.openEditorFile(old)
	waitForAccessText(t, tt, "package main")

	if err := tt.RightClick("main.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasExactText("Rename") {
		t.Fatalf("tree menu missing Rename: %q", tt.Texts())
	}
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("main.go") {
		t.Fatalf("the entry's input is not shown: %q", tt.Texts())
	}
	tt.Type("renamed.go")
	tt.Key(0, ui.KeyEnter)

	renamed := filepath.Join(dir, "renamed.go")
	if !waitFrames(t, tt, func() bool {
		_, err := os.Stat(renamed)
		return err == nil && tt.HasText("renamed.go") && !tt.HasText("main.go")
	}) {
		t.Fatalf("the tree did not follow the rename: %q", tt.Texts())
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the old file is still there: %v", err)
	}
	tab := a.activeEditorTab()
	if tab == nil || tab.Path != renamed || tab.Name != "renamed.go" {
		t.Fatalf("the open editor did not follow the rename: %+v", tab)
	}
	if got := tab.State.Buffer.String(); got != "package main\n" {
		t.Errorf("the renamed editor's text = %q", got)
	}

	// A folder rename moves the files under it.
	if err := tt.RightClick("sub"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("docs")
	tt.Key(0, ui.KeyEnter)
	docs := filepath.Join(dir, "docs")
	if !waitFrames(t, tt, func() bool {
		_, err := os.Stat(filepath.Join(docs, "note.go"))
		return err == nil && tt.HasText("docs") && !tt.HasText("sub")
	}) {
		t.Fatalf("the tree did not follow the folder rename: %q", tt.Texts())
	}

	// Clicking another row aborts the rename, as Escape does.
	if err := tt.RightClick("renamed.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("cancelled.go")
	tt.Frame()
	if err := tt.Click("docs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("renamed.go") || tt.HasText("cancelled.go") {
		t.Fatalf("clicking another row did not abort the rename: %q", tt.Texts())
	}
	if _, err := os.Stat(filepath.Join(dir, "cancelled.go")); !os.IsNotExist(err) {
		t.Errorf("the aborted rename created a file: %v", err)
	}
	if err := tt.RightClick("renamed.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("cancelled.go")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText("renamed.go") || tt.HasText("cancelled.go") {
		t.Fatalf("Escape did not abort the rename: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

// The tree entry menu offers Delete under Rename, which asks for
// confirmation before moving the entry to the trash, and Cancel leaves it
// where it is.
func TestTreeEntryContextMenuDeletesToTrash(t *testing.T) {
	a, tt, dir := treeSearchApp(t, map[string]string{
		"main.go":     "package main\n",
		"sub/note.go": "package sub\n",
	})
	if !waitFrames(t, tt, func() bool { return tt.HasText("main.go") && tt.HasText("sub") }) {
		t.Fatalf("the tree did not show the workspace: %q", tt.Texts())
	}
	old := filepath.Join(dir, "main.go")
	a.openEditorFile(old)
	waitForAccessText(t, tt, "package main")
	tab := a.activeEditorTab()

	if err := tt.RightClick("main.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasExactText("Rename") || !tt.HasExactText("Delete") {
		t.Fatalf("tree menu missing Rename or Delete: %q", tt.Texts())
	}
	if rename, ok := tt.Find("Rename"); ok {
		if del, ok := tt.Find("Delete"); !ok || del.Y <= rename.Y {
			t.Fatalf("Delete is not under Rename: rename %v, delete %v", rename, del)
		}
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Delete main.go?") || !tt.HasText("trash") {
		t.Fatalf("no delete confirmation: %q", tt.Texts())
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("the file went before it was confirmed: %v", err)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("Cancel removed the file: %v", err)
	}

	if err := tt.RightClick("main.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	treeHas := func(name string) bool {
		for _, n := range a.activeTreeItems() {
			if n.Name == name {
				return true
			}
		}
		return false
	}
	if !waitFrames(t, tt, func() bool {
		_, err := os.Stat(old)
		return os.IsNotExist(err) && tab.Deleted.Peek() && !treeHas("main.go")
	}) {
		t.Fatalf("the file was not moved to the trash or the editor was not marked deleted: %q", tt.Texts())
	}
	if runtime.GOOS == "darwin" {
		trashed := filepath.Join(os.Getenv("HOME"), ".Trash", "main.go")
		if _, err := os.Stat(trashed); err != nil {
			t.Errorf("the file is not in the trash at %s: %v", trashed, err)
		}
	}

	// A folder moves to the trash too.
	if err := tt.RightClick("sub"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	if !waitFrames(t, tt, func() bool {
		_, err := os.Stat(filepath.Join(dir, "sub"))
		return os.IsNotExist(err) && !tt.HasText("sub") && !treeHas("sub")
	}) {
		t.Fatalf("the folder was not moved to the trash: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

// searchCancelBackend is a search backend that keeps a search running until
// its context is canceled.
type searchCancelBackend struct {
	backend.Backend
	started  chan string
	canceled chan error
}

func (b *searchCancelBackend) SearchWorkspace(ctx context.Context, roots []string, query string, opts search.Options) ([]search.Match, int, error) {
	b.started <- query
	<-ctx.Done()
	b.canceled <- ctx.Err()
	return nil, 0, ctx.Err()
}

// A new query cancels the search of the previous one instead of letting both
// read the workspace.
func TestTreeSearchCancelsStaleQuery(t *testing.T) {
	a, _, _ := treeSearchApp(t, map[string]string{"main.go": "package main\n"})
	st := a.treeStateAt(paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: "tree"})
	b := &searchCancelBackend{
		Backend:  backend.Local{},
		started:  make(chan string, 4),
		canceled: make(chan error, 4),
	}
	a.SetBackend(b)

	st.query.Set("first")
	a.runTreeSearch(st)
	select {
	case q := <-b.started:
		if q != "first" {
			t.Fatalf("started search = %q, want first", q)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first search did not start")
	}

	st.query.Set("second")
	a.runTreeSearch(st)
	select {
	case err := <-b.canceled:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("stale search stopped with %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stale search was not canceled")
	}
	select {
	case q := <-b.started:
		if q != "second" {
			t.Fatalf("started search = %q, want second", q)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the second search did not start")
	}

	// Clearing the query cancels the search too.
	st.query.Set("")
	a.runTreeSearch(st)
	select {
	case <-b.canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("the cleared search was not canceled")
	}
}
