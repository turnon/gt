package lsp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTyLive connects the client to the real ty, if it is installed, on a
// small Python file, and waits for the diagnostics of a wrong argument
// and for them to clear when it is fixed.
func TestTyLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping ty in short mode")
	}
	ty, err := exec.LookPath("ty")
	if err != nil {
		t.Skip("ty is not installed")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "main.py")
	text := "def greet(name: str) -> str:\n    return \"hello \" + name\n\n\ngreet(42)\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}

	events := make(chan diagnosticEvent, 32)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c, err := Start(ctx, Config{
		Command: ty,
		Args:    []string{"server"},
		Dir:     dir,
		Stderr:  os.Stderr,
		Timeout: 30 * time.Second,
		OnDiagnostics: func(path string, revision uint64, ds []Diagnostic) {
			events <- diagnosticEvent{path: path, revision: revision, ds: ds}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := c.Open(path, "python", text, 1); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(45 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.revision != 1 {
				t.Errorf("diagnostics revision = %d, want 1", ev.revision)
			}
			found := false
			for _, d := range ev.ds {
				if strings.TrimSpace(d.Message) != "" {
					found = true
					if d.Start <= 0 || d.End <= d.Start {
						t.Errorf("diagnostic range = %d..%d", d.Start, d.End)
					}
				}
			}
			if found {
				goto fixed
			}
		case <-deadline:
			t.Fatal("ty did not report the wrong argument")
		}
	}

fixed:
	fixedText := strings.Replace(text, "greet(42)", "greet(\"world\")", 1)
	if err := c.Sync(path, fixedText, 2); err != nil {
		t.Fatal(err)
	}
	deadline = time.After(30 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.revision != 2 {
				continue
			}
			if len(ev.ds) == 0 {
				return
			}
		case <-deadline:
			t.Fatal("ty did not clear the diagnostics")
		}
	}
}
