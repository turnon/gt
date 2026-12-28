package lsp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestJdtlsLive connects the client to the real jdtls, if it is installed,
// on a small Java file, and waits for the diagnostics of a missing method
// and for them to clear when the call goes.
func TestJdtlsLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping jdtls in short mode")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "Main.java")
	text := "public class Main {\n    public static void main(String[] args) {\n        int x = 1;\n        System.out.println(x);\n        missing();\n    }\n}\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd, _, ok := ServerCommandEnvForRoot("java", dir, nil)
	if !ok {
		t.Skip("jdtls is not installed")
	}
	meta := t.TempDir()
	data := filepath.Join(meta, "data")
	config := filepath.Join(meta, "configuration")
	events := make(chan diagnosticEvent, 64)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	c, err := Start(ctx, Config{
		Command: cmd,
		Args:    []string{"-data", data, "-configuration", config},
		Dir:     dir,
		Env:     ServerEnv("java", nil),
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
	if info := c.ServerInfo(); info == nil || !strings.Contains(strings.ToLower(info.Name), "jdt") {
		t.Fatalf("server info = %+v", info)
	}

	if err := c.Open(path, "java", text, 1); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(70 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.path != path {
				t.Errorf("diagnostics path = %q, want %q", ev.path, path)
			}
			if ev.revision != 1 {
				t.Errorf("diagnostics revision = %d, want 1", ev.revision)
			}
			found := false
			for _, d := range ev.ds {
				if strings.Contains(d.Message, "missing") {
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
			t.Fatal("jdtls did not report the missing method")
		}
	}

fixed:
	fixedText := strings.Replace(text, "        missing();\n", "", 1)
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
			t.Fatal("jdtls did not clear the diagnostics")
		}
	}
}
