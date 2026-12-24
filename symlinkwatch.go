package main

import (
	"context"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/turnon/gt/search"
	"github.com/turnon/gt/symlinkdir"
)

// symlinkWatchManager follows the folders symlinked under a workspace root.
// mygo.WatchFiles does not follow symlinks, so every symlinked folder gets a
// watch of its own; its events are rewritten to the path through the link,
// which is how the tree and the editors know the files.
type symlinkWatchManager struct {
	ctx  context.Context
	root string
	emit func([]mygo.FileEvent)

	refreshMu sync.Mutex
	mu        sync.Mutex
	watchers  map[string]*symlinkWatch
}

// symlinkWatch is one running watch of a symlinked folder.
type symlinkWatch struct {
	target string
	link   string
	cancel context.CancelFunc
}

func newSymlinkWatchManager(ctx context.Context, root string, emit func([]mygo.FileEvent)) *symlinkWatchManager {
	return &symlinkWatchManager{
		ctx:      ctx,
		root:     root,
		emit:     emit,
		watchers: map[string]*symlinkWatch{},
	}
}

// refresh starts the watches of the symlinked folders that came, stops those
// that went, and replaces those pointing somewhere else.
func (m *symlinkWatchManager) refresh() {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	if m.ctx.Err() != nil {
		return
	}
	desired := symlinkdir.Scan(m.root)
	if m.ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil {
		return
	}
	for rel, w := range m.watchers {
		d, ok := desired[rel]
		if ok && d.Target == w.target && d.Link == w.link {
			continue
		}
		// The link still names the same folder, though the folder is gone
		// for now: its watch retries and follows it when it comes back.
		if !ok && m.sameLink(rel, w.link) {
			continue
		}
		w.cancel()
		delete(m.watchers, rel)
	}
	for rel, d := range desired {
		if _, ok := m.watchers[rel]; ok {
			continue
		}
		ctx, cancel := context.WithCancel(m.ctx)
		m.watchers[rel] = &symlinkWatch{target: d.Target, link: d.Link, cancel: cancel}
		go m.watchAlias(ctx, rel, d.Target)
	}
}

// sameLink reports whether rel is still a symlink whose text is link.
func (m *symlinkWatchManager) sameLink(rel, link string) bool {
	full := filepath.Join(m.root, filepath.FromSlash(rel))
	info, err := os.Lstat(full)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	cur, err := os.Readlink(full)
	return err == nil && cur == link
}

// activeAliases lists the symlinked folders being watched, for the tests.
func (m *symlinkWatchManager) activeAliases() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.watchers))
	for rel := range m.watchers {
		out = append(out, rel)
	}
	return out
}

// watchAlias follows one symlinked folder, rewriting its events through the
// link. It retries while the target is missing, as the link may outlive the
// folder it names, and is stopped when the link goes away.
func (m *symlinkWatchManager) watchAlias(ctx context.Context, rel, target string) {
	wait := 500 * time.Millisecond
	const maxWait = 5 * time.Second
	lost := false
	for ctx.Err() == nil {
		w, err := mygo.WatchFiles(ctx, target, mygo.FileWatchOptions{
			Recursive: true,
			Ignore:    search.Ignored,
		})
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if !waitWatchRetry(ctx, wait) {
				return
			}
			if wait < maxWait {
				wait *= 2
				if wait > maxWait {
					wait = maxWait
				}
			}
			continue
		}
		wait = 500 * time.Millisecond
		if lost {
			lost = false
			m.emit([]mygo.FileEvent{{Op: mygo.FileCreate, Path: rel, IsDir: true}})
			go m.refresh()
		}
		for {
			events, err := w.Next(ctx)
			if err != nil {
				w.Close()
				break
			}
			if len(events) == 0 {
				continue
			}
			mapped := mapAliasEvents(rel, events)
			m.emit(mapped)
			if m.needsRefresh(mapped) {
				go m.refresh()
			}
		}
		w.Close()
		if ctx.Err() != nil {
			return
		}
		lost = true
		if !waitWatchRetry(ctx, wait) {
			return
		}
	}
}

func waitWatchRetry(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// mapAliasEvents rewrites events of the target folder to the path through
// the link.
func mapAliasEvents(alias string, events []mygo.FileEvent) []mygo.FileEvent {
	out := make([]mygo.FileEvent, len(events))
	for i, ev := range events {
		out[i] = ev
		out[i].Path = pathpkg.Join(alias, ev.Path)
		if ev.OldPath != "" {
			out[i].OldPath = pathpkg.Join(alias, ev.OldPath)
		}
	}
	return out
}

// needsRefresh reports whether a batch may have changed which symlinked
// folders exist: a folder or link was created, removed or moved, or a link
// itself changed.
func (m *symlinkWatchManager) needsRefresh(events []mygo.FileEvent) bool {
	for _, ev := range events {
		switch ev.Op {
		case mygo.FileCreate:
			if ev.IsDir || m.isAliasOrParent(ev.Path) || isSymlinkPath(m.root, ev.Path) {
				return true
			}
		case mygo.FileWrite:
			if m.isAliasOrParent(ev.Path) || isSymlinkPath(m.root, ev.Path) {
				return true
			}
		case mygo.FileRemove, mygo.FileRename:
			if ev.IsDir {
				return true
			}
			for _, p := range []string{ev.OldPath, ev.Path} {
				if p != "" && (m.isAliasOrParent(p) || isSymlinkPath(m.root, p)) {
					return true
				}
			}
		}
	}
	return false
}

// isAliasOrParent reports whether p is a watched link itself, or a folder
// holding one.
func (m *symlinkWatchManager) isAliasOrParent(p string) bool {
	if p == "" || p == "." {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for rel := range m.watchers {
		if rel == p || strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	return false
}

// isSymlinkPath reports whether rel under root is a symlink.
func isSymlinkPath(root, rel string) bool {
	if rel == "" || rel == "." {
		return false
	}
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil && info.Mode()&os.ModeSymlink != 0
}
