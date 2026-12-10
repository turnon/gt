package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func okResponse(command string, data any) *Response {
	r := &Response{Type: "response", Command: command, Success: true}
	if data != nil {
		r.Data = raw(data)
	}
	return r
}

// newTestApp makes an app whose view runs without starting pi. Commands go
// through exec, which tests replace.
func newTestApp() *app {
	a := newApp(config{piBin: "pi2", streamingBehavior: "steer"})
	a.autoStart = false
	a.exec = func(cmdType string, fields map[string]any, done func(*Response, error)) {
		if done != nil {
			done(okResponse(cmdType, nil), nil)
		}
	}
	return a
}

func TestComposerSendsPrompt(t *testing.T) {
	a := newTestApp()
	var sent []string
	a.exec = func(cmdType string, fields map[string]any, done func(*Response, error)) {
		sent = append(sent, cmdType)
		if fields["message"] != "Hello gt" {
			t.Errorf("%s fields = %v", cmdType, fields)
		}
		if done != nil {
			done(okResponse(cmdType, map[string]any{"disposition": "started"}), nil)
		}
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Type("Hello gt")
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if !tt.HasText("Hello gt") {
		t.Fatalf("no user message in %q", tt.Texts())
	}
	if len(sent) == 0 || sent[0] != "prompt" {
		t.Fatalf("sent = %v", sent)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestStreamedEventsRender(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(a.view, 980, 760)

	a.handleEvent(Event{Type: "agent_start"})
	a.handleEvent(Event{Type: "message_start", Message: raw(map[string]any{"role": "assistant"})})
	a.handleEvent(Event{Type: "message_update", AssistantMessageEvt: &AssistantMessageEvent{Type: "text_start", ContentIndex: 0}})
	a.handleEvent(Event{Type: "message_update", AssistantMessageEvt: &AssistantMessageEvent{Type: "text_delta", ContentIndex: 0, Delta: "Hello "}})
	a.handleEvent(Event{Type: "message_update", AssistantMessageEvt: &AssistantMessageEvent{Type: "text_delta", ContentIndex: 0, Delta: "world"}})
	a.handleEvent(Event{Type: "message_update", AssistantMessageEvt: &AssistantMessageEvent{Type: "text_end", ContentIndex: 0, Content: "Hello world"}})
	a.handleEvent(Event{Type: "tool_execution_start", ToolCallID: "t1", ToolName: "bash", Args: raw(map[string]any{"command": "echo hi"})})
	a.handleEvent(Event{Type: "tool_execution_end", ToolCallID: "t1", ToolName: "bash", Result: raw(map[string]any{
		"content": []map[string]any{{"type": "text", "text": "hi\n"}},
	}), DurationMs: 12})
	a.handleEvent(Event{Type: "message_end", Message: raw(map[string]any{
		"role":       "assistant",
		"content":    []map[string]any{{"type": "text", "text": "Hello world"}},
		"stopReason": "stop",
		"usage": map[string]any{
			"input": 10, "output": 2, "totalTokens": 12,
			"cost": map[string]any{"total": 0.001},
		},
	})})
	a.handleEvent(Event{Type: "agent_settled"})
	tt.Advance(time.Second)

	for _, want := range []string{"Hello world", "bash", "echo hi", "hi", "Output", "12 tokens"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestStatsCommandOpensDialog(t *testing.T) {
	a := newTestApp()
	a.exec = func(cmdType string, fields map[string]any, done func(*Response, error)) {
		if cmdType == "get_session_stats" && done != nil {
			done(okResponse(cmdType, map[string]any{
				"userMessages": 1, "assistantMessages": 1, "toolCalls": 2,
				"tokens": map[string]any{"input": 100, "output": 20, "total": 120},
				"cost":   0.1234,
				"contextUsage": map[string]any{
					"tokens": 120, "contextWindow": 200000, "percent": 12,
				},
			}), nil)
		}
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Type("/stats")
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	for _, want := range []string{"Session stats", "120", "$0.1234", "12%"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Session stats") {
		t.Errorf("dialog still shows: %q", tt.Texts())
	}
}

func TestExtensionSelectAnswers(t *testing.T) {
	a := newTestApp()
	var replies []map[string]any
	a.replyHook = func(id string, payload map[string]any) {
		payload["id"] = id
		replies = append(replies, payload)
	}

	tt := ui.NewTester(a.view, 980, 760)
	a.handleUI(ExtensionUIRequest{
		Type: "extension_ui_request", ID: "ui-1", Method: "select",
		Title: "Pick a tool", Options: []string{"bash", "read"},
	})
	tt.Frame()

	if !tt.HasText("Pick a tool") || !tt.HasText("read") {
		t.Fatalf("dialog not shown: %q", tt.Texts())
	}
	if err := tt.Click("read"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if len(replies) != 1 {
		t.Fatalf("replies = %v", replies)
	}
	if replies[0]["value"] != "read" {
		t.Errorf("reply = %v", replies[0])
	}
	if tt.HasText("Pick a tool") {
		t.Errorf("dialog still open: %q", tt.Texts())
	}
}

func TestExtensionEscapeCancels(t *testing.T) {
	a := newTestApp()
	var replies []map[string]any
	a.replyHook = func(id string, payload map[string]any) {
		payload["id"] = id
		replies = append(replies, payload)
	}

	tt := ui.NewTester(a.view, 980, 760)
	a.handleUI(ExtensionUIRequest{
		Type: "extension_ui_request", ID: "ui-2", Method: "confirm",
		Title: "Allow?", Message: "Run rm -rf",
	})
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	if len(replies) != 1 {
		t.Fatalf("replies = %v", replies)
	}
	if replies[0]["cancelled"] != true {
		t.Errorf("reply = %v", replies[0])
	}
}

func TestExtensionDialogsQueue(t *testing.T) {
	a := newTestApp()
	var replies []map[string]any
	a.replyHook = func(id string, payload map[string]any) {
		payload["id"] = id
		replies = append(replies, payload)
	}

	tt := ui.NewTester(a.view, 980, 760)
	a.handleUI(ExtensionUIRequest{Type: "extension_ui_request", ID: "ui-3", Method: "input", Title: "First"})
	a.handleUI(ExtensionUIRequest{Type: "extension_ui_request", ID: "ui-4", Method: "input", Title: "Second"})
	tt.Frame()
	if !tt.HasText("First") {
		t.Fatalf("first dialog missing: %q", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText("Second") {
		t.Fatalf("second dialog missing: %q", tt.Texts())
	}
	tt.Type("hello")
	if err := tt.Click("OK"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if len(replies) != 2 {
		t.Fatalf("replies = %v", replies)
	}
	if replies[0]["cancelled"] != true {
		t.Errorf("first reply = %v", replies[0])
	}
	if replies[1]["value"] != "hello" {
		t.Errorf("second reply = %v", replies[1])
	}
}
