package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/pi"
)

func writeTestSession(t *testing.T, dir, name, id, keyword string, at time.Time) string {
	t.Helper()
	path := filepath.Join(dir, name)
	body := `{"type":"session","version":3,"id":"` + id + `","timestamp":"` + at.Format(time.RFC3339Nano) + `","cwd":"/work"}` + "\n" +
		`{"type":"message","id":"m1","message":{"role":"user","content":"question about ` + keyword + `"}}` + "\n" +
		`{"type":"message","id":"m2","message":{"role":"assistant","content":[{"type":"text","text":"the answer mentions ` + keyword + ` twice: ` + keyword + `"}]}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSessionMenuSearchesFullHistoryGroupedBySession(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	oldPath := writeTestSession(t, dir, "old.jsonl", "old", "zebra", now.Add(-2*time.Hour))
	newPath := writeTestSession(t, dir, "new.jsonl", "new", "giraffe", now.Add(-time.Hour))
	a := newTestApp()
	g := testAgent(a)
	g.Sessions.Set([]pi.SessionInfo{
		{Path: newPath, ID: "new", FirstMessage: "question about giraffe", Modified: now.Add(-time.Hour), Messages: 2},
		{Path: oldPath, ID: "old", FirstMessage: "question about zebra", Modified: now.Add(-2 * time.Hour), Messages: 2},
	})

	var switched string
	g.Exec = func(cmdType string, fields map[string]any, done func(*pi.Response, error)) {
		if done == nil {
			return
		}
		switch cmdType {
		case "switch_session":
			switched, _ = fields["sessionPath"].(string)
			done(okResponse(cmdType, map[string]any{"cancelled": false}), nil)
		case "get_messages":
			done(okResponse(cmdType, map[string]any{"messages": []any{}}), nil)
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
	if !tt.Focused("Search sessions") {
		t.Fatalf("the session search field does not have the focus: %q", tt.Texts())
	}
	tt.Type("zebra")
	if !waitFrames(t, tt, func() bool { return tt.HasText("1 match in 1 session") }) {
		t.Fatalf("history search results missing: %q", tt.Texts())
	}
	if !tt.HasText("question about zebra") {
		t.Fatalf("user history match missing: %q", tt.Texts())
	}
	if tt.HasText("the answer mentions zebra twice: zebra") {
		t.Fatalf("default user filter listed an assistant match: %q", tt.Texts())
	}
	if tt.HasText("question about giraffe") {
		t.Fatalf("search listed another session: %q", tt.Texts())
	}

	if err := tt.Click("Message types"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("assistant"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if !waitFrames(t, tt, func() bool { return tt.HasText("3 matches in 1 session") }) {
		t.Fatalf("assistant filter did not add its matches: %q", tt.Texts())
	}
	if !tt.HasText("the answer mentions zebra twice: zebra") {
		t.Fatalf("assistant history match missing: %q", tt.Texts())
	}

	if err := tt.Click("Collapse question about zebra"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("the answer mentions zebra twice: zebra") {
		t.Errorf("collapsed session still shows its matches: %q", tt.Texts())
	}
	if err := tt.Click("Expand question about zebra"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if err := tt.Click("the answer mentions zebra twice: zebra"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if switched != oldPath {
		t.Fatalf("clicking a match switched to %q, want %q", switched, oldPath)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once at %v", u)
	}
}

func TestSessionMenuSearchShowsNoMatches(t *testing.T) {
	dir := t.TempDir()
	path := writeTestSession(t, dir, "one.jsonl", "one", "alpha", time.Now())
	a := newTestApp()
	g := testAgent(a)
	g.Sessions.Set([]pi.SessionInfo{{Path: path, ID: "one", FirstMessage: "alpha", Modified: time.Now(), Messages: 2}})
	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Session"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("zzz-not-there")
	if !waitFrames(t, tt, func() bool { return tt.HasText("No matches.") }) {
		t.Fatalf("missing no-match status: %q", tt.Texts())
	}
	if strings.Contains(strings.Join(tt.Texts(), " "), "alpha") {
		t.Fatalf("no-match search still lists sessions: %q", tt.Texts())
	}
}

func TestSessionMenuSearchFiltersMessageTypes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "roles.jsonl")
	body := `{"type":"session","version":3,"id":"roles","timestamp":"` + time.Now().UTC().Format(time.RFC3339Nano) + `","cwd":"/work"}` + "\n" +
		`{"type":"session_info","id":"n1","name":"Role session"}` + "\n" +
		`{"type":"message","id":"m1","message":{"role":"user","content":"user needle"}}` + "\n" +
		`{"type":"message","id":"m2","message":{"role":"assistant","content":[{"type":"text","text":"assistant needle"},{"type":"thinking","thinking":"thinking needle"},{"type":"toolCall","id":"t1","name":"read","arguments":{"path":"needle.txt"}}]}}` + "\n" +
		`{"type":"message","id":"m3","message":{"role":"toolResult","toolCallId":"t1","toolName":"read","content":[{"type":"text","text":"tool needle"}]}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	g := testAgent(a)
	g.Sessions.Set([]pi.SessionInfo{{Path: path, ID: "roles", FirstMessage: "user needle", Modified: time.Now(), Messages: 3}})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Session"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("needle")
	if !waitFrames(t, tt, func() bool { return tt.HasText("1 match in 1 session") }) {
		t.Fatalf("default user search missing: %q", tt.Texts())
	}
	if !tt.HasText("user needle") || tt.HasText("assistant needle") || tt.HasText("thinking needle") || tt.HasText("tool needle") {
		t.Fatalf("default user filter = %q", tt.Texts())
	}

	if err := tt.Click("Message types"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("call"); ok {
		t.Fatalf("the message type select still offers call: %q", tt.Texts())
	}
	for _, role := range []string{"assistant", "think"} {
		if err := tt.Click(role); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(0, ui.KeyEscape)
	if !waitFrames(t, tt, func() bool { return tt.HasText("3 matches in 1 session") }) {
		t.Fatalf("user, assistant and think = %q", tt.Texts())
	}
	for _, want := range []string{"user needle", "assistant needle", "thinking needle"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("tool needle") || tt.HasText("read needle.txt") {
		t.Errorf("tool call lines appeared without a call type: %q", tt.Texts())
	}

	if err := tt.Click("Message types"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("user"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if !waitFrames(t, tt, func() bool { return tt.HasText("2 matches in 1 session") }) {
		t.Fatalf("without user = %q", tt.Texts())
	}
	if tt.HasText("user needle") {
		t.Errorf("user match remained after removing the user type: %q", tt.Texts())
	}

	// Removing the last chosen type keeps it chosen.
	if err := tt.Click("Message types"); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"assistant", "think"} {
		if err := tt.Click(role); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(0, ui.KeyEscape)
	if !waitFrames(t, tt, func() bool { return tt.HasText("1 match in 1 session") }) {
		t.Fatalf("one type left = %q", tt.Texts())
	}
	if tt.HasText("assistant needle") || !tt.HasText("thinking needle") {
		t.Errorf("last type was not kept: %q", tt.Texts())
	}
	if got, ok := tt.AccessByRole(ui.RolePopUpButton, "Message types"); !ok || got.Value != "think" {
		t.Errorf("message types read %q, %v; want think", got.Value, ok)
	}
}

func TestSessionMenuSearchScrollsLongResultsSideways(t *testing.T) {
	dir := t.TempDir()
	line := "needle " + strings.Repeat("w", 120)
	path := filepath.Join(dir, "long.jsonl")
	body := `{"type":"session","version":3,"id":"long","timestamp":"` + time.Now().UTC().Format(time.RFC3339Nano) + `","cwd":"/work"}` + "\n" +
		`{"type":"session_info","id":"n1","name":"Long session"}` + "\n" +
		`{"type":"message","id":"m1","message":{"role":"user","content":"` + line + `"}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	g := testAgent(a)
	g.Sessions.Set([]pi.SessionInfo{{Path: path, ID: "long", Name: "Long session", Modified: time.Now(), Messages: 1}})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Session"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("needle")
	if !waitFrames(t, tt, func() bool { return tt.HasText("1 match in 1 session") }) {
		t.Fatalf("search result missing: %q", tt.Texts())
	}
	before, ok := tt.Find(line)
	if !ok {
		t.Fatalf("long match line not found: %q", tt.Texts())
	}
	if before.W <= 400 {
		t.Fatalf("long match row is not wider than the pane: %v", before)
	}
	tt.Scroll(before.Center(), 120, 0)
	tt.Frame()
	after, ok := tt.Find(line)
	if !ok {
		t.Fatal("long match line not shown after scrolling")
	}
	if after.X >= before.X {
		t.Fatalf("session search results did not scroll sideways: x %v -> %v", before.X, after.X)
	}
}
