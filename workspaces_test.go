package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	gtlayout "github.com/turnon/gt/layout"

	"github.com/turnon/gt/pi"
)

var uuid7RE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestWorkspacesConfigCreated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	path := gtConfigPath()
	if want := filepath.Join(home, ".gt97", "layout.json"); path != want {
		t.Fatalf("config path = %q, want %q", path, want)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("config exists before startup: %v", err)
	}

	list, err := loadWorkspaces(path, "/work/project")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "/work/project" {
		t.Fatalf("workspaces = %+v", list)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg workspaceConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("created config is not JSON: %v\n%s", err, data)
	}
	if len(cfg.Workspaces) != 1 || cfg.Workspaces[0].ID != "/work/project" {
		t.Fatalf("created config = %+v", cfg)
	}

	// The file is read back, not overwritten, once it exists.
	cfg.Workspaces = append(cfg.Workspaces, workspace{ID: "/work/other"})
	data, _ = json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	list, err = loadWorkspaces(path, "/elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[1].ID != "/work/other" {
		t.Fatalf("workspaces = %+v", list)
	}
}

func TestWorkspacesConfigIDIsStableUUID7(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	path := gtConfigPath()
	cfg, err := loadConfig(path, "/work/project")
	if err != nil {
		t.Fatal(err)
	}
	if !uuid7RE.MatchString(cfg.ID) {
		t.Fatalf("config id = %q, want a UUID7", cfg.ID)
	}
	first := cfg.ID

	// Saving, and loading again, keeps the ID assigned at creation.
	if err := writeConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	again, err := loadConfig(path, "/elsewhere")
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != first {
		t.Fatalf("config id changed: %q then %q", first, again.ID)
	}

	// A config written without an ID gets one and keeps it on the next write.
	other := filepath.Join(home, "other.json")
	if err := writeConfig(other, workspaceConfig{
		Active:     []string{"/one"},
		Workspaces: []workspace{{ID: "/one"}},
	}); err != nil {
		t.Fatal(err)
	}
	created, err := loadConfig(other, "")
	if err != nil {
		t.Fatal(err)
	}
	if !uuid7RE.MatchString(created.ID) {
		t.Fatalf("created id = %q, want a UUID7", created.ID)
	}
	if err := writeConfig(other, created); err != nil {
		t.Fatal(err)
	}
	preserved, err := loadConfig(other, "")
	if err != nil {
		t.Fatal(err)
	}
	if preserved.ID != created.ID {
		t.Fatalf("created id changed: %q then %q", created.ID, preserved.ID)
	}
}

func TestLayoutIDsAreUUID7AndOpenedTracksPanes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newTestApp()
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: defaultLayout()}},
	})

	root := a.workspaceLayout(dir)
	var ids []string
	var walk func(layoutNode)
	walk = func(n layoutNode) {
		ids = append(ids, n.ID)
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(root)
	if len(ids) != 3 {
		t.Fatalf("layout ids = %v, want a split and two panes", ids)
	}
	for _, id := range ids {
		if !uuid7RE.MatchString(id) {
			t.Fatalf("layout node id = %q, want a UUID7", id)
		}
	}

	path := gtOpenedPath()
	if want := filepath.Join(home, ".gt97", "opened.json"); path != want {
		t.Fatalf("opened path = %q, want %q", path, want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		List []map[string]json.RawMessage `json:"list"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("opened.json is not JSON: %v\n%s", err, data)
	}
	var paneIDs []string
	for _, n := range []layoutNode{root.Children[0], root.Children[1]} {
		paneIDs = append(paneIDs, n.ID)
	}
	if len(raw.List) != len(paneIDs) {
		t.Fatalf("opened entries = %s, want ids %v", data, paneIDs)
	}
	for i, entry := range raw.List {
		var id string
		if err := json.Unmarshal(entry["id"], &id); err != nil {
			t.Fatal(err)
		}
		if id != paneIDs[i] {
			t.Fatalf("opened[%d] id = %q, want %q", i, id, paneIDs[i])
		}
	}

	// Fields under an entry survive a layout save.
	seeded := fmt.Sprintf(`{"list":[{"id":%q,"extra":["a","b"]}]}`, paneIDs[0])
	if err := os.WriteFile(path, []byte(seeded), 0o644); err != nil {
		t.Fatal(err)
	}
	tabID := a.Tabs.Peek()[0].ID
	a.SplitPane(paneKey{Tab: tabID, Cell: paneIDs[0]}, splitRight)

	cfg, err := loadOpened(path)
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, entry := range cfg.List {
		if entry.ID != paneIDs[0] {
			continue
		}
		kept = true
		var extra []string
		if err := json.Unmarshal(entry.Fields["extra"], &extra); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(extra, []string{"a", "b"}) {
			t.Fatalf("opened fields = %v", extra)
		}
	}
	if !kept {
		t.Fatalf("opened entry %q dropped: %+v", paneIDs[0], cfg.List)
	}
	old := map[string]bool{paneIDs[0]: true, paneIDs[1]: true}
	newPane := ""
	for id := range leafIDs(a.workspaceLayout(dir)) {
		if !old[id] {
			newPane = id
		}
	}
	if newPane == "" || !uuid7RE.MatchString(newPane) {
		t.Fatalf("split pane id = %q, want a UUID7", newPane)
	}
}

func TestClientConfigPathUsesLayoutID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	id := "0190f5c2-7d4a-7b31-8a2f-6b1d2e3f4a5b"
	want := filepath.Join(home, ".gt97", "layout_"+id+".json")
	if got := gtClientConfigPath(id); got != want {
		t.Fatalf("client config path = %q, want %q", got, want)
	}
	cfg := config{connect: "ws://server:7777", clientLayoutID: id}
	if got := cfg.configFile(); got != want {
		t.Fatalf("config file = %q, want %q", got, want)
	}
	if got := cfg.configLabel(); got != "~/.gt97/layout_"+id+".json" {
		t.Fatalf("config label = %q", got)
	}
}

func TestWorkspacesConfigNormalizes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	path := filepath.Join(home, "workspaces.json")
	body := `{"workspaces": [
		{"path": "~/one"},
		{"path": "  "},
		{"path": "~/one"},
		{"path": "relative"}
	]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	list, err := loadWorkspaces(path, "")
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Abs("relative")
	want := []string{filepath.Join(home, "one"), rel}
	got := make([]string, len(list))
	for i, w := range list {
		got[i] = w.ID
	}
	if !slices.Equal(got, want) {
		t.Fatalf("workspaces = %v, want %v", got, want)
	}
}

func TestReadDirNodesFoldsFoldersFirst(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"beta", "Alpha"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"b.go", "A.md", ".hidden"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	nodes, err := readDirNodes(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(nodes))
	for i, n := range nodes {
		names[i] = n.Name
	}
	if want := []string{"Alpha", "beta", ".hidden", "A.md", "b.go"}; !slices.Equal(names, want) {
		t.Fatalf("nodes = %v, want %v", names, want)
	}
	for i, n := range nodes {
		if want := i < 2; n.Dir != want {
			t.Errorf("%s: dir = %v", n.Name, n.Dir)
		}
		if n.Root {
			t.Errorf("%s is a workspace root", n.Name)
		}
	}
}

func TestTreePaneListsWorkspaceFiles(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	a.setWorkspaces([]workspace{{ID: dir}})

	// List the root now, so the test does not wait for the tree to load it.
	root := a.workspaceRoots.Peek()[0]
	kids, err := readDirNodes(dir)
	if err != nil {
		t.Fatal(err)
	}
	root.kids.Set(kids)
	root.loaded = true

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	for _, want := range []string{"docs", "main.go"} {
		row, ok := tt.AccessByRole(ui.RoleTreeItem, want)
		if !ok {
			t.Errorf("tree pane missing %q in %q", want, tt.Texts())
			continue
		}
		if row.Level != 1 {
			t.Errorf("%q is at level %d, want the top level", want, row.Level)
		}
	}
	// The workspace root has no row of its own: its files and folders
	// are the tree's top rows.
	if row, ok := tt.AccessByRole(ui.RoleTreeItem, workspaceLabel(dir)); ok {
		t.Errorf("the tree shows the workspace root as a row at %v", row.Bounds)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestConversationControlsUnderComposerAndSessionInHeader(t *testing.T) {
	a := newTestApp()
	testAgent(a).ModelLabel.Set("Sonnet 4.5")
	testAgent(a).Thinking.Set("high")
	testAgent(a).SessionID.Set("s1")
	testAgent(a).Sessions.Set([]pi.SessionInfo{{ID: "s1", FirstMessage: "Fix the parser"}})
	testAgent(a).Stats.Set(pi.StatsInfo{Tokens: "1.2k tokens", Context: "12% context"})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	var at [4]ui.Rect
	for i, label := range []string{"Model", "Thinking", "Session", "1.2k tokens 12% context"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("conversation controls missing %q in %q", label, tt.Texts())
		}
		at[i] = r
	}
	model, thinking, session, stats := at[0], at[1], at[2], at[3]
	if session.Y >= model.Y || session.Y >= thinking.Y || session.Y >= stats.Y {
		t.Errorf("session stays in the header while model, thinking, and stats sit under the composer: %v", at)
	}
	if model.X >= thinking.X || thinking.X >= stats.X {
		t.Errorf("composer controls out of order: %v", at)
	}
	if !tt.HasText("Fix the parser") {
		t.Errorf("session button does not show its first prompt: %q", tt.Texts())
	}
}

func TestWorkspaceTreeLoadsFoldersWhenOpened(t *testing.T) {
	a := newTestApp()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.setWorkspaces([]workspace{{ID: dir}})

	tt := ui.NewTester(a.view, 980, 760)
	// The root opens at once, so its listing is read off the main thread
	// and posted back to the next frame.
	for i := 0; i < 200 && !tt.HasText("main.go"); i++ {
		tt.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tt.HasText("main.go") {
		t.Fatalf("folder did not load: %q", tt.Texts())
	}
}

func TestLayoutNodesGetUniqueIDs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".gt97", "layout.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"tabs": ["/one"], "workspaces": [
		{"path": "/one", "layout": {"direction": "horizontal", "children": [
			{"type": "conversation"},
			{"type": "tree"},
			{"direction": "vertical", "children": [
				{"type": "conversation", "id": "tree"},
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
	ids := layoutIDsIn(*cfg.Workspaces[0].Layout)
	if len(ids) != 6 {
		t.Fatalf("ids = %v", ids)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" {
			t.Fatalf("a node has no id: %v", ids)
		}
		if seen[id] {
			t.Fatalf("ids repeat: %v", ids)
		}
		seen[id] = true
	}

	// The ids are what a conversation's agent is keyed by, so they must
	// survive a trip through the file.
	if err := writeConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	again, err := loadConfig(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := layoutIDsIn(*again.Workspaces[0].Layout); !slices.Equal(got, ids) {
		t.Fatalf("ids changed: %v then %v", ids, got)
	}
}

// layoutIDsIn lists the ids of a layout tree in reading order.
func layoutIDsIn(n layoutNode) []string {
	ids := []string{n.ID}
	for _, child := range n.Children {
		ids = append(ids, layoutIDsIn(child)...)
	}
	return ids
}

func TestSplitLayoutNodeDirections(t *testing.T) {
	for _, tc := range []struct {
		side      splitDirection
		direction string
		before    bool
	}{
		{splitLeft, "horizontal", true},
		{splitRight, "horizontal", false},
		{splitUp, "vertical", true},
		{splitDown, "vertical", false},
	} {
		root := layoutNode{ID: "pane", Type: paneConversation}
		got, ok := gtlayout.Split(root, "pane", paneEditor, tc.side)
		if !ok {
			t.Fatalf("%s: no split", tc.side.Label())
		}
		if got.Direction != tc.direction || len(got.Children) != 2 {
			t.Fatalf("%s: layout = %+v", tc.side.Label(), got)
		}
		newPane, oldPane := got.Children[0], got.Children[1]
		if !tc.before {
			newPane, oldPane = oldPane, newPane
		}
		if newPane.Type != paneEditor || oldPane.Type != paneConversation || oldPane.ID != "pane" {
			t.Errorf("%s: children = %+v", tc.side.Label(), got.Children)
		}
	}
}

func TestEmptyLayoutStaysEmpty(t *testing.T) {
	if got := gtlayout.Normalize(&layoutNode{}, defaultLayout); got == nil || !got.Empty() {
		t.Fatalf("an explicit empty layout became %+v", got)
	}
	if got := gtlayout.Normalize(nil, defaultLayout); got == nil || !gtlayout.HasPanes(*got) {
		t.Fatalf("a missing layout did not get the default: %+v", got)
	}
	layout := layoutNode{Direction: "horizontal", Children: []layoutNode{
		{ID: "a", Type: paneTree},
		{ID: "b", Type: paneConversation},
	}}
	if got := gtlayout.Remove(layout, "b"); got.ID != "a" || got.Type != paneTree {
		t.Fatalf("removing a pane left %+v, want the tree alone", got)
	}
	if got := gtlayout.Remove(layoutNode{ID: "a", Type: paneTree}, "a"); !got.Empty() {
		t.Fatalf("removing the last pane left %+v", got)
	}
}
