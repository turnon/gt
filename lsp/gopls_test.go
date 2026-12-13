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

// TestGoplsLive connects the client to the real gopls, if it is
// installed, on a small module, and waits for the diagnostics of an
// undefined name and for them to clear when the name goes.
func TestGoplsLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping gopls in short mode")
	}
	gopls, err := exec.LookPath("gopls")
	if err != nil {
		t.Skip("gopls is not installed")
	}

	dir := t.TempDir()
	gomod := "module example.com/lspcheck\n\ngo 1.22\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.go")
	text := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hello\")\n\tundefined()\n}\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}

	events := make(chan diagnosticEvent, 32)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	c, err := Start(ctx, Config{
		Command: gopls,
		Dir:     dir,
		Env:     []string{"GOWORK=off", "GOTOOLCHAIN=local"},
		Stderr:  os.Stderr,
		Timeout: 60 * time.Second,
		OnDiagnostics: func(path string, revision uint64, ds []Diagnostic) {
			events <- diagnosticEvent{path: path, revision: revision, ds: ds}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if info := c.ServerInfo(); info == nil || !strings.Contains(strings.ToLower(info.Name), "gopls") {
		t.Fatalf("server info = %+v", info)
	}

	if err := c.Open(path, "go", text, 1); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(70 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.revision != 1 {
				t.Errorf("diagnostics revision = %d, want 1", ev.revision)
			}
			found := false
			for _, d := range ev.ds {
				if strings.Contains(d.Message, "undefined") {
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
			t.Fatal("gopls did not report the undefined name")
		}
	}

fixed:
	fixedText := strings.Replace(text, "\tundefined()\n", "", 1)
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
			clean := true
			for _, d := range ev.ds {
				if strings.Contains(d.Message, "undefined") {
					clean = false
				}
			}
			if clean {
				return
			}
		case <-deadline:
			t.Fatal("gopls did not clear the diagnostics")
		}
	}
}
