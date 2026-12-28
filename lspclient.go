package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"github.com/turnon/gt/lsp"
	"github.com/turnon/gt/remote"
	"github.com/turnon/gt/shellenv"
	"github.com/turnon/gt/symlinkdir"
)

// revealTarget is where a definition opens: a position of a file, and the
// encoding its server counts it in.
type revealTarget struct {
	pos lsp.Position
	enc lsp.PositionEncoding
	// length is how many bytes to select from pos, 0 for a caret.
	length int
	// selection, when set, is a place in the editor to restore instead of
	// pos and length, as going back in its navigation history does.
	selection *editorLocation
}

// languageServers runs the language servers of the editor files, one per
// workspace module, Python project or Java project: gopls for Go, ty for
// Python, jdtls for Java. A
// server starts when a file it serves opens, and stops with the window.
// Operations go through a server's queue, so a document opens before it
// is asked for completions and changes after it.
type languageServers struct {
	app      *app
	disabled bool

	mu       sync.Mutex
	servers  map[string]*languageServer
	byPath   map[string]*languageServer
	remoteNo map[string]bool
	warned   map[string]bool
}

func newLanguageServers(a *app) *languageServers {
	return &languageServers{
		app:      a,
		servers:  map[string]*languageServer{},
		byPath:   map[string]*languageServer{},
		remoteNo: map[string]bool{},
		warned:   map[string]bool{},
	}
}

// languageServer is one server process, its queue, and the documents the
// operations open with it.
type languageServer struct {
	root      string
	language  string
	workspace string
	shell     string
	command   string
	args      []string

	ready chan struct{}
	stop  chan struct{}
	wake  chan struct{}
	once  sync.Once

	mu     sync.Mutex
	queue  []func(*lsp.Client)
	client *lsp.Client
	err    error

	// remote is the server-side language server's stand-in when the window
	// is remote; nil for a local language server process.
	remote *remote.LSPQueue
}

// serverFor returns the server of a file, starting it on first use, nil
// when no server serves the file.
func (m *languageServers) serverFor(f *editorTab) *languageServer {
	if m == nil || m.disabled || f == nil || f.Truncated.Peek() {
		return nil
	}
	if m.app != nil && m.app.remote != nil {
		return m.remoteServerFor(f)
	}
	language, ok := lsp.LanguageIDForPath(f.Path)
	if !ok || !lsp.SupportsLanguage(language) {
		return nil
	}
	root := lsp.ProjectRoot(f.Path, f.Root, language)
	key := language + "\x00" + root

	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.servers[key]; s != nil {
		return s
	}
	workspace := f.Root
	if workspace == "" {
		workspace = root
	}
	s := &languageServer{
		root:      root,
		language:  language,
		workspace: workspace,
		shell:     m.app.workspaceShell(workspace),
		ready:     make(chan struct{}),
		stop:      make(chan struct{}),
		wake:      make(chan struct{}, 1),
	}
	m.servers[key] = s
	go s.run(m.app, m, key)
	return s
}

// dropServer forgets a server that could not be resolved or started, so a
// later file open asks again.
func (m *languageServers) dropServer(key string, s *languageServer) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.servers[key] == s {
		delete(m.servers, key)
	}
	m.mu.Unlock()
}

// warnOnce shows a warning once per key.
func (m *languageServers) warnOnce(key, msg string) {
	if m == nil || msg == "" {
		return
	}
	m.mu.Lock()
	warned := m.warned[key]
	m.warned[key] = true
	m.mu.Unlock()
	if warned {
		return
	}
	if m.app != nil {
		m.app.post(func() { m.app.toast(msg) })
	} else {
		fmt.Fprintln(os.Stderr, "gt: "+msg)
	}
}

// remoteServerFor finds or makes the client's handle of the remote server
// for a file, asking the server which language server serves it.
func (m *languageServers) remoteServerFor(f *editorTab) *languageServer {
	m.mu.Lock()
	if s := m.byPath[f.Path]; s != nil {
		m.mu.Unlock()
		return s
	}
	if m.remoteNo[f.Path] {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	shell := m.app.workspaceShell(f.Root)
	res, err := m.app.remote.PrepareLSPWithShell(f.Path, f.Root, shell)
	if err != nil || !res.OK {
		if err != nil {
			m.warnOnce("remote-lsp:"+f.Root, err.Error())
		} else if res.Hint != "" {
			m.warnOnce("missing:"+res.Hint, res.Hint)
		}
		m.mu.Lock()
		m.remoteNo[f.Path] = true
		m.mu.Unlock()
		return nil
	}

	m.mu.Lock()
	if s := m.servers[res.Session]; s != nil {
		m.byPath[f.Path] = s
		m.mu.Unlock()
		return s
	}
	s := &languageServer{
		root:     res.Root,
		language: res.Language,
		remote:   remote.NewLSPQueue(m.app.remote, res.Session),
	}
	m.servers[res.Session] = s
	m.byPath[f.Path] = s
	m.mu.Unlock()
	return s
}

// run runs the workspace's shell setup, resolves the language server against
// its environment, starts it, and then works through the queue until it stops.
func (s *languageServer) run(a *app, m *languageServers, key string) {
	env, err := shellenv.Run(s.workspace, s.shell)
	if err != nil {
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		close(s.ready)
		m.dropServer(key, s)
		fmt.Fprintf(os.Stderr, "gt: shell setup for %s: %v\n", s.workspace, err)
		m.warnOnce("shell:"+s.workspace, fmt.Sprintf("Shell setup for %s failed: %v", s.workspace, err))
		return
	}
	if env == nil {
		env, _ = shellenv.Environment(s.workspace)
	}
	env = lsp.ServerEnv(s.language, env)
	command, args, ok := lsp.ServerCommandEnvForRoot(s.language, s.root, env)
	if !ok {
		hint := lsp.ServerHint(s.language)
		s.mu.Lock()
		s.err = errors.New(hint)
		s.mu.Unlock()
		close(s.ready)
		m.dropServer(key, s)
		m.warnOnce("missing:"+s.language, hint)
		return
	}
	s.mu.Lock()
	s.command, s.args = command, args
	s.mu.Unlock()
	client, err := lsp.Start(context.Background(), lsp.Config{
		Command:       command,
		Args:          args,
		Dir:           s.root,
		Env:           env,
		Stderr:        os.Stderr,
		ClientName:    "gt",
		ClientVersion: "0.1.0",
		Timeout:       30 * time.Second,
		OnDiagnostics: func(path string, revision uint64, ds []lsp.Diagnostic) {
			a.applyLanguageDiagnostics(path, revision, ds)
		},
	})
	s.mu.Lock()
	s.client, s.err = client, err
	s.mu.Unlock()
	close(s.ready)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gt: language server for %s: %v\n", s.root, err)
		return
	}
	defer client.Close()
	select {
	case <-s.stop:
		return
	default:
	}
	for {
		select {
		case <-s.stop:
			return
		case <-s.wake:
			for {
				s.mu.Lock()
				if len(s.queue) == 0 {
					s.mu.Unlock()
					break
				}
				op := s.queue[0]
				s.queue = s.queue[1:]
				s.mu.Unlock()
				op(client)
			}
		}
	}
}

// enqueue adds an operation to the server's queue, in order. Operations
// of a server that failed are dropped.
func (s *languageServer) enqueue(op func(*lsp.Client)) {
	if s == nil || op == nil {
		return
	}
	s.mu.Lock()
	if s.err != nil {
		s.mu.Unlock()
		return
	}
	s.queue = append(s.queue, op)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// close stops a server and shuts it down, waiting for a start in progress
// a while.
func (s *languageServer) close() {
	if s.remote != nil {
		s.remote.Close()
		return
	}
	s.once.Do(func() { close(s.stop) })
	select {
	case <-s.ready:
	case <-time.After(5 * time.Second):
	}
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()
	if client != nil {
		client.Close()
	}
}

// closeAll stops every server, together.
func (m *languageServers) closeAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	servers := make([]*languageServer, 0, len(m.servers))
	for _, s := range m.servers {
		servers = append(servers, s)
	}
	m.servers = map[string]*languageServer{}
	m.byPath = map[string]*languageServer{}
	m.remoteNo = map[string]bool{}
	m.mu.Unlock()

	done := make(chan struct{})
	go func() {
		var wg sync.WaitGroup
		for _, s := range servers {
			wg.Add(1)
			go func(s *languageServer) {
				defer wg.Done()
				s.close()
			}(s)
		}
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}

// watchedFile is one file change on disk the workspace watch saw.
type watchedFile struct {
	path string
	kind lsp.FileChangeType
}

// filesChanged tells each language server whose project holds a changed
// file about it. The server keeps an index of the files it was started on,
// and without this it would not know code another program added, changed,
// or removed outside the editor, nor find callers across it.
func (m *languageServers) filesChanged(changes []watchedFile) {
	if m == nil || len(changes) == 0 {
		return
	}
	m.mu.Lock()
	servers := make([]*languageServer, 0, len(m.servers))
	for _, s := range m.servers {
		servers = append(servers, s)
	}
	m.mu.Unlock()
	for _, s := range servers {
		var local []lsp.FileEvent
		var remoteChanges []remote.LSPFileChange
		for _, c := range changes {
			language, ok := lsp.WatchedLanguage(c.path)
			if !ok || language != s.language || !pathWithin(c.path, s.root) {
				continue
			}
			if s.remote != nil {
				remoteChanges = append(remoteChanges, remote.LSPFileChange{Path: c.path, Type: c.kind})
			} else {
				local = append(local, lsp.FileEvent{URI: lsp.PathToURI(c.path), Type: c.kind})
			}
		}
		if len(local) == 0 && len(remoteChanges) == 0 {
			continue
		}
		if s.remote != nil {
			s.remote.Enqueue(func(rc *remote.Client, session string) {
				if err := rc.LSPWatchedFiles(session, remoteChanges); err != nil {
					fmt.Fprintf(os.Stderr, "gt: language server watch: %v\n", err)
				}
			})
			continue
		}
		s.enqueue(func(c *lsp.Client) {
			if err := c.DidChangeWatchedFiles(local); err != nil {
				fmt.Fprintf(os.Stderr, "gt: language server watch: %v\n", err)
			}
		})
	}
}

// pathWithin reports whether path is root or under it.
func pathWithin(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// syncDocument opens a document of the editor with its server, or sends
// its text when it changed. A document not loaded, or a cut-short copy,
// stays with the editor alone.
func (m *languageServers) syncDocument(f *editorTab) {
	if m == nil || f == nil || !f.loaded || f.Truncated.Peek() {
		return
	}
	language, ok := lsp.LanguageIDForPath(f.Path)
	if !ok {
		return
	}
	s := m.serverFor(f)
	if s == nil {
		return
	}
	snapshot := f.State.Buffer.Snapshot()
	text := snapshot.String()
	revision := snapshot.Version()
	path := f.Path
	if s.remote != nil {
		s.remote.Enqueue(func(rc *remote.Client, session string) {
			if err := rc.LSPOpen(session, path, language, text, revision); err != nil {
				fmt.Fprintf(os.Stderr, "gt: language server %s: %v\n", path, err)
			}
		})
		return
	}
	s.enqueue(func(c *lsp.Client) {
		if err := c.Open(path, language, text, revision); err != nil {
			fmt.Fprintf(os.Stderr, "gt: language server %s: %v\n", path, err)
		}
	})
}

// closeDocument closes a document with its server, when no editor shows
// it any more.
func (m *languageServers) closeDocument(f *editorTab) {
	if m == nil || f == nil || !f.loaded || f.Truncated.Peek() {
		return
	}
	s := m.serverFor(f)
	if s == nil {
		return
	}
	path := f.Path
	if s.remote != nil {
		s.remote.Enqueue(func(rc *remote.Client, session string) {
			_ = rc.LSPCloseDocument(session, path)
		})
		return
	}
	s.enqueue(func(c *lsp.Client) { _ = c.CloseDocument(path) })
}

// saveDocument tells a document's server that it was saved.
func (m *languageServers) saveDocument(f *editorTab) {
	if m == nil || f == nil {
		return
	}
	s := m.serverFor(f)
	if s == nil {
		return
	}
	path := f.Path
	text := f.State.Buffer.Snapshot().String()
	if s.remote != nil {
		s.remote.Enqueue(func(rc *remote.Client, session string) {
			_ = rc.LSPSave(session, path, text)
		})
		return
	}
	s.enqueue(func(c *lsp.Client) { _ = c.Save(path, text) })
}

// complete asks for completions at the editor's request, and shows them
// when the server answers for the same text the editor still shows.
func (m *languageServers) complete(f *editorTab, req editor.CompletionRequest) {
	if m == nil || f == nil {
		return
	}
	s := m.serverFor(f)
	if s == nil {
		return
	}
	path := f.Path
	if s.remote != nil {
		s.remote.Enqueue(func(rc *remote.Client, session string) {
			res, err := rc.LSPCompletion(session, path, req.Offset, len(req.Prefix))
			if err != nil || len(res.Items) == 0 {
				return
			}
			start := req.Offset - len(req.Prefix)
			if res.Start >= 0 {
				start = res.Start
			}
			m.showCompletions(f, req, start, res.Items)
		})
		return
	}
	s.enqueue(func(c *lsp.Client) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		items, err := c.Completion(ctx, path, req.Offset)
		if err != nil || len(items) == 0 {
			return
		}
		start := req.Offset - len(req.Prefix)
		if items[0].TextEdit != nil {
			if off, ok := c.Offset(path, items[0].TextEdit.Range.Start); ok {
				start = off
			}
		}
		m.showCompletions(f, req, start, items)
	})
}

// showCompletions turns a server's completion items into the editor's and
// shows them if the text the request was for is still showing.
func (m *languageServers) showCompletions(f *editorTab, req editor.CompletionRequest, start int, items []lsp.CompletionItem) {
	out := make([]editor.Completion, 0, len(items))
	for _, item := range items {
		out = append(out, editorCompletion(item))
	}
	m.app.post(func() {
		if f.State.Buffer.Version() != req.Version {
			return
		}
		f.State.ShowCompletions(start, out)
	})
}

// editorCompletion turns a server completion into the editor's.
func editorCompletion(item lsp.CompletionItem) editor.Completion {
	c := editor.Completion{
		Label:         item.Label,
		Detail:        item.Detail,
		Kind:          completionKind(item.Kind),
		FilterText:    item.FilterText,
		Documentation: item.Documentation.Value,
	}
	if item.LabelDetails != nil && c.Detail == "" {
		c.Detail = item.LabelDetails.Detail
	}
	insert := ""
	if item.TextEdit != nil {
		insert = item.TextEdit.NewText
	}
	if insert == "" {
		insert = item.InsertText
	}
	if insert == "" {
		insert = item.Label
	}
	if item.InsertTextFormat == lsp.InsertTextSnippet {
		if snippet, err := editor.ParseSnippet(insert); err == nil {
			c.Snippet = snippet
			return c
		}
	}
	c.Insert = insert
	return c
}

// completionKind maps a protocol completion kind to the editor's icon.
func completionKind(kind lsp.CompletionItemKind) editor.CompletionKind {
	switch kind {
	case lsp.CompletionMethod:
		return editor.CompletionMethod
	case lsp.CompletionFunction, lsp.CompletionConstructor:
		return editor.CompletionFunction
	case lsp.CompletionField, lsp.CompletionProperty:
		return editor.CompletionField
	case lsp.CompletionVariable, lsp.CompletionValue, lsp.CompletionReference, lsp.CompletionUnit:
		return editor.CompletionVariable
	case lsp.CompletionClass, lsp.CompletionInterface, lsp.CompletionStruct, lsp.CompletionEnum, lsp.CompletionTypeParameter:
		return editor.CompletionType
	case lsp.CompletionModule, lsp.CompletionFile, lsp.CompletionFolder:
		return editor.CompletionModule
	case lsp.CompletionConstant, lsp.CompletionEnumMember:
		return editor.CompletionConstant
	case lsp.CompletionKeyword:
		return editor.CompletionKeyword
	case lsp.CompletionSnippet:
		return editor.CompletionSnippet
	default:
		return editor.CompletionText
	}
}

// hover asks what the text under the editor's pointer or caret is, and
// shows it when the text has not changed.
func (m *languageServers) hover(f *editorTab, req editor.HoverRequest) {
	if m == nil || f == nil {
		return
	}
	s := m.serverFor(f)
	if s == nil {
		return
	}
	path := f.Path
	if s.remote != nil {
		s.remote.Enqueue(func(rc *remote.Client, session string) {
			res, err := rc.LSPHover(session, path, req.Offset)
			if err != nil || res.Text == "" {
				return
			}
			m.app.post(func() {
				if f.State.Buffer.Version() != req.Version {
					return
				}
				f.State.ShowHover(res.Start, res.End, res.Text, nil)
			})
		})
		return
	}
	s.enqueue(func(c *lsp.Client) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		h, err := c.Hover(ctx, path, req.Offset)
		if err != nil || h == nil {
			return
		}
		text := h.Text()
		if text == "" {
			return
		}
		start, end := req.Offset, req.Offset
		if h.Range != nil {
			if off, ok := c.Offset(path, h.Range.Start); ok {
				start = off
			}
			if off, ok := c.Offset(path, h.Range.End); ok {
				end = off
			}
		}
		m.app.post(func() {
			if f.State.Buffer.Version() != req.Version {
				return
			}
			f.State.ShowHover(start, end, text, nil)
		})
	})
}

// definition asks where the symbol at offset is defined, and reveals it.
// On the definition itself, where F12 would stay put, it asks for the
// symbol's references instead, showing its callers.
func (m *languageServers) definition(f *editorTab, key editorKey, offset int) {
	if m == nil || f == nil {
		return
	}
	gen := m.app.beginReference()
	s := m.serverFor(f)
	if s == nil {
		return
	}
	path := f.Path
	if s.remote != nil {
		s.remote.Enqueue(func(rc *remote.Client, session string) {
			res, err := rc.LSPDefinition(session, path, offset)
			if err != nil || len(res.Locations) == 0 {
				return
			}
			if res.Self {
				m.remoteReferencesWith(rc, session, f, key, path, offset, gen)
				return
			}
			loc := res.Locations[0]
			target := lsp.URIToPath(loc.URI)
			if target == "" {
				return
			}
			target = symlinkdir.Alias(f.Root, target)
			m.app.post(func() { m.app.revealDefinition(target, loc.Range.Start, res.Encoding) })
		})
		return
	}
	s.enqueue(func(c *lsp.Client) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		locs, err := c.Definition(ctx, path, offset)
		if err != nil || len(locs) == 0 {
			return
		}
		loc := locs[0]
		target := lsp.URIToPath(loc.URI)
		if target == "" {
			return
		}
		target = symlinkdir.Alias(f.Root, target)
		enc := c.Encoding()
		if lsp.DefinitionIsSelf(c, path, loc, offset) {
			m.referencesWith(c, f, key, path, offset, enc, gen)
			return
		}
		m.app.post(func() { m.app.revealDefinition(target, loc.Range.Start, enc) })
	})
}

// references asks where the symbol at offset is referenced, and shows the
// callers grouped by file in a layer over the editor pane key names.
func (m *languageServers) references(f *editorTab, key editorKey, offset int) {
	if m == nil || f == nil {
		return
	}
	gen := m.app.beginReference()
	s := m.serverFor(f)
	if s == nil {
		return
	}
	path := f.Path
	if s.remote != nil {
		s.remote.Enqueue(func(rc *remote.Client, session string) {
			m.remoteReferencesWith(rc, session, f, key, path, offset, gen)
		})
		return
	}
	s.enqueue(func(c *lsp.Client) {
		m.referencesWith(c, f, key, path, offset, c.Encoding(), gen)
	})
}

// languageHasImplementations reports whether references lookups also ask
// for implementations: Go interfaces and Java types and methods.
func languageHasImplementations(path string) bool {
	language, _ := lsp.LanguageIDForPath(path)
	return language == "go" || language == "java"
}

// remoteReferencesWith asks the server for references and, for Go and Java
// when the server supports them, implementations.
func (m *languageServers) remoteReferencesWith(rc *remote.Client, session string, f *editorTab, key editorKey, path string, offset, gen int) {
	refs, refErr := rc.LSPReferences(session, path, offset)
	enc := refs.Encoding
	var impls []lsp.Location
	showImpl := false
	if languageHasImplementations(path) {
		res, err := rc.LSPImplementations(session, path, offset)
		if err == nil && res.Supported {
			showImpl = true
			impls = res.Locations
			if enc == "" {
				enc = res.Encoding
			}
		}
	}
	if refErr != nil {
		if len(impls) == 0 {
			return
		}
		refs.Locations = nil
	}
	m.showReferenceLookup(f, key, refs.Locations, impls, showImpl, enc, gen)
}

// referencesWith asks a server for references on its queue, and for Go and
// Java implementations beside them, reads the referenced files off the main
// thread, and shows them unless a newer lookup has since started.
func (m *languageServers) referencesWith(c *lsp.Client, f *editorTab, key editorKey, path string, offset int, enc lsp.PositionEncoding, gen int) {
	// jdtls builds its search index on the first cross-file reference query,
	// which can take longer than a minute on a large project.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	locs, err := c.References(ctx, path, offset, false)
	cancel()
	var impls []lsp.Location
	showImpl := false
	if languageHasImplementations(path) && c.Capabilities().HasImplementation() {
		ictx, icancel := context.WithTimeout(context.Background(), 2*time.Minute)
		found, ierr := c.Implementation(ictx, path, offset)
		icancel()
		if ierr == nil {
			showImpl = true
			impls = found
		}
	}
	if err != nil {
		if len(impls) == 0 {
			return
		}
		locs = nil
	}
	m.showReferenceLookup(f, key, locs, impls, showImpl, enc, gen)
}

// finishReferences shows a references lookup's result, reading the files it
// names through the app's backend.
func (m *languageServers) finishReferences(f *editorTab, key editorKey, locs []lsp.Location, enc lsp.PositionEncoding, gen int) {
	m.showReferenceLookup(f, key, locs, nil, false, enc, gen)
}

// showReferenceLookup builds the references section and, when asked, the
// implementations section, and publishes them for the layer.
func (m *languageServers) showReferenceLookup(f *editorTab, key editorKey, refs, impls []lsp.Location, showImpl bool, enc lsp.PositionEncoding, gen int) {
	if len(refs) == 0 && len(impls) == 0 {
		m.app.post(func() {
			if gen != m.app.referenceGen {
				return
			}
			m.app.toast("No references found")
		})
		return
	}
	refs = aliasLocations(f.Root, refs)
	impls = aliasLocations(f.Root, impls)
	var res *referenceResult
	if showImpl {
		res = buildReferencesAndImplementationsWith(f.Root, refs, impls, enc, m.app.backend.ReadReferenceFile)
	} else {
		res = buildReferencesWith(f.Root, refs, enc, m.app.backend.ReadReferenceFile)
	}
	m.app.post(func() {
		if gen != m.app.referenceGen {
			return
		}
		p := m.app.editors.pane(key)
		if p == nil || p.activeTab() != f {
			return
		}
		m.app.showReferences(key, f, res)
	})
}

// aliasLocations rewrites locations a server reported with canonical paths
// to the paths through symlinks under the workspace root, as the tree and
// open editors use.
func aliasLocations(root string, locs []lsp.Location) []lsp.Location {
	out := make([]lsp.Location, len(locs))
	for i, loc := range locs {
		out[i] = loc
		path := lsp.URIToPath(loc.URI)
		if alias := symlinkdir.Alias(root, path); alias != path {
			out[i].URI = lsp.PathToURI(alias)
		}
	}
	return out
}

// applyLanguageDiagnostics shows a server's diagnostics in every editor
// showing the file, at the revision of the text they are of.
func (a *app) applyLanguageDiagnostics(path string, revision uint64, ds []lsp.Diagnostic) {
	a.post(func() {
		out := make([]editor.Diagnostic, len(ds))
		for i, d := range ds {
			out[i] = editor.Diagnostic{
				Start:    d.Start,
				End:      d.End,
				Severity: editorSeverity(d.Severity),
				Message:  d.Message,
				Source:   d.Source,
			}
		}
		for _, f := range a.editors.tabsAt(path) {
			if f.Truncated.Peek() {
				continue
			}
			f.State.SetDiagnostics(revision, out)
			f.State.Refresh()
		}
	})
}

// editorSeverity maps a protocol diagnostic severity to the editor's.
func editorSeverity(severity lsp.DiagnosticSeverity) editor.Severity {
	switch severity {
	case lsp.SeverityWarning:
		return editor.SeverityWarning
	case lsp.SeverityInformation:
		return editor.SeverityInfo
	case lsp.SeverityHint:
		return editor.SeverityHint
	default:
		return editor.SeverityError
	}
}

// revealDefinition opens the file a definition is in, in the editor pane
// the user viewed last, and selects line and character there.
func (a *app) revealDefinition(path string, pos lsp.Position, enc lsp.PositionEncoding) {
	a.revealEditorTarget(path, revealTarget{pos: pos, enc: enc})
}

// revealEditorTarget opens path in the editor pane the user viewed last
// and selects target in it, keeping where the pane was for going back.
func (a *app) revealEditorTarget(path string, target revealTarget) {
	key, ok := a.fileEditorKey()
	if !ok {
		for _, f := range a.editors.tabsAt(path) {
			if f.loaded {
				a.applyRevealTarget(f, target)
				return
			}
		}
		a.setPendingReveal(path, target)
		return
	}
	if !a.revealMatchesCurrent(key, path, target) {
		a.recordEditorNavigation(key)
	}
	f := a.openEditorFileIn(key, path)
	if f != nil && f.loaded {
		a.applyRevealTarget(f, target)
		return
	}
	a.setPendingReveal(path, target)
}

// revealMatchesCurrent reports whether target is already the selection of
// the active file in an editor pane, so a jump to it records no move.
func (a *app) revealMatchesCurrent(key editorKey, path string, target revealTarget) bool {
	p := a.editors.pane(key)
	if p == nil {
		return false
	}
	f := p.activeTab()
	if f == nil || f.Path != path || !f.loaded {
		return false
	}
	b := f.State.Buffer
	sel := f.State.Selection()
	if target.selection != nil {
		return sel.Anchor == b.Offset(target.selection.Anchor) && sel.Head == b.Offset(target.selection.Head)
	}
	text := b.String()
	offset := lsp.OffsetAt(text, target.enc, target.pos)
	end := min(offset+max(target.length, 0), len(text))
	return sel.Anchor == min(offset, len(text)) && sel.Head == end
}

// applyRevealTarget selects target in a loaded editor.
func (a *app) applyRevealTarget(f *editorTab, target revealTarget) {
	if f == nil || !f.loaded {
		return
	}
	if target.selection != nil {
		b := f.State.Buffer
		f.State.Select(b.Offset(target.selection.Anchor), b.Offset(target.selection.Head))
		a.saveOpened()
		return
	}
	a.revealEditorSelection(f, target.pos, target.enc, target.length)
}

// revealEditorPosition selects a protocol position of a loaded editor.
func (a *app) revealEditorPosition(f *editorTab, pos lsp.Position, enc lsp.PositionEncoding) {
	a.revealEditorSelection(f, pos, enc, 0)
}

// revealEditorSelection selects length bytes from a protocol position of a
// loaded editor, or a caret when length is 0.
func (a *app) revealEditorSelection(f *editorTab, pos lsp.Position, enc lsp.PositionEncoding, length int) {
	if f == nil || !f.loaded {
		return
	}
	text := f.State.Buffer.String()
	offset := lsp.OffsetAt(text, enc, pos)
	end := min(offset+max(length, 0), len(text))
	f.State.Select(min(offset, len(text)), end)
	a.saveOpened()
}

// setPendingReveal remembers target for a file still loading.
func (a *app) setPendingReveal(path string, target revealTarget) {
	if a.pendingReveal == nil {
		a.pendingReveal = map[string]revealTarget{}
	}
	a.pendingReveal[path] = target
}

// openEditorSelection opens path in the editor pane the user viewed last,
// selecting length bytes from the line and byte column of a search match.
func (a *app) openEditorSelection(path string, line, col, length int) {
	pos := lsp.Position{Line: line, Character: col}
	a.revealEditorTarget(path, revealTarget{pos: pos, enc: lsp.UTF8, length: length})
}
