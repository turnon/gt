package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/pi"
)

func TestRobotPageListsSessionsAndTalksSyncedWithConversation(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()

	first := c.CurrentAgent()
	first.Entries.Set([]*pi.Entry{
		{ID: 1, Kind: pi.EntryUser, Text: ui.NewSignal("Review the parser"), Done: ui.NewSignal(true)},
		{ID: 2, Kind: pi.EntryAssistant, Text: ui.NewSignal("Parser looks good"), Done: ui.NewSignal(true)},
	})
	background := c.newAgent()
	background.Entries.Set([]*pi.Entry{
		{ID: 1, Kind: pi.EntryUser, Text: ui.NewSignal("Run background tests"), Done: ui.NewSignal(true)},
	})
	background.Busy.Set(true)
	c.addTag(background, pi.SessionInfo{}, true, false)

	var sent []string
	record := func(g *pi.Agent) {
		g.Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
			if cmdType == "prompt" {
				msg, _ := fields["message"].(string)
				sent = append(sent, msg)
			}
			if done != nil {
				done(okResponse(cmdType, nil), nil)
			}
		}
	}
	record(first)
	record(background)

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if _, ok := tt.Find("Robot"); !ok {
		t.Fatalf("no robot icon in %q", tt.Texts())
	}
	if err := tt.Click("Robot"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	for _, want := range []string{"Review the parser", "Run background tests", c.path, "Streaming"} {
		if !tt.HasText(want) {
			t.Fatalf("robot page missing %q in %q", want, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, paneTree); ok {
		t.Fatal("the layout is still shown on the robot page")
	}

	if err := tt.Click("Review the parser"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Parser looks good") {
		t.Fatalf("session dialog is missing its transcript: %q", tt.Texts())
	}
	if dialog, ok := tt.AccessByRole(ui.RoleDialog, "Session"); !ok {
		t.Fatalf("no session dialog in %q", tt.Texts())
	} else if dialog.Bounds.W < 900 || dialog.Bounds.H < 700 {
		t.Fatalf("session dialog is not enlarged like a focused pane: %+v", dialog.Bounds)
	} else if dialog.Bounds.X < sidebarWidth {
		t.Fatalf("session dialog covers the sidebar: %+v", dialog.Bounds)
	}

	if err := tt.Focus("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("From robot")
	tt.Key(ui.Shift, ui.KeyEnter)
	settle(tt)
	if len(sent) != 1 || sent[0] != "From robot" {
		t.Fatalf("prompts sent from the dialog = %v", sent)
	}
	if !tt.HasText("From robot") {
		t.Fatalf("dialog does not show its sent prompt: %q", tt.Texts())
	}

	if err := tt.Click("Close session dialog"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Folder"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("From robot") || !tt.HasText("Parser looks good") {
		t.Fatalf("conversation did not show the dialog's prompt: %q", tt.Texts())
	}

	if err := tt.Focus("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("From conversation")
	tt.Key(ui.Shift, ui.KeyEnter)
	settle(tt)
	if len(sent) != 2 || sent[1] != "From conversation" {
		t.Fatalf("prompts sent from the conversation = %v", sent)
	}

	if err := tt.Click("Robot"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("From conversation") {
		t.Fatalf("robot page did not show the conversation's prompt: %q", tt.Texts())
	}
	if err := tt.Click("From conversation"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("From robot") || !tt.HasText("From conversation") {
		t.Fatalf("session dialog did not show both sides of the conversation: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestRobotPageHidesEmptyNewSessionPlaceholder(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Robot"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if tt.HasText("New session") {
		t.Fatalf("robot page lists an untouched placeholder: %q", tt.Texts())
	}
	if !tt.HasText("No sessions yet.") {
		t.Fatalf("robot page does not show its empty state: %q", tt.Texts())
	}

	// Once the session runs it is listed, even before any prompt row shows.
	g := testAgent(a)
	g.Busy.Set(true)
	settle(tt)
	if !tt.HasText("New session") || !tt.HasText("Streaming") {
		t.Fatalf("running session is not listed: %q", tt.Texts())
	}
	g.Busy.Set(false)
	g.Done.Set(true)
	settle(tt)
	if !tt.HasText("New session") || !tt.HasText("Done") {
		t.Fatalf("settled session is no longer listed: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}
