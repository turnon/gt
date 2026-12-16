package layout

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitDirectionsAndRemove(t *testing.T) {
	root := Node{ID: "pane", Type: "conversation"}
	for _, tc := range []struct {
		side      SplitDirection
		direction string
		before    bool
	}{
		{SplitLeft, "horizontal", true},
		{SplitRight, "horizontal", false},
		{SplitUp, "vertical", true},
		{SplitDown, "vertical", false},
	} {
		got, ok := Split(root, "pane", "editor", tc.side)
		if !ok {
			t.Fatalf("%s: no split", tc.side.Label())
		}
		if got.Layout != tc.direction || len(got.Children) != 2 {
			t.Fatalf("%s: layout = %+v", tc.side.Label(), got)
		}
		newPane, oldPane := got.Children[0], got.Children[1]
		if !tc.before {
			newPane, oldPane = oldPane, newPane
		}
		if newPane.Type != "editor" || oldPane.Type != "conversation" || oldPane.ID != "pane" {
			t.Errorf("%s: children = %+v", tc.side.Label(), got.Children)
		}
	}

	split, _ := Split(root, "pane", "editor", SplitRight)
	if got := Remove(split, split.Children[1].ID); got.ID != "pane" || got.Type != "conversation" {
		t.Fatalf("removing a pane left %+v, want the conversation alone", got)
	}
	if got := Remove(root, "pane"); !got.Empty() {
		t.Fatalf("removing the last pane left %+v", got)
	}
}

func TestSwapKeepsPaneIDs(t *testing.T) {
	root := Node{Layout: "horizontal", Children: []Node{
		{ID: "left", Type: "tree"},
		{ID: "right", Type: "conversation"},
	}}
	got, ok := Swap(root, "left", "right")
	if !ok {
		t.Fatal("no swap")
	}
	if got.Children[0].ID != "right" || got.Children[0].Type != "conversation" ||
		got.Children[1].ID != "left" || got.Children[1].Type != "tree" {
		t.Fatalf("panes did not swap: %+v", got.Children)
	}
}

func TestNormalizeKeepsEmptyAndDefaultsMissing(t *testing.T) {
	def := func() *Node { return &Node{ID: "root", Type: "tree"} }
	if got := Normalize(&Node{}, def); got == nil || !got.Empty() {
		t.Fatalf("an explicit empty layout became %+v", got)
	}
	if got := Normalize(nil, def); got == nil || !HasPanes(*got) {
		t.Fatalf("a missing layout did not get the default: %+v", got)
	}
}

func TestConfigNormalizesAndPersists(t *testing.T) {
	def := func() *Node { return &Node{ID: "root", Type: "tree"} }
	path := filepath.Join(t.TempDir(), "layout.json")
	opts := ConfigOptions{DefaultLayout: def}
	cfg, err := LoadConfig(path, "/work/project", opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Active) != 1 || cfg.Active[0] != "/work/project" || len(cfg.Workspaces) != 1 {
		t.Fatalf("default config = %+v", cfg)
	}
	if cfg.Workspaces[0].Layout == nil || !HasPanes(*cfg.Workspaces[0].Layout) {
		t.Fatalf("workspace has no layout: %+v", cfg.Workspaces[0])
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"active"`) || strings.Contains(string(data), `"tabs"`) {
		t.Fatalf("saved config does not call the open list active:\n%s", data)
	}
	again, err := LoadConfig(path, "", opts)
	if err != nil {
		t.Fatal(err)
	}
	if again.Active[0] != cfg.Active[0] {
		t.Fatalf("saved active = %v, want %v", again.Active, cfg.Active)
	}
}

func TestConfigReadsLegacyTabsKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "layout.json")
	body := `{"tabs": ["group-one"], "workspaces": [{"id": "group-one"}]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path, "", ConfigOptions{DefaultLayout: func() *Node { return NewPaneLayout() }})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Active) != 1 || cfg.Active[0] != "group-one" {
		t.Fatalf("legacy tabs read as active = %v", cfg.Active)
	}
}

func TestLayoutSplitsChoosesAndClosesPane(t *testing.T) {
	path := filepath.Join(t.TempDir(), "layout.json")
	closed := 0
	s := New(Options{
		ConfigPath: path,
		DefaultLayout: func() *Node {
			return &Node{ID: "root", Type: "conversation"}
		},
		Kinds: []Kind{
			{Name: "tree", Label: "Tree"},
			{Name: "conversation", Label: "Conversation"},
			{Name: "terminal", Label: "Terminal"},
		},
		OnPaneClosed: func(s *Layout, key Key, workspace string) { closed++ },
	})
	dir := t.TempDir()
	s.SetConfig(Config{Active: []string{dir}, Workspaces: []Workspace{{ID: dir}}})
	tab := s.Tabs.Peek()[0]
	key := Key{Tab: tab.ID, Cell: "root"}

	s.SplitPane(key, SplitRight)
	layout := s.Workspaces.Peek()[0].Layout
	if layout == nil || layout.Layout != "horizontal" || len(layout.Children) != 2 {
		t.Fatalf("layout after split = %+v", layout)
	}
	child := Key{Tab: tab.ID, Cell: layout.Children[1].ID}
	s.ChoosePaneType(child, "terminal")
	if got := s.Workspaces.Peek()[0].Layout.Children[1].Type; got != "terminal" {
		t.Fatalf("chosen pane type = %q", got)
	}
	s.ClosePane(key, dir)
	if closed != 1 {
		t.Errorf("OnPaneClosed ran %d times, want 1", closed)
	}
	if layout := s.Workspaces.Peek()[0].Layout; layout == nil || layout.Type != "terminal" {
		t.Fatalf("layout after close = %+v", layout)
	}
	cfg, err := LoadConfig(path, "", ConfigOptions{DefaultLayout: func() *Node { return NewPaneLayout() }})
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Workspaces[0].Layout; got == nil || got.Type != "terminal" {
		t.Errorf("saved layout = %+v", got)
	}
}
