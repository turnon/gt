package search

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Search looks into a folder reached through a symlink, as the tree lists
// it, and into a linked file; a link back up the tree does not loop.
func TestSearchFollowsSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	base := t.TempDir()
	root := filepath.Join(base, "root")
	target := filepath.Join(base, "target")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("needle in target\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkedFile := filepath.Join(base, "linked.txt")
	if err := os.WriteFile(linkedFile, []byte("needle in linked file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "linked-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(linkedFile, filepath.Join(root, "linked.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(target, "loop")); err != nil {
		t.Fatal(err)
	}

	matches, files, err := Search([]string{root}, "needle", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 || files != 2 {
		t.Fatalf("matches = %d in %d files, want 2 in 2", len(matches), files)
	}
	got := map[string]bool{}
	for _, m := range matches {
		got[m.Rel] = true
	}
	for _, want := range []string{"linked-dir/a.txt", "linked.txt"} {
		if !got[want] {
			t.Errorf("missing match in %s: %v", want, got)
		}
	}
}
