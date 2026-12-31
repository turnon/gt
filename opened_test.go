package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/turnon/gt/pi"
)

func openedEntryAt(t *testing.T, id string) openedEntry {
	t.Helper()
	cfg, err := loadOpened(gtOpenedPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range cfg.List {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("opened entry %q not found in %+v", id, cfg.List)
	return openedEntry{}
}

func TestOpenedSavesEditorFilesAndLines(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sub", "main.go")
	if err := os.WriteFile(path, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{
			Direction: "horizontal", Children: []layoutNode{{Type: paneEditor}},
		}}},
	})
	pane := editorPanes(a.workspaceLayout(dir))[0]
	key := editorKey{path: dir, cell: pane.ID}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	a.openEditorFile(path)
	waitForAccessText(t, tt, "package main")

	tab := a.editors.tags(key)[0]
	at := tab.State.Buffer.Offset(editor.Pos{Line: 2, Col: 0})
	tab.State.Select(at, at)
	a.saveOpened()

	entry := openedEntryAt(t, pane.ID)
	var opened []string
	if err := json.Unmarshal(entry.Fields["opened"], &opened); err != nil {
		t.Fatalf("opened = %s: %v", entry.Fields["opened"], err)
	}
	if want := []string{"sub/main.go:3"}; !slices.Equal(opened, want) {
		t.Fatalf("opened = %v, want %v", opened, want)
	}
	var active string
	if err := json.Unmarshal(entry.Fields["active"], &active); err != nil {
		t.Fatal(err)
	}
	if active != "sub/main.go" {
		t.Fatalf("active = %q, want sub/main.go", active)
	}

	a.closeEditorFile(key, 0)
	entry = openedEntryAt(t, pane.ID)
	if err := json.Unmarshal(entry.Fields["opened"], &opened); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 0 {
		t.Fatalf("opened after close = %v, want none", opened)
	}
}

func TestOpenedSavesConversationSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{
			Direction: "horizontal", Children: []layoutNode{{Type: paneConversation}},
		}}},
	})
	pane := conversationPanes(a.workspaceLayout(dir))[0]
	tabID := a.Tabs.Peek()[0].ID
	c := a.convAt(paneKey{Tab: tabID, Cell: pane.ID})
	mockSessionAgent(c.CurrentAgent())

	one := pi.SessionInfo{Path: "/tmp/one.jsonl", ID: "sess-1", FirstMessage: "One", Modified: time.Now()}
	two := pi.SessionInfo{Path: "/tmp/two.jsonl", ID: "sess-2", FirstMessage: "Two", Modified: time.Now()}
	c.OpenSession(one)
	c.OpenSession(two)

	entry := openedEntryAt(t, pane.ID)
	var opened []string
	if err := json.Unmarshal(entry.Fields["opened"], &opened); err != nil {
		t.Fatalf("opened = %s: %v", entry.Fields["opened"], err)
	}
	if want := []string{"sess-1", "sess-2"}; !slices.Equal(opened, want) {
		t.Fatalf("opened = %v, want %v", opened, want)
	}
	var active string
	if err := json.Unmarshal(entry.Fields["active"], &active); err != nil {
		t.Fatal(err)
	}
	if active != "sess-2" {
		t.Fatalf("active = %q, want sess-2", active)
	}

	c.CloseSessionTag(c.order[1].key)
	entry = openedEntryAt(t, pane.ID)
	if err := json.Unmarshal(entry.Fields["opened"], &opened); err != nil {
		t.Fatal(err)
	}
	if want := []string{"sess-1"}; !slices.Equal(opened, want) {
		t.Fatalf("opened after close = %v, want %v", opened, want)
	}
	if err := json.Unmarshal(entry.Fields["active"], &active); err != nil {
		t.Fatal(err)
	}
	if active != "sess-1" {
		t.Fatalf("active after close = %q, want sess-1", active)
	}
}

func TestOpenedRestoresEditorFilesAndLines(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sub", "main.go")
	other := filepath.Join(dir, "other.go")
	if err := os.WriteFile(path, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("package other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	paneID := "0190f5c2-7d4a-7b31-8a2f-6b1d2e3f4a5b"
	if err := writeOpened(gtOpenedPath(), openedConfig{List: []openedEntry{{
		ID: paneID,
		Fields: map[string]json.RawMessage{
			"opened": mustRawJSON([]string{"sub/main.go:3", "other.go:1"}),
			"active": mustRawJSON("sub/main.go"),
		},
	}}}); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{
			ID: paneID, Type: paneEditor,
		}}},
	})
	tt := ui.NewTester(a.view, 980, 760)
	for i := 0; i < 300; i++ {
		tt.Frame()
		tabs := a.editors.tags(editorKey{path: dir, cell: paneID})
		if len(tabs) == 2 && tabs[0].Loaded && tabs[1].Loaded {
			break
		}
		time.Sleep(time.Millisecond)
	}
	tabs := a.editors.tags(editorKey{path: dir, cell: paneID})
	if len(tabs) != 2 || tabs[0].Path != path || tabs[1].Path != other {
		t.Fatalf("restored editor tabs = %+v", tabs)
	}
	if !tabs[0].Loaded || !tabs[1].Loaded {
		t.Fatal("restored files did not load")
	}
	if got := tabs[0].State.CursorPos().Line; got != 2 {
		t.Fatalf("restored cursor line = %d, want index 2", got)
	}
	if got := a.editors.pane(editorKey{path: dir, cell: paneID}).Active.Peek(); got != 0 {
		t.Fatalf("active tab = %d, want 0", got)
	}
	entry := openedEntryAt(t, paneID)
	var opened []string
	if err := json.Unmarshal(entry.Fields["opened"], &opened); err != nil {
		t.Fatal(err)
	}
	if want := []string{"sub/main.go:3", "other.go:1"}; !slices.Equal(opened, want) {
		t.Fatalf("saved opened after restore = %v, want %v", opened, want)
	}
	var active string
	if err := json.Unmarshal(entry.Fields["active"], &active); err != nil {
		t.Fatal(err)
	}
	if active != "sub/main.go" {
		t.Fatalf("saved active after restore = %q, want sub/main.go", active)
	}
}

func TestOpenedRestoresConversationSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	paneID := "0190f5c2-7d4a-7b31-8a2f-6b1d2e3f4a5b"
	if err := writeOpened(gtOpenedPath(), openedConfig{List: []openedEntry{{
		ID: paneID,
		Fields: map[string]json.RawMessage{
			"opened": mustRawJSON([]string{"sess-1", "sess-2"}),
			"active": mustRawJSON("sess-1"),
		},
	}}}); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{
			ID: paneID, Type: paneConversation,
		}}},
	})
	tabID := a.Tabs.Peek()[0].ID
	c := a.convs[paneKey{Tab: tabID, Cell: paneID}]
	if c == nil {
		t.Fatal("conversation pane was not restored")
	}
	if got := len(c.order); got != 2 {
		t.Fatalf("restored conversation tags = %d, want 2", got)
	}
	var ids []string
	for _, t := range c.DisplayTags() {
		ids = append(ids, t.Info.ID)
	}
	if want := []string{"sess-1", "sess-2"}; !slices.Equal(ids, want) {
		t.Fatalf("restored session ids = %v, want %v", ids, want)
	}
	if got := c.tagInfo(c.activeTag()).ID; got != "sess-1" {
		t.Fatalf("restored active session = %q, want sess-1", got)
	}

	entry := openedEntryAt(t, paneID)
	var opened []string
	if err := json.Unmarshal(entry.Fields["opened"], &opened); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(opened, []string{"sess-1", "sess-2"}) {
		t.Fatalf("saved opened after restore = %v", opened)
	}
	var active string
	if err := json.Unmarshal(entry.Fields["active"], &active); err != nil {
		t.Fatal(err)
	}
	if active != "sess-1" {
		t.Fatalf("saved active after restore = %q, want sess-1", active)
	}
}

func TestOpenedSavesTerminalTags(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	paneID := "0190f5c2-7d4a-7b31-8a2f-6b1d2e3f4a5b"
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{
			ID: paneID, Type: paneTerminal,
		}}},
	})
	tabID := a.Tabs.Peek()[0].ID
	p := a.termPanes[paneKey{Tab: tabID, Cell: paneID}]
	if p == nil {
		t.Fatal("terminal pane was not prepared")
	}
	p.NewTag()
	first, second := p.order[0], p.order[1]
	p.setDir(first, "/tmp/first")
	p.setDir(second, "/tmp/second")
	p.ActivateTag(first.key)

	entry := openedEntryAt(t, paneID)
	var opened []string
	if err := json.Unmarshal(entry.Fields["opened"], &opened); err != nil {
		t.Fatalf("opened = %s: %v", entry.Fields["opened"], err)
	}
	if want := []string{"/tmp/first", "/tmp/second"}; !slices.Equal(opened, want) {
		t.Fatalf("opened = %v, want %v", opened, want)
	}
	var active string
	if err := json.Unmarshal(entry.Fields["active"], &active); err != nil {
		t.Fatal(err)
	}
	if active != "/tmp/first" {
		t.Fatalf("active = %q, want /tmp/first", active)
	}

	p.CloseTag(first.key)
	entry = openedEntryAt(t, paneID)
	if err := json.Unmarshal(entry.Fields["opened"], &opened); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/tmp/second"}; !slices.Equal(opened, want) {
		t.Fatalf("opened after close = %v, want %v", opened, want)
	}
	if err := json.Unmarshal(entry.Fields["active"], &active); err != nil {
		t.Fatal(err)
	}
	if active != "/tmp/second" {
		t.Fatalf("active after close = %q, want /tmp/second", active)
	}
}

func TestOpenedRestoresTerminalTags(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	paneID := "0190f5c2-7d4a-7b31-8a2f-6b1d2e3f4a5b"
	firstDir := filepath.Join(t.TempDir(), "first")
	secondDir := filepath.Join(t.TempDir(), "second")
	if err := os.MkdirAll(firstDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(secondDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeOpened(gtOpenedPath(), openedConfig{List: []openedEntry{{
		ID: paneID,
		Fields: map[string]json.RawMessage{
			"opened": mustRawJSON([]string{firstDir, secondDir}),
			"active": mustRawJSON(secondDir),
		},
	}}}); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	var started []string
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		started = append(started, dir)
		return nil, errNoTerminalTest
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{
			ID: paneID, Type: paneTerminal,
		}}},
	})
	tabID := a.Tabs.Peek()[0].ID
	p := a.termPanes[paneKey{Tab: tabID, Cell: paneID}]
	if p == nil {
		t.Fatal("terminal pane was not restored")
	}
	if got := len(p.order); got != 2 {
		t.Fatalf("restored terminal tags = %d, want 2", got)
	}
	if got := []string{p.TagDir(p.order[0].key), p.TagDir(p.order[1].key)}; !slices.Equal(got, []string{firstDir, secondDir}) {
		t.Fatalf("restored directories = %v", got)
	}
	if got := p.Active.Peek(); got != p.order[1].key {
		t.Fatalf("restored active tag = %q, want %q", got, p.order[1].key)
	}

	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	if len(started) != 1 || started[0] != secondDir {
		t.Fatalf("active tag started %q, want %q", started, secondDir)
	}
	p.ActivateTag(p.order[0].key)
	tt.Frame()
	if len(started) != 2 || started[1] != firstDir {
		t.Fatalf("first tag started %q, want a shell in %q", started, firstDir)
	}

	entry := openedEntryAt(t, paneID)
	var opened []string
	if err := json.Unmarshal(entry.Fields["opened"], &opened); err != nil {
		t.Fatal(err)
	}
	if want := []string{firstDir, secondDir}; !slices.Equal(opened, want) {
		t.Fatalf("saved opened after restore = %v, want %v", opened, want)
	}
	var active string
	if err := json.Unmarshal(entry.Fields["active"], &active); err != nil {
		t.Fatal(err)
	}
	if active != firstDir {
		t.Fatalf("saved active after restore = %q, want %q", active, firstDir)
	}
}

func TestOpenedRestoresDeletedTerminalDirInWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	gone := filepath.Join(t.TempDir(), "gone")
	if err := os.MkdirAll(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	paneID := "0190f5c2-7d4a-7b31-8a2f-6b1d2e3f4a5b"
	if err := writeOpened(gtOpenedPath(), openedConfig{List: []openedEntry{{
		ID: paneID,
		Fields: map[string]json.RawMessage{
			"opened": mustRawJSON([]string{gone}),
			"active": mustRawJSON(gone),
		},
	}}}); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	var started []string
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		started = append(started, dir)
		return nil, errNoTerminalTest
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{
			ID: paneID, Type: paneTerminal,
		}}},
	})
	tabID := a.Tabs.Peek()[0].ID
	p := a.termPanes[paneKey{Tab: tabID, Cell: paneID}]
	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	if len(started) != 1 || started[0] != dir {
		t.Fatalf("deleted remembered dir started %q, want workspace %q", started, dir)
	}
	if got := p.TagDir(p.order[0].key); got != dir {
		t.Fatalf("tag directory after fallback = %q, want %q", got, dir)
	}
}
