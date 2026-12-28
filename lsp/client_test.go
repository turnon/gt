package lsp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type diagnosticEvent struct {
	path     string
	revision uint64
	ds       []Diagnostic
}

func startFake(t *testing.T) (*Client, chan diagnosticEvent, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping language server process test in short mode")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan diagnosticEvent, 16)
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := Start(ctx, Config{
		Command: exe,
		Args:    []string{"-test.run=^TestLSPHelperProcess$"},
		Dir:     dir,
		Env:     []string{"GT_LSP_HELPER=1"},
		Stderr:  os.Stderr,
		OnDiagnostics: func(path string, revision uint64, ds []Diagnostic) {
			events <- diagnosticEvent{path: path, revision: revision, ds: ds}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c, events, dir
}

func waitDiagnostics(t *testing.T, events <-chan diagnosticEvent) diagnosticEvent {
	t.Helper()
	select {
	case ev := <-events:
		return ev
	case <-time.After(10 * time.Second):
		t.Fatal("no diagnostics")
		return diagnosticEvent{}
	}
}

func TestClientDocumentRequests(t *testing.T) {
	c, events, dir := startFake(t)
	path := filepath.Join(dir, "main.go")
	text := "package main\n\nfunc main() { bad }\n"
	if err := c.Open(path, "go", text, 7); err != nil {
		t.Fatal(err)
	}

	ev := waitDiagnostics(t, events)
	if ev.path != path {
		t.Errorf("diagnostics path = %q, want %q", ev.path, path)
	}
	if ev.revision != 7 {
		t.Errorf("diagnostics revision = %d, want 7", ev.revision)
	}
	if len(ev.ds) != 1 || !strings.Contains(ev.ds[0].Message, "bad") {
		t.Fatalf("diagnostics = %+v", ev.ds)
	}
	if got := ev.ds[0].Start; got != strings.Index(text, "bad") {
		t.Errorf("diagnostic start = %d, want %d", got, strings.Index(text, "bad"))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	items, err := c.Completion(ctx, path, strings.Index(text, "bad")+3)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Label != "Println" {
		t.Fatalf("completions = %+v", items)
	}

	h, err := c.Hover(ctx, path, strings.Index(text, "bad"))
	if err != nil {
		t.Fatal(err)
	}
	if h == nil || !strings.Contains(h.Text(), "fake hover") {
		t.Fatalf("hover = %+v", h)
	}

	locs, err := c.Definition(ctx, path, strings.Index(text, "bad"))
	if err != nil {
		t.Fatal(err)
	}
	if len(locs) != 1 || locs[0].URI != PathToURI(path) || locs[0].Range.Start.Line != 1 {
		t.Fatalf("definitions = %+v", locs)
	}
	if off, ok := c.Offset(path, locs[0].Range.Start); !ok || off != len("package main\n") {
		t.Errorf("definition offset = %d, %v", off, ok)
	}

	refs, err := c.References(ctx, path, strings.Index(text, "bad"), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].URI != PathToURI(path) || refs[0].Range.Start.Line != 2 {
		t.Fatalf("references = %+v", refs)
	}
	decls, err := c.References(ctx, path, strings.Index(text, "bad"), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(decls) != 1 || decls[0].Range.Start.Line != 0 {
		t.Fatalf("references with declaration = %+v", decls)
	}

	impls, err := c.Implementation(ctx, path, strings.Index(text, "bad"))
	if err != nil {
		t.Fatal(err)
	}
	if len(impls) != 1 || impls[0].URI != PathToURI(path) || impls[0].Range.Start.Line != 3 {
		t.Fatalf("implementations = %+v", impls)
	}

	next := "package main\n\nfunc main() { }\n"
	if err := c.Sync(path, next, 8); err != nil {
		t.Fatal(err)
	}
	ev = waitDiagnostics(t, events)
	if ev.revision != 8 {
		t.Errorf("cleared diagnostics revision = %d, want 8", ev.revision)
	}
	if len(ev.ds) != 0 {
		t.Errorf("diagnostics after the fix = %+v", ev.ds)
	}

	if err := c.CloseDocument(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Document(path); ok {
		t.Error("document still open")
	}
	if err := c.Sync(path, next, 9); err != ErrDocumentNotOpen {
		t.Errorf("sync of a closed document = %v, want %v", err, ErrDocumentNotOpen)
	}
}

func TestReferencesRefreshStaleIndex(t *testing.T) {
	t.Setenv("GT_LSP_STALE_REFERENCES", "1")
	c, _, dir := startFake(t)
	path := filepath.Join(dir, "main.go")
	text := "package main\n\nfunc main() { bad }\n"
	if err := c.Open(path, "go", text, 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	refs, err := c.References(ctx, path, strings.Index(text, "bad"), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].URI != PathToURI(path) || refs[0].Range.Start.Line != 2 {
		t.Fatalf("references after stale index refresh = %+v", refs)
	}
}

func TestClientInitializationAndShutdown(t *testing.T) {
	c, _, _ := startFake(t)
	if c.ServerInfo() == nil || c.ServerInfo().Name != "fake" {
		t.Fatalf("server info = %+v", c.ServerInfo())
	}
	if c.Encoding() != UTF16 {
		t.Errorf("encoding = %s", c.Encoding())
	}
	if !c.Capabilities().HasCompletion() || !c.Capabilities().HasHover() || !c.Capabilities().HasDefinition() ||
		!c.Capabilities().HasReferences() || !c.Capabilities().HasImplementation() {
		t.Errorf("capabilities = %+v", c.Capabilities())
	}
	if c.Capabilities().TextDocumentSync.Change != SyncIncremental {
		t.Errorf("sync kind = %d", c.Capabilities().TextDocumentSync.Change)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if _, err := c.Completion(ctx, "not-open.go", 0); err != ErrDocumentNotOpen {
		t.Errorf("completion without a document = %v", err)
	}
}

func TestClientDidChangeWatchedFiles(t *testing.T) {
	watchLog := filepath.Join(t.TempDir(), "watch.json")
	t.Setenv("GT_LSP_WATCH_FILE", watchLog)
	c, _, dir := startFake(t)
	changes := []FileEvent{
		{URI: PathToURI(filepath.Join(dir, "new.go")), Type: FileCreated},
		{URI: PathToURI(filepath.Join(dir, "old.go")), Type: FileDeleted},
	}
	if err := c.DidChangeWatchedFiles(nil); err != nil {
		t.Fatal(err)
	}
	if err := c.DidChangeWatchedFiles(changes); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(watchLog)
		if err == nil {
			var p DidChangeWatchedFilesParams
			if err := json.Unmarshal(data, &p); err != nil {
				t.Fatal(err)
			}
			if len(p.Changes) != 2 || p.Changes[0] != changes[0] || p.Changes[1] != changes[1] {
				t.Fatalf("watched files = %+v, want %+v", p.Changes, changes)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the server did not receive the watched files notification")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStartWithoutCommand(t *testing.T) {
	if _, err := Start(context.Background(), Config{}); err == nil {
		t.Fatal("started a client without a command")
	}
}

func TestMissingServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := Start(ctx, Config{
		Command: filepath.Join(t.TempDir(), "no-such-language-server"),
		Dir:     t.TempDir(),
		Stderr:  os.Stderr,
	})
	if err == nil {
		t.Fatal("started a missing server")
	}
}
