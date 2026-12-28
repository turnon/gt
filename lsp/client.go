package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// ErrDocumentNotOpen is what a request about a document the client has
// not opened fails with.
var ErrDocumentNotOpen = errors.New("lsp: document is not open")

// Config starts a language server for one workspace.
type Config struct {
	// Command and Args start the server, which speaks LSP over stdio, as
	// gopls does with no arguments.
	Command string
	Args    []string
	// Dir is the workspace root: the server's working directory, and the
	// root URI it is given. A module root, for gopls.
	Dir     string
	RootURI string
	Env     []string
	// Stderr receives the server's diagnostics, which are not protocol
	// messages. os.Stderr when nil.
	Stderr io.Writer

	// InitializationOptions goes to the server's initialize, as gopls's
	// settings, and Settings answers the workspace/configuration requests
	// it makes, by section.
	InitializationOptions any
	Settings              map[string]any
	ClientName            string
	ClientVersion         string

	// OnDiagnostics sees the diagnostics a server publishes for a
	// document: its path, the revision the document's version had, and
	// the diagnostics with Start and End in bytes of that text.
	OnDiagnostics func(path string, revision uint64, diagnostics []Diagnostic)
	// Logf sees the server's log and show-message notifications, which
	// are not errors: a server may log its progress there.
	Logf func(format string, args ...any)

	// Timeout bounds initialize. 30 seconds when zero.
	Timeout time.Duration
}

// Client is one language server process and the documents open with it.
type Client struct {
	conn *Conn

	root    string
	rootURI string
	info    *ServerInfo
	caps    ServerCapabilities
	enc     PositionEncoding

	cfg Config

	docMu       sync.Mutex
	docs        map[string]*Document
	docAliases  map[string]*Document
	diagnostics map[string][]Diagnostic
}

// Start starts a language server, initializes it on cfg.Dir, and connects
// the client's handlers to it.
func Start(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Command == "" {
		return nil, errors.New("lsp: no server command")
	}
	if cfg.Dir == "" {
		dir, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("lsp: working directory: %w", err)
		}
		cfg.Dir = dir
	}
	if abs, err := filepath.Abs(cfg.Dir); err == nil {
		cfg.Dir = abs
	}
	if cfg.RootURI == "" {
		cfg.RootURI = PathToURI(cfg.Dir)
	}
	if cfg.Stderr == nil {
		cfg.Stderr = os.Stderr
	}
	if cfg.ClientName == "" {
		cfg.ClientName = "gt"
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	conn, err := startProcess(ProcessConfig{
		Command: cfg.Command,
		Args:    cfg.Args,
		Dir:     cfg.Dir,
		Env:     cfg.Env,
		Stderr:  cfg.Stderr,
	})
	if err != nil {
		return nil, err
	}
	c := &Client{
		conn:        conn,
		root:        cfg.Dir,
		rootURI:     cfg.RootURI,
		enc:         UTF16,
		cfg:         cfg,
		docs:        map[string]*Document{},
		docAliases:  map[string]*Document{},
		diagnostics: map[string][]Diagnostic{},
	}
	c.installHandlers()

	initCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var result InitializeResult
	if err := c.conn.Request(initCtx, "initialize", c.initializeParams(), &result); err != nil {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = conn.Close(closeCtx)
		closeCancel()
		return nil, fmt.Errorf("lsp: initialize: %w", err)
	}
	c.caps = result.Capabilities
	c.info = result.ServerInfo
	c.enc = normalizeEncoding(result.Capabilities.PositionEncoding)
	if err := c.conn.Notify("initialized", struct{}{}); err != nil {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = conn.Close(closeCtx)
		closeCancel()
		return nil, fmt.Errorf("lsp: initialized: %w", err)
	}
	return c, nil
}

// Capabilities are what the server says it can do.
func (c *Client) Capabilities() ServerCapabilities { return c.caps }

// ServerInfo names the server.
func (c *Client) ServerInfo() *ServerInfo { return c.info }

// Encoding is the unit the server counts positions in.
func (c *Client) Encoding() PositionEncoding { return c.enc }

// Root is the workspace root the server serves.
func (c *Client) Root() string { return c.root }

// Request sends a protocol request, for methods this package does not
// wrap.
func (c *Client) Request(ctx context.Context, method string, params, result any) error {
	return c.conn.Request(ctx, method, params, result)
}

// Notify sends a protocol notification, for methods this package does
// not wrap.
func (c *Client) Notify(method string, params any) error {
	return c.conn.Notify(method, params)
}

func (c *Client) initializeParams() InitializeParams {
	rootName := filepath.Base(c.root)
	if rootName == "" || rootName == string(filepath.Separator) {
		rootName = c.root
	}
	return InitializeParams{
		ProcessID:             os.Getpid(),
		ClientInfo:            &ClientInfo{Name: c.cfg.ClientName, Version: c.cfg.ClientVersion},
		RootPath:              c.root,
		RootURI:               c.rootURI,
		InitializationOptions: c.cfg.InitializationOptions,
		Capabilities: ClientCapabilities{
			Workspace: &WorkspaceClientCapabilities{
				ApplyEdit:        false,
				Configuration:    true,
				WorkspaceFolders: true,
				DidChangeWatchedFiles: &struct {
					DynamicRegistration bool `json:"dynamicRegistration,omitempty"`
				}{DynamicRegistration: true},
			},
			TextDocument: &TextDocumentClientCapabilities{
				Synchronization: &SynchronizationClientCapabilities{
					DidSave: true,
				},
				PublishDiagnostics: &PublishDiagnosticsClientCapabilities{
					VersionSupport: true,
				},
				Completion: &CompletionClientCapabilities{
					ContextSupport: true,
					CompletionItem: &CompletionItemClientCapabilities{
						SnippetSupport:      true,
						DocumentationFormat: []string{"markdown", "plaintext"},
					},
				},
				Hover: &HoverClientCapabilities{
					ContentFormat: []string{"markdown", "plaintext"},
				},
				Definition: &DefinitionClientCapabilities{
					LinkSupport: true,
				},
			},
			General: &GeneralClientCapabilities{
				PositionEncodings: []PositionEncoding{UTF8, UTF16, UTF32},
			},
			Window: &WindowClientCapabilities{},
		},
		Trace:            "off",
		WorkspaceFolders: []WorkspaceFolder{{URI: c.rootURI, Name: rootName}},
	}
}

func (c *Client) installHandlers() {
	c.conn.SetNotificationHandler("textDocument/publishDiagnostics", c.publishDiagnostics)
	c.conn.SetNotificationHandler("window/logMessage", c.logMessage)
	c.conn.SetNotificationHandler("window/showMessage", c.showMessage)
	c.conn.SetNotificationHandler("$/progress", nil)

	c.conn.SetRequestHandler("client/registerCapability", func(json.RawMessage) (any, error) { return nil, nil })
	c.conn.SetRequestHandler("client/unregisterCapability", func(json.RawMessage) (any, error) { return nil, nil })
	c.conn.SetRequestHandler("window/workDoneProgress/create", func(json.RawMessage) (any, error) { return nil, nil })
	c.conn.SetRequestHandler("workspace/workspaceFolders", func(json.RawMessage) (any, error) {
		name := filepath.Base(c.root)
		return []WorkspaceFolder{{URI: c.rootURI, Name: name}}, nil
	})
	c.conn.SetRequestHandler("workspace/configuration", func(raw json.RawMessage) (any, error) {
		var params ConfigurationParams
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, err
		}
		out := make([]any, len(params.Items))
		for i, item := range params.Items {
			if c.cfg.Settings != nil {
				out[i] = c.cfg.Settings[item.Section]
			}
		}
		return out, nil
	})
	c.conn.SetRequestHandler("workspace/applyEdit", func(json.RawMessage) (any, error) {
		return ApplyWorkspaceEditResponse{Applied: false, FailureReason: "gt does not apply server edits"}, nil
	})
	c.conn.SetRequestHandler("window/showMessageRequest", func(json.RawMessage) (any, error) { return nil, nil })
	c.conn.SetRequestHandler("window/showDocument", func(json.RawMessage) (any, error) {
		return ShowDocumentResult{Success: false}, nil
	})
}

func (c *Client) logf(format string, args ...any) {
	if c.cfg.Logf != nil {
		c.cfg.Logf(format, args...)
	}
}

func (c *Client) logMessage(raw json.RawMessage) {
	var m struct {
		Type    int    `json:"type"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &m); err == nil && m.Message != "" {
		c.logf("lsp: %s", m.Message)
	}
}

func (c *Client) showMessage(raw json.RawMessage) {
	c.logMessage(raw)
}

// Open opens a document, or synchronizes it when it is already open. The
// revision is the caller's version of the text, which diagnostics of a
// document version carry back.
func (c *Client) Open(path, languageID, text string, revision uint64) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	c.docMu.Lock()
	defer c.docMu.Unlock()
	if doc := c.docs[path]; doc != nil {
		return c.syncLocked(doc, text, revision)
	}
	doc := newDocument(path, PathToURI(path), languageID, text, revision, c.enc)
	c.docs[path] = doc
	c.aliasDocumentLocked(doc)
	params := DidOpenTextDocumentParams{TextDocument: TextDocumentItem{
		URI:        doc.URI,
		LanguageID: languageID,
		Version:    doc.Version,
		Text:       text,
	}}
	if err := c.conn.Notify("textDocument/didOpen", params); err != nil {
		delete(c.docs, path)
		c.removeDocumentAliasLocked(doc)
		return err
	}
	return nil
}

// Sync sends the new text of an open document, incrementally or whole as
// the server asked, and records the revision it is of.
func (c *Client) Sync(path, text string, revision uint64) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	c.docMu.Lock()
	defer c.docMu.Unlock()
	doc := c.docs[path]
	if doc == nil {
		return ErrDocumentNotOpen
	}
	return c.syncLocked(doc, text, revision)
}

func (c *Client) syncLocked(doc *Document, text string, revision uint64) error {
	oldText := doc.Text()
	start, end, changed := doc.update(text, revision)
	if !changed {
		return nil
	}
	kind := c.caps.TextDocumentSync.Change
	if !c.caps.TextDocumentSync.Supported {
		return nil
	}
	if kind == SyncNone {
		return nil
	}
	params := DidChangeTextDocumentParams{
		TextDocument: VersionedTextDocumentIdentifier{URI: doc.URI, Version: doc.Version},
	}
	if kind == SyncIncremental {
		oldStart := PositionAt(oldText, c.enc, start)
		oldEnd := PositionAt(oldText, c.enc, end)
		params.ContentChanges = []TextDocumentContentChangeEvent{{
			Range:       &Range{Start: oldStart, End: oldEnd},
			RangeLength: end - start,
			Text:        text[start : len(text)-(len(oldText)-end)],
		}}
	} else {
		params.ContentChanges = []TextDocumentContentChangeEvent{{Text: text}}
	}
	return c.conn.Notify("textDocument/didChange", params)
}

// Save tells the server a document was saved, with its text when the
// server asked for it.
func (c *Client) Save(path, text string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	c.docMu.Lock()
	defer c.docMu.Unlock()
	doc := c.docs[path]
	if doc == nil {
		return nil
	}
	params := DidSaveTextDocumentParams{TextDocument: TextDocumentIdentifier{URI: doc.URI}}
	if save := c.caps.TextDocumentSync.Save; save != nil && save.IncludeText {
		params.Text = text
	}
	return c.conn.Notify("textDocument/didSave", params)
}

// CloseDocument closes a document, forgetting its diagnostics. Closing
// one that is not open does nothing.
func (c *Client) CloseDocument(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	c.docMu.Lock()
	defer c.docMu.Unlock()
	doc := c.docs[path]
	if doc == nil {
		return nil
	}
	delete(c.docs, path)
	c.removeDocumentAliasLocked(doc)
	delete(c.diagnostics, path)
	return c.conn.Notify("textDocument/didClose", DidCloseTextDocumentParams{
		TextDocument: TextDocumentIdentifier{URI: doc.URI},
	})
}

// Document returns an open document.
func (c *Client) Document(path string) (*Document, bool) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, false
	}
	c.docMu.Lock()
	defer c.docMu.Unlock()
	doc := c.docs[path]
	return doc, doc != nil
}

// Offset is the byte offset in an open document of a protocol position.
func (c *Client) Offset(path string, pos Position) (int, bool) {
	doc, ok := c.Document(path)
	if !ok {
		return 0, false
	}
	return doc.Offset(pos), true
}

// Diagnostics are the last diagnostics a server published for a document.
func (c *Client) Diagnostics(path string) ([]Diagnostic, bool) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, false
	}
	c.docMu.Lock()
	defer c.docMu.Unlock()
	ds, ok := c.diagnostics[path]
	if !ok {
		return nil, false
	}
	return append([]Diagnostic(nil), ds...), true
}

// aliasDocumentLocked records a document under its symlink-resolved path,
// since servers such as jdtls publish diagnostics with the canonical URI.
func (c *Client) aliasDocumentLocked(doc *Document) {
	if canonical := canonicalPath(doc.Path); canonical != doc.Path {
		c.docAliases[canonical] = doc
	}
}

func (c *Client) removeDocumentAliasLocked(doc *Document) {
	for alias, d := range c.docAliases {
		if d == doc {
			delete(c.docAliases, alias)
		}
	}
}

// canonicalPath resolves the symlinks of path when it exists, else returns
// the clean absolute path.
func canonicalPath(path string) string {
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

func (c *Client) publishDiagnostics(raw json.RawMessage) {
	var params PublishDiagnosticsParams
	if err := json.Unmarshal(raw, &params); err != nil {
		c.logf("lsp: decode diagnostics: %v", err)
		return
	}
	path := URIToPath(params.URI)
	c.docMu.Lock()
	doc := c.docs[path]
	if doc == nil {
		doc = c.docAliases[canonicalPath(path)]
		if doc != nil {
			path = doc.Path
		}
	}
	if doc == nil {
		c.docMu.Unlock()
		return
	}
	revision := doc.revisionFor(params.Version)
	ds := make([]Diagnostic, len(params.Diagnostics))
	for i, d := range params.Diagnostics {
		d.Start = doc.Offset(d.Range.Start)
		d.End = doc.Offset(d.Range.End)
		if d.End < d.Start {
			d.End = d.Start
		}
		ds[i] = d
	}
	c.diagnostics[path] = ds
	cb := c.cfg.OnDiagnostics
	c.docMu.Unlock()
	if cb != nil {
		cb(path, revision, ds)
	}
}

// Completion are the completions at a byte offset of an open document.
func (c *Client) Completion(ctx context.Context, path string, offset int) ([]CompletionItem, error) {
	doc, ok := c.Document(path)
	if !ok {
		return nil, ErrDocumentNotOpen
	}
	params := CompletionParams{
		TextDocument: TextDocumentIdentifier{URI: doc.URI},
		Position:     doc.Position(offset),
		Context:      &CompletionContext{TriggerKind: 1},
	}
	var raw json.RawMessage
	if err := c.conn.Request(ctx, "textDocument/completion", params, &raw); err != nil {
		return nil, err
	}
	return decodeCompletionResult(raw)
}

// Hover is what the server says about the text at a byte offset of an
// open document.
func (c *Client) Hover(ctx context.Context, path string, offset int) (*Hover, error) {
	doc, ok := c.Document(path)
	if !ok {
		return nil, ErrDocumentNotOpen
	}
	params := HoverParams{
		TextDocument: TextDocumentIdentifier{URI: doc.URI},
		Position:     doc.Position(offset),
	}
	var raw json.RawMessage
	if err := c.conn.Request(ctx, "textDocument/hover", params, &raw); err != nil {
		return nil, err
	}
	raw = trimJSON(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var h Hover
	if err := json.Unmarshal(raw, &h); err != nil {
		return nil, err
	}
	return &h, nil
}

// Definition are the locations the symbol at a byte offset of an open
// document is defined at.
func (c *Client) Definition(ctx context.Context, path string, offset int) ([]Location, error) {
	doc, ok := c.Document(path)
	if !ok {
		return nil, ErrDocumentNotOpen
	}
	params := DefinitionParams{
		TextDocument: TextDocumentIdentifier{URI: doc.URI},
		Position:     doc.Position(offset),
	}
	var raw json.RawMessage
	if err := c.conn.Request(ctx, "textDocument/definition", params, &raw); err != nil {
		return nil, err
	}
	return decodeLocations(raw)
}

// References are the locations the symbol at a byte offset of an open
// document is referenced at. The declaration is left out unless
// includeDeclaration is set.
//
// A server can answer from a stale search index, as jdtls does after files
// changed while it was not running. When a returned location's range does
// not spell the symbol under the cursor in the current file, the client
// reports those files as changed to the server and asks again, so the caller
// sees the current positions instead of the old index's. Java references in
// comments and string literals are left out: jdtls reports Javadoc links as
// references, but they are not call sites.
func (c *Client) References(ctx context.Context, path string, offset int, includeDeclaration bool) ([]Location, error) {
	locs, err := c.references(ctx, path, offset, includeDeclaration)
	if err != nil {
		return nil, err
	}
	for _, delay := range []time.Duration{100 * time.Millisecond, 500 * time.Millisecond} {
		stale := c.staleReferenceFiles(path, offset, locs)
		if len(stale) == 0 {
			return c.filterReferenceLocations(path, locs), nil
		}
		if err := c.DidChangeWatchedFiles(stale); err != nil {
			return c.filterReferenceLocations(path, locs), nil
		}
		if !waitContext(ctx, delay) {
			return c.filterReferenceLocations(path, locs), nil
		}
		next, err := c.references(ctx, path, offset, includeDeclaration)
		if err != nil {
			return c.filterReferenceLocations(path, locs), nil
		}
		locs = next
	}
	return c.filterReferenceLocations(path, locs), nil
}

func (c *Client) references(ctx context.Context, path string, offset int, includeDeclaration bool) ([]Location, error) {
	doc, ok := c.Document(path)
	if !ok {
		return nil, ErrDocumentNotOpen
	}
	params := ReferenceParams{
		TextDocument: TextDocumentIdentifier{URI: doc.URI},
		Position:     doc.Position(offset),
		Context:      ReferenceContext{IncludeDeclaration: includeDeclaration},
	}
	var raw json.RawMessage
	if err := c.conn.Request(ctx, "textDocument/references", params, &raw); err != nil {
		return nil, err
	}
	return decodeLocations(raw)
}

// filterReferenceLocations drops Java references whose position is inside a
// comment or string literal, such as a Javadoc {@link} to the symbol.
func (c *Client) filterReferenceLocations(path string, locs []Location) []Location {
	if len(locs) == 0 {
		return locs
	}
	doc, ok := c.Document(path)
	if !ok || doc.LanguageID != "java" {
		return locs
	}
	kept := make([]Location, 0, len(locs))
	texts := map[string]string{}
	missing := map[string]bool{}
	for _, loc := range locs {
		file := URIToPath(loc.URI)
		text, ok := texts[file]
		if !ok && !missing[file] {
			text, ok = c.referenceFileText(file)
			if ok {
				texts[file] = text
			} else {
				missing[file] = true
			}
		}
		if !ok || file == "" {
			kept = append(kept, loc)
			continue
		}
		off := OffsetAt(text, c.enc, loc.Range.Start)
		if off >= 0 && off <= len(text) && javaInCommentOrString(text, off) {
			continue
		}
		kept = append(kept, loc)
	}
	return kept
}

// staleReferenceFiles lists the file changes to send when locations do not
// match the current file text, or nil when they all look current. A location
// whose file is gone counts as stale too: the symbol may have moved to
// another file in a refactor, and the server needs the old file deleted from
// its index before it can answer from the new one.
func (c *Client) staleReferenceFiles(path string, offset int, locs []Location) []FileEvent {
	doc, ok := c.Document(path)
	if !ok {
		return nil
	}
	symbol := identifierAt(doc.Text(), offset)
	if symbol == "" {
		return nil
	}
	seen := map[string]bool{}
	var stale []FileEvent
	for _, loc := range locs {
		uri := loc.URI
		file, ok := filePathForLocation(uri)
		if !ok || seen[file] {
			continue
		}
		text, ok := c.referenceFileText(file)
		if !ok {
			if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
				seen[file] = true
				stale = append(stale, FileEvent{URI: uri, Type: FileDeleted})
			}
			continue
		}
		if locationMatchesSymbol(text, c.enc, loc, symbol) {
			continue
		}
		seen[file] = true
		stale = append(stale, FileEvent{URI: uri, Type: FileChanged})
	}
	return stale
}

// filePathForLocation is the local path of a file URI, false for other
// schemes such as jdt's own archive URIs.
func filePathForLocation(uri string) (string, bool) {
	if !strings.HasPrefix(uri, "file:") {
		return "", false
	}
	path := URIToPath(uri)
	return path, path != ""
}

// locationMatchesSymbol reports whether loc's range in text spells symbol.
// The range must be inside the file, so an old line past the current text is
// stale, and the range itself (not just the line) must be the symbol.
func locationMatchesSymbol(text string, enc PositionEncoding, loc Location, symbol string) bool {
	if loc.Range.Start.Line < 0 || loc.Range.End.Line < 0 || loc.Range.End.Line < loc.Range.Start.Line {
		return false
	}
	if loc.Range.Start.Line >= strings.Count(text, "\n")+1 || loc.Range.End.Line >= strings.Count(text, "\n")+1 {
		return false
	}
	start := OffsetAt(text, enc, loc.Range.Start)
	end := OffsetAt(text, enc, loc.Range.End)
	if start < 0 || end < start || end > len(text) {
		return false
	}
	if end > start {
		return strings.TrimSpace(text[start:end]) == symbol
	}
	return identifierAt(text, start) == symbol
}

// javaInCommentOrString reports whether offset of Java source is inside a
// comment, string, text block or character literal.
func javaInCommentOrString(text string, offset int) bool {
	if offset < 0 {
		offset = 0
	}
	if offset > len(text) {
		offset = len(text)
	}
	for i := 0; i < len(text); {
		if i > offset {
			return false
		}
		c := text[i]
		if c == '/' && i+1 < len(text) && text[i+1] == '/' {
			start := i
			i += 2
			for i < len(text) && text[i] != '\n' {
				i++
			}
			if offset >= start && offset < i {
				return true
			}
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '*' {
			start := i
			i += 2
			for i+1 < len(text) && !(text[i] == '*' && text[i+1] == '/') {
				i++
			}
			if i+1 < len(text) {
				i += 2
			} else {
				i = len(text)
			}
			if offset >= start && offset < i {
				return true
			}
			continue
		}
		if c == '"' {
			start := i
			if i+2 < len(text) && text[i+1] == '"' && text[i+2] == '"' {
				i += 3
				for i < len(text) {
					if text[i] == '\\' {
						i += 2
						continue
					}
					if i+2 < len(text) && text[i] == '"' && text[i+1] == '"' && text[i+2] == '"' {
						i += 3
						break
					}
					i++
				}
			} else {
				i++
				for i < len(text) {
					if text[i] == '\\' {
						i += 2
						continue
					}
					if text[i] == '"' {
						i++
						break
					}
					if text[i] == '\n' {
						break
					}
					i++
				}
			}
			if offset >= start && offset < i {
				return true
			}
			continue
		}
		if c == '\'' {
			start := i
			i++
			for i < len(text) {
				if text[i] == '\\' {
					i += 2
					continue
				}
				if text[i] == '\'' {
					i++
					break
				}
				if text[i] == '\n' {
					break
				}
				i++
			}
			if offset >= start && offset < i {
				return true
			}
			continue
		}
		i++
	}
	return false
}

// referenceFileText reads a referenced file, preferring the text of an open
// document, as a server's locations can name a canonical path through which
// the same document is open.
func (c *Client) referenceFileText(path string) (string, bool) {
	c.docMu.Lock()
	doc := c.docs[path]
	if doc == nil {
		doc = c.docAliases[canonicalPath(path)]
	}
	if doc == nil {
		doc = c.docs[canonicalPath(path)]
	}
	c.docMu.Unlock()
	if doc != nil {
		return doc.Text(), true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(data), true
}

// identifierAt is the identifier the cursor byte offset touches: the run of
// letters, digits, underscores and dollars ending, covering or starting at
// offset. It is empty on other text.
func identifierAt(text string, offset int) string {
	if offset < 0 {
		offset = 0
	}
	if offset > len(text) {
		offset = len(text)
	}
	start := offset
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:start])
		if !isIdentifierRune(r) {
			break
		}
		start -= size
	}
	end := offset
	for end < len(text) {
		r, size := utf8.DecodeRuneInString(text[end:])
		if !isIdentifierRune(r) {
			break
		}
		end += size
	}
	return text[start:end]
}

func isIdentifierRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}

func waitContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// Implementation are the locations the symbol at a byte offset of an open
// document is implemented at.
func (c *Client) Implementation(ctx context.Context, path string, offset int) ([]Location, error) {
	doc, ok := c.Document(path)
	if !ok {
		return nil, ErrDocumentNotOpen
	}
	params := ImplementationParams{
		TextDocument: TextDocumentIdentifier{URI: doc.URI},
		Position:     doc.Position(offset),
	}
	var raw json.RawMessage
	if err := c.conn.Request(ctx, "textDocument/implementation", params, &raw); err != nil {
		return nil, err
	}
	return decodeLocations(raw)
}

// DidChangeWatchedFiles tells the server which files changed on disk, as
// the workspace watcher saw them, for files not open with the client.
func (c *Client) DidChangeWatchedFiles(changes []FileEvent) error {
	if len(changes) == 0 {
		return nil
	}
	return c.conn.Notify("workspace/didChangeWatchedFiles", DidChangeWatchedFilesParams{Changes: changes})
}

// DocumentSymbols asks for a document's symbols, for a client's own
// outline.
func (c *Client) DocumentSymbols(ctx context.Context, path string) (json.RawMessage, error) {
	doc, ok := c.Document(path)
	if !ok {
		return nil, ErrDocumentNotOpen
	}
	var raw json.RawMessage
	err := c.conn.Request(ctx, "textDocument/documentSymbol", struct {
		TextDocument TextDocumentIdentifier `json:"textDocument"`
	}{TextDocumentIdentifier{URI: doc.URI}}, &raw)
	return raw, err
}

// Format asks the server to format an open document into text edits.
func (c *Client) Format(ctx context.Context, path string, tabSize int, insertSpaces bool) ([]TextEdit, error) {
	doc, ok := c.Document(path)
	if !ok {
		return nil, ErrDocumentNotOpen
	}
	params := DocumentFormattingParams{
		TextDocument: TextDocumentIdentifier{URI: doc.URI},
		Options:      FormattingOptions{TabSize: tabSize, InsertSpaces: insertSpaces},
	}
	var edits []TextEdit
	if err := c.conn.Request(ctx, "textDocument/formatting", params, &edits); err != nil {
		return nil, err
	}
	return edits, nil
}

// Shutdown asks the server to shut down, sends exit, and waits for the
// process, killing it as ctx ends.
func (c *Client) Shutdown(ctx context.Context) error {
	return c.conn.Close(ctx)
}

// Close shuts the client down with a five-second bound.
func (c *Client) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = c.Shutdown(ctx)
}

// LanguageIDForPath is the language ID of a file's extension for the
// servers gt starts, when it has one.
func LanguageIDForPath(path string) (string, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go", true
	case ".py", ".pyi":
		return "python", true
	case ".java":
		return "java", true
	}
	return "", false
}
