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

// A folder linked under another name inside the root is searched and listed
// under both paths, even when its real path was walked first, and replacing
// rewrites the shared file only once.
func TestSearchFollowsLinkedFolderUnderRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a-real"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "a-real", "note.txt")
	if err := os.WriteFile(file, []byte("a needle\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a-real", filepath.Join(root, "z-link")); err != nil {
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
	for _, want := range []string{"a-real/note.txt", "z-link/note.txt"} {
		if !got[want] {
			t.Errorf("missing match in %s: %v", want, got)
		}
	}

	listed := ListFiles([]string{root})
	rels := map[string]bool{}
	for _, f := range listed {
		rels[f.Rel] = true
	}
	for _, want := range []string{"a-real/note.txt", "z-link/note.txt"} {
		if !rels[want] {
			t.Errorf("missing listed file %s: %v", want, rels)
		}
	}

	changed, nmatches, nfiles, err := Replace([]string{root}, "needle", "needle needle", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if nmatches != 1 || nfiles != 1 || len(changed) != 1 {
		t.Fatalf("replace = %d matches in %d files, %d changed", nmatches, nfiles, len(changed))
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "a needle needle\n" {
		t.Errorf("file = %q, want one replacement", data)
	}
}
