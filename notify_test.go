package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"github.com/turnon/gt/pi"
)

func TestSettledRunPopsSystemNotification(t *testing.T) {
	a := newTestApp()
	var shown []mygo.NotificationOptions
	var clicks []func()
	a.systemNotify = func(opts mygo.NotificationOptions, onClick func()) {
		shown = append(shown, opts)
		clicks = append(clicks, onClick)
	}

	c := a.primaryConversation()
	g := c.CurrentAgent()
	g.SessionID.Set("sess-42")
	c.addTag(c.newAgent(), pi.SessionInfo{}, true, true)

	g.HandleEvent(pi.Event{Type: "agent_start"})
	g.HandleEvent(pi.Event{Type: "message_start", Message: raw(map[string]any{"role": "user", "content": "Fix the tests"})})
	g.HandleEvent(pi.Event{Type: "message_start", Message: raw(map[string]any{"role": "assistant"})})
	g.HandleEvent(pi.Event{
		Type: "message_update",
		AssistantMessageEvt: &pi.AssistantMessageEvent{
			Type: "text_delta", ContentIndex: 0, Delta: "All 12 tests pass!\n\nReady to merge.",
		},
	})
	g.HandleEvent(pi.Event{
		Type: "message_end",
		Message: raw(map[string]any{
			"role":       "assistant",
			"content":    []map[string]any{{"type": "text", "text": "All 12 tests pass!\n\nReady to merge."}},
			"stopReason": "stop",
		}),
	})
	g.HandleEvent(pi.Event{Type: "agent_settled"})

	if len(shown) != 1 {
		t.Fatalf("shown %d notifications, want 1", len(shown))
	}
	opts := shown[0]
	if opts.ID != "gt:settled:sess-42" {
		t.Errorf("notification ID = %q, want session ID", opts.ID)
	}
	if !strings.HasSuffix(opts.Title, "· Session settled") {
		t.Errorf("notification title = %q, want workspace and settled", opts.Title)
	}
	if opts.Body != "All 12 tests pass! Ready to merge." {
		t.Errorf("notification body = %q", opts.Body)
	}
	if opts.Group == "" {
		t.Error("notification has no group")
	}

	a.sidebarSection.Set(sidebarSettings)
	clicks[0]()
	if got := a.sidebarSection.Peek(); got != sidebarFolder {
		t.Errorf("clicked notification left sidebar on %q", got)
	}
	if got := c.Active.Peek(); got != c.order[0].key {
		t.Errorf("clicked notification activated %q, want %q", got, c.order[0].key)
	}
}

func TestSettledNotificationFallsBackToPromptAndSkipsClosingAgent(t *testing.T) {
	a := newTestApp()
	var shown []mygo.NotificationOptions
	a.systemNotify = func(opts mygo.NotificationOptions, onClick func()) {
		shown = append(shown, opts)
	}

	g := testAgent(a)
	g.HandleEvent(pi.Event{Type: "agent_start"})
	g.HandleEvent(pi.Event{Type: "message_start", Message: raw(map[string]any{"role": "user", "content": "Summarize the repo"})})
	g.HandleEvent(pi.Event{Type: "agent_settled"})
	if len(shown) != 1 {
		t.Fatalf("shown %d notifications, want 1", len(shown))
	}
	if shown[0].Body != "Summarize the repo" {
		t.Errorf("fallback body = %q", shown[0].Body)
	}

	g.HandleEvent(pi.Event{Type: "agent_start"})
	g.Closing = true
	g.HandleEvent(pi.Event{Type: "agent_settled"})
	if len(shown) != 1 {
		t.Fatalf("closing agent popped a notification: %+v", shown[1:])
	}
}

func TestSummarizeNotificationFoldsWhitespaceAndTruncates(t *testing.T) {
	if got := summarizeNotification("  one\n\ntwo\tthree  "); got != "one two three" {
		t.Errorf("folded = %q", got)
	}
	long := strings.Repeat("word ", 80)
	got := summarizeNotification(long)
	if !strings.HasSuffix(got, "…") || len([]rune(got)) > 180 {
		t.Errorf("long summary = %q (%d runes)", got, len([]rune(got)))
	}
}
