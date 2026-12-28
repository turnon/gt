package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPositionConversions(t *testing.T) {
	text := "aé中😀\nnext\n"
	tests := []struct {
		enc PositionEncoding
		off int
		pos Position
	}{
		{UTF8, 0, Position{0, 0}},
		{UTF8, 1, Position{0, 1}},
		{UTF8, 3, Position{0, 3}},   // é is 2 bytes
		{UTF8, 6, Position{0, 6}},   // 中 is 3 bytes
		{UTF8, 10, Position{0, 10}}, // 😀 is 4 bytes
		{UTF16, 0, Position{0, 0}},
		{UTF16, 3, Position{0, 2}},  // after é
		{UTF16, 6, Position{0, 3}},  // after 中
		{UTF16, 10, Position{0, 5}}, // 😀 is a surrogate pair
		{UTF32, 3, Position{0, 2}},
		{UTF32, 6, Position{0, 3}},
		{UTF32, 10, Position{0, 4}},
	}
	for _, tt := range tests {
		if got := PositionAt(text, tt.enc, tt.off); got != tt.pos {
			t.Errorf("PositionAt(%s, %d) = %+v, want %+v", tt.enc, tt.off, got, tt.pos)
		}
		if got := OffsetAt(text, tt.enc, tt.pos); got != tt.off {
			t.Errorf("OffsetAt(%s, %+v) = %d, want %d", tt.enc, tt.pos, got, tt.off)
		}
	}

	if got := PositionAt(text, UTF16, len("aé中😀\n")); got != (Position{1, 0}) {
		t.Errorf("second line starts at %+v", got)
	}
	if got := OffsetAt(text, UTF16, Position{1, 2}); got != len("aé中😀\nne") {
		t.Errorf("second line offset = %d", got)
	}
	if got := OffsetAt(text, UTF16, Position{99, 0}); got != len(text) {
		t.Errorf("past the last line = %d", got)
	}
}

func TestChangedRange(t *testing.T) {
	tests := []struct {
		old, new   string
		start, end int
	}{
		{"abc", "abc", 3, 3},
		{"abc", "abXc", 2, 2},
		{"abXc", "abc", 2, 3},
		{"hello", "world", 0, 5},
		{"aé", "aè", 1, 3},
		{"😀x", "😁x", 0, 4},
		{"", "abc", 0, 0},
		{"abc", "", 0, 3},
	}
	for _, tt := range tests {
		start, end := changedRange(tt.old, tt.new)
		if start != tt.start || end != tt.end {
			t.Errorf("changedRange(%q, %q) = %d, %d, want %d, %d", tt.old, tt.new, start, end, tt.start, tt.end)
		}
	}
}

func TestDocumentUpdates(t *testing.T) {
	d := newDocument("/tmp/a.go", "file:///tmp/a.go", "go", "one\ntwo\n", 10, UTF16)
	if d.Version != 1 || d.Revision != 10 || d.Text() != "one\ntwo\n" {
		t.Fatalf("document = %+v", d)
	}
	start, end, changed := d.update("one\nTWO\n", 11)
	if !changed || start != 4 || end != 7 {
		t.Fatalf("update = %d, %d, %v", start, end, changed)
	}
	if d.Version != 2 || d.Revision != 11 {
		t.Fatalf("version = %d, revision = %d", d.Version, d.Revision)
	}
	if got := d.revisionFor(1); got != 10 {
		t.Errorf("revision of version 1 = %d, want 10", got)
	}
	if got := d.revisionFor(2); got != 11 {
		t.Errorf("revision of version 2 = %d, want 11", got)
	}
	if got := d.revisionFor(0); got != 11 {
		t.Errorf("revision of no version = %d, want 11", got)
	}
	if _, _, changed := d.update("one\nTWO\n", 12); changed {
		t.Error("the same text changed")
	}
	if d.Revision != 12 {
		t.Errorf("revision after the same text = %d, want 12", d.Revision)
	}
}

func TestURIRoundTrip(t *testing.T) {
	path := t.TempDir() + "/a file.go"
	uri := PathToURI(path)
	if !strings.HasPrefix(uri, "file://") {
		t.Fatalf("uri = %s", uri)
	}
	if got := URIToPath(uri); got != path {
		t.Fatalf("URIToPath(PathToURI(%q)) = %q", path, got)
	}
}

// TestLSPHelperProcess is the fake language server: the client tests start
// the test binary again with the environment set, and it serves the
// protocol on stdio.
func TestLSPHelperProcess(t *testing.T) {
	if os.Getenv("GT_LSP_HELPER") != "1" {
		return
	}
	serveFake()
	os.Exit(0)
}

func serveFake() {
	r := bufio.NewReader(os.Stdin)
	docs := map[string]string{}
	staleReferences := os.Getenv("GT_LSP_STALE_REFERENCES") == "1"
	referencesRefreshed := false
	for {
		body, err := readMessage(r)
		if err != nil {
			return
		}
		var m rpcMessage
		if err := json.Unmarshal(body, &m); err != nil {
			return
		}
		hasID := len(m.ID) > 0 && string(m.ID) != "null"
		switch m.Method {
		case "initialize":
			fakeReply(m.ID, map[string]any{
				"capabilities": map[string]any{
					"positionEncoding": "utf-16",
					"textDocumentSync": map[string]any{
						"openClose": true,
						"change":    2,
						"save":      map[string]any{"includeText": true},
					},
					"completionProvider":     map[string]any{"triggerCharacters": []string{"."}},
					"hoverProvider":          true,
					"definitionProvider":     true,
					"implementationProvider": true,
					"referencesProvider":     true,
				},
				"serverInfo": map[string]any{"name": "fake", "version": "1"},
			})
		case "shutdown":
			fakeReply(m.ID, nil)
		case "exit":
			return
		case "textDocument/didOpen":
			var p DidOpenTextDocumentParams
			_ = json.Unmarshal(m.Params, &p)
			docs[p.TextDocument.URI] = p.TextDocument.Text
			fakeDiagnostics(p.TextDocument.URI, p.TextDocument.Version, p.TextDocument.Text)
		case "textDocument/didChange":
			var p DidChangeTextDocumentParams
			_ = json.Unmarshal(m.Params, &p)
			text := docs[p.TextDocument.URI]
			if len(p.ContentChanges) > 0 {
				text = applyFakeChange(text, p.ContentChanges)
			}
			docs[p.TextDocument.URI] = text
			fakeDiagnostics(p.TextDocument.URI, p.TextDocument.Version, text)
		case "textDocument/didClose":
			var p DidCloseTextDocumentParams
			_ = json.Unmarshal(m.Params, &p)
			delete(docs, p.TextDocument.URI)
		case "workspace/didChangeWatchedFiles":
			referencesRefreshed = true
			if path := os.Getenv("GT_LSP_WATCH_FILE"); path != "" {
				_ = os.WriteFile(path, m.Params, 0o644)
			}
		case "textDocument/completion":
			fakeReply(m.ID, CompletionList{Items: []CompletionItem{{
				Label:            "Println",
				Kind:             CompletionFunction,
				Detail:           "func Println",
				Documentation:    MarkupContent{Kind: "markdown", Value: "prints"},
				InsertText:       "Println",
				InsertTextFormat: InsertTextPlain,
				TextEdit: &TextEdit{
					Range:   Range{Start: Position{0, 0}, End: Position{0, 0}},
					NewText: "Println",
				},
			}}})
		case "textDocument/hover":
			fakeReply(m.ID, map[string]any{
				"contents": map[string]any{"kind": "markdown", "value": "**fake hover**"},
				"range":    map[string]any{"start": map[string]int{"line": 0, "character": 0}, "end": map[string]int{"line": 0, "character": 3}},
			})
		case "textDocument/definition":
			var p DefinitionParams
			_ = json.Unmarshal(m.Params, &p)
			fakeReply(m.ID, []Location{{
				URI: p.TextDocument.URI,
				Range: Range{
					Start: Position{Line: 1, Character: 0},
					End:   Position{Line: 1, Character: 4},
				},
			}})
		case "textDocument/references":
			var p ReferenceParams
			_ = json.Unmarshal(m.Params, &p)
			line, start := 2, 14
			if p.Context.IncludeDeclaration {
				line, start = 0, 0
			}
			if staleReferences && !referencesRefreshed {
				line, start = 0, 0
			}
			fakeReply(m.ID, []Location{{
				URI: p.TextDocument.URI,
				Range: Range{
					Start: Position{Line: line, Character: start},
					End:   Position{Line: line, Character: start + 3},
				},
			}})
		case "textDocument/implementation":
			var p ImplementationParams
			_ = json.Unmarshal(m.Params, &p)
			fakeReply(m.ID, []Location{{
				URI: p.TextDocument.URI,
				Range: Range{
					Start: Position{Line: 3, Character: 4},
					End:   Position{Line: 3, Character: 7},
				},
			}})
		default:
			if hasID {
				fakeReplyError(m.ID, -32601, "method not found: "+m.Method)
			}
		}
	}
}

func applyFakeChange(text string, changes []TextDocumentContentChangeEvent) string {
	for _, ch := range changes {
		if ch.Range == nil {
			text = ch.Text
			continue
		}
		start := OffsetAt(text, UTF16, ch.Range.Start)
		end := OffsetAt(text, UTF16, ch.Range.End)
		text = text[:start] + ch.Text + text[end:]
	}
	return text
}

func fakeDiagnostics(uri string, version int, text string) {
	at := strings.Index(text, "bad")
	var ds []map[string]any
	if at >= 0 {
		start := PositionAt(text, UTF16, at)
		end := PositionAt(text, UTF16, at+3)
		ds = append(ds, map[string]any{
			"range":    map[string]any{"start": start, "end": end},
			"severity": 1,
			"source":   "fake",
			"message":  "bad is undeclared",
		})
	}
	fakeNotify("textDocument/publishDiagnostics", map[string]any{
		"uri":         uri,
		"version":     version,
		"diagnostics": ds,
	})
}

func fakeSend(v any) {
	body, _ := json.Marshal(v)
	fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body)
}

func fakeReply(id json.RawMessage, result any) {
	fakeSend(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func fakeReplyError(id json.RawMessage, code int, message string) {
	fakeSend(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
}

func fakeNotify(method string, params any) {
	fakeSend(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func TestDefinitionIsSelfThroughSymlink(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(base, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	realFile := filepath.Join(realDir, "Main.java")
	linkFile := filepath.Join(linkDir, "Main.java")
	text := "class Main {\n    void run() {}\n}\n"
	if err := os.WriteFile(realFile, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &Client{docs: map[string]*Document{
		linkFile: newDocument(linkFile, PathToURI(linkFile), "java", text, 1, UTF16),
	}}
	offset := strings.Index(text, "run")
	loc := Location{
		URI: PathToURI(realFile),
		Range: Range{
			Start: PositionAt(text, UTF16, offset),
			End:   PositionAt(text, UTF16, offset+len("run")),
		},
	}
	if !DefinitionIsSelf(c, linkFile, loc, offset) {
		t.Error("definition at the symbol itself through a symlink was not treated as self")
	}
	if !DefinitionIsSelf(c, linkFile, loc, offset+1) {
		t.Error("definition inside the symbol range should still be self")
	}
	if DefinitionIsSelf(c, linkFile, loc, offset-1) {
		t.Error("definition outside the symbol was treated as self")
	}
}

func TestWatchedLanguage(t *testing.T) {
	tests := map[string]string{
		"main.go":          "go",
		"go.mod":           "go",
		"go.work.sum":      "go",
		"a.py":             "python",
		"pyproject.toml":   "python",
		"requirements.txt": "python",
		"Main.java":        "java",
		"pom.xml":          "java",
		"build.gradle":     "java",
		"build.gradle.kts": "java",
		"settings.gradle":  "java",
		"README.md":        "",
	}
	for path, want := range tests {
		got, ok := WatchedLanguage(path)
		if got != want || ok != (want != "") {
			t.Errorf("WatchedLanguage(%q) = %q, %v, want %q", path, got, ok, want)
		}
	}
}

func TestLanguageIDForPath(t *testing.T) {
	tests := map[string]string{
		"main.go":    "go",
		"a.py":       "python",
		"b.PYI":      "python",
		"Main.java":  "java",
		"Other.JAVA": "java",
		"c.txt":      "",
	}
	for path, want := range tests {
		got, ok := LanguageIDForPath(path)
		if got != want || ok != (want != "") {
			t.Errorf("LanguageIDForPath(%q) = %q, %v, want %q", path, got, ok, want)
		}
	}
}

func TestIdentifierAt(t *testing.T) {
	text := "foo = bar_baz($x + 中名)"
	tests := []struct {
		at   int
		want string
	}{
		{strings.Index(text, "foo"), "foo"},
		{strings.Index(text, "foo") + 3, "foo"},
		{strings.Index(text, "bar_baz") + 3, "bar_baz"},
		{strings.Index(text, "$x") + 1, "$x"},
		{strings.Index(text, "中名") + len("中"), "中名"},
		{strings.Index(text, "=") + 1, ""},
	}
	for _, tt := range tests {
		if got := identifierAt(text, tt.at); got != tt.want {
			t.Errorf("identifierAt(%q, %d) = %q, want %q", text, tt.at, got, tt.want)
		}
	}
}

func TestJavaInCommentOrString(t *testing.T) {
	text := "class A {\n" +
		"  /** See {@link B#target()}. */\n" +
		"  String s = \"target // not a comment\";\n" +
		"  char c = '/';\n" +
		"  void a() { B.target(); } // target\n" +
		"}\n"
	tests := []struct {
		needle string
		nth    int
		want   bool
	}{
		{"target", 0, true},  // Javadoc link
		{"target", 1, true},  // string literal
		{"target", 2, false}, // real call
		{"target", 3, true},  // line comment
	}
	for _, tt := range tests {
		off := -1
		rest := text
		for i := 0; i <= tt.nth; i++ {
			at := strings.Index(rest, tt.needle)
			if at < 0 {
				t.Fatalf("missing %q occurrence %d", tt.needle, tt.nth)
			}
			if i == tt.nth {
				off = len(text) - len(rest) + at
			}
			rest = rest[at+len(tt.needle):]
		}
		if got := javaInCommentOrString(text, off); got != tt.want {
			t.Errorf("javaInCommentOrString(%d) = %v, want %v", off, got, tt.want)
		}
	}
}

func TestLocationMatchesSymbolUsesRange(t *testing.T) {
	text := "class A {\n  // target\n  void a() { target(); }\n}\n"
	symbol := "target"
	commentOff := strings.Index(text, "target")
	loc := func(off int) Location {
		return Location{URI: PathToURI("/tmp/A.java"), Range: Range{
			Start: PositionAt(text, UTF16, off),
			End:   PositionAt(text, UTF16, off+len(symbol)),
		}}
	}
	if locationMatchesSymbol(text, UTF16, loc(commentOff), symbol) != true {
		t.Error("the range spelling the symbol should match")
	}
	// A stale range on a line that happens to mention the symbol elsewhere
	// must not pass.
	bad := Location{URI: PathToURI("/tmp/A.java"), Range: Range{
		Start: PositionAt(text, UTF16, strings.Index(text, "class")),
		End:   PositionAt(text, UTF16, strings.Index(text, "class")+5),
	}}
	if locationMatchesSymbol(text, UTF16, bad, symbol) {
		t.Error("a range spelling another word on a line with the symbol matched")
	}
}

func TestFilterJavaCommentReferences(t *testing.T) {
	path := "/tmp/FilterRefs.java"
	text := "class A {\n  /** See {@link A#target()}. */\n  void a() { target(); }\n}\n"
	doc := newDocument(path, PathToURI(path), "java", text, 1, UTF16)
	c := &Client{
		docs:       map[string]*Document{path: doc},
		docAliases: map[string]*Document{},
		enc:        UTF16,
	}
	makeLoc := func(off int) Location {
		return Location{URI: PathToURI(path), Range: Range{
			Start: PositionAt(text, UTF16, off),
			End:   PositionAt(text, UTF16, off+len("target")),
		}}
	}
	locs := []Location{
		makeLoc(strings.Index(text, "target()")),
		makeLoc(strings.LastIndex(text, "target")),
	}
	got := c.filterReferenceLocations(path, locs)
	if len(got) != 1 || got[0].Range.Start.Line != 2 {
		t.Fatalf("filtered references = %+v, want only the call on line 3", got)
	}
}

func TestStaleReferenceFilesHandlesMovedAndDeletedFiles(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "A.java")
	srcText := "class A { void a() { A.target(); } }\n"
	if err := os.WriteFile(srcPath, []byte(srcText), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := newDocument(srcPath, PathToURI(srcPath), "java", srcText, 1, UTF16)
	c := &Client{
		docs:       map[string]*Document{srcPath: doc},
		docAliases: map[string]*Document{},
		enc:        UTF16,
	}
	off := strings.Index(srcText, "target")
	makeLoc := func(path string) Location {
		return Location{
			URI:   PathToURI(path),
			Range: Range{Start: Position{Line: 0, Character: 0}, End: Position{Line: 0, Character: 6}},
		}
	}
	missing := filepath.Join(dir, "Deleted.java")
	movedFrom := filepath.Join(dir, "Moved.java")
	if err := os.WriteFile(movedFrom, []byte("class Moved { void other() {} }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changes := c.staleReferenceFiles(srcPath, off, []Location{
		makeLoc(missing),
		makeLoc(movedFrom),
	})
	got := map[string]FileChangeType{}
	for _, ch := range changes {
		got[URIToPath(ch.URI)] = ch.Type
	}
	if got[missing] != FileDeleted {
		t.Errorf("missing file event = %v, want FileDeleted (%v)", got[missing], got)
	}
	if got[movedFrom] != FileChanged {
		t.Errorf("moved-from file event = %v, want FileChanged (%v)", got[movedFrom], got)
	}
}
