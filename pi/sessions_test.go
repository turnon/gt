package pi

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionMetaShowsExactTime(t *testing.T) {
	at := time.Date(2026, 2, 11, 9, 5, 7, 0, time.Local)
	got := SessionMeta(SessionInfo{Modified: at, Messages: 3})
	want := "2026-02-11 09:05:07 · 3 msgs"
	if got != want {
		t.Fatalf("SessionMeta = %q, want %q", got, want)
	}
	if got := SessionMeta(SessionInfo{}); got != "empty" {
		t.Errorf("SessionMeta of nothing = %q, want %q", got, "empty")
	}
}

func TestListSessionsKeepsWholeLastPrompt(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	body := `{"type":"session","version":3,"id":"s1","timestamp":"` + now.Format(time.RFC3339Nano) + `","cwd":"/work"}` + "\n" +
		`{"type":"message","message":{"role":"user","content":"first question"}}` + "\n" +
		`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"answer"}]}}` + "\n" +
		`{"type":"message","message":{"role":"user","content":"the last prompt, whole and long enough to be cut in a tag"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	sessions := ListSessions(dir)
	if len(sessions) != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	if got := sessions[0].FirstMessage; got != "first question" {
		t.Errorf("first message = %q", got)
	}
	if got := sessions[0].LastMessage; got != "the last prompt, whole and long enough to be cut in a tag" {
		t.Errorf("last message = %q", got)
	}
	if got := SessionPrompt(sessions[0]); got != sessions[0].LastMessage {
		t.Errorf("session prompt = %q", got)
	}
}

func TestQueuedUserPromptRecognizesSteering(t *testing.T) {
	at := time.UnixMilli(10_000)
	cases := []struct {
		name       string
		prev       *Message
		prevAt     time.Time
		prevQueued bool
		userAt     float64
		want       bool
	}{
		{"first prompt", nil, time.Time{}, false, 10_000, false},
		{"after tool result", &Message{Role: "toolResult"}, time.Time{}, false, 2_000, true},
		{"typed while assistant answered", &Message{Role: "assistant", StopReason: "stop", Timestamp: 3_000}, at, false, 9_500, true},
		{"typed after assistant answered", &Message{Role: "assistant", StopReason: "stop", Timestamp: 3_000}, at, false, 10_500, false},
		{"duration fallback", &Message{Role: "assistant", StopReason: "stop", Timestamp: 9_000, DurationMs: 2_000}, time.Time{}, false, 10_500, true},
		{"after tool use", &Message{Role: "assistant", StopReason: "toolUse"}, time.Time{}, false, 10_500, true},
		{"second queued prompt", &Message{Role: "user"}, time.Time{}, true, 10_500, true},
		{"new prompt after prompt", &Message{Role: "user"}, time.Time{}, false, 10_500, false},
		{"after system", &Message{Role: "system"}, time.Time{}, false, 9_000, false},
	}
	for _, tc := range cases {
		if got := queuedUserPrompt(tc.prev, tc.prevAt, tc.prevQueued, tc.userAt); got != tc.want {
			t.Errorf("%s = %v, want %v", tc.name, got, tc.want)
		}
	}
}
