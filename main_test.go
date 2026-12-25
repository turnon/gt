package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/pi"
)

// TestMain keeps tests away from the user's real ~/.gt97 configuration:
// tests that do not set HOME themselves use ~/.gt97_test instead.
func TestMain(m *testing.M) {
	if home, err := os.UserHomeDir(); err == nil {
		testHome := filepath.Join(home, ".gt97_test")
		if err := os.MkdirAll(testHome, 0o755); err == nil {
			_ = os.Setenv("HOME", testHome)
		}
	}
	os.Exit(m.Run())
}

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// errNoTerminalTest is what terminals fail with in tests, which draw the
// panes without starting shells.
var errNoTerminalTest = errors.New("terminal: libghostty-vt is not available")

func okResponse(command string, data any) *pi.Response {
	r := &pi.Response{Type: "response", Command: command, Success: true}
	if data != nil {
		r.Data = raw(data)
	}
	return r
}

// testAgent is the agent the test app's conversation shows: the folder gt
// started in, until a test opens tabs.
func testAgent(a *app) *pi.Agent { return a.primaryAgent() }

// newTestApp makes an app whose view runs without starting pi. Commands go
// through exec, which tests replace.
func newTestApp() *app {
	a := newApp(config{piBin: "pi2", streamingBehavior: "steer"})
	a.autoStart = false
	// Tests decide the models and their order, not the machine's models.json.
	a.modelsConfigPath = ""
	a.configuredModels = nil
	// Tests do not start gopls: the editors' language servers stay quiet.
	a.languageServers.disabled = true
	// Tests draw the panes without starting shells. The error is what a
	// terminal pane shows without libghostty-vt.
	a.newTerminal = func(string) (*terminal.Terminal, error) {
		return nil, errNoTerminalTest
	}
	g := a.primaryAgent()
	g.Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if done != nil {
			done(okResponse(cmdType, nil), nil)
		}
	}
	return a
}

func TestComposerSendsPrompt(t *testing.T) {
	a := newTestApp()
	var sent []string
	testAgent(a).Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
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
	tt.Key(ui.Shift, ui.KeyEnter)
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

func TestComposerEnterAddsNewline(t *testing.T) {
	a := newTestApp()
	sent := 0
	testAgent(a).Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		sent++
		if done != nil {
			done(okResponse(cmdType, nil), nil)
		}
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Type("first line")
	tt.Key(0, ui.KeyEnter)
	tt.Type("second line")
	tt.Frame()

	if got := testAgent(a).Input.Peek(); got != "first line\nsecond line" {
		t.Errorf("input after Enter = %q, want a newline", got)
	}
	if sent != 0 {
		t.Errorf("Enter submitted %d times", sent)
	}
}

func TestStreamedEventsRender(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(a.view, 980, 760)

	testAgent(a).HandleEvent(pi.Event{Type: "agent_start"})
	testAgent(a).HandleEvent(pi.Event{Type: "message_start", Message: raw(map[string]any{"role": "assistant"})})
	testAgent(a).HandleEvent(pi.Event{Type: "message_update", AssistantMessageEvt: &pi.AssistantMessageEvent{Type: "text_start", ContentIndex: 0}})
	testAgent(a).HandleEvent(pi.Event{Type: "message_update", AssistantMessageEvt: &pi.AssistantMessageEvent{Type: "text_delta", ContentIndex: 0, Delta: "Hello "}})
	testAgent(a).HandleEvent(pi.Event{Type: "message_update", AssistantMessageEvt: &pi.AssistantMessageEvent{Type: "text_delta", ContentIndex: 0, Delta: "world"}})
	testAgent(a).HandleEvent(pi.Event{Type: "message_update", AssistantMessageEvt: &pi.AssistantMessageEvent{Type: "text_end", ContentIndex: 0, Content: "Hello world"}})
	testAgent(a).HandleEvent(pi.Event{Type: "tool_execution_start", ToolCallID: "t1", ToolName: "bash", Args: raw(map[string]any{"command": "echo hi"})})
	testAgent(a).HandleEvent(pi.Event{Type: "tool_execution_end", ToolCallID: "t1", ToolName: "bash", Result: raw(map[string]any{
		"content": []map[string]any{{"type": "text", "text": "hi\n"}},
	}), DurationMs: 12})
	testAgent(a).HandleEvent(pi.Event{Type: "message_end", Message: raw(map[string]any{
		"role":       "assistant",
		"content":    []map[string]any{{"type": "text", "text": "Hello world"}},
		"stopReason": "stop",
		"usage": map[string]any{
			"input": 10, "output": 2, "reasoning": 1, "totalTokens": 12,
			"cost": map[string]any{"total": 0.001},
		},
	})})
	testAgent(a).HandleEvent(pi.Event{Type: "agent_settled"})
	tt.Advance(time.Second)

	for _, want := range []string{"Hello world", "bash", "echo hi", "hi", "↑10", "↓2", "R1"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestHeaderStatsRefreshDuringTurn(t *testing.T) {
	a := newTestApp()
	g := testAgent(a)
	calls := 0
	g.Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if cmdType != "get_session_stats" {
			if done != nil {
				done(okResponse(cmdType, nil), nil)
			}
			return
		}
		calls++
		total := calls * 1000
		input, output, reasoning := calls*600, calls*300, calls*100
		done(okResponse(cmdType, map[string]any{
			"tokens": map[string]any{
				"input": input, "output": output, "reasoning": reasoning, "total": total,
			},
			"contextUsage": map[string]any{
				"tokens": total, "contextWindow": 10000, "percent": calls * 10,
			},
		}), nil)
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	// A user message updates context usage before the assistant answers.
	g.HandleEvent(pi.Event{Type: "message_end", Message: raw(map[string]any{
		"role": "user", "content": "Hello",
	})})
	tt.Frame()
	if !tt.HasText("↑600 ↓300 R100 10%") {
		t.Errorf("composer did not show updated usage after user message: %q", tt.Texts())
	}

	// Each assistant message refreshes the stats while the turn is still running,
	// without waiting for agent_settled.
	g.HandleEvent(pi.Event{Type: "message_end", Message: raw(map[string]any{
		"role":       "assistant",
		"content":    []map[string]any{{"type": "text", "text": "Working"}},
		"stopReason": "toolUse",
		"usage": map[string]any{
			"input": 10, "output": 2, "reasoning": 1, "totalTokens": 12,
			"cost": map[string]any{"total": 0.001},
		},
	})})
	tt.Frame()
	if !tt.HasText("↑1.2k ↓600 R200 20%") {
		t.Errorf("composer did not show updated usage before run settled: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestExtensionSelectAnswers(t *testing.T) {
	a := newTestApp()
	var replies []map[string]any
	testAgent(a).ReplyHook = func(id string, payload map[string]any) {
		payload["id"] = id
		replies = append(replies, payload)
	}

	tt := ui.NewTester(a.view, 980, 760)
	testAgent(a).HandleUI(pi.ExtensionUIRequest{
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
	testAgent(a).ReplyHook = func(id string, payload map[string]any) {
		payload["id"] = id
		replies = append(replies, payload)
	}

	tt := ui.NewTester(a.view, 980, 760)
	testAgent(a).HandleUI(pi.ExtensionUIRequest{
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
	testAgent(a).ReplyHook = func(id string, payload map[string]any) {
		payload["id"] = id
		replies = append(replies, payload)
	}

	tt := ui.NewTester(a.view, 980, 760)
	testAgent(a).HandleUI(pi.ExtensionUIRequest{Type: "extension_ui_request", ID: "ui-3", Method: "input", Title: "First"})
	testAgent(a).HandleUI(pi.ExtensionUIRequest{Type: "extension_ui_request", ID: "ui-4", Method: "input", Title: "Second"})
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

func TestConfiguredModelsComeFirst(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	path := pi.ModelsConfigPath()
	if want := filepath.Join(dir, "models.json"); path != want {
		t.Fatalf("models config path = %q, want %q", path, want)
	}

	// Comments are allowed, as pi allows them.
	content := `{
		"$schema": "https://example.invalid/models.json",
		// Mine, from the gateway.
		"providers": {
			"glm": {
				"models": [{ "id": "glm-4.7-flash" }]
			},
			"lm-studio": {
				"models": [
					{ "id": "google/gemma-4-e4b" },
					{ "id": "qwen/qwen3.5-9b" }
				]
			}
		}
	}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	keys := pi.ConfiguredModelsFrom(path)
	wantKeys := []string{"glm/glm-4.7-flash", "lm-studio/google/gemma-4-e4b", "lm-studio/qwen/qwen3.5-9b"}
	if !slices.Equal(keys, wantKeys) {
		t.Fatalf("configured models = %v, want %v", keys, wantKeys)
	}

	a := newTestApp()
	a.configuredModels = keys
	models := []pi.ModelInfo{
		{Provider: "deepseek", ID: "deepseek-flash"},
		{Provider: "lm-studio", ID: "qwen/qwen3.5-9b"},
		{Provider: "anthropic", ID: "claude-sonnet-4-5"},
		{Provider: "glm", ID: "glm-4.7-flash"},
	}
	got := make([]string, 0, len(models))
	for _, mi := range pi.ConfiguredFirst(models, a.configuredModels) {
		got = append(got, mi.Key())
	}
	wantOrder := []string{
		"glm/glm-4.7-flash",
		"lm-studio/qwen/qwen3.5-9b",
		"deepseek/deepseek-flash",
		"anthropic/claude-sonnet-4-5",
	}
	if !slices.Equal(got, wantOrder) {
		t.Fatalf("ordered models = %v, want %v", got, wantOrder)
	}
}

func TestStatusModelChipOpensMenuAndFilters(t *testing.T) {
	a := newTestApp()
	var calls []string
	var setFields map[string]any
	testAgent(a).Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		calls = append(calls, cmdType)
		if cmdType == "set_model" {
			setFields = fields
			if done != nil {
				done(okResponse(cmdType, map[string]any{
					"provider": "anthropic", "id": "claude-opus-4-1", "name": "Opus 4.1",
				}), nil)
			}
			return
		}
		if done != nil {
			done(okResponse(cmdType, nil), nil)
		}
	}
	testAgent(a).Models.Set([]pi.ModelInfo{
		{Provider: "anthropic", ID: "claude-sonnet-4-5", Name: "Sonnet 4.5", Context: 200000},
		{Provider: "anthropic", ID: "claude-opus-4-1", Name: "Opus 4.1", Context: 200000},
	})

	tt := ui.NewTester(a.view, 980, 760)
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Sonnet 4.5") || !tt.HasText("Opus 4.1") {
		t.Fatalf("menu missing models: %q", tt.Texts())
	}
	if !tt.Focused("Filter models") {
		t.Fatalf("the filter does not have the focus: %q", tt.Texts())
	}
	pane, ok := tt.AccessByRole(ui.RoleGroup, "conversation")
	if !ok {
		t.Fatalf("no conversation sub-window in %q", tt.Texts())
	}
	chip, ok := tt.Find("Model")
	if !ok {
		t.Fatalf("no model chip in the composer: %q", tt.Texts())
	}
	if r, ok := tt.Find("Filter models"); !ok || r.Y+r.H > chip.Y || r.X < pane.Bounds.X || r.X+r.W > pane.Bounds.X+pane.Bounds.W {
		t.Errorf("the model menu is not above the composer chip inside the sub-window: %v in %v", r, pane.Bounds)
	}
	if r, ok := tt.Find("Type to filter · Esc to close"); !ok || r.Y < pane.Bounds.Y || r.Y+r.H > chip.Y {
		t.Errorf("the model menu leaves its sub-window: %v in %v", r, pane.Bounds)
	}
	if r, ok := tt.Find("Switch model"); !ok || !centered(r, pane.Bounds) {
		t.Errorf("the model menu is not horizontally centered in its sub-window: %v in %v", r, pane.Bounds)
	}

	tt.Type("opus")
	tt.Frame()
	if !tt.HasText("Opus 4.1") || tt.HasText("Sonnet 4.5") {
		t.Fatalf("filter did not narrow the models: %q", tt.Texts())
	}

	tt.Type("zzz")
	tt.Frame()
	if !tt.HasText("No matches.") {
		t.Fatalf("no message for a filter matching nothing: %q", tt.Texts())
	}

	// A blank filter lists every model again.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if !tt.HasText("Sonnet 4.5") || !tt.HasText("Opus 4.1") {
		t.Fatalf("blank filter does not list all models: %q", tt.Texts())
	}
	if err := tt.Click("Opus 4.1"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	if setFields["provider"] != "anthropic" || setFields["modelId"] != "claude-opus-4-1" {
		t.Errorf("set_model fields = %v (calls %v)", setFields, calls)
	}
	if got := testAgent(a).ModelLabel.Peek(); got != "Opus 4.1" {
		t.Errorf("model label = %q", got)
	}
	if tt.HasText("Sonnet 4.5") {
		t.Errorf("menu still open: %q", tt.Texts())
	}
	if !tt.HasText("Opus 4.1") {
		t.Errorf("composer does not show the model: %q", tt.Texts())
	}
}

// centered reports whether r is horizontally centered in within, give or
// take a pixel of rounding.
func centered(r, within ui.Rect) bool {
	d := (r.X - within.X) - (within.X + within.W - r.X - r.W)
	return d >= -1 && d <= 1
}

// settle runs frames until nothing animates, as a menu takes a moment to
// arrive and leave.
func settle(tt *ui.Tester) {
	for tt.Animating() {
		tt.Frame()
	}
}

func TestStatusThinkingChipOpensMenuAndPicks(t *testing.T) {
	a := newTestApp()
	var fields map[string]any
	testAgent(a).Exec = func(cmdType string, cmdFields map[string]any, done func(*pi.Response, error)) {
		if cmdType == "set_thinking_level" {
			fields = cmdFields
		}
		if done != nil {
			done(okResponse(cmdType, cmdFields), nil)
		}
	}
	testAgent(a).ThinkingLevels.Set([]string{"off", "low", "high"})

	tt := ui.NewTester(a.view, 980, 760)
	if err := tt.Click("Thinking"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("off") || !tt.HasText("low") || !tt.HasText("high") {
		t.Fatalf("menu missing levels: %q", tt.Texts())
	}
	pane, ok := tt.AccessByRole(ui.RoleGroup, "conversation")
	if !ok {
		t.Fatalf("no conversation sub-window in %q", tt.Texts())
	}
	chip, ok := tt.Find("Thinking")
	if !ok {
		t.Fatalf("no thinking chip in the composer: %q", tt.Texts())
	}
	if r, ok := tt.Find("Thinking level"); !ok || r.Y+r.H > chip.Y || r.X < pane.Bounds.X || r.X+r.W > pane.Bounds.X+pane.Bounds.W || r.Y < pane.Bounds.Y {
		t.Errorf("the thinking menu is not above the composer chip inside the sub-window: %v in %v", r, pane.Bounds)
	}
	if r, ok := tt.Find("Thinking level"); !ok || !centered(r, pane.Bounds) {
		t.Errorf("the thinking menu is not horizontally centered in its sub-window: %v in %v", r, pane.Bounds)
	}
	if tt.HasText("Filter levels") {
		t.Errorf("the thinking menu has a filter: %q", tt.Texts())
	}
	if err := tt.Click("high"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	if fields["level"] != "high" {
		t.Errorf("fields = %v", fields)
	}
	if got := testAgent(a).Thinking.Peek(); got != "high" {
		t.Errorf("thinking = %q", got)
	}
	if tt.HasText("low") {
		t.Errorf("menu still open: %q", tt.Texts())
	}
	if !tt.HasText("high") {
		t.Errorf("composer does not show the level: %q", tt.Texts())
	}
}

func TestSessionPanelListsSessionsAndOpensOne(t *testing.T) {
	a := newTestApp()
	testAgent(a).Sessions.Set([]pi.SessionInfo{
		{Path: "/tmp/one.jsonl", ID: "s1", Name: "Fix the parser", Modified: time.Now(), Messages: 4},
		{Path: "/tmp/two.jsonl", ID: "s2", FirstMessage: "Review the RPC client", Modified: time.Now().Add(-2 * time.Hour), Messages: 2},
	})

	var switched string
	testAgent(a).Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if done == nil {
			return
		}
		switch cmdType {
		case "switch_session":
			switched, _ = fields["sessionPath"].(string)
			done(okResponse(cmdType, map[string]any{"cancelled": false}), nil)
		case "get_messages":
			done(okResponse(cmdType, map[string]any{"messages": []any{
				map[string]any{"role": "user", "content": "hello from history"},
				map[string]any{"role": "assistant", "content": []any{
					map[string]any{"type": "text", "text": "welcome back"},
				}},
			}}), nil)
		default:
			done(okResponse(cmdType, nil), nil)
		}
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	// Sessions belong to the header's menu, not the sidebar.
	for _, unwanted := range []string{"Fix the parser", "Review the RPC client"} {
		if tt.HasText(unwanted) {
			t.Fatalf("sidebar lists session %q in %q", unwanted, tt.Texts())
		}
	}
	if err := tt.Click("Session"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, want := range []string{"Fix the parser", "Review the RPC client"} {
		if !tt.HasText(want) {
			t.Fatalf("session panel missing %q in %q", want, tt.Texts())
		}
	}

	if err := tt.Click("Fix the parser"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	if switched != "/tmp/one.jsonl" {
		t.Fatalf("switched to %q", switched)
	}
	for _, want := range []string{"hello from history", "welcome back"} {
		if !tt.HasText(want) {
			t.Errorf("history missing %q in %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestSessionMenuShowsWholePrompt(t *testing.T) {
	a := newTestApp()
	// Longer than the 60 characters the row used to cut prompts to, and
	// shorter than what reading a session file keeps.
	prompt := "Explain how the session loader parses entries and builds titles from the first user prompt it finds"
	testAgent(a).Sessions.Set([]pi.SessionInfo{{Path: "/tmp/long.jsonl", ID: "s1", FirstMessage: prompt, Modified: time.Now(), Messages: 3}})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Session"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText(prompt) {
		t.Fatalf("the session menu cuts its prompt: %q", tt.Texts())
	}
	pane, ok := tt.AccessByRole(ui.RoleGroup, "conversation")
	if !ok {
		t.Fatalf("no conversation sub-window in %q", tt.Texts())
	}
	if r, ok := tt.Find("Switch session"); !ok || !centered(r, pane.Bounds) {
		t.Errorf("the session menu is not horizontally centered in its sub-window: %v in %v", r, pane.Bounds)
	}
}

func TestListSessionsFromDisk(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	header := func(id string, ts time.Time, cwd string) string {
		return `{"type":"session","version":3,"id":"` + id + `","timestamp":"` + ts.Format(time.RFC3339Nano) + `","cwd":"` + cwd + `"}` + "\n"
	}
	write("older.jsonl", header("old", now.Add(-3*time.Hour), "/work")+
		`{"type":"message","id":"m1","parentId":null,"timestamp":"`+now.Add(-3*time.Hour).Format(time.RFC3339Nano)+`","message":{"role":"user","content":"old question","timestamp":`+fmt.Sprint(now.Add(-3*time.Hour).UnixMilli())+`}}`+"\n")
	write("newer.jsonl", header("new", now.Add(-time.Hour), "/work")+
		`{"type":"session_info","id":"n1","parentId":null,"timestamp":"`+now.Add(-50*time.Minute).Format(time.RFC3339Nano)+`","name":"Named session"}`+"\n"+
		`{"type":"message","id":"m1","parentId":null,"timestamp":"`+now.Add(-10*time.Minute).Format(time.RFC3339Nano)+`","message":{"role":"user","content":[{"type":"text","text":"new question\nsecond line"}],"timestamp":`+fmt.Sprint(now.Add(-10*time.Minute).UnixMilli())+`}}`+"\n")

	sessions := pi.ListSessions(dir)
	if len(sessions) != 2 {
		t.Fatalf("sessions = %+v", sessions)
	}
	if sessions[0].ID != "new" || sessions[1].ID != "old" {
		t.Errorf("order = %q, %q", sessions[0].ID, sessions[1].ID)
	}
	if sessions[0].Name != "Named session" {
		t.Errorf("name = %q", sessions[0].Name)
	}
	if sessions[0].FirstMessage != "new question" {
		t.Errorf("first message = %q", sessions[0].FirstMessage)
	}
	if sessions[0].Messages != 1 {
		t.Errorf("messages = %d", sessions[0].Messages)
	}
}

func TestSwitchedSessionScrollsAndKeepsComposer(t *testing.T) {
	a := newTestApp()
	testAgent(a).Sessions.Set([]pi.SessionInfo{{Path: "/tmp/long.jsonl", ID: "s1", Name: "Long session", Modified: time.Now(), Messages: 40}})

	var messages []any
	for i := 0; i < 40; i++ {
		messages = append(messages,
			map[string]any{"role": "user", "content": fmt.Sprintf("question %d", i)},
			map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "text", "text": fmt.Sprintf("answer %d", i)},
			}},
		)
	}
	testAgent(a).Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if done == nil {
			return
		}
		switch cmdType {
		case "switch_session":
			done(okResponse(cmdType, map[string]any{"cancelled": false}), nil)
		case "get_messages":
			done(okResponse(cmdType, map[string]any{"messages": messages}), nil)
		default:
			done(okResponse(cmdType, nil), nil)
		}
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Session"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Long session"); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	if _, ok := tt.Find("Message"); !ok {
		t.Fatalf("composer is not visible after switching: %q", tt.Texts())
	}
	rect, ok := tt.Find("Conversation")
	if !ok {
		t.Fatal("no conversation list")
	}
	first, last := a.lists[testAgent(a)].Visible()
	tt.Scroll(rect.Center(), 0, -100)
	afterFirst, afterLast := a.lists[testAgent(a)].Visible()
	if afterFirst == first && afterLast == last {
		t.Fatalf("transcript did not scroll up: rows %d..%d", first, last)
	}
}

func TestConversationSessionTagShowsLastPromptTruncatedWithFullTooltip(t *testing.T) {
	a := newTestApp()
	first := "First prompt"
	last := "Explain how the session tag shows the last prompt and reveals the whole thing on hover"
	testAgent(a).Sessions.Set([]pi.SessionInfo{
		{Path: "/tmp/s.jsonl", ID: "s1", FirstMessage: first, LastMessage: last, Modified: time.Now(), Messages: 5},
	})
	testAgent(a).Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if done == nil {
			return
		}
		switch cmdType {
		case "switch_session":
			done(okResponse(cmdType, map[string]any{"cancelled": false}), nil)
		default:
			done(okResponse(cmdType, nil), nil)
		}
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Session"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click(pi.SessionTitle(pi.SessionInfo{FirstMessage: first})); err != nil {
		t.Fatal(err)
	}
	settle(tt)

	if got := sessionTagPromptLabel(last); got != last {
		t.Fatalf("tag label was cut to %q, want the whole prompt", got)
	}
	shown := func() int {
		n := 0
		for _, s := range tt.Texts() {
			n += strings.Count(s, last)
		}
		return n
	}
	if n := shown(); n != 1 {
		t.Fatalf("tag shows the prompt %d times before hover, want 1: %q", n, tt.Texts())
	}
	plus, ok := tt.Find("Session")
	if !ok {
		t.Fatal("plus missing")
	}
	tag, ok := tt.Find(last)
	if !ok {
		t.Fatal("tag missing")
	}
	if tag.W > 240 {
		t.Errorf("tag is %v wide, want at most 240", tag.W)
	}
	if plus.X >= tag.X {
		t.Errorf("plus is not left of the tag: plus %v, tag %v", plus, tag)
	}
	if err := tt.Hover(last); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if n := shown(); n != 2 {
		t.Fatalf("tooltip shows the whole prompt %d times, want 2: %q", n, tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestPressingSessionTagDoesNotCopyIt(t *testing.T) {
	a := newTestApp()
	g := testAgent(a)
	old := pi.SessionInfo{
		Path:         "/tmp/s.jsonl",
		ID:           "s1",
		LastMessage:  "Brand new prompt",
		FirstMessage: "Brand new prompt",
		Modified:     time.Now(),
	}
	g.Sessions.Set([]pi.SessionInfo{old})
	// A tag saved before its session id arrived is keyed by path.
	g.SessionTags.Set([]pi.SessionTag{{Key: old.Path, Info: pi.SessionInfo{Path: old.Path}}})
	g.Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if done == nil {
			return
		}
		switch cmdType {
		case "switch_session":
			done(okResponse(cmdType, map[string]any{"cancelled": false}), nil)
		case "get_messages":
			done(okResponse(cmdType, map[string]any{"messages": []any{}}), nil)
		case "get_state":
			done(okResponse(cmdType, map[string]any{"sessionId": old.ID, "sessionFile": old.Path}), nil)
		default:
			done(okResponse(cmdType, nil), nil)
		}
	}

	tags := g.DisplaySessionTags()
	if len(tags) != 1 {
		t.Fatalf("tags before press = %+v, want one", tags)
	}
	g.ActivateSessionTag(tags[0].Key)
	after := g.DisplaySessionTags()
	if len(after) != 1 {
		t.Fatalf("pressing the session tag copied it: %+v", after)
	}
	if after[0].Key != old.ID {
		t.Errorf("tag key after press = %q, want %q", after[0].Key, old.ID)
	}
}

func TestPressingNewSessionTagDoesNotCopyIt(t *testing.T) {
	a := newTestApp()
	g := testAgent(a)
	old := pi.SessionInfo{Path: "/tmp/old.jsonl", ID: "old", LastMessage: "Old prompt", FirstMessage: "Old prompt", Modified: time.Now()}
	g.Sessions.Set([]pi.SessionInfo{old})
	g.SessionID.Set(old.ID)
	g.SessionPath.Set(old.Path)
	g.SessionTags.Set([]pi.SessionTag{{Key: old.ID, Info: old}})

	cur := old
	g.Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if done == nil {
			return
		}
		switch cmdType {
		case "new_session":
			cur = pi.SessionInfo{Path: "/tmp/new.jsonl", ID: "new"}
			done(okResponse(cmdType, map[string]any{"cancelled": false}), nil)
		case "get_state":
			done(okResponse(cmdType, map[string]any{"sessionId": cur.ID, "sessionFile": cur.Path}), nil)
		default:
			done(okResponse(cmdType, nil), nil)
		}
	}
	g.NewSession()
	tags := g.DisplaySessionTags()
	if len(tags) != 2 {
		t.Fatalf("tags after New session = %+v, want old and new", tags)
	}
	newTag := tags[len(tags)-1]
	g.ActivateSessionTag(newTag.Key)
	after := g.DisplaySessionTags()
	if len(after) != len(tags) {
		t.Fatalf("pressing the new session tag copied it: before %+v, after %+v", tags, after)
	}
}

func TestConversationSessionTagsScrollSidewaysWithScrollBar(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	c.order = nil
	c.agents = map[string]*pi.Agent{}
	tags := make([]pi.SessionTag, 0, 8)
	for i := 0; i < 8; i++ {
		prompt := fmt.Sprintf("Session %d with a prompt long enough to fill the header", i)
		info := pi.SessionInfo{ID: fmt.Sprintf("s%d", i), LastMessage: prompt}
		t := c.addTag(c.newAgent(), info, false, i == 0)
		tags = append(tags, pi.SessionTag{Key: t.key, Info: info})
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()

	if c.Scroll.MaxX() <= 0 {
		t.Fatalf("session tags do not overflow their strip: max x = %v", c.Scroll.MaxX())
	}
	if got := c.Scroll.X(); got != 0 {
		t.Fatalf("session tags start scrolled to %v", got)
	}
	first, ok := tt.Find(sessionTagPromptLabel(tags[0].Info.LastMessage))
	if !ok {
		t.Fatal("first session tag missing")
	}
	tt.Scroll(ui.Point{X: first.X + 10, Y: first.Y + first.H/2}, 120, 0)
	if got := c.Scroll.X(); got <= 0 || got > c.Scroll.MaxX() {
		t.Fatalf("session tags scrolled to %v, want in (0, %v]", got, c.Scroll.MaxX())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestActivatingHiddenSessionTagScrollsItIntoViewOnce(t *testing.T) {
	a := newTestApp()
	c := a.primaryConversation()
	c.order = nil
	c.agents = map[string]*pi.Agent{}
	tags := make([]pi.SessionTag, 0, 16)
	for i := 0; i < 16; i++ {
		prompt := fmt.Sprintf("Session %d with a prompt long enough to fill the header", i)
		info := pi.SessionInfo{ID: fmt.Sprintf("s%d", i), LastMessage: prompt}
		tag := c.addTag(c.newAgent(), info, false, i == 0)
		tags = append(tags, pi.SessionTag{Key: tag.key, Info: info})
	}

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if c.Scroll.MaxX() <= 0 {
		t.Fatalf("session tags do not overflow their strip: max x = %v", c.Scroll.MaxX())
	}

	// Activating the last tag scrolled it into the strip, even though it was
	// off its right edge before.
	lastTag := tags[len(tags)-1]
	c.ActivateSessionTag(lastTag.Key)
	tt.Frame()
	if got := c.Scroll.X(); got <= 0 || got > c.Scroll.MaxX() {
		t.Fatalf("session tags scrolled to %v, want in (0, %v]", got, c.Scroll.MaxX())
	}
	last, ok := tt.Find(sessionTagPromptLabel(lastTag.Info.LastMessage))
	if !ok {
		t.Fatal("last session tag missing")
	}
	if last.X < 0 || last.X+last.W > 980 {
		t.Fatalf("active session tag is out of view: %+v", last)
	}

	// Scrolling away from the active tag stays put, even when its own state
	// rebuilds its tag.
	c.Scroll.ScrollTo(0, 0)
	tt.Frame()
	if got := c.Scroll.X(); got != 0 {
		t.Fatalf("session tags scrolled to %v after scrolling back, want 0", got)
	}
	c.CurrentAgent().Busy.Set(true)
	tt.Frame()
	if got := c.Scroll.X(); got != 0 {
		t.Fatalf("active tag state change scrolled the strip back to %v", got)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestSessionListHighlightsOpenSessionState(t *testing.T) {
	a := newTestApp()
	g := testAgent(a)
	c := a.primaryConversation()
	mockSessionAgent(g)
	s := pi.SessionInfo{Path: "/tmp/state.jsonl", ID: "state", Name: "State session", Modified: time.Now(), Messages: 1}
	g.Sessions.Set([]pi.SessionInfo{s})
	c.OpenSession(s)
	g.SessionID.Set(s.ID)
	g.SessionPath.Set(s.Path)

	if streaming, done := a.sessionAgentState(s); streaming || done {
		t.Fatalf("idle session state = streaming %v, done %v", streaming, done)
	}
	g.HandleEvent(pi.Event{Type: "agent_start"})
	if streaming, done := a.sessionAgentState(s); !streaming || done {
		t.Fatalf("streaming session state = streaming %v, done %v", streaming, done)
	}
	g.HandleEvent(pi.Event{Type: "agent_settled"})
	if streaming, done := a.sessionAgentState(s); streaming || !done {
		t.Fatalf("settled session state = streaming %v, done %v", streaming, done)
	}

	// Closing a busy tag keeps its session highlighted until the run settles.
	g.HandleEvent(pi.Event{Type: "agent_start"})
	c.CloseSessionTag(c.order[0].key)
	if streaming, done := a.sessionAgentState(s); !streaming || done {
		t.Fatalf("retiring session state = streaming %v, done %v", streaming, done)
	}
	g.HandleEvent(pi.Event{Type: "agent_settled"})
	if streaming, done := a.sessionAgentState(s); streaming || done {
		t.Fatalf("shut down session state = streaming %v, done %v", streaming, done)
	}
}
