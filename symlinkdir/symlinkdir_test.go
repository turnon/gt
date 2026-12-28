package symlinkdir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAliasMapsCanonicalPathsBackThroughLinks(t *testing.T) {
	base := t.TempDir()
	realProject := filepath.Join(base, "real", "project")
	file := filepath.Join(realProject, "src", "Main.java")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("class Main {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(base, "workspace")
	if err := os.MkdirAll(filepath.Join(workspace, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realProject, filepath.Join(workspace, "project")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realProject, filepath.Join(workspace, "nested", "linked")); err != nil {
		t.Fatal(err)
	}

	got := Alias(workspace, file)
	want := filepath.Join(workspace, "project", "src", "Main.java")
	if got != want {
		t.Errorf("Alias(workspace, real file) = %q, want %q", got, want)
	}
	aliasPath := filepath.Join(workspace, "nested", "linked", "src", "Main.java")
	if got := Alias(workspace, aliasPath); got != aliasPath {
		t.Errorf("Alias of already aliased path = %q, want %q", got, aliasPath)
	}
	if got := Alias(workspace, "/somewhere/else/Main.java"); got != "/somewhere/else/Main.java" {
		t.Errorf("Alias of unrelated path = %q", got)
	}

	linkRoot := filepath.Join(base, "workspace-link")
	if err := os.Symlink(workspace, linkRoot); err != nil {
		t.Fatal(err)
	}
	got = Alias(linkRoot, file)
	want = filepath.Join(linkRoot, "project", "src", "Main.java")
	if got != want {
		t.Errorf("Alias through symlinked root = %q, want %q", got, want)
	}
}
