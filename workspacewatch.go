package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"
)

// workspaceWatch is one workspace root being followed.
type workspaceWatch struct {
	cancel context.CancelFunc
}

// syncWatches follows the files of every workspace root, starting a watch
// for the roots that have none and stopping those of the roots gone.
func (a *app) syncWatches() {
	roots := a.workspaceRoots.Peek()
	want := make(map[string]bool, len(roots))
	for _, root := range roots {
		want[root.Path] = true
		if _, ok := a.watches[root.Path]; ok {
			continue
		}
		a.watches[root.Path] = a.watchWorkspace(root.Path)
	}
	for path, w := range a.watches {
		if !want[path] {
			w.cancel()
			delete(a.watches, path)
		}
	}
}

// watchWorkspace follows a root's files, posting each batch of changes to
// the main thread. The watch itself starts off the main thread, as reading
// a large tree may take a while, and stops as its context ends.
func (a *app) watchWorkspace(root string) *workspaceWatch {
	ctx, cancel := context.WithCancel(context.Background())
	watch := &workspaceWatch{cancel: cancel}
	go func() {
		w, err := mygo.WatchFiles(ctx, root, mygo.FileWatchOptions{
			Recursive: true,
			Ignore:    watchIgnored,
		})
		if err != nil {
			if ctx.Err() == nil {
				a.post(func() {
					// A later sync tries again, as a folder may come back.
					if a.watches[root] == watch {
						delete(a.watches, root)
					}
					a.toast(fmt.Sprintf("Cannot watch %s: %v", root, err))
				})
			}
			return
		}
		defer w.Close()
		for {
			events, err := w.Next(ctx)
			if err == nil {
				a.post(func() { a.handleFileEvents(root, events) })
				continue
			}
			// The app stops its watches when it quits, which is no failure.
			if ctx.Err() == nil && !errors.Is(err, io.EOF) {
				a.post(func() {
					if a.watches[root] == watch {
						delete(a.watches, root)
					}
					a.toast(fmt.Sprintf("Watching %s stopped: %v", root, err))
				})
			}
			return
		}
	}()
	return watch
}

// stopWatches stops following the workspaces, as the window closes.
func (a *app) stopWatches() {
	for path, w := range a.watches {
		w.cancel()
		delete(a.watches, path)
	}
}

// watchIgnored skips what the tree hides and the folders that hold more than
// a watch should follow: hidden entries, as .git, and node_modules.
func watchIgnored(path string, isDir bool) bool {
	name := filepath.Base(filepath.FromSlash(path))
	if strings.HasPrefix(name, ".") {
		return true
	}
	return isDir && name == "node_modules"
}

// handleFileEvents applies a watch's batch for the workspace at root: the
// tree lists again the folders whose entries changed, the editors open on
// the files read them again, and the marks of the changes follow.
func (a *app) handleFileEvents(root string, events []mygo.FileEvent) {
	dirs := map[string]bool{}
	for _, ev := range events {
		path := filepath.Join(root, filepath.FromSlash(ev.Path))
		old := ""
		switch ev.Op {
		case mygo.FileCreate, mygo.FileRemove, mygo.FileRename:
			dirs[filepath.Dir(path)] = true
		case mygo.FileWrite:
			// Content changed; the entries did not.
		default:
			continue // a hint says no file
		}
		if ev.Op == mygo.FileRename && ev.OldPath != "" {
			old = filepath.Join(root, filepath.FromSlash(ev.OldPath))
			dirs[filepath.Dir(old)] = true
		}
		a.fileEvent(path, old, ev.Op)
	}
	a.reloadDirs(dirs)
	a.refreshGitStatus()
}

// fileEvent refreshes what the app shows of one watched file: the editors
// open on it read it again when it changed, and mark it gone when it went or
// moved away as old.
func (a *app) fileEvent(path, old string, op mygo.FileOp) {
	switch op {
	case mygo.FileRemove:
		for _, f := range a.editorTabsWithin(path) {
			a.setEditorDeleted(f, true)
		}
	case mygo.FileRename:
		if old != "" {
			for _, f := range a.editorTabsWithin(old) {
				a.setEditorDeleted(f, true)
			}
		}
	case mygo.FileCreate, mygo.FileWrite:
		for _, f := range a.editorTabsAt(path) {
			a.setEditorDeleted(f, false)
			a.reloadEditorTab(f)
		}
	}
}

// reloadDirs lists again the folders the tree shows that the watch saw
// change, so the files that came show and those gone drop out.
func (a *app) reloadDirs(paths map[string]bool) {
	if len(paths) == 0 {
		return
	}
	nodes := a.loadedDirs()
	for path := range paths {
		for _, n := range nodes[path] {
			a.refreshDir(n)
		}
	}
}

// loadedDirs is the folders of the workspaces' trees that are listed, by
// path: a folder may show in more than one tree, as one workspace opened
// inside another shows in both.
func (a *app) loadedDirs() map[string][]*fileNode {
	dirs := map[string][]*fileNode{}
	var walk func(n *fileNode)
	walk = func(n *fileNode) {
		if !n.Dir || !n.loaded {
			return
		}
		dirs[n.Path] = append(dirs[n.Path], n)
		for _, kid := range n.kids.Peek() {
			walk(kid)
		}
	}
	for _, root := range a.workspaceRoots.Peek() {
		walk(root)
	}
	return dirs
}

// editorTabsAt are the files open in the editor panes at exactly path.
func (a *app) editorTabsAt(path string) []*editorTab {
	var out []*editorTab
	for _, p := range a.editors {
		for _, f := range p.Tabs.Peek() {
			if f.Path == path {
				out = append(out, f)
			}
		}
	}
	return out
}

// editorTabsWithin are the files open in the editor panes at path or under
// it, as of a folder that went away.
func (a *app) editorTabsWithin(path string) []*editorTab {
	prefix := path + string(filepath.Separator)
	var out []*editorTab
	for _, p := range a.editors {
		for _, f := range p.Tabs.Peek() {
			if f.Path == path || strings.HasPrefix(f.Path, prefix) {
				out = append(out, f)
			}
		}
	}
	return out
}

// reloadEditorTab reads a file again after the watch saw it written, when
// the buffer has no unsaved changes, as VS Code reloads one: Buffer.Reset
// keeps the selections, scroll and folds of the editor showing it.
func (a *app) reloadEditorTab(f *editorTab) {
	path := f.Path
	go func() {
		data, err := os.ReadFile(path)
		if err != nil {
			// It went as the watch waited: the batch that says so follows.
			return
		}
		truncated := len(data) > editorReadLimit
		text := string(data)
		if truncated {
			text = string(data[:editorReadLimit]) + "\n…"
		}
		a.post(func() {
			if f.State.Buffer.Modified() || f.State.Buffer.String() == text {
				return
			}
			f.State.ReadOnly = truncated
			f.State.Buffer.Reset(text)
			f.Truncated.Set(truncated)
			f.State.Refresh()
		})
	}()
}

// setEditorDeleted marks a file open in an editor as deleted from disk, or
// back as it appears again: its name shows red and struck through, and its
// gutter's numbers red, as nothing on disk is left to compare its lines
// with.
func (a *app) setEditorDeleted(f *editorTab, deleted bool) {
	if f.Deleted.Peek() == deleted {
		return
	}
	f.Deleted.Set(deleted)
	if deleted {
		f.State.Theme = &editor.Theme{
			LineNumber:       s.Palette.Danger,
			ActiveLineNumber: s.Palette.Danger,
		}
	} else {
		f.State.Theme = nil
	}
	f.State.Refresh()
}
