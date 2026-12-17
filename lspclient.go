package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"github.com/turnon/gt/lsp"
)

// revealTarget is where a definition opens: a position of a file, and the
// encoding its server counts it in.
type revealTarget struct {
	pos lsp.Position
	enc lsp.PositionEncoding
	// length is how many bytes to select from pos, 0 for a caret.
	length int
}

// languageServers runs the language servers of the editor files, one per
// workspace module or Python project: gopls for Go, ty for Python. A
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
	root     string
	language string
	command  string
	args     []string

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
	remote *remoteLSPServer
}

// languageServerCommand is the server of a language, when it is on PATH.
// GT_GOPLS names the gopls to run, and GT_TY the ty.
func languageServerCommand(language string) (string, []string, bool) {
	var command, env string
	var args []string
	switch language {
	case "go":
		command, env = "gopls", "GT_GOPLS"
	case "python":
		command, env, args = "ty", "GT_TY", []string{"server"}
	default:
		return "", nil, false
	}
	if v := os.Getenv(env); v != "" {
		command = v
	}
	if _, err := exec.LookPath(command); err != nil {
		return "", nil, false
	}
	return command, args, true
}

// languageServerHint says what to install when a language has no server.
func languageServerHint(language string) string {
	switch language {
	case "go":
		return "No language server for Go files: install gopls or set GT_GOPLS."
	case "python":
		return "No language server for Python files: install ty or set GT_TY."
	}
	return "No language server for these files."
}

// languageRoot is the root a server serves for a file: its Go module or
// Python project, else its workspace folder.
func languageRoot(f *editorTab, language string) string {
	root := f.Root
	if root == "" {
		root = filepath.Dir(f.Path)
	}
	switch language {
	case "go":
		if module := goModuleRoot(f.Path, root); module != "" {
			return module
		}
	case "python":
		if project := pythonProjectRoot(f.Path, root); project != "" {
			return project
		}
	}
	return root
}

// pythonProjectRoot is the nearest folder above path with a Python project
// file, inside workspace: the root ty checks the project from.
func pythonProjectRoot(path, workspace string) string {
	return markerRoot(path, workspace, []string{"pyproject.toml", "setup.py", "setup.cfg"})
}

// goModuleRoot is the nearest folder with a go.mod above path, inside
// workspace.
func goModuleRoot(path, workspace string) string {
	return markerRoot(path, workspace, []string{"go.mod"})
}

// markerRoot is the nearest folder above path with one of markers, inside
// workspace, or empty when there is none.
func markerRoot(path, workspace string, markers []string) string {
	dir := filepath.Dir(path)
	if workspace != "" {
		if rel, err := filepath.Rel(workspace, dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return ""
		}
	}
	for {
		for _, marker := range markers {
			if info, err := os.Stat(filepath.Join(dir, marker)); err == nil && !info.IsDir() {
				return dir
			}
		}
		if workspace != "" && filepath.Clean(dir) == filepath.Clean(workspace) {
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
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
	if !ok {
		return nil
	}
	command, args, ok := languageServerCommand(language)
	if !ok {
		m.mu.Lock()
		warned := m.warned[language]
		m.warned[language] = true
		m.mu.Unlock()
		if !warned {
			m.app.toast(languageServerHint(language))
		}
		return nil
	}
	root := languageRoot(f, language)
	key := command + "\x00" + root

	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.servers[key]; s != nil {
		return s
	}
	s := &languageServer{
		root:     root,
		language: language,
		command:  command,
		args:     args,
		ready:    make(chan struct{}),
		stop:     make(chan struct{}),
		wake:     make(chan struct{}, 1),
	}
	m.servers[key] = s
	go s.run(m.app)
	return s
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

	res, err := m.app.remote.PrepareLSP(f.Path, f.Root)
	if err != nil || !res.OK {
		if err == nil && res.Hint != "" {
			m.mu.Lock()
			warned := m.warned[res.Hint]
			m.warned[res.Hint] = true
			m.mu.Unlock()
			if !warned {
				m.app.toast(res.Hint)
			}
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
		remote:   newRemoteLSPServer(m.app.remote, res.Session),
	}
	m.servers[res.Session] = s
	m.byPath[f.Path] = s
	m.mu.Unlock()
	return s
}

// run starts the server, then works through the queue until it stops.
func (s *languageServer) run(a *app) {
	client, err := lsp.Start(context.Background(), lsp.Config{
		Command:       s.command,
		Args:          s.args,
		Dir:           s.root,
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
		s.remote.close()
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
		s.remote.enqueue(func(rc *remoteClient, session string) {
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
		s.remote.enqueue(func(rc *remoteClient, session string) {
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
		s.remote.enqueue(func(rc *remoteClient, session string) {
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
		s.remote.enqueue(func(rc *remoteClient, session string) {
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
		s.remote.enqueue(func(rc *remoteClient, session string) {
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
		s.remote.enqueue(func(rc *remoteClient, session string) {
			res, err := rc.LSPDefinition(session, path, offset)
			if err != nil || len(res.Locations) == 0 {
				return
			}
			if res.Self {
				refs, err := rc.LSPReferences(session, path, offset)
				if err == nil {
					m.finishReferences(f, key, refs.Locations, refs.Encoding, gen)
				}
				return
			}
			loc := res.Locations[0]
			target := lsp.URIToPath(loc.URI)
			if target == "" {
				return
			}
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
		enc := c.Encoding()
		if definitionIsSelf(c, path, loc, offset) {
			m.referencesWith(c, f, key, path, offset, enc, gen)
			return
		}
		m.app.post(func() { m.app.revealDefinition(target, loc.Range.Start, enc) })
	})
}

// definitionIsSelf reports whether a definition location is the symbol at
// offset itself, so that going to it would not move.
func definitionIsSelf(c *lsp.Client, path string, loc lsp.Location, offset int) bool {
	if lsp.URIToPath(loc.URI) != path {
		return false
	}
	start, ok := c.Offset(path, loc.Range.Start)
	if !ok {
		return false
	}
	end, ok := c.Offset(path, loc.Range.End)
	if !ok {
		return false
	}
	return start <= offset && offset <= end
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
		s.remote.enqueue(func(rc *remoteClient, session string) {
			refs, err := rc.LSPReferences(session, path, offset)
			if err != nil {
				return
			}
			m.finishReferences(f, key, refs.Locations, refs.Encoding, gen)
		})
		return
	}
	s.enqueue(func(c *lsp.Client) {
		m.referencesWith(c, f, key, path, offset, c.Encoding(), gen)
	})
}

// referencesWith asks a server for references on its queue, reads the
// referenced files off the main thread, and shows them unless a newer
// lookup has since started.
func (m *languageServers) referencesWith(c *lsp.Client, f *editorTab, key editorKey, path string, offset int, enc lsp.PositionEncoding, gen int) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	locs, err := c.References(ctx, path, offset, false)
	if err != nil {
		return
	}
	if len(locs) == 0 {
		m.app.post(func() {
			if gen != m.app.referenceGen {
				return
			}
			m.app.toast("No references found")
		})
		return
	}
	res := buildReferencesWith(f.Root, locs, enc, m.app.backend.ReadReferenceFile)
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

// finishReferences shows a references lookup's result, reading the files it
// names through the app's backend.
func (m *languageServers) finishReferences(f *editorTab, key editorKey, locs []lsp.Location, enc lsp.PositionEncoding, gen int) {
	if len(locs) == 0 {
		m.app.post(func() {
			if gen != m.app.referenceGen {
				return
			}
			m.app.toast("No references found")
		})
		return
	}
	res := buildReferencesWith(f.Root, locs, enc, m.app.backend.ReadReferenceFile)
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
	a.openEditorFile(path)
	for _, f := range a.editors.tabsAt(path) {
		if f.loaded {
			a.revealEditorPosition(f, pos, enc)
			return
		}
	}
	if a.pendingReveal == nil {
		a.pendingReveal = map[string]revealTarget{}
	}
	a.pendingReveal[path] = revealTarget{pos: pos, enc: enc}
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
}

// openEditorSelection opens path in the editor pane the user viewed last,
// selecting length bytes from the line and byte column of a search match.
func (a *app) openEditorSelection(path string, line, col, length int) {
	pos := lsp.Position{Line: line, Character: col}
	a.openEditorFile(path)
	for _, f := range a.editors.tabsAt(path) {
		if f.loaded {
			a.revealEditorSelection(f, pos, lsp.UTF8, length)
			return
		}
	}
	if a.pendingReveal == nil {
		a.pendingReveal = map[string]revealTarget{}
	}
	a.pendingReveal[path] = revealTarget{pos: pos, enc: lsp.UTF8, length: length}
}
