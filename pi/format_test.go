package pi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFormatArgsKeepsFullCommand(t *testing.T) {
	command := "echo first\necho " + strings.Repeat("x", 200) + "\necho last"
	raw, err := json.Marshal(map[string]any{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	summary := formatArgs(raw)
	if strings.Contains(summary, "\n") || !strings.HasSuffix(summary, "…") {
		t.Fatalf("summary = %q, want a flattened truncated line", summary)
	}
	if full := formatArgsFull(raw); full != command {
		t.Fatalf("full args = %q, want %q", full, command)
	}
}
