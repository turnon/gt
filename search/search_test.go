package search

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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

// Search reads files on several goroutines but reports their matches in the
// order the walk lists them.
func TestSearchKeepsWalkOrder(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"a.txt":     "needle one\nneedle two\n",
		"b/n.txt":   "needle three\n",
		"c/d/n.txt": "needle four\n",
		"e.txt":     "needle five\n",
	}
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	matches, found, err := Search([]string{root}, "needle", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if found != 4 {
		t.Errorf("files = %d, want 4", found)
	}
	var got []string
	for _, m := range matches {
		got = append(got, fmt.Sprintf("%s:%d", m.Rel, m.Line+1))
	}
	want := []string{"a.txt:1", "a.txt:2", "b/n.txt:1", "c/d/n.txt:1", "e.txt:1"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("matches = %v, want %v", got, want)
	}
}

// Search keeps the first treeSearchLimit matches in the walk's order, even
// when another file fills the limit before the walk reaches it.
func TestSearchStopsAtLimitInWalkOrder(t *testing.T) {
	root := t.TempDir()
	for name, lines := range map[string]int{"a.txt": 300, "b.txt": 300, "c.txt": 1} {
		body := strings.Repeat("needle\n", lines)
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	matches, files, err := Search([]string{root}, "needle", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != treeSearchLimit || files != 2 {
		t.Fatalf("matches = %d in %d files, want %d in 2", len(matches), files, treeSearchLimit)
	}
	if matches[0].Rel != "a.txt" || matches[len(matches)-1].Rel != "b.txt" {
		t.Errorf("matches run from %s to %s, want a.txt to b.txt", matches[0].Rel, matches[len(matches)-1].Rel)
	}
	if matches[299].Rel != "a.txt" || matches[300].Rel != "b.txt" {
		t.Errorf("matches at the file change: %s, %s", matches[299].Rel, matches[300].Rel)
	}
	if matches[299].Line != 299 || matches[300].Line != 0 || matches[len(matches)-1].Line != 199 {
		t.Errorf("lines = %d, %d, %d", matches[299].Line, matches[300].Line, matches[len(matches)-1].Line)
	}
}

// One file holding more matches than a search keeps fills the limit alone.
func TestSearchLimitWithinOneFile(t *testing.T) {
	root := t.TempDir()
	body := strings.Repeat("needle\n", treeSearchLimit+100)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	matches, files, err := Search([]string{root}, "needle", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != treeSearchLimit || files != 1 {
		t.Fatalf("matches = %d in %d files, want %d in 1", len(matches), files, treeSearchLimit)
	}
	for i, m := range matches {
		if m.Line != i {
			t.Fatalf("match %d on line %d", i, m.Line)
		}
	}
}

// A canceled search returns its context's error instead of results.
func TestSearchContextAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := SearchContext(ctx, []string{t.TempDir()}, "needle", Options{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("SearchContext = %v, want context.Canceled", err)
	}
}

// Canceling a running search stops it before it reads every file.
func TestSearchContextStopsRunningSearch(t *testing.T) {
	root := t.TempDir()
	body := strings.Repeat("a needle in a haystack\n", (2<<20)/24)
	for i := range 8 {
		name := filepath.Join(root, fmt.Sprintf("%d.txt", i))
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := SearchContext(ctx, []string{root}, "zzzznottherezzzz", Options{})
		done <- err
	}()
	time.Sleep(time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("SearchContext = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled search did not stop")
	}
}
