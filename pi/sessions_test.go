package pi

import (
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
