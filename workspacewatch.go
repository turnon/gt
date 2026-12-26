package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"

	"github.com/turnon/gt/git"
	"github.com/turnon/gt/lsp"

	"github.com/turnon/gt/search"
)

// workspaceWatch is one workspace root being followed.
type workspaceWatch struct {
	cancel context.CancelFunc
	// links follows the folders symlinked under the root, which the root's
	// own watch does not follow.
	links *symlinkWatchManager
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
			// The repository's HEAD is forgotten with the root: a workspace
			// opened there again reads its editors' base again.
			delete(a.heads, path)
		}
	}
}

// watchWorkspace follows a root's files, and its repository's HEAD and
// refs, posting each batch of changes to the main thread. The watches
// themselves start off the main thread, as reading a large tree may take a
// while, and stop as their context ends.
func (a *app) watchWorkspace(root string) *workspaceWatch {
	if a.remote != nil {
		watch := &workspaceWatch{}
		watch.cancel = func() { a.remote.StopWatch(root) }
		go func() {
			err := a.remote.Watch(root,
				func(events []mygo.FileEvent) {
					a.post(func() { a.handleFileEvents(root, events) })
				},
				func() {
					a.post(func() { a.onGitEvent(root) })
				},
				func(err error) {
					a.post(func() {
						if a.watches[root] == watch {
							delete(a.watches, root)
						}
						a.toast(fmt.Sprintf("Watching %s stopped: %v", root, err))
					})
				},
			)
			if err != nil {
				a.post(func() {
					if a.watches[root] == watch {
						delete(a.watches, root)
					}
					a.toast(fmt.Sprintf("Cannot watch %s: %v", root, err))
				})
			}
		}()
		return watch
	}
	ctx, cancel := context.WithCancel(context.Background())
	links := newSymlinkWatchManager(ctx, root, func(events []mygo.FileEvent) {
		a.post(func() { a.handleFileEvents(root, events) })
	})
	watch := &workspaceWatch{cancel: cancel, links: links}
	go func() {
		w, err := mygo.WatchFiles(ctx, root, mygo.FileWatchOptions{
			Recursive: true,
			Ignore:    search.Ignored,
		})
		if err != nil {
			if ctx.Err() == nil {
				cancel()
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
		links.refresh()
		for {
			events, err := w.Next(ctx)
			if err == nil {
				a.post(func() { a.handleFileEvents(root, events) })
				if links.needsRefresh(events) {
					go links.refresh()
				}
				continue
			}
			// The app stops its watches when it quits, which is no failure.
			if ctx.Err() == nil && !errors.Is(err, io.EOF) {
				cancel()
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
	go a.watchWorkspaceGit(ctx, root)
	return watch
}

// gitWatchRetry is how long the repository's watch waits before looking for
// one again: a workspace whose repository is not there yet, or whose
// repository went for a while, as a clone makes it, comes to be followed.
const gitWatchRetry = 10 * time.Second

// gitWatchMaxRetry caps how rarely a workspace without a repository looks
// for one: a folder that never gets one costs a git command now and then,
// and one that does comes to be followed.
const gitWatchMaxRetry = time.Minute

// watchWorkspaceGit follows what a commit, a checkout or a reset moves in
// the workspace's repository: HEAD and the refs it names, which the files'
// watch hides with the rest of .git. Their changes say what the work tree's
// do not, as a commit writes no file of it: without them the tree's marks,
// and the editors' gutter, would keep marking changes HEAD no longer has.
func (a *app) watchWorkspaceGit(ctx context.Context, root string) {
	wait := gitWatchRetry
	for {
		dirs := git.Dirs(root)
		if len(dirs) == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if wait < gitWatchMaxRetry {
				wait *= 2
			}
			continue
		}
		wait = gitWatchRetry
		watchCtx, stop := context.WithCancel(ctx)
		ended := make(chan struct{}, len(dirs))
		for _, dir := range dirs {
			dir := dir
			go func() {
				defer func() { ended <- struct{}{} }()
				a.watchGitDir(watchCtx, root, dir)
			}()
		}
		select {
		case <-ctx.Done():
		case <-ended:
			// A watch ended, as its folder went: the repository's watches
			// start again, and follow it as it comes back.
		}
		stop()
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// watchGitDir follows one folder of a repository until its watch ends: the
// HEAD file and the refs under it, which a commit, a checkout or a reset
// moves, and the marks follow.
func (a *app) watchGitDir(ctx context.Context, root, dir string) {
	w, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{
		Recursive: true,
		Ignore:    gitWatchIgnored,
	})
	if err != nil {
		return
	}
	defer w.Close()
	for {
		if _, err := w.Next(ctx); err != nil {
			return
		}
		a.post(func() { a.onGitEvent(root) })
	}
}

// gitWatchIgnored keeps a repository's watch to what moves HEAD: the HEAD
// file, the packed refs, and the refs themselves. The objects a commit
// writes are not followed, nor the index, which git status itself writes:
// its watch would set the refresh off again.
func gitWatchIgnored(path string, isDir bool) bool {
	switch path {
	case "HEAD", "packed-refs", "refs":
		return false
	}
	return !strings.HasPrefix(path, "refs/")
}

// stopWatches stops following the workspaces, as the window closes.
func (a *app) stopWatches() {
	for path, w := range a.watches {
		w.cancel()
		delete(a.watches, path)
	}
}

// handleFileEvents applies a watch's batch for the workspace at root: the
// tree lists again the folders whose entries changed, the editors open on
// the files read them again, and the marks of the changes follow.
func (a *app) handleFileEvents(root string, events []mygo.FileEvent) {
	dirs := map[string]bool{}
	var lspChanges []watchedFile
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
		switch ev.Op {
		case mygo.FileCreate:
			if !ev.IsDir {
				lspChanges = append(lspChanges, watchedFile{path: path, kind: lsp.FileCreated})
			}
		case mygo.FileWrite:
			if !ev.IsDir {
				lspChanges = append(lspChanges, watchedFile{path: path, kind: lsp.FileChanged})
			}
		case mygo.FileRemove:
			if !ev.IsDir {
				lspChanges = append(lspChanges, watchedFile{path: path, kind: lsp.FileDeleted})
			}
		case mygo.FileRename:
			if !ev.IsDir {
				if old != "" {
					lspChanges = append(lspChanges, watchedFile{path: old, kind: lsp.FileDeleted})
				}
				lspChanges = append(lspChanges, watchedFile{path: path, kind: lsp.FileCreated})
			}
		}
		a.fileEvent(path, old, ev.Op, ev.IsDir)
	}
	a.languageServers.filesChanged(lspChanges)
	a.reloadDirs(dirs)
	if len(dirs) > 0 {
		for _, st := range a.treePanes {
			st.listRev.Set(st.listRev.Peek() + 1)
		}
	}
	a.refreshGitStatus()
}

// fileEvent refreshes what the app shows of one watched file: the editors
// open on it read it again when it changed, and mark it gone when it went or
// moved away as old. A folder that appears again brings back the editors
// open under it, as removing one marks them deleted.
func (a *app) fileEvent(path, old string, op mygo.FileOp, isDir bool) {
	switch op {
	case mygo.FileRemove:
		for _, f := range a.editors.tabsWithin(path) {
			a.setEditorDeleted(f, true)
		}
	case mygo.FileRename:
		if old != "" {
			for _, f := range a.editors.tabsWithin(old) {
				a.setEditorDeleted(f, true)
			}
		}
	case mygo.FileCreate:
		if isDir {
			for _, f := range a.editors.tabsWithin(path) {
				a.setEditorDeleted(f, false)
				a.reloadEditorTab(f)
			}
			return
		}
		for _, f := range a.editors.tabsAt(path) {
			a.setEditorDeleted(f, false)
			a.reloadEditorTab(f)
		}
	case mygo.FileWrite:
		for _, f := range a.editors.tabsAt(path) {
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

// reloadEditorTab reads a file again after the watch saw it written, when
// the buffer has no unsaved changes, as VS Code reloads one: Buffer.Reset
// keeps the selections, scroll and folds of the editor showing it.
func (a *app) reloadEditorTab(f *editorTab) {
	path := f.Path
	go func() {
		data, err := a.backend.ReadFile(path)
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
			f.loaded = true
			a.languageServers.syncDocument(f)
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
