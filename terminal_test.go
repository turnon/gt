package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// terminalLayout is a window with one terminal pane in a temp folder.
func terminalLayout(t *testing.T, a *app) (string, paneKey) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{Type: paneTerminal}}},
	})
	tab := a.Tabs.Peek()[0]
	return dir, paneKey{Tab: tab.ID, Cell: a.Workspaces.Peek()[0].Layout.ID}
}

// stopTestTerminals hangs up every shell the panes run and waits for them to
// finish: a shell writes its history into the test's HOME as it exits, which
// must be done before the test's temp folders go.
func stopTestTerminals(t *testing.T, a *app) {
	t.Helper()
	var terms []*terminal.Terminal
	seen := map[*terminal.Terminal]bool{}
	for _, p := range a.termPanes {
		for _, tag := range p.order {
			if tag.term != nil && !seen[tag.term] {
				seen[tag.term] = true
				terms = append(terms, tag.term)
			}
		}
	}
	a.stopTerminals(func(paneKey) bool { return true })
	for _, term := range terms {
		select {
		case <-term.Done():
		case <-time.After(10 * time.Second):
			t.Error("a pane's shell still runs")
		}
	}
}

// A pane starts one shell, in its workspace folder, and keeps it across
// frames; one that cannot start says why instead of trying again.
func TestTerminalPaneStartsOneShell(t *testing.T) {
	a := newTestApp()
	var dirs []string
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		dirs = append(dirs, dir)
		return nil, errNoTerminalTest
	}
	dir, key := terminalLayout(t, a)

	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	tt.Frame()
	if len(dirs) != 1 || dirs[0] != dir {
		t.Fatalf("the pane started %q, want one shell in %q", dirs, dir)
	}
	if !tt.HasText(errNoTerminalTest.Error()) {
		t.Errorf("the pane does not say why the shell did not start: %q", tt.Texts())
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("signals written during render at %v", w)
	}

	// Closing the pane forgets the failure, so one opened again starts anew.
	a.ClosePane(key, dir)
	if _, ok := a.termErrs[key]; ok {
		t.Errorf("the closed pane keeps its failure: %v", a.termErrs)
	}
	tt.Frame()
	if len(dirs) != 1 {
		t.Errorf("a closed pane started a shell: %q", dirs)
	}
}

// A tab that closes hangs up the shells it ran.
func TestClosingTabClosesItsTerminals(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skipf("libghostty-vt: %v", err)
	}
	a := newTestApp()
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		return terminal.New(terminal.Options{Command: []string{"/bin/sh"}, Dir: dir})
	}
	_, key := terminalLayout(t, a)
	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	term := a.terms[key]
	if term == nil {
		t.Fatalf("the pane started no shell: %v", a.termErrs)
	}

	a.closeTabProcesses(key.Tab)
	if len(a.terms) != 0 {
		t.Errorf("the closed tab keeps its terminals: %v", a.terms)
	}
	select {
	case <-term.Done():
	case <-time.After(10 * time.Second):
		t.Error("the closed tab's shell still runs")
	}
}

// The pane runs the user's shell in its workspace folder, and what is typed
// reaches it: the terminal plugin's view in a pane of the layout.
func TestTerminalPaneRunsAShell(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skipf("libghostty-vt: %v", err)
	}
	a := newTestApp()
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		return terminal.New(terminal.Options{Command: []string{"/bin/sh"}, Dir: dir})
	}
	dir, key := terminalLayout(t, a)
	defer stopTestTerminals(t, a)

	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	term := a.terms[key]
	if term == nil {
		t.Fatalf("the pane started no shell in %q: %v", dir, a.termErrs)
	}
	if err := tt.Click("Terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Type("echo hi-there")
	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(term.Text(), "\nhi-there") {
		if time.Now().After(deadline) {
			t.Fatalf("the shell printed nothing:\n%s", term.Text())
		}
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
}

// A terminal pane's header shows its shell's working directory in a tag,
// with the plus to its left adding another tag and shell in the workspace
// folder.
func TestTerminalHeaderTagsAndPlus(t *testing.T) {
	a := newTestApp()
	var dirs []string
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		dirs = append(dirs, dir)
		return nil, errNoTerminalTest
	}
	dir, key := terminalLayout(t, a)

	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	if len(dirs) != 1 || dirs[0] != dir {
		t.Fatalf("the pane started %q, want one shell in %q", dirs, dir)
	}
	label := terminalTagLabel(dir)
	if !tt.HasText(label) || tt.HasText(dir) {
		t.Fatalf("the terminal tag does not show just the last folder %q: %q", label, tt.Texts())
	}
	plus, ok := tt.Find("New terminal")
	if !ok {
		t.Fatal("terminal header has no plus")
	}
	tag, ok := tt.Find(label)
	if !ok {
		t.Fatal("terminal header has no tag")
	}
	if plus.X >= tag.X {
		t.Errorf("plus is not left of the tag: plus %v, tag %v", plus, tag)
	}

	if err := tt.Click("New terminal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	p := a.termPanes[key]
	if p == nil || len(p.order) != 2 {
		t.Fatalf("the plus did not add a tag: %+v", p)
	}
	if len(dirs) != 2 || dirs[1] != dir {
		t.Fatalf("the new tag started %q, want one shell in %q", dirs, dir)
	}
	if p.Active.Peek() != p.order[1].key {
		t.Errorf("the new tag is not the active one: %q", p.Active.Peek())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

// The tag follows the directory the shell reports, and closing the active
// tag shows a neighbor's terminal (or a fresh tag when it was the last).
func TestTerminalTagShowsShellDirAndCloses(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skipf("libghostty-vt: %v", err)
	}
	a := newTestApp()
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		sink := a.termSink
		return terminal.New(terminal.Options{
			Command:     []string{"/bin/cat"},
			Dir:         dir,
			OnDirChange: sink,
		})
	}
	dir, key := terminalLayout(t, a)
	defer stopTestTerminals(t, a)

	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	p := a.termPanes[key]
	term := a.terms[key]
	if term == nil {
		t.Fatalf("the pane started no shell in %q: %v", dir, a.termErrs)
	}
	term.Feed([]byte("\x1b]7;file://host/tmp/terminal-elsewhere\a"))
	tt.Frame()
	if got := p.TagDir(p.order[0].key); got != "/tmp/terminal-elsewhere" {
		t.Fatalf("tag directory = %q, want the shell's /tmp/terminal-elsewhere", got)
	}
	if !tt.HasText("terminal-elsewhere") || tt.HasText("/tmp/terminal-elsewhere") {
		t.Fatalf("header does not show just the last folder: %q", tt.Texts())
	}

	first := p.order[0].key
	p.NewTag()
	tt.Frame()
	if len(p.order) != 2 {
		t.Fatalf("tags = %d, want 2", len(p.order))
	}
	second := p.order[1].key
	p.ActivateTag(first)
	tt.Frame()
	if a.terms[key] != term {
		t.Fatal("activating the first tag did not show its terminal")
	}
	p.CloseTag(first)
	tt.Frame()
	if len(p.order) != 1 || p.order[0].key != second {
		t.Fatalf("closing the active tag did not keep the neighbor: %+v", p.order)
	}
	if a.terms[key] == nil || a.terms[key] == term {
		t.Fatal("closing the active tag did not show the neighbor's terminal")
	}
	select {
	case <-term.Done():
	case <-time.After(10 * time.Second):
		t.Error("closing the tag left its shell running")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

// Closing every tag of a terminal pane leaves a fresh tag with its own
// shell, as closing the last conversation tag leaves a new session tag.
func TestTerminalTagsContextMenu(t *testing.T) {
	a := newTestApp()
	_, key := terminalLayout(t, a)
	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	p := a.termPanes[key]
	p.NewTag()
	p.NewTag()
	p.order[0].dir.Set("/tmp/first")
	p.order[1].dir.Set("/tmp/second")
	p.order[2].dir.Set("/tmp/third")
	tt.Frame()
	if len(p.order) != 3 {
		t.Fatalf("tags = %d, want 3", len(p.order))
	}
	if err := tt.RightClick("second"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, label := range []string{"Close", "Close Others", "Close to the Right", "Close All"} {
		if !tt.HasExactText(label) {
			t.Fatalf("terminal tag menu missing %q: %q", label, tt.Texts())
		}
	}
	if err := tt.Click("Close Others"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(p.order) != 1 || p.order[0].key != "tag-2" {
		t.Fatalf("Close Others left %+v, want only tag-2", p.order)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

// A terminal tag's dot reports whether its shell is idle or running, from
// the shell's prompt markers.
func TestTerminalTagShowsShellIdleState(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skipf("libghostty-vt: %v", err)
	}
	a := newTestApp()
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		sink, statusSink := a.termSink, a.termStatusSink
		return terminal.New(terminal.Options{
			Command:       []string{"/bin/cat"},
			Dir:           dir,
			OnDirChange:   sink,
			OnShellStatus: statusSink,
		})
	}
	_, key := terminalLayout(t, a)
	defer stopTestTerminals(t, a)

	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	p := a.termPanes[key]
	term := a.terms[key]
	if term == nil {
		t.Fatalf("the pane started no shell: %v", a.termErrs)
	}
	first := p.order[0].key
	if got := p.TagStatus(first).Phase; got != terminal.ShellUnknown {
		t.Fatalf("shell starts %v, want unknown", got)
	}
	term.Feed([]byte("\x1b]133;C\a"))
	tt.Frame()
	if got := p.TagStatus(first).Phase; got != terminal.ShellRunning {
		t.Fatalf("shell after command start is %v, want running", got)
	}
	term.Feed([]byte("\x1b]133;D;0\a"))
	tt.Frame()
	if got := p.TagStatus(first).Phase; got != terminal.ShellIdle {
		t.Fatalf("shell after command end is %v, want idle", got)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

// terminalHistoryApp sets up a terminal window with one pane whose shells
// run /bin/cat, so tests can feed history without a shell prompt.
func terminalHistoryApp(home, dir, paneID string) *app {
	a := newTestApp()
	a.newTerminal = func(dir string) (*terminal.Terminal, error) {
		sink, statusSink := a.termSink, a.termStatusSink
		return terminal.New(terminal.Options{
			Command:       []string{"/bin/cat"},
			Dir:           dir,
			OnDirChange:   sink,
			OnShellStatus: statusSink,
		})
	}
	a.setConfig(workspaceConfig{
		Active: []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: &layoutNode{
			ID: paneID, Type: paneTerminal,
		}}},
	})
	return a
}

// Each terminal tag's history is kept across restarts and comes back in its
// own tag, above the fresh shell.
func TestTerminalTagHistoryRestoredAcrossRestart(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skipf("libghostty-vt: %v", err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	paneID := "0190f5c2-7d4a-7b31-8a2f-6b1d2e3f4a5b"

	a := terminalHistoryApp(home, dir, paneID)
	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	key := paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: paneID}
	p := a.termPanes[key]
	if p == nil || len(p.order) != 1 {
		t.Fatalf("terminal pane = %+v", p)
	}
	first := p.order[0]
	if first.term == nil {
		t.Fatalf("the pane started no shell: %v", a.termErrs)
	}
	first.term.Feed([]byte("first-tag-history\r\n"))
	p.NewTag()
	tt.Frame()
	second := p.order[1]
	if second.term == nil {
		t.Fatalf("the second tag started no shell: %v", a.termErrs)
	}
	second.term.Feed([]byte("second-tag-history\r\n"))
	a.saveOpened()
	for _, tag := range []*terminalTag{first, second} {
		if path := terminalHistoryPath(paneID, tag.historyID); path == "" {
			t.Fatal("tag has no history path")
		} else if data, err := os.ReadFile(path); err != nil || len(data) == 0 {
			t.Fatalf("history file %q = %q, err %v", path, data, err)
		}
	}
	stopTestTerminals(t, a)

	b := terminalHistoryApp(home, dir, paneID)
	ttb := ui.NewTester(b.view, 640, 400)
	ttb.Frame()
	defer stopTestTerminals(t, b)
	pb := b.termPanes[paneKey{Tab: b.Tabs.Peek()[0].ID, Cell: paneID}]
	if pb == nil || len(pb.order) != 2 {
		t.Fatalf("restored terminal pane = %+v", pb)
	}
	// The pane shows the tag that was active, and starts a tag's shell when
	// it is shown.
	if got := pb.order[1].term; got == nil {
		t.Fatalf("restored second tag started no shell: %v", b.termErrs)
	} else if text := got.Text(); !strings.Contains(text, "second-tag-history") || strings.Contains(text, "first-tag-history") {
		t.Fatalf("restored second tag history = %q", text)
	}
	pb.ActivateTag(pb.order[0].key)
	ttb.Frame()
	if got := pb.order[0].term; got == nil {
		t.Fatalf("restored first tag started no shell: %v", b.termErrs)
	} else if text := got.Text(); !strings.Contains(text, "first-tag-history") || strings.Contains(text, "second-tag-history") {
		t.Fatalf("restored first tag history = %q", text)
	}
}

// Closing a terminal tag deletes its saved history, while the tags that
// remain keep theirs across the restart.
func TestClosingTerminalTagDeletesItsHistory(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skipf("libghostty-vt: %v", err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	paneID := "0190f5c2-7d4a-7b31-8a2f-6b1d2e3f4a5b"

	a := terminalHistoryApp(home, dir, paneID)
	tt := ui.NewTester(a.view, 640, 400)
	tt.Frame()
	key := paneKey{Tab: a.Tabs.Peek()[0].ID, Cell: paneID}
	p := a.termPanes[key]
	first := p.order[0]
	firstTerm := first.term
	first.term.Feed([]byte("closed-tag-history\r\n"))
	p.NewTag()
	tt.Frame()
	second := p.order[1]
	second.term.Feed([]byte("kept-tag-history\r\n"))
	a.saveOpened()

	firstPath := terminalHistoryPath(paneID, first.historyID)
	if _, err := os.Stat(firstPath); err != nil {
		t.Fatalf("first tag's history was not saved: %v", err)
	}
	p.CloseTag(first.key)
	tt.Frame()
	if _, err := os.Stat(firstPath); !os.IsNotExist(err) {
		t.Fatalf("closing the tag left its history file: %v", err)
	}
	select {
	case <-firstTerm.Done():
	case <-time.After(10 * time.Second):
		t.Error("closing the tag left its shell running")
	}
	stopTestTerminals(t, a)

	b := terminalHistoryApp(home, dir, paneID)
	ttb := ui.NewTester(b.view, 640, 400)
	ttb.Frame()
	defer stopTestTerminals(t, b)
	pb := b.termPanes[paneKey{Tab: b.Tabs.Peek()[0].ID, Cell: paneID}]
	if pb == nil || len(pb.order) != 1 {
		t.Fatalf("restored terminal pane = %+v", pb)
	}
	if got := pb.order[0].term; got == nil {
		t.Fatalf("restored tag started no shell: %v", b.termErrs)
	} else if text := got.Text(); !strings.Contains(text, "kept-tag-history") || strings.Contains(text, "closed-tag-history") {
		t.Fatalf("restored history = %q", text)
	}
}
