package remote

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/turnon/gt/pi"
)

func TestRemoteSearchSessions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", dir)
	at := time.Now().UTC()
	body := `{"type":"session","version":3,"id":"s1","timestamp":"` + at.Format(time.RFC3339Nano) + `","cwd":"/work"}` + "\n" +
		`{"type":"message","id":"m1","message":{"role":"user","content":"a remote needle here"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	url, stop := startTestRemote(t, Config{}, dir)
	defer stop()
	rc, _, err := Dial(url, "")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()

	groups, matches, err := rc.SearchSessions(context.Background(), dir, "needle", pi.SessionSearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if matches != 1 || len(groups) != 1 || groups[0].Session.ID != "s1" || len(groups[0].Matches) != 1 {
		t.Fatalf("SearchSessions = %+v, %d matches, %v", groups, matches, err)
	}
}
