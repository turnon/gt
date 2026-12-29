package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	gtlayout "github.com/turnon/layout/lib"
	"github.com/turnon/gt/pi"
)

func TestConfigLoadsTabsAndLayout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".gt97.json")
	body := `{"tabs": ["/one", "/two", "/one"], "workspaces": [
		{"path": "/one", "layout": {"direction": "horizontal", "children": [
			{"type": "tree"},
			{"direction": "vertical", "children": [
				{"type": "editor"},
				{"type": "conversation"}
			]}
		]}}
	]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := loadConfig(path, "")
	if err != nil {
		t.Fatal(err)
	}
	wantTabs := []string{"/one", "/two", "/one"}
	if !slices.Equal(cfg.Active, wantTabs) {
		t.Fatalf("tabs = %v, want %v", cfg.Active, wantTabs)
	}
	if len(cfg.Workspaces) != 2 {
		t.Fatalf("workspaces = %+v", cfg.Workspaces)
	}
	layout := cfg.Workspaces[0].Layout
	if layout == nil || layout.Direction != "horizontal" || len(layout.Children) != 2 {
		t.Fatalf("layout = %+v", layout)
	}
	if got := layout.Children[0].Type; got != paneTree {
		t.Errorf("first pane = %q, want tree", got)
	}
	column := layout.Children[1]
	if column.Direction != "vertical" || len(column.Children) != 2 {
		t.Fatalf("nested layout = %+v", column)
	}
	if got := column.Children[1].Type; got != paneConversation {
		t.Errorf("last pane = %q, want conversation", got)
	}
	if got := cfg.Workspaces[1].Layout; got == nil || !gtlayout.HasPanes(*got) {
		t.Errorf("workspace from a tab has no layout")
	}
}

func TestDefaultConfigHasTabsAndLayouts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg, err := loadConfig(filepath.Join(home, ".gt97.json"), "/work/project")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Active, []string{"/work/project"}) {
		t.Fatalf("tabs = %v", cfg.Active)
	}
	if len(cfg.Workspaces) != 1 || cfg.Workspaces[0].Layout == nil || !gtlayout.HasPanes(*cfg.Workspaces[0].Layout) {
		t.Fatalf("workspaces = %+v", cfg.Workspaces)
	}

	data, err := os.ReadFile(filepath.Join(home, ".gt97.json"))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["active"] == nil || raw["workspaces"] == nil {
		t.Fatalf("config = %s", data)
	}
}

func TestPlusOpensNewTabPanel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	a.setWorkspaces([]workspace{{ID: dir}})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("New tab"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Choose a workspace") || !tt.HasText("Create workspace") {
		t.Fatalf("new tab panel missing: %q", tt.Texts())
	}

	if err := tt.Click(workspaceLabel(dir)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(a.Tabs.Peek()); got != 2 {
		t.Fatalf("tabs = %d, want 2", got)
	}
	if a.AddTabOpen.Peek() {
		t.Errorf("the new tab panel stayed open")
	}
}

func TestPlusCreatesWorkspaceFromFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	first := t.TempDir()
	a.setWorkspaces([]workspace{{ID: first}})
	second := t.TempDir()

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("New tab"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type(second)
	if err := tt.Click("Create workspace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if got := len(a.Tabs.Peek()); got != 2 {
		t.Fatalf("tabs = %d, want 2", got)
	}
	if ws := workspaceByPath(a.Workspaces.Peek(), second); ws == nil {
		t.Errorf("workspace %s not added: %+v", second, a.Workspaces.Peek())
	}
	// The new configuration is on disk, with both workspaces.
	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(cfg.Active, second) {
		t.Errorf("saved tabs = %v", cfg.Active)
	}
}

func TestNewWorkspaceOpensWithOneChooserPane(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	first := t.TempDir()
	a.setWorkspaces([]workspace{{ID: first}})
	second := t.TempDir()

	a.AddTabInput.Set(second)
	a.CreateWorkspaceTab()

	ws := workspaceByPath(a.Workspaces.Peek(), second)
	if ws == nil || ws.Layout == nil {
		t.Fatalf("workspace %s not added: %+v", second, a.Workspaces.Peek())
	}
	if layout := ws.Layout; !layout.IsLeaf() || layout.Type != paneNew {
		t.Fatalf("new workspace layout = %+v, want one %q pane", layout, paneNew)
	}

	// The one sub-window asks what it should show, and the choice sticks.
	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	for _, choice := range []string{"Open a pane", "Editor", "Conversation", "Terminal"} {
		if !tt.HasText(choice) {
			t.Fatalf("the new workspace does not list %q: %q", choice, tt.Texts())
		}
	}
	if tt.HasText("Tree") {
		t.Fatalf("the new workspace lists the removed tree pane: %q", tt.Texts())
	}
	if err := tt.Click("Terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if ws := workspaceByPath(a.Workspaces.Peek(), second); ws == nil || ws.Layout == nil || !ws.Layout.IsLeaf() || ws.Layout.Type != paneTerminal {
		t.Fatalf("chosen layout = %+v", ws)
	}
	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	if ws := workspaceByPath(cfg.Workspaces, second); ws == nil || ws.Layout == nil || ws.Layout.Type != paneTerminal {
		t.Errorf("saved workspace = %+v", ws)
	}
}

func TestCloseTabAsksThenCloses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	one, two := t.TempDir(), t.TempDir()
	a.setWorkspaces([]workspace{{ID: one}, {ID: two}})
	a.ActiveTab.Set(1)

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Close tab"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Close tab") || !tt.HasText("Cancel") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	if got := len(a.Tabs.Peek()); got != 2 {
		t.Fatalf("tab closed before confirmation: %d", got)
	}

	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(a.Tabs.Peek()); got != 1 {
		t.Fatalf("tabs = %d, want 1", got)
	}
	if got := a.Tabs.Peek()[0].Workspace; got != two {
		t.Errorf("wrong tab left: %s", got)
	}
}

func TestLayoutPlacesSubWindows(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Direction: "vertical", Children: []layoutNode{
					{Type: paneConversation},
					{Type: paneTerminal},
				}},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	for _, want := range []string{"tree", "conversation", "terminal"} {
		if !tt.HasText(want) {
			t.Errorf("layout missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("editor") {
		t.Errorf("the layout made a pane it does not place: %q", tt.Texts())
	}

	tree, ok := tt.Find("tree")
	if !ok {
		t.Fatal("no tree pane")
	}
	conv, ok := tt.Find("conversation")
	if !ok {
		t.Fatal("no conversation pane")
	}
	if tree.X >= conv.X {
		t.Errorf("tree is not left of conversation: tree %v, conversation %v", tree, conv)
	}
	term, ok := tt.Find("terminal")
	if !ok {
		t.Fatal("no terminal pane")
	}
	if term.Y <= conv.Y {
		t.Errorf("terminal is not below conversation: terminal %v, conversation %v", term, conv)
	}
	if tree.Y != conv.Y {
		t.Errorf("tree and conversation do not start together: tree %v, conversation %v", tree, conv)
	}
}

// TestLayoutPanesShareOneDivider is the doubled border the panes used to
// have: each drew its own border, so siblings met in a 2 DIP line. The
// split draws the one line, and the panes draw none.

func TestLayoutPanesShareOneDivider(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneConversation},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	left, ok := tt.AccessByRole(ui.RoleGroup, "tree")
	if !ok {
		t.Fatalf("no tree pane in %q", tt.Texts())
	}
	right, ok := tt.AccessByRole(ui.RoleGroup, "conversation")
	if !ok {
		t.Fatalf("no conversation pane in %q", tt.Texts())
	}
	l, r := left.Bounds, right.Bounds
	if gap := r.X - (l.X + l.W); gap != 1 {
		t.Errorf("the panes are %v DIPs apart, want the 1 DIP divider: tree %v, conversation %v", gap, l, r)
	}
	if l.X != sidebarWidth || r.X+r.W != 980 {
		t.Errorf("the panes do not fill the area right of the sidebar: tree %v, conversation %v", l, r)
	}
	if l.Y != r.Y || l.H != r.H {
		t.Errorf("side by side panes differ: tree %v, conversation %v", l, r)
	}
}

func TestLayoutSplitsThreePanes(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "vertical", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
				{Type: paneTerminal},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	var at [3]ui.Rect
	for i, kind := range []string{"tree", "editor", "terminal"} {
		r, ok := tt.Find(kind)
		if !ok {
			t.Fatalf("layout missing %q in %q", kind, tt.Texts())
		}
		at[i] = r
	}
	for i := 1; i < len(at); i++ {
		if at[i].Y <= at[i-1].Y {
			t.Errorf("panes are not stacked: %v", at)
		}
	}
	if d := at[0].H - at[1].H; d > 6 || d < -6 {
		t.Errorf("three panes are not even: %v", at)
	}
}

func TestConfigKeepsSplitSize(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".gt97.json")
	body := `{"tabs": ["/one"], "workspaces": [
		{"path": "/one", "layout": {"direction": "horizontal", "size": 28, "children": [
			{"type": "tree"},
			{"type": "conversation"}
		]}}
	]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Workspaces[0].Layout.Size; got != 28 {
		t.Fatalf("split size = %v, want 28", got)
	}
	if err := writeConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	again, err := loadConfig(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Workspaces[0].Layout.Size; got != 28 {
		t.Errorf("split size after reload = %v, want 28", got)
	}
}

func TestDraggedSplitSizeIsSavedAndRestored(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneConversation},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	tree, ok := tt.AccessByRole(ui.RoleGroup, "tree")
	if !ok {
		t.Fatalf("no tree pane in %q", tt.Texts())
	}
	divider, ok := tt.AccessByRole(ui.RoleSplitter, "Divider")
	if !ok {
		t.Fatalf("no divider in %q", tt.Texts())
	}
	from := divider.Bounds.Center()
	tt.Drag(from, ui.Point{X: from.X + 120, Y: from.Y})
	tt.Frame()

	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	size := cfg.Workspaces[0].Layout.Size
	if size <= 50 || size >= 100 {
		t.Fatalf("saved split size = %v, want the tree wider than half", size)
	}
	resized, ok := tt.AccessByRole(ui.RoleGroup, "tree")
	if !ok || resized.Bounds.W <= tree.Bounds.W {
		t.Fatalf("dragging did not widen the tree: before %v, after %v", tree.Bounds, resized.Bounds)
	}

	// A fresh app reading the saved configuration lays the panes out at
	// the size the drag left them.
	b := newTestApp()
	b.setConfig(cfg)
	tt2 := ui.NewTester(b.view, 980, 760)
	tt2.Frame()
	restored, ok := tt2.AccessByRole(ui.RoleGroup, "tree")
	if !ok {
		t.Fatalf("restored app has no tree pane in %q", tt2.Texts())
	}
	if d := restored.Bounds.W - resized.Bounds.W; d < -2 || d > 2 {
		t.Errorf("restored tree width = %v, want %v", restored.Bounds.W, resized.Bounds.W)
	}
}

func TestTabsSwitchWorkspaces(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	base := t.TempDir()
	one := filepath.Join(base, "alpha")
	two := filepath.Join(base, "beta")
	for _, dir := range []string{one, two} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(one, "one.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(two, "two.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setWorkspaces([]workspace{{ID: one}, {ID: two}})

	tt := ui.NewTester(a.view, 980, 760)
	for i := 0; i < 200 && !tt.HasText("one.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tt.HasText("one.go") || tt.HasText("two.go") {
		t.Fatalf("first tab's tree = %q", tt.Texts())
	}

	if err := tt.Click("beta"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && !tt.HasText("two.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tt.HasText("two.go") || tt.HasText("one.go") {
		t.Fatalf("second tab's tree = %q", tt.Texts())
	}
	if got := a.ActiveTab.Peek(); got != 1 {
		t.Errorf("active tab = %d, want 1", got)
	}
}

func TestActiveTabIsRememberedAcrossRestarts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	one, two := t.TempDir(), t.TempDir()
	a.setWorkspaces([]workspace{{ID: one}, {ID: two}})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click(workspaceLabel(two)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.ActiveTab.Peek(); got != 1 {
		t.Fatalf("active tab = %d, want 1", got)
	}

	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ActiveTab != 1 {
		t.Fatalf("saved active tab = %d, want 1", cfg.ActiveTab)
	}

	restarted := newTestApp()
	restarted.setConfig(cfg)
	if got := restarted.ActiveTab.Peek(); got != 1 {
		t.Fatalf("restored active tab = %d, want 1", got)
	}
}

func TestClosingActiveTabChoosesNeighbor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	one, two, three := t.TempDir(), t.TempDir(), t.TempDir()
	a.setWorkspaces([]workspace{{ID: one}, {ID: two}, {ID: three}})
	a.ActiveTab.Set(2)

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Close tab"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if got := len(a.Tabs.Peek()); got != 2 {
		t.Fatalf("tabs = %d", got)
	}
	if got := a.ActiveTab.Peek(); got != 1 {
		t.Errorf("active tab = %d, want 1", got)
	}

	// The confirmation's Escape leaves the tab alone.
	a.AskCloseTab(a.Tabs.Peek()[0].ID)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got := len(a.Tabs.Peek()); got != 2 {
		t.Errorf("Escape closed a tab: %d", got)
	}
}

func TestPaneMenuSplitsPaneThenChoosesTypeInCenter(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID:     dir,
			Layout: &layoutNode{Type: paneConversation},
		}},
	})
	oldID := a.Workspaces.Peek()[0].Layout.ID

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("conversation pane menu"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Split") {
		t.Fatalf("the pane menu has no Split: %q", tt.Texts())
	}
	if err := tt.Hover("Split"); err != nil {
		t.Fatal(err)
	}
	for _, side := range []string{"Left", "Right", "Up", "Down"} {
		if !tt.HasText(side) {
			t.Fatalf("the split submenu has no %q: %q", side, tt.Texts())
		}
	}
	if err := tt.Click("Left"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	layout := a.Workspaces.Peek()[0].Layout
	if layout == nil || layout.Direction != "horizontal" || len(layout.Children) != 2 {
		t.Fatalf("layout after splitting = %+v", layout)
	}
	if layout.Children[0].Type != paneNew || layout.Children[1].Type != paneConversation {
		t.Fatalf("the split did not make a chooser: %+v", layout.Children)
	}
	if layout.Children[1].ID != oldID {
		t.Errorf("Left put the old pane on the right: %+v", layout.Children)
	}
	if layout.Children[0].ID == "" || layout.Children[0].ID == oldID {
		t.Errorf("the new pane has no id of its own: %+v", layout.Children)
	}

	// The new pane lists what it can become, in its center.
	for _, choice := range []string{"Open a pane", "Editor", "Conversation", "Terminal"} {
		if !tt.HasText(choice) {
			t.Fatalf("the new pane does not list %q: %q", choice, tt.Texts())
		}
	}
	if tt.HasText("Tree") {
		t.Fatalf("the new pane lists the removed tree pane: %q", tt.Texts())
	}
	if err := tt.Click("Terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	layout = a.Workspaces.Peek()[0].Layout
	if layout == nil || layout.Direction != "horizontal" || len(layout.Children) != 2 {
		t.Fatalf("layout after choosing = %+v", layout)
	}
	if layout.Children[0].Type != paneTerminal || layout.Children[1].Type != paneConversation {
		t.Fatalf("the chosen pane is %+v", layout.Children)
	}
	if tt.HasText("Open a pane") {
		t.Errorf("the chooser stayed after a choice: %q", tt.Texts())
	}

	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Workspaces[0].Layout; got == nil || got.Direction != "horizontal" || len(got.Children) != 2 || got.Children[0].Type != paneTerminal {
		t.Errorf("saved layout = %+v", got)
	}
}

func TestPaneMenuFocusEnlargesPaneAndRestore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{ID: "root", Direction: "horizontal", Children: []layoutNode{
				{ID: "left", Type: paneTree},
				{ID: "right", Type: paneConversation},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	before, ok := tt.Find("tree")
	if !ok {
		t.Fatal("no tree pane")
	}
	if err := tt.Click("tree pane menu"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Focus") || !tt.HasText("Split") {
		t.Fatalf("the pane menu has no Focus and Split: %q", tt.Texts())
	}
	if err := tt.Click("Focus"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	focused, ok := tt.Find("tree")
	if !ok {
		t.Fatal("no focused tree pane")
	}
	if focused.W <= before.W {
		t.Errorf("focused pane is not wider: before %v, after %v", before, focused)
	}
	if focused.W < 900 || focused.H < 600 {
		t.Errorf("focused pane did not expand over the layout: %v", focused)
	}

	// A focused sub-window's menu only offers Restore.
	if err := tt.Click("tree pane menu"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Restore") {
		t.Fatalf("the focused pane menu has no Restore: %q", tt.Texts())
	}
	for _, gone := range []string{"Focus", "Split", "Swap"} {
		if tt.HasText(gone) {
			t.Errorf("the focused pane menu still has %q: %q", gone, tt.Texts())
		}
	}
	if err := tt.Click("Restore"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	restored, ok := tt.Find("tree")
	if !ok {
		t.Fatal("no tree pane after Restore")
	}
	if restored != before {
		t.Errorf("Restore did not put the pane back: before %v, after %v", before, restored)
	}
	if err := tt.Click("tree pane menu"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Split") {
		t.Fatalf("the restored pane menu has no Split: %q", tt.Texts())
	}
}

func TestPaneMenuSwapsTwoPanesInWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{ID: "root", Direction: "horizontal", Children: []layoutNode{
				{ID: "left", Type: paneTree},
				{ID: "right", Type: paneConversation},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("tree pane menu"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Swap") {
		t.Fatalf("the pane menu has no Swap: %q", tt.Texts())
	}
	if err := tt.Click("Swap"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	console := a.agentAt(paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: "right"})
	if err := tt.Click("conversation pane menu"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Swap"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	layout := a.Workspaces.Peek()[0].Layout
	if layout == nil || len(layout.Children) != 2 {
		t.Fatalf("layout after swap = %+v", layout)
	}
	if layout.Children[0].ID != "right" || layout.Children[0].Type != paneConversation ||
		layout.Children[1].ID != "left" || layout.Children[1].Type != paneTree {
		t.Fatalf("the panes did not swap places: %+v", layout.Children)
	}
	if got := a.agentAt(paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: "right"}); got != console {
		t.Errorf("the conversation's agent did not move with its pane")
	}

	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.Workspaces[0].Layout
	if got == nil || len(got.Children) != 2 || got.Children[0].ID != "right" || got.Children[0].Type != paneConversation {
		t.Errorf("saved layout = %+v", got)
	}

	// Choosing the same pane twice cancels instead of swapping.
	if err := tt.Click("conversation pane menu"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Swap"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("conversation pane menu"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Swap"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	layout = a.Workspaces.Peek()[0].Layout
	if layout.Children[0].ID != "right" || layout.Children[1].ID != "left" {
		t.Errorf("cancelling changed the layout: %+v", layout.Children)
	}
}

func TestConfigKeepsLayoutTree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".gt97.json")
	body := `{"tabs": ["/one"], "workspaces": [
		{"path": "/one", "layout": {"direction": "horizontal", "children": [
			{"type": "tree"},
			{"direction": "vertical", "children": [
				{"type": "editor"},
				{"type": "conversation"}
			]}
		]}}
	]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeConfig(path, cfg); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Workspaces []struct {
			Layout *layoutNode `json:"layout"`
		} `json:"workspaces"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	layout := raw.Workspaces[0].Layout
	if layout == nil || layout.Direction != "horizontal" || len(layout.Children) != 2 {
		t.Fatalf("saved layout = %+v\n%s", layout, data)
	}
	nested := layout.Children[1]
	if nested.Direction != "vertical" || len(nested.Children) != 2 || nested.Children[1].Type != paneConversation {
		t.Errorf("saved nested layout = %+v\n%s", nested, data)
	}
	if strings.Contains(string(data), "span") {
		t.Errorf("the saved layout kept an old span:\n%s", data)
	}
}

func waitForText(t *testing.T, tt *ui.Tester, want string) {
	t.Helper()
	for i := 0; i < 200 && !tt.HasText(want); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tt.HasText(want) {
		t.Fatalf("the window did not show %q: %q", want, tt.Texts())
	}
}

// waitForAccessText frames until the accessibility tree shows want.

func waitForAccessText(t *testing.T, tt *ui.Tester, want string) {
	t.Helper()
	for i := 0; i < 200 && !accessHasText(tt, want); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !accessHasText(tt, want) {
		t.Fatalf("the editor did not show %q", want)
	}
}

// accessHasText reports whether the accessibility tree shows a text, as an
// editor's value is not an element of its own in the tester's Texts.

func accessHasText(tt *ui.Tester, want string) bool {
	for _, node := range tt.AccessAll() {
		if strings.Contains(node.Value, want) || strings.Contains(node.Name, want) {
			return true
		}
	}
	return false
}

// conversationIDs lists the ids of a workspace's conversation panes.

func conversationIDs(a *app, path string) []string {
	var ids []string
	for _, node := range conversationPanes(a.workspaceLayout(path)) {
		ids = append(ids, node.ID)
	}
	return ids
}

func TestEachConversationPaneHasItsOwnAgent(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneConversation},
				{Type: paneConversation},
			}},
		}},
	})

	tab := a.Tabs.Peek()[0]
	ids := conversationIDs(a, dir)
	if len(ids) != 2 || ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
		t.Fatalf("conversation node ids = %v", ids)
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	one := a.agents[paneKey{Tab: tab.ID, Cell: ids[0]}]
	two := a.agents[paneKey{Tab: tab.ID, Cell: ids[1]}]
	if one == nil || two == nil {
		t.Fatalf("agents = %v", a.agents)
	}
	if one == two {
		t.Fatal("two conversation panes share one agent")
	}
	for _, g := range []*pi.Agent{one, two} {
		if g.Path != dir {
			t.Errorf("agent starts in %q, want %q", g.Path, dir)
		}
	}
}

func TestTabConversationAgentUsesItsWorkspace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	one, two := t.TempDir(), t.TempDir()
	a.setWorkspaces([]workspace{{ID: one}, {ID: two}})
	a.ActiveTab.Set(1)

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	tabs := a.Tabs.Peek()
	if len(tabs) != 2 {
		t.Fatalf("tabs = %v", tabs)
	}
	tabAgents := 0
	for k := range a.agents {
		if k.Tab != 0 {
			tabAgents++
		}
	}
	if tabAgents != 1 {
		t.Fatalf("tab agents = %d, want only the active tab's: %v", tabAgents, a.agents)
	}
	active := a.agents[paneKey{Tab: tabs[1].ID, Cell: conversationIDs(a, two)[0]}]
	if active == nil {
		t.Fatalf("no agent for the active tab: %v", a.agents)
	}
	if active.Path != two {
		t.Errorf("agent on tab %q starts in %q", two, active.Path)
	}

	// Switching tabs draws that workspace's conversation, and its agent
	// starts in its own folder.
	if err := tt.Click(workspaceLabel(one)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	other := a.agents[paneKey{Tab: tabs[0].ID, Cell: conversationIDs(a, one)[0]}]
	if other == nil {
		t.Fatalf("no agent for the first tab: %v", a.agents)
	}
	if other.Path != one {
		t.Errorf("agent on tab %q starts in %q", one, other.Path)
	}
}

func TestClosePaneKeepsSiblingSizes(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Size: 30, Children: []layoutNode{
				{ID: "tree", Type: paneTree},
				{ID: "col", Direction: "vertical", Size: 40, Children: []layoutNode{
					{ID: "conv", Type: paneConversation},
					{ID: "term", Type: paneTerminal},
				}},
			}},
		}},
	})
	tab := a.Tabs.Peek()[0]
	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	treeBefore, ok := tt.AccessByRole(ui.RoleGroup, "tree")
	if !ok {
		t.Fatalf("no tree pane in %q", tt.Texts())
	}

	a.ClosePane(gtlayout.Key{Tab: tab.ID, Cell: "term"}, dir)
	tt.Frame()
	treeAfter, ok := tt.AccessByRole(ui.RoleGroup, "tree")
	if !ok {
		t.Fatalf("no tree pane after close in %q", tt.Texts())
	}
	if d := treeAfter.Bounds.W - treeBefore.Bounds.W; d < -2 || d > 2 {
		t.Errorf("closing a sibling resized the tree from %v to %v", treeBefore.Bounds, treeAfter.Bounds)
	}
	conv, ok := tt.AccessByRole(ui.RoleGroup, "conversation")
	if !ok {
		t.Fatalf("no conversation pane after close in %q", tt.Texts())
	}
	if conv.Bounds.Y != treeAfter.Bounds.Y || conv.Bounds.H != treeAfter.Bounds.H {
		t.Errorf("conversation did not take its sibling's room: tree %v, conversation %v", treeAfter.Bounds, conv.Bounds)
	}
}

func TestClosePaneAsksThenCloses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneConversation},
				{Type: paneTree},
			}},
		}},
	})
	tab := a.Tabs.Peek()[0]
	ws := a.Workspaces.Peek()[0]
	convID := ws.Layout.Children[0].ID
	treeID := ws.Layout.Children[1].ID

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	convAgent := a.agents[paneKey{Tab: tab.ID, Cell: convID}]
	if convAgent == nil {
		t.Fatalf("no conversation agent: %v", a.agents)
	}

	// Cancel leaves the sub-window where it is.
	if err := tt.Click("tree pane menu"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Close tree pane?") || !tt.HasText("Cancel") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(a.Workspaces.Peek()[0].Layout.Children); got != 2 {
		t.Fatalf("a canceled close removed a pane: layout %+v", a.Workspaces.Peek()[0].Layout)
	}

	// Confirming removes the conversation pane and stops its agent.
	if err := tt.Click("conversation pane menu"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	layout := a.Workspaces.Peek()[0].Layout
	if layout == nil || layout.ID != treeID || layout.Type != paneTree {
		t.Fatalf("layout after closing = %+v", layout)
	}
	if _, ok := a.agents[paneKey{Tab: tab.ID, Cell: convID}]; ok {
		t.Errorf("the closed pane's agent still runs: %v", a.agents)
	}
	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Workspaces[0].Layout; got == nil || got.Type != paneTree {
		t.Errorf("saved layout = %+v", got)
	}
	if !tt.HasText("tree") || tt.HasText("conversation") {
		t.Errorf("closed pane still drawn: %q", tt.Texts())
	}
}

func TestCloseTabStopsItsAgents(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	a.setWorkspaces([]workspace{{ID: dir}})
	tab := a.Tabs.Peek()[0]

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	key := paneKey{Tab: tab.ID, Cell: conversationIDs(a, dir)[0]}
	if a.agents[key] == nil {
		t.Fatalf("no agent for the tab: %v", a.agents)
	}

	if err := tt.Click("Close tab"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if _, ok := a.agents[key]; ok {
		t.Errorf("the closed tab's agent still runs: %v", a.agents)
	}
}

func TestSheetSpeaksForThePaneThatRaisedIt(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneConversation},
				{Type: paneConversation},
			}},
		}},
	})
	tab := a.Tabs.Peek()[0]
	ids := conversationIDs(a, dir)
	first := a.primaryAgent()
	second := a.agentAt(paneKey{Tab: tab.ID, Cell: ids[1]})
	if first == second {
		t.Fatal("the panes share an agent")
	}

	second.ShowThinkingSheet()
	if got := a.dialogAgent(); got != second {
		t.Errorf("the sheet speaks for %p, want the pane that raised it (%p)", got, second)
	}
}

func TestEmptyLayoutLetsUserOpenPane(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{}}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if !tt.HasText("No sub-windows") {
		t.Fatalf("empty layout is not explained: %q", tt.Texts())
	}
	for _, want := range []string{"Editor", "Conversation", "Terminal"} {
		if !tt.HasText(want) {
			t.Errorf("empty layout offers no %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("Tree") {
		t.Errorf("empty layout offers the removed tree pane: %q", tt.Texts())
	}
	if err := tt.Click("Editor"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	layout := a.Workspaces.Peek()[0].Layout
	if layout == nil || !layout.IsLeaf() || layout.Type != paneEditor || layout.ID == "" {
		t.Fatalf("chosen layout = %+v, want one editor pane", layout)
	}
	if tt.HasText("No sub-windows") {
		t.Errorf("the chooser stayed after opening a pane: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, paneEditor); !ok {
		t.Errorf("the chosen editor pane is not drawn: %q", tt.Texts())
	}
	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Workspaces[0].Layout; got == nil || got.Type != paneEditor {
		t.Errorf("saved layout = %+v", got)
	}
}

// waitFrames frames until done, or the wait runs out.
func waitFrames(t *testing.T, tt *ui.Tester, done func() bool) bool {
	t.Helper()
	for i := 0; i < 200 && !done(); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	return done()
}
