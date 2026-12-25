package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	gtlayout "github.com/turnon/gt/layout"
	"github.com/turnon/gt/pi"

	"github.com/turnon/gt/git"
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
	for _, choice := range []string{"Open a pane", "Tree", "Conversation", "Editor", "Terminal"} {
		if !tt.HasText(choice) {
			t.Fatalf("the new workspace does not list %q: %q", choice, tt.Texts())
		}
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
	for _, choice := range []string{"Open a pane", "Tree", "Conversation", "Editor", "Terminal"} {
		if !tt.HasText(choice) {
			t.Fatalf("the new pane does not list %q: %q", choice, tt.Texts())
		}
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

func TestEditorPaneShowsSelectedFile(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	content := "package main // editor probe\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	for i := 0; i < 200 && !tt.HasText("main.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if err := tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && !accessHasText(tt, content); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !accessHasText(tt, content) {
		if tab := a.activeEditorTab(); tab != nil {
			t.Fatalf("editor did not show the file: %q", tab.State.Buffer.String())
		}
		t.Fatal("editor did not open the file")
	}
}

// Opening a file from the tree updates the editor pane alone, without remaking
// the layout around it: the tree keeps its scroll position.
func TestTreeKeepsScrollWhenFileOpened(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	dir := t.TempDir()
	const content = "// tree scroll probe\n"
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("f%03d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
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

	tt := ui.NewTester(a.view, 980, 420)
	for i := 0; i < 200 && !tt.HasText("f000.txt"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	tree, ok := tt.AccessByRole(ui.RoleTree, "Workspaces")
	if !ok {
		t.Fatalf("no tree in %v", tt.AccessAll())
	}
	tt.Scroll(tree.Bounds.Center(), 0, 600)
	tt.Frame()
	if r, ok := tt.Find("f000.txt"); ok && r.H > 0 {
		t.Fatalf("tree did not scroll: f000 at %v", r)
	}
	marker, ok := tt.Find("f022.txt")
	if !ok || marker.H == 0 {
		t.Fatalf("f022 not in view after scrolling: %v, %v", marker, ok)
	}

	const clicked = "f030.txt"
	if r, ok := tt.Find(clicked); !ok || r.H == 0 {
		t.Fatalf("%s not in view: %v, %v", clicked, r, ok)
	}
	if err := tt.Click(clicked); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.fileSel.Peek(); got != filepath.Join(dir, clicked) {
		t.Fatalf("tree selection = %q, want %s", got, clicked)
	}
	waitForAccessText(t, tt, content)
	if got, ok := tt.Find("f022.txt"); !ok || got != marker {
		t.Fatalf("tree moved after opening a file: f022 %v -> %v", marker, got)
	}
	if r, ok := tt.Find("f000.txt"); ok && r.H > 0 {
		t.Fatalf("tree scrolled back to top: f000 at %v", r)
	}
}

// A file chosen in the tree before there is an editor pane opens when it is
// clicked again after one is split open: the click leaves the selection as
// it was, so the selection watcher alone does not hear it.
func TestChosenFileOpensAfterEditorSplit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	dir := t.TempDir()
	content := "package main // split probe\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID:     dir,
			Layout: &layoutNode{Type: paneTree},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	for i := 0; i < 200 && !tt.HasText("main.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if err := tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.fileSel.Peek(); got != filepath.Join(dir, "main.go") {
		t.Fatalf("tree selection = %q, want main.go", got)
	}
	if a.activeEditorTab() != nil {
		t.Fatal("a file opened before the editor pane existed")
	}

	// Split the tree and turn the new pane into an editor.
	tabID := a.Tabs.Peek()[0].ID
	a.SplitPane(paneKey{Tab: tabID, Cell: a.workspaceLayout(dir).ID}, splitRight)
	tt.Frame()
	fresh := ""
	for id, kind := range leafIDs(a.workspaceLayout(dir)) {
		if kind == paneNew {
			fresh = id
		}
	}
	if fresh == "" {
		t.Fatal("the split made no pane to choose a kind for")
	}
	a.ChoosePaneType(paneKey{Tab: tabID, Cell: fresh}, paneEditor)

	for i := 0; i < 200 && !tt.HasText("main.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if err := tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	waitForAccessText(t, tt, content)
}

func TestEditorPaneTagsOpenAndCloseFiles(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one.go"), filepath.Join(dir, "two.go")
	if err := os.WriteFile(one, []byte("package one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(two, []byte("package two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	for i := 0; i < 200 && !tt.HasText("one.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if err := tt.Click("one.go"); err != nil {
		t.Fatal(err)
	}
	waitForAccessText(t, tt, "package one")
	if err := tt.Click("two.go"); err != nil {
		t.Fatal(err)
	}
	waitForAccessText(t, tt, "package two")

	// Both files are tags, and choosing one shows its text again.
	if err := tt.Click("Open one.go"); err != nil {
		t.Fatalf("the first file's tag is missing: %v", err)
	}
	waitForAccessText(t, tt, "package one")

	// The cross closes a tag and chooses the file next to it.
	if err := tt.Click("Close one.go"); err != nil {
		t.Fatal(err)
	}
	waitForAccessText(t, tt, "package two")
	if _, ok := tt.Find("Open one.go"); ok {
		t.Errorf("the closed file's tag is still shown")
	}

	if err := tt.Click("Close two.go"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && !tt.HasText("Select a file in the tree."); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tt.HasText("Select a file in the tree.") {
		t.Fatalf("closing every tag left no empty state: %q", tt.Texts())
	}
}

func TestFileOpensInLastViewedEditor(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	one := write("one.go", "package one\n")
	two := write("two.go", "package two\n")
	three := write("three.go", "package three\n")
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
				{Type: paneEditor},
			}},
		}},
	})
	panes := editorPanes(a.workspaceLayout(dir))
	if len(panes) != 2 {
		t.Fatalf("editor panes = %d, want 2", len(panes))
	}
	first := editorKey{path: dir, cell: panes[0].ID}
	second := editorKey{path: dir, cell: panes[1].ID}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	// The first file goes to the first editor, which the workspace remembers.
	a.openEditorFile(one)
	waitForAccessText(t, tt, "package one")
	if p := a.editors.pane(second); p != nil && len(p.Tabs.Peek()) != 0 {
		t.Fatalf("the first file opened in the second editor: %d tags", len(p.Tabs.Peek()))
	}
	if got := a.editors.last[dir]; got != first.cell {
		t.Fatalf("last editor = %q, want %q", got, first.cell)
	}

	// Viewing the second editor brings the next file there, leaving the first
	// with the file it showed.
	a.editors.remember(second)
	a.openEditorFile(two)
	waitForAccessText(t, tt, "package two")
	if got := len(a.editors.tags(first)); got != 1 {
		t.Errorf("the first editor has %d tags, want 1", got)
	}
	if got := len(a.editors.tags(second)); got != 1 {
		t.Fatalf("the second editor has %d tags, want 1", got)
	}

	// Pressing a tag of the first editor makes it the one viewed last, so the
	// next file comes back to it.
	if err := tt.Click("Open one.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.openEditorFile(three)
	waitForAccessText(t, tt, "package three")
	if got := len(a.editors.tags(first)); got != 2 {
		t.Errorf("the first editor has %d tags, want 2", got)
	}
	if got := len(a.editors.tags(second)); got != 1 {
		t.Errorf("the second editor has %d tags, want 1", got)
	}
}

func TestEditingEditorRemembersIt(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	one := write("one.go", "package one\n")
	two := write("two.go", "package two\n")
	three := write("three.go", "package three\n")
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
				{Type: paneEditor},
			}},
		}},
	})
	panes := editorPanes(a.workspaceLayout(dir))
	if len(panes) != 2 {
		t.Fatalf("editor panes = %d, want 2", len(panes))
	}
	first := editorKey{path: dir, cell: panes[0].ID}
	second := editorKey{path: dir, cell: panes[1].ID}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(one)
	waitForAccessText(t, tt, "package one")
	a.editors.remember(second)
	a.openEditorFile(two)
	waitForAccessText(t, tt, "package two")

	// Editing the first editor makes it the one edited last, so the next file
	// opened shows there too.
	a.editors.tags(first)[0].State.Buffer.Set("package changed\n")
	for i := 0; i < 200 && a.editors.last[dir] != first.cell; i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if got := a.editors.last[dir]; got != first.cell {
		t.Fatalf("last editor = %q, want the edited %q", got, first.cell)
	}
	a.openEditorFile(three)
	waitForAccessText(t, tt, "package three")
	if got := len(a.editors.tags(first)); got != 2 {
		t.Errorf("the first editor has %d tags, want 2", got)
	}
	if got := len(a.editors.tags(second)); got != 1 {
		t.Errorf("the second editor has %d tags, want 1", got)
	}
}

func TestEmptyEditorClickRemembersIt(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	path := filepath.Join(dir, "one.go")
	if err := os.WriteFile(path, []byte("package one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
				{Type: paneEditor},
			}},
		}},
	})
	panes := editorPanes(a.workspaceLayout(dir))
	if len(panes) != 2 {
		t.Fatalf("editor panes = %d, want 2", len(panes))
	}
	first := editorKey{path: dir, cell: panes[0].ID}
	second := editorKey{path: dir, cell: panes[1].ID}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	// Both editors are empty. Clicking the second one's empty state makes it
	// the editor viewed last, with nothing opened in it yet.
	var empty []ui.Rect
	for _, info := range tt.AccessAll() {
		if strings.Contains(info.Name, "Select a file in the tree.") || strings.Contains(info.Value, "Select a file in the tree.") {
			empty = append(empty, info.Bounds)
		}
	}
	if len(empty) != 2 {
		t.Fatalf("empty editor states = %d, want 2: %q", len(empty), tt.Texts())
	}
	rightmost := empty[0]
	for _, r := range empty[1:] {
		if r.X > rightmost.X {
			rightmost = r
		}
	}
	tt.ClickAt(rightmost.Center())
	tt.Frame()
	if got := a.editors.last[dir]; got != second.cell {
		t.Fatalf("last editor = %q, want the clicked empty %q", got, second.cell)
	}

	a.openEditorFile(path)
	waitForAccessText(t, tt, "package one")
	if p := a.editors.pane(first); p != nil && len(p.Tabs.Peek()) != 0 {
		t.Errorf("the first file went to the first editor")
	}
	if got := len(a.editors.tags(second)); got != 1 {
		t.Fatalf("the second editor has %d tags, want 1", got)
	}
}

func TestEditorTagsScrollSideways(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("file%02d.go", i)
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	for _, path := range paths {
		a.openEditorFile(path)
	}
	tt.Frame()

	// The file opened last is the active one, and its tag is scrolled into view.
	last, ok := tt.Find("Open file11.go")
	if !ok {
		t.Fatalf("the last file's tag is missing: %q", tt.Texts())
	}
	if last.X < 0 || last.X+last.W > 980 {
		t.Errorf("the active tag is out of view: %+v", last)
	}

	// The strip scrolls sideways to the tags off its left.
	first, ok := tt.Find("Open file00.go")
	if !ok {
		t.Fatal("the first file's tag is missing")
	}
	tt.Scroll(ui.Point{X: last.X + 4, Y: last.Y + last.H/2}, -300, 0)
	tt.Frame()
	after, ok := tt.Find("Open file00.go")
	if !ok {
		t.Fatal("the first file's tag is missing after scrolling")
	}
	if after.X <= first.X {
		t.Errorf("the tag strip did not scroll sideways: %v, then %v", first, after)
	}
}

func TestEditorEditsAndSavesWithShortcut(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	path := filepath.Join(dir, "one.go")
	if err := os.WriteFile(path, []byte("package one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(path)
	waitForAccessText(t, tt, "package one")
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}
	tab.State.Buffer.Set("package changed\n")
	for i := 0; i < 200 && !tab.Modified.Peek(); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tab.Modified.Peek() {
		t.Fatal("the edit did not mark the file modified")
	}
	if !tt.HasText("●") {
		t.Errorf("the modified tag has no mark: %q", tt.Texts())
	}

	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	if tab.Modified.Peek() {
		t.Error("the file is still marked modified after saving")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), "package changed\n"; got != want {
		t.Errorf("saved file = %q, want %q", got, want)
	}
}

func TestEditorLargeFileIsReadOnly(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	path := filepath.Join(dir, "large.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", editorReadLimit+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(path)
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}
	for i := 0; i < 200 && !tab.Truncated.Peek(); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tab.Truncated.Peek() || !tab.State.ReadOnly {
		t.Fatalf("a file over the read limit is editable: truncated=%v readOnly=%v", tab.Truncated.Peek(), tab.State.ReadOnly)
	}
	waitForText(t, tt, "read-only copy")
}

// The editor's gutter marks its changes against HEAD, as Git's do: a dirty
// working tree is marked as the file is opened, and saving keeps the marks
// until the change is committed.
func TestEditorMarksChangesAgainstHead(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		all := append([]string{"-C", dir, "-c", "user.email=gt@example.com", "-c", "user.name=gt", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", all...).CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
		}
	}
	runGit("init", "-q")
	path := filepath.Join(dir, "README.md")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-qm", "first")
	// The working tree is dirty already when the editor reads it.
	if err := os.WriteFile(path, []byte("one\nTWO\nthree\nfour\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(path)
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}
	for i := 0; i < 200 && tab.State.DiffBase == nil; i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if tab.State.DiffBase == nil {
		t.Fatal("the editor has no changes to mark: no DiffBase")
	}
	if got, want := tab.State.DiffBase.String(), "one\ntwo\nthree\n"; got != want {
		t.Fatalf("diff base = %q, want HEAD's %q", got, want)
	}
	tt.Frame()

	// The changes are the hunks against HEAD: the changed line, then the
	// added one.
	if !tab.State.Run(editor.NextHunk) {
		t.Fatal("the editor found no change to go to")
	}
	if got := tab.State.CursorPos().Line; got != 1 {
		t.Errorf("first change at line %d, want 1", got)
	}
	if !tab.State.Run(editor.NextHunk) {
		t.Fatal("the editor found no second change")
	}
	if got := tab.State.CursorPos().Line; got != 3 {
		t.Errorf("second change at line %d, want 3", got)
	}

	// Saving leaves the marks: they are the working tree against HEAD, not
	// against the text last saved.
	if err := a.saveEditorFile(tab); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tab.State.Run(editor.NextHunk) {
		t.Error("saving took the changes' marks away")
	}

	// A file HEAD does not have is all added.
	if base, ok := git.HeadText(filepath.Join(dir, "new.md")); !ok || base != "" {
		t.Errorf("untracked file's base = %q, %v, want an empty one in the work tree", base, ok)
	}
	// A path outside a Git work tree has no base to mark changes against.
	if base, ok := git.HeadText(filepath.Join(t.TempDir(), "plain.md")); ok || base != "" {
		t.Errorf("plain file's base = %q, %v, want none", base, ok)
	}
}

// A commit takes the changes the editor's gutter and the tree mark into
// HEAD: the repository's watch refreshes both, leaving the gutter nothing
// to mark and the tree's file clean.
func TestCommitClearsMarks(t *testing.T) {
	dir := t.TempDir()
	runGit := gitRepo(t, dir)
	path := filepath.Join(dir, "README.md")
	write(t, path, "one\ntwo\nthree\n")
	runGit("add", "README.md")
	runGit("commit", "-qm", "first")
	write(t, path, "one\nTWO\nthree\nfour\n")

	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(path)
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}
	for i := 0; i < 200 && tab.State.DiffBase == nil; i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if tab.State.DiffBase == nil {
		t.Fatal("the editor has no changes to mark: no DiffBase")
	}
	tt.Frame()
	if !tab.State.Run(editor.NextHunk) {
		t.Fatal("the dirty file shows no change to go to")
	}
	if !waitFrames(t, tt, func() bool { return a.changeAt(path) == git.Modified }) {
		t.Fatalf("the tree does not mark the dirty file: %v", a.changeAt(path))
	}

	// Committing writes no file of the work tree: the repository's watch
	// asks for the marks again, as gt's does when HEAD moves.
	runGit("add", "README.md")
	runGit("commit", "-qm", "second")
	a.onGitEvent(dir)
	if !waitFrames(t, tt, func() bool {
		base := tab.State.DiffBase
		return base != nil && base.String() == "one\nTWO\nthree\nfour\n"
	}) {
		t.Fatalf("the gutter still marks changes against %q", tab.State.DiffBase)
	}
	tt.Frame()
	if tab.State.Run(editor.NextHunk) {
		t.Error("the commit left the gutter's marks")
	}
	if got := tab.State.Buffer.String(); got != "one\nTWO\nthree\nfour\n" {
		t.Errorf("the commit changed the open text: %q", got)
	}
	if !waitFrames(t, tt, func() bool { return a.changeAt(path) == git.Clean }) {
		t.Errorf("the tree still marks the committed file: %v", a.changeAt(path))
	}
}

// A click on a changed line's number in the editor's gutter shows the file's
// diff against HEAD, scrolled to that change; a click on an unchanged line
// selects the line, as the gutter does.
func TestEditorGutterClickShowsDiff(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		all := append([]string{"-C", dir, "-c", "user.email=gt@example.com", "-c", "user.name=gt", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", all...).CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
		}
	}
	runGit("init", "-q")
	path := filepath.Join(dir, "README.md")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-qm", "first")
	if err := os.WriteFile(path, []byte("one\nTWO\nthree\nfour\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(path)
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}
	for i := 0; i < 200 && tab.State.DiffBase == nil; i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if tab.State.DiffBase == nil {
		t.Fatal("the editor has no changes to show: no DiffBase")
	}
	key, ok := a.fileEditorKey()
	if !ok {
		t.Fatal("the file's editor pane is not known")
	}

	// A line without a change is selected, and no diff shows.
	a.showEditorDiff(key, tab, 0)
	if a.diffOpen.Peek() {
		t.Error("a click on an unchanged line showed a diff")
	}
	if got, want := tab.State.SelectedText(), "one\n"; got != want {
		t.Errorf("the click selected %q, want the line %q", got, want)
	}

	// The changed line shows the diff at its change.
	a.showEditorDiff(key, tab, 1)
	if !a.diffOpen.Peek() {
		t.Fatal("the click on a change did not show the diff")
	}
	if got := a.diffState.Layout; got != editor.DiffUnified {
		t.Errorf("the diff lays out %v, want the unified one", got)
	}
	if !a.diffState.ExpandUnchanged {
		t.Error("the diff hides unchanged lines")
	}
	hunks := a.diffState.Hunks()
	if len(hunks) != 2 || hunks[0].NewStart != 1 || hunks[1].NewStart != 3 {
		t.Fatalf("the diff's hunks = %+v, want the change at 1 and the addition at 3", hunks)
	}
	waitForText(t, tt, "HEAD → working tree")
	// The diff shows both texts: HEAD's changed line and the added one.
	waitForAccessText(t, tt, "TWO")
	waitForAccessText(t, tt, "four")

	// The layer is as wide as the editor's sub-window, ten lines high, and
	// centered in the sub-window.
	tt.Frame()
	tt.Frame()
	pane, ok := tt.Find("editor")
	if !ok {
		t.Fatal("the window shows no editor sub-window")
	}
	layer, ok := tt.Find("Changes against HEAD")
	if !ok {
		t.Fatal("the diff layer does not show")
	}
	if layer.X < pane.X || layer.X+layer.W > pane.X+pane.W || layer.W < pane.W-2 {
		t.Errorf("the layer %v is not as wide as its sub-window %v", layer, pane)
	}
	if layer.H != diffPeekHeight {
		t.Errorf("the layer is %g high, want ten lines, %g", layer.H, float32(diffPeekHeight))
	}
	if center, want := layer.Y+layer.H/2, pane.Y+pane.H/2; math.Abs(float64(center-want)) > 1 {
		t.Errorf("the layer's middle is at %g, want the sub-window's at %g", center, want)
	}
	// Dragging the bottom border resizes the layer, keeping its middle in
	// the sub-window's.
	from := ui.Point{X: layer.Center().X, Y: layer.Y + layer.H - 2}
	tt.Drag(from, ui.Point{X: from.X, Y: from.Y + 25})
	tt.Frame()
	tt.Frame()
	if layer, ok = tt.Find("Changes against HEAD"); !ok {
		t.Fatal("the diff layer went away while resizing")
	}
	if got, want := layer.H, float32(diffPeekHeight+50); math.Abs(float64(got-want)) > 2 {
		t.Errorf("dragging the bottom border made the layer %g high, want %g", got, want)
	}
	if center, want := layer.Y+layer.H/2, pane.Y+pane.H/2; math.Abs(float64(center-want)) > 1 {
		t.Errorf("the resized layer's middle is at %g, want the sub-window's at %g", center, want)
	}
	// A line is a line high, not the layer's ten lines: the rows the diff
	// shows are the editor's.
	if top, next := a.diffState.LineTop(editor.DiffNew, 2), a.diffState.LineTop(editor.DiffNew, 3); next-top < 15 || next-top > 25 {
		t.Errorf("a diff line is %g high, want about %d", next-top, diffPeekLineHeight)
	}
	// The layer has the keyboard, so what it covers takes no keys.
	if !tt.Focused("Changes against HEAD") {
		t.Error("the diff layer does not have the keyboard")
	}
	text := tab.State.Buffer.String()
	tt.Type("x")
	if got := tab.State.Buffer.String(); got != text {
		t.Errorf("typing reached the covered editor: %q", got)
	}

	// Escape closes the layer.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.diffOpen.Peek() {
		t.Error("Escape did not close the diff layer")
	}

	// Switching the pane to another file closes the layer.
	a.showEditorDiff(key, tab, 1)
	tt.Frame()
	if !a.diffOpen.Peek() {
		t.Fatal("the diff did not show again")
	}
	other := filepath.Join(dir, "other.md")
	if err := os.WriteFile(other, []byte("other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openEditorFile(other)
	tt.Frame()
	tt.Frame()
	if a.diffOpen.Peek() {
		t.Error("switching files left the diff layer showing")
	}
	if _, ok := tt.Find("Changes against HEAD"); ok {
		t.Error("the diff layer still shows over another file")
	}
}

func TestEditorCloseConfirmsUnsavedChanges(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	path := filepath.Join(dir, "one.go")
	if err := os.WriteFile(path, []byte("package one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(path)
	waitForAccessText(t, tt, "package one")
	tab := a.activeEditorTab()
	if tab == nil {
		t.Fatal("the file did not open in an editor")
	}
	modify := func() {
		tab.State.Buffer.Set("package changed\n")
		for i := 0; i < 200 && !tab.Modified.Peek(); i++ {
			tt.Frame()
			time.Sleep(time.Millisecond)
		}
		if !tab.Modified.Peek() {
			t.Fatal("the edit did not mark the file modified")
		}
	}

	modify()
	if err := tt.Click("Close one.go"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && !tt.HasText("It has unsaved changes."); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tt.HasText("It has unsaved changes.") {
		t.Fatalf("closing did not ask about unsaved changes: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Open one.go"); !ok {
		t.Fatal("Cancel closed the tag")
	}

	// Discard leaves the file on disk as it was.
	if err := tt.Click("Close one.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Discard"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tt, "Select a file in the tree.")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), "package one\n"; got != want {
		t.Errorf("Discard saved the edit: file = %q, want %q", got, want)
	}

	// Save in the confirmation writes the file and closes its tag.
	a.openEditorFile(path)
	waitForAccessText(t, tt, "package one")
	tab = a.activeEditorTab()
	modify()
	if err := tt.Click("Close one.go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tt, "Select a file in the tree.")
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), "package changed\n"; got != want {
		t.Errorf("Save did not write the file: %q, want %q", got, want)
	}
}

// waitForText frames until the window shows want.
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
	for _, want := range []string{"Tree", "Conversation", "Editor", "Terminal"} {
		if !tt.HasText(want) {
			t.Errorf("empty layout offers no %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Tree"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	layout := a.Workspaces.Peek()[0].Layout
	if layout == nil || !layout.IsLeaf() || layout.Type != paneTree || layout.ID == "" {
		t.Fatalf("chosen layout = %+v, want one tree pane", layout)
	}
	if tt.HasText("No sub-windows") {
		t.Errorf("the chooser stayed after opening a pane: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, "tree"); !ok {
		t.Errorf("the chosen tree pane is not drawn: %q", tt.Texts())
	}
	cfg, err := loadConfig(gtConfigPath(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Workspaces[0].Layout; got == nil || got.Type != paneTree {
		t.Errorf("saved layout = %+v", got)
	}
}

func TestEditorTagContextMenu(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	for _, name := range []string{"one.go", "two.go", "three.go"} {
		body := "package " + strings.TrimSuffix(name, ".go") + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	open := func(name string) {
		t.Helper()
		a.openEditorFile(filepath.Join(dir, name))
		waitForAccessText(t, tt, "package "+strings.TrimSuffix(name, ".go"))
	}
	open("one.go")
	open("two.go")
	open("three.go")

	if err := tt.RightClick("Open two.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if tt.SystemMenu() != nil || tt.Menu() != nil {
		t.Fatal("editor tag menu is the system's, want one drawn in the window")
	}
	wantMenu := []string{"Close", "Close Others", "Close to the Right", "Close All", "Copy Path", "Copy Relative Path"}
	for _, label := range wantMenu {
		if !tt.HasExactText(label) {
			t.Fatalf("editor tag menu missing %q: %q", label, tt.Texts())
		}
	}
	if err := tt.Click("Copy Path"); err != nil {
		t.Fatal(err)
	}
	if got, want := tt.Clipboard(), filepath.Join(dir, "two.go"); got != want {
		t.Errorf("Copy Path copied %q, want %q", got, want)
	}
	if err := tt.RightClick("Open two.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Copy Relative Path"); err != nil {
		t.Fatal(err)
	}
	if got, want := tt.Clipboard(), "two.go"; got != want {
		t.Errorf("Copy Relative Path copied %q, want %q", got, want)
	}
	if err := tt.RightClick("Open two.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Close Others"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Open one.go"); ok {
		t.Error("Close Others kept one.go")
	}
	if _, ok := tt.Find("Open two.go"); !ok {
		t.Error("Close Others closed the clicked tag")
	}
	if _, ok := tt.Find("Open three.go"); ok {
		t.Error("Close Others kept three.go")
	}

	open("one.go")
	open("three.go")
	if err := tt.RightClick("Open one.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Close to the Right"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Open three.go"); ok {
		t.Error("Close to the Right kept the tag after one.go")
	}
	if _, ok := tt.Find("Open one.go"); !ok {
		t.Error("Close to the Right closed the clicked tag")
	}

	if err := tt.RightClick("Open two.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Open two.go"); ok {
		t.Error("Close kept the clicked tag")
	}
	if _, ok := tt.Find("Open one.go"); !ok {
		t.Error("Close closed another tag")
	}

	open("two.go")
	if err := tt.RightClick("Open one.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Close All"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tt, "Select a file in the tree.")
	if p := a.editors.pane(a.editorKeyAt(paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: editorPanes(a.workspaceLayout(dir))[0].ID})); p != nil && len(p.Tabs.Peek()) != 0 {
		t.Fatalf("Close All left %d tags open", len(p.Tabs.Peek()))
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestEditorTagContextMenuCloseAllAsksAboutUnsavedChanges(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one.go"), filepath.Join(dir, "two.go")
	if err := os.WriteFile(one, []byte("package one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(two, []byte("package two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{
			ID: dir,
			Layout: &layoutNode{Direction: "horizontal", Children: []layoutNode{
				{Type: paneTree},
				{Type: paneEditor},
			}},
		}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(one)
	waitForAccessText(t, tt, "package one")
	a.openEditorFile(two)
	waitForAccessText(t, tt, "package two")
	a.openEditorFile(one)
	tab := a.activeEditorTab()
	if tab == nil || tab.Path != one {
		t.Fatal("one.go did not become the active tag")
	}
	tab.State.Buffer.Set("package changed\n")
	for i := 0; i < 200 && !tab.Modified.Peek(); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tab.Modified.Peek() {
		t.Fatal("the edit did not mark one.go modified")
	}

	if err := tt.RightClick("Open one.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Close All"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tt, "It has unsaved changes.")
	for _, name := range []string{"Open one.go", "Open two.go"} {
		if _, ok := tt.Find(name); !ok {
			t.Fatalf("%s closed before its close was confirmed", name)
		}
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, name := range []string{"Open one.go", "Open two.go"} {
		if _, ok := tt.Find(name); !ok {
			t.Fatalf("Cancel closed %s", name)
		}
	}

	if err := tt.RightClick("Open one.go"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Close All"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Discard"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tt, "Select a file in the tree.")
	if _, ok := tt.Find("Open two.go"); ok {
		t.Error("Close All kept the clean tag after Discard")
	}
}
