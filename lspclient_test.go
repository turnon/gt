package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/turnon/gt/lsp"
)

func TestEditorCompletionFromLSP(t *testing.T) {
	item := lsp.CompletionItem{
		Label:            "Printf",
		Kind:             lsp.CompletionFunction,
		Detail:           "func(format string, a ...any)",
		InsertTextFormat: lsp.InsertTextSnippet,
		TextEdit:         &lsp.TextEdit{NewText: "Printf(${1:format})"},
	}
	got := editorCompletion(item)
	if got.Label != "Printf" || got.Detail != item.Detail {
		t.Fatalf("completion = %+v", got)
	}
	if got.Kind != editor.CompletionFunction {
		t.Errorf("kind = %v", got.Kind)
	}
	if got.Snippet == nil || got.Snippet.Text() != "Printf(format)" {
		t.Fatalf("snippet = %+v", got.Snippet)
	}

	plain := editorCompletion(lsp.CompletionItem{
		Label:      "x",
		Kind:       lsp.CompletionVariable,
		InsertText: "x",
	})
	if plain.Snippet != nil || plain.Insert != "x" || plain.Kind != editor.CompletionVariable {
		t.Fatalf("plain completion = %+v", plain)
	}
}

func TestEditorSeverity(t *testing.T) {
	tests := map[lsp.DiagnosticSeverity]editor.Severity{
		lsp.SeverityError:       editor.SeverityError,
		lsp.SeverityWarning:     editor.SeverityWarning,
		lsp.SeverityInformation: editor.SeverityInfo,
		lsp.SeverityHint:        editor.SeverityHint,
	}
	for in, want := range tests {
		if got := editorSeverity(in); got != want {
			t.Errorf("editorSeverity(%d) = %v, want %v", in, got, want)
		}
	}
}

func TestPythonProjectRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte("[project]\nname = \"x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "main.py")

	if got := lsp.PythonProjectRoot(file, root); got != root {
		t.Errorf("project root = %q, want %q", got, root)
	}
	if got := lsp.PythonProjectRoot(file, sub); got != root {
		t.Errorf("project root above the workspace = %q, want %q", got, root)
	}
	if got := lsp.PythonProjectRoot(filepath.Join(t.TempDir(), "x.py"), root); got != "" {
		t.Errorf("project root outside the workspace = %q", got)
	}
	if got := lsp.ProjectRoot(file, sub, "python"); got != root {
		t.Errorf("ProjectRoot above the workspace = %q, want %q", got, root)
	}
	if got := lsp.ProjectRoot(filepath.Join(t.TempDir(), "x.py"), root, "python"); got != root {
		t.Errorf("ProjectRoot without marker = %q, want workspace %q", got, root)
	}
}

func TestGoModuleRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "main.go")

	if got := lsp.GoModuleRoot(file, root); got != root {
		t.Errorf("module root = %q, want %q", got, root)
	}
	if got := lsp.GoModuleRoot(file, sub); got != root {
		t.Errorf("module root above the workspace = %q, want %q", got, root)
	}
	if got := lsp.GoModuleRoot(filepath.Join(t.TempDir(), "x.go"), root); got != "" {
		t.Errorf("module root outside the workspace = %q", got)
	}
	if got := lsp.ProjectRoot(file, sub, "go"); got != root {
		t.Errorf("ProjectRoot above the workspace = %q, want %q", got, root)
	}
}

func TestWorkspaceShellRunsBeforeLanguageServer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	order := filepath.Join(dir, "order")
	fakeGopls := filepath.Join(dir, "fake-gopls")
	script := "#!/bin/sh\necho \"gopls:$GT97_LSP_ENV\" >> " + order + "\n"
	if err := os.WriteFile(fakeGopls, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestSettings(t, settingsConfig{Workspaces: []workspaceSettings{{
		ID: dir,
		Shell: `echo shell >> ` + order + "\n" +
			`export GT97_LSP_ENV=yes` + "\n" +
			`export GT_GOPLS=` + fakeGopls,
	}}})

	a := newTestApp()
	a.languageServers.disabled = false
	defer a.languageServers.closeAll()
	file := filepath.Join(dir, "main.go")
	f := &editorTab{
		Path:      file,
		Root:      dir,
		Truncated: ui.NewSignal(false),
		loaded:    true,
	}
	if s := a.languageServers.serverFor(f); s == nil {
		t.Fatal("no language server was prepared")
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		data, _ := os.ReadFile(order)
		if string(data) == "shell\ngopls:yes\n" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("order = %q, want shell setup before the language server", data)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
