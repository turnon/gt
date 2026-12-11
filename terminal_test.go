package main

import (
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
		Tabs:       []string{dir},
		Workspaces: []workspace{{Path: dir, Layout: &layoutNode{Type: paneTerminal}}},
	})
	tab := a.tabs.Peek()[0]
	return dir, paneKey{tab: tab.ID, cell: a.workspaces.Peek()[0].Layout.ID}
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

	// Closing the pane forgets the failure, so one opened again starts anew.
	a.closePane(key, dir)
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

	a.closeTabProcesses(key.tab)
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
	defer a.stopTerminals(func(paneKey) bool { return true })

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
