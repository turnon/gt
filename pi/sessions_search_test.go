package pi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSearchSessionsGroupsHistoryBySession(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	header := func(id string, at time.Time) string {
		return `{"type":"session","version":3,"id":"` + id + `","timestamp":"` + at.Format(time.RFC3339Nano) + `","cwd":"/work"}` + "\n"
	}
	older := header("old", now.Add(-2*time.Hour)) +
		`{"type":"message","id":"m1","message":{"role":"user","content":"first question"}}` + "\n" +
		`{"type":"message","id":"m2","message":{"role":"assistant","content":[{"type":"text","text":"the needle is in the answer"}]}}` + "\n" +
		`{"type":"message","id":"m3","message":{"role":"assistant","content":[{"type":"thinking","thinking":"thinking about needle too"}]}}` + "\n"
	newer := header("new", now.Add(-time.Hour)) +
		`{"type":"session_info","id":"n1","name":"Named needle session"}` + "\n" +
		`{"type":"message","id":"m1","message":{"role":"user","content":"nothing here"}}` + "\n" +
		`{"type":"message","id":"m2","message":{"role":"assistant","content":[{"type":"text","text":"no match"}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "old.jsonl"), []byte(older), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.jsonl"), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}

	groups, total, err := SearchSessions(dir, "needle", SessionSearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(groups) != 2 {
		t.Fatalf("search = %d matches in %d sessions, want 3 in 2: %+v", total, len(groups), groups)
	}
	if groups[0].Session.ID != "new" || groups[1].Session.ID != "old" {
		t.Fatalf("session order = %q, %q, want newest first", groups[0].Session.ID, groups[1].Session.ID)
	}
	if len(groups[0].Matches) != 1 || groups[0].Matches[0].Role != "name" {
		t.Errorf("named session match = %+v", groups[0].Matches)
	}
	if len(groups[1].Matches) != 2 {
		t.Errorf("older session matches = %+v", groups[1].Matches)
	} else {
		roles := []string{groups[1].Matches[0].Role, groups[1].Matches[1].Role}
		if strings.Join(roles, ",") != "assistant,thinking" {
			t.Errorf("match roles = %v", roles)
		}
	}

	matches, _, err := SearchSessions(dir, "NEEDLE", SessionSearchOptions{MatchCase: true})
	if err != nil || matches != nil {
		t.Errorf("case-sensitive search = %+v, %v", matches, err)
	}
	if _, _, err := SearchSessions(dir, "^needle$", SessionSearchOptions{Regex: true}); err != nil {
		t.Errorf("regex search: %v", err)
	}
	if _, _, err := SearchSessions(dir, "(", SessionSearchOptions{Regex: true}); err == nil {
		t.Error("invalid regular expression did not fail")
	}
}

func TestSearchSessionFilesUsesGivenSessionsAndCancels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "headless.jsonl")
	body := `{"type":"message","id":"m1","message":{"role":"user","content":"find the keyword here"}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	info := SessionInfo{Path: path, ID: "headless", Name: "Headless session"}
	groups, total, err := SearchSessionFiles(context.Background(), []SessionInfo{info}, "keyword", SessionSearchOptions{})
	if err != nil || total != 1 || len(groups) != 1 {
		t.Fatalf("headerless search = %+v, %d, %v", groups, total, err)
	}
	if groups[0].Session.Name != "Headless session" {
		t.Errorf("session name = %q", groups[0].Session.Name)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := SearchSessionFiles(ctx, []SessionInfo{info}, "keyword", SessionSearchOptions{}); err != context.Canceled {
		t.Errorf("canceled search = %v, want context.Canceled", err)
	}
}

func TestSearchSessionFilesMatchesMetadataWhenFileMissing(t *testing.T) {
	info := SessionInfo{Path: "/no/such/session.jsonl", ID: "missing", Name: "Named keyword session", FirstMessage: "first keyword", LastMessage: "last keyword"}
	groups, total, err := SearchSessionFiles(context.Background(), []SessionInfo{info}, "keyword", SessionSearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(groups) != 1 || len(groups[0].Matches) != 3 {
		t.Fatalf("metadata search = %+v, %d, %v", groups, total, err)
	}
}
