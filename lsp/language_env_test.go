package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServerCommandEnvUsesEnvironment(t *testing.T) {
	dir := t.TempDir()
	gopls := filepath.Join(dir, "gopls")
	if err := os.WriteFile(gopls, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ty := filepath.Join(dir, "my-ty")
	if err := os.WriteFile(ty, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + dir, "GT_TY=" + ty}
	cmd, args, ok := ServerCommandEnv("go", env)
	if !ok || cmd != gopls {
		t.Fatalf("go server = %q, %v, %v; want %q", cmd, args, ok, gopls)
	}
	cmd, args, ok = ServerCommandEnv("python", env)
	if !ok || cmd != ty || len(args) != 1 || args[0] != "server" {
		t.Fatalf("python server = %q, %v, %v; want %q server", cmd, args, ok, ty)
	}
}
