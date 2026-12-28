// Package lsp is a Language Server Protocol client for the editor. It
// starts a language server as a child process, speaks JSON-RPC 2.0 with
// Content-Length framing over its stdio, keeps the documents the editor
// has open synchronized with it, and answers the editor's requests for
// completions, hovers and definitions, passing the diagnostics the
// server publishes.
//
// A client serves one workspace root, as a language server does:
//
//	c, err := lsp.Start(ctx, lsp.Config{
//		Command: "gopls",
//		Dir:     "/path/to/module",
//		OnDiagnostics: func(path string, revision uint64, ds []lsp.Diagnostic) {
//			// Show ds in the editor of path, whose text was revision.
//		},
//	})
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer c.Shutdown(context.Background())
//
//	c.Open("/path/to/module/main.go", "go", src, 1)
//	items, err := c.Completion(ctx, "/path/to/module/main.go", caret)
package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// JSONRPCVersion is the version of the JSON-RPC protocol LSP uses.
const JSONRPCVersion = "2.0"

// PositionEncoding is the unit a Position's character counts: UTF-16 code
// units when the server names none, as the protocol says.
type PositionEncoding string

const (
	UTF8  PositionEncoding = "utf-8"
	UTF16 PositionEncoding = "utf-16"
	UTF32 PositionEncoding = "utf-32"
)

// Position is a place in a document: a line from 0, and a character into
// it in the negotiated encoding.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range is a span of a document, Start included and End excluded.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Location is a range of a file, as a definition or a reference.
type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// LocationLink is a definition a server links to a target range, as
// gopls does for a symbol of another file.
type LocationLink struct {
	OriginSelectionRange *Range `json:"originSelectionRange,omitempty"`
	TargetURI            string `json:"targetUri"`
	TargetRange          Range  `json:"targetRange"`
	TargetSelectionRange Range  `json:"targetSelectionRange"`
}

// DiagnosticSeverity is how bad a diagnostic is, as the protocol numbers
// them.
type DiagnosticSeverity int

const (
	SeverityError       DiagnosticSeverity = 1
	SeverityWarning     DiagnosticSeverity = 2
	SeverityInformation DiagnosticSeverity = 3
	SeverityHint        DiagnosticSeverity = 4
)

// Diagnostic is a problem a server reports with a range of a document.
type Diagnostic struct {
	Range    Range              `json:"range"`
	Severity DiagnosticSeverity `json:"severity,omitempty"`
	Code     json.RawMessage    `json:"code,omitempty"`
	Source   string             `json:"source,omitempty"`
	Message  string             `json:"message"`
	Tags     []int              `json:"tags,omitempty"`

	// Start and End are Range in bytes of the document, filled by the
	// client when it publishes the diagnostic, for an editor whose offsets
	// count bytes.
	Start int `json:"-"`
	End   int `json:"-"`
}

// PublishDiagnosticsParams are the diagnostics of a document a server
// publishes after it opens or changes.
type PublishDiagnosticsParams struct {
	URI         string       `json:"uri"`
	Version     int          `json:"version,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// TextDocumentIdentifier names a document.
type TextDocumentIdentifier struct {
	URI string `json:"uri"`
}

// VersionedTextDocumentIdentifier names a document at a version.
type VersionedTextDocumentIdentifier struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
}

// TextDocumentItem is a document a client opens.
type TextDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int    `json:"version"`
	Text       string `json:"text"`
}

// TextDocumentPositionParams asks about the text at a position.
type TextDocumentPositionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
}

// TextDocumentContentChangeEvent replaces a range of a document's text,
// or all of it when there is no range.
type TextDocumentContentChangeEvent struct {
	Range       *Range `json:"range,omitempty"`
	RangeLength int    `json:"rangeLength,omitempty"`
	Text        string `json:"text"`
}

// DidOpenTextDocumentParams opens a document.
type DidOpenTextDocumentParams struct {
	TextDocument TextDocumentItem `json:"textDocument"`
}

// DidChangeTextDocumentParams changes a document.
type DidChangeTextDocumentParams struct {
	TextDocument   VersionedTextDocumentIdentifier  `json:"textDocument"`
	ContentChanges []TextDocumentContentChangeEvent `json:"contentChanges"`
}

// DidCloseTextDocumentParams closes a document.
type DidCloseTextDocumentParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
}

// DidSaveTextDocumentParams saves a document.
type DidSaveTextDocumentParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Text         string                 `json:"text,omitempty"`
}

// TextDocumentSyncKind is how a server wants document changes sent.
type TextDocumentSyncKind int

const (
	SyncNone        TextDocumentSyncKind = 0
	SyncFull        TextDocumentSyncKind = 1
	SyncIncremental TextDocumentSyncKind = 2
)

// SaveOptions is what a server wants of a save.
type SaveOptions struct {
	IncludeText bool `json:"includeText,omitempty"`
}

// TextDocumentSync is a server's textDocumentSync capability: a number,
// or an object when it has options.
type TextDocumentSync struct {
	Supported bool
	OpenClose bool
	Change    TextDocumentSyncKind
	Save      *SaveOptions
}

// UnmarshalJSON reads either form of textDocumentSync.
func (s *TextDocumentSync) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return nil
	}
	if data[0] == '{' {
		var v struct {
			OpenClose         bool                 `json:"openClose"`
			Change            TextDocumentSyncKind `json:"change"`
			Save              json.RawMessage      `json:"save"`
			WillSave          bool                 `json:"willSave"`
			WillSaveWaitUntil bool                 `json:"willSaveWaitUntil"`
			SaveOptions       *SaveOptions         `json:"saveOptions,omitempty"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		s.Supported, s.OpenClose, s.Change = true, v.OpenClose, v.Change
		if len(v.Save) > 0 && !bytes.Equal(v.Save, []byte("false")) && !bytes.Equal(v.Save, []byte("null")) {
			if v.Save[0] == '{' {
				var so SaveOptions
				if err := json.Unmarshal(v.Save, &so); err != nil {
					return err
				}
				s.Save = &so
			} else {
				s.Save = &SaveOptions{}
			}
		}
		return nil
	}
	var kind TextDocumentSyncKind
	if err := json.Unmarshal(data, &kind); err != nil {
		return err
	}
	s.Supported, s.Change = true, kind
	return nil
}

// CompletionOptions is a server's completionProvider capability.
type CompletionOptions struct {
	ResolveProvider   bool     `json:"resolveProvider,omitempty"`
	TriggerCharacters []string `json:"triggerCharacters,omitempty"`
}

// ServerCapabilities are what a server says it can do.
type ServerCapabilities struct {
	PositionEncoding           PositionEncoding   `json:"positionEncoding,omitempty"`
	TextDocumentSync           TextDocumentSync   `json:"textDocumentSync,omitempty"`
	CompletionProvider         *CompletionOptions `json:"completionProvider,omitempty"`
	HoverProvider              json.RawMessage    `json:"hoverProvider,omitempty"`
	DefinitionProvider         json.RawMessage    `json:"definitionProvider,omitempty"`
	DeclarationProvider        json.RawMessage    `json:"declarationProvider,omitempty"`
	TypeDefinitionProvider     json.RawMessage    `json:"typeDefinitionProvider,omitempty"`
	ImplementationProvider     json.RawMessage    `json:"implementationProvider,omitempty"`
	ReferencesProvider         json.RawMessage    `json:"referencesProvider,omitempty"`
	DocumentSymbolProvider     json.RawMessage    `json:"documentSymbolProvider,omitempty"`
	WorkspaceSymbolProvider    json.RawMessage    `json:"workspaceSymbolProvider,omitempty"`
	DocumentFormattingProvider json.RawMessage    `json:"documentFormattingProvider,omitempty"`
	RenameProvider             json.RawMessage    `json:"renameProvider,omitempty"`
}

// ProviderEnabled reports whether a provider capability, which is a bool
// or an options object, is on.
func ProviderEnabled(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) || bytes.Equal(raw, []byte("false")) {
		return false
	}
	return true
}

// HasHover reports whether the server offers hovers.
func (c ServerCapabilities) HasHover() bool { return ProviderEnabled(c.HoverProvider) }

// HasDefinition reports whether the server offers definitions.
func (c ServerCapabilities) HasDefinition() bool { return ProviderEnabled(c.DefinitionProvider) }

// HasReferences reports whether the server offers references.
func (c ServerCapabilities) HasReferences() bool { return ProviderEnabled(c.ReferencesProvider) }

// HasImplementation reports whether the server offers implementations.
func (c ServerCapabilities) HasImplementation() bool {
	return ProviderEnabled(c.ImplementationProvider)
}

// HasCompletion reports whether the server offers completions.
func (c ServerCapabilities) HasCompletion() bool { return c.CompletionProvider != nil }

// HasDiagnostics reports whether the server publishes diagnostics.
func (c ServerCapabilities) HasDiagnostics() bool { return true }

// ServerInfo names the server behind a client.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// InitializeResult is a server's answer to initialize.
type InitializeResult struct {
	Capabilities ServerCapabilities `json:"capabilities"`
	ServerInfo   *ServerInfo        `json:"serverInfo,omitempty"`
}

// WorkspaceFolder is a folder a client has open.
type WorkspaceFolder struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

// ClientInfo names this client to a server.
type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// InitializeParams asks a server to start on a workspace.
type InitializeParams struct {
	ProcessID             int                `json:"processId"`
	ClientInfo            *ClientInfo        `json:"clientInfo,omitempty"`
	Locale                string             `json:"locale,omitempty"`
	RootPath              string             `json:"rootPath,omitempty"`
	RootURI               string             `json:"rootUri"`
	InitializationOptions any                `json:"initializationOptions,omitempty"`
	Capabilities          ClientCapabilities `json:"capabilities"`
	Trace                 string             `json:"trace,omitempty"`
	WorkspaceFolders      []WorkspaceFolder  `json:"workspaceFolders,omitempty"`
}

// FileChangeType is what happened to a watched file.
type FileChangeType int

const (
	FileCreated FileChangeType = 1
	FileChanged FileChangeType = 2
	FileDeleted FileChangeType = 3
)

// FileEvent is one change to a watched file.
type FileEvent struct {
	URI  string         `json:"uri"`
	Type FileChangeType `json:"type"`
}

// DidChangeWatchedFilesParams reports changes to watched files.
type DidChangeWatchedFilesParams struct {
	Changes []FileEvent `json:"changes"`
}

// ClientCapabilities are what this client can do.
type ClientCapabilities struct {
	Workspace    *WorkspaceClientCapabilities    `json:"workspace,omitempty"`
	TextDocument *TextDocumentClientCapabilities `json:"textDocument,omitempty"`
	General      *GeneralClientCapabilities      `json:"general,omitempty"`
	Window       *WindowClientCapabilities       `json:"window,omitempty"`
}

// WorkspaceClientCapabilities are the workspace capabilities.
type WorkspaceClientCapabilities struct {
	ApplyEdit     bool `json:"applyEdit,omitempty"`
	WorkspaceEdit *struct {
		DocumentChanges bool `json:"documentChanges,omitempty"`
	} `json:"workspaceEdit,omitempty"`
	DidChangeConfiguration *struct {
		DynamicRegistration bool `json:"dynamicRegistration,omitempty"`
	} `json:"didChangeConfiguration,omitempty"`
	DidChangeWatchedFiles *struct {
		DynamicRegistration bool `json:"dynamicRegistration,omitempty"`
	} `json:"didChangeWatchedFiles,omitempty"`
	Configuration    bool `json:"configuration,omitempty"`
	WorkspaceFolders bool `json:"workspaceFolders,omitempty"`
	ExecuteCommand   *struct {
		DynamicRegistration bool `json:"dynamicRegistration,omitempty"`
	} `json:"executeCommand,omitempty"`
}

// TextDocumentClientCapabilities are the document capabilities.
type TextDocumentClientCapabilities struct {
	Synchronization    *SynchronizationClientCapabilities    `json:"synchronization,omitempty"`
	PublishDiagnostics *PublishDiagnosticsClientCapabilities `json:"publishDiagnostics,omitempty"`
	Completion         *CompletionClientCapabilities         `json:"completion,omitempty"`
	Hover              *HoverClientCapabilities              `json:"hover,omitempty"`
	Definition         *DefinitionClientCapabilities         `json:"definition,omitempty"`
}

// SynchronizationClientCapabilities are the document sync capabilities.
type SynchronizationClientCapabilities struct {
	DynamicRegistration bool `json:"dynamicRegistration,omitempty"`
	WillSave            bool `json:"willSave,omitempty"`
	WillSaveWaitUntil   bool `json:"willSaveWaitUntil,omitempty"`
	DidSave             bool `json:"didSave,omitempty"`
}

// PublishDiagnosticsClientCapabilities are the diagnostics capabilities.
type PublishDiagnosticsClientCapabilities struct {
	RelatedInformation bool `json:"relatedInformation,omitempty"`
	VersionSupport     bool `json:"versionSupport,omitempty"`
	TagSupport         *struct {
		ValueSet []int `json:"valueSet,omitempty"`
	} `json:"tagSupport,omitempty"`
}

// CompletionClientCapabilities are the completion capabilities.
type CompletionClientCapabilities struct {
	DynamicRegistration bool                              `json:"dynamicRegistration,omitempty"`
	ContextSupport      bool                              `json:"contextSupport,omitempty"`
	CompletionItem      *CompletionItemClientCapabilities `json:"completionItem,omitempty"`
	CompletionItemKind  *struct {
		ValueSet []int `json:"valueSet,omitempty"`
	} `json:"completionItemKind,omitempty"`
}

// CompletionItemClientCapabilities are the completion item capabilities.
type CompletionItemClientCapabilities struct {
	SnippetSupport          bool     `json:"snippetSupport,omitempty"`
	CommitCharactersSupport bool     `json:"commitCharactersSupport,omitempty"`
	DocumentationFormat     []string `json:"documentationFormat,omitempty"`
	DeprecatedSupport       bool     `json:"deprecatedSupport,omitempty"`
	PreselectSupport        bool     `json:"preselectSupport,omitempty"`
	InsertReplaceSupport    bool     `json:"insertReplaceSupport,omitempty"`
}

// HoverClientCapabilities are the hover capabilities.
type HoverClientCapabilities struct {
	DynamicRegistration bool     `json:"dynamicRegistration,omitempty"`
	ContentFormat       []string `json:"contentFormat,omitempty"`
}

// DefinitionClientCapabilities are the definition capabilities.
type DefinitionClientCapabilities struct {
	DynamicRegistration bool `json:"dynamicRegistration,omitempty"`
	LinkSupport         bool `json:"linkSupport,omitempty"`
}

// GeneralClientCapabilities are the protocol-wide capabilities.
type GeneralClientCapabilities struct {
	PositionEncodings []PositionEncoding `json:"positionEncodings,omitempty"`
}

// WindowClientCapabilities are the window capabilities.
type WindowClientCapabilities struct {
	WorkDoneProgress bool `json:"workDoneProgress,omitempty"`
	ShowDocument     *struct {
		Support bool `json:"support,omitempty"`
	} `json:"showDocument,omitempty"`
}

// CompletionItemKind is what a completion is, as the protocol numbers
// them.
type CompletionItemKind int

const (
	CompletionText          CompletionItemKind = 1
	CompletionMethod        CompletionItemKind = 2
	CompletionFunction      CompletionItemKind = 3
	CompletionConstructor   CompletionItemKind = 4
	CompletionField         CompletionItemKind = 5
	CompletionVariable      CompletionItemKind = 6
	CompletionClass         CompletionItemKind = 7
	CompletionInterface     CompletionItemKind = 8
	CompletionModule        CompletionItemKind = 9
	CompletionProperty      CompletionItemKind = 10
	CompletionUnit          CompletionItemKind = 11
	CompletionValue         CompletionItemKind = 12
	CompletionEnum          CompletionItemKind = 13
	CompletionKeyword       CompletionItemKind = 14
	CompletionSnippet       CompletionItemKind = 15
	CompletionColor         CompletionItemKind = 16
	CompletionFile          CompletionItemKind = 17
	CompletionReference     CompletionItemKind = 18
	CompletionFolder        CompletionItemKind = 19
	CompletionEnumMember    CompletionItemKind = 20
	CompletionConstant      CompletionItemKind = 21
	CompletionStruct        CompletionItemKind = 22
	CompletionEvent         CompletionItemKind = 23
	CompletionOperator      CompletionItemKind = 24
	CompletionTypeParameter CompletionItemKind = 25
)

// InsertTextFormat says how a completion's text is interpreted.
type InsertTextFormat int

const (
	InsertTextPlain   InsertTextFormat = 1
	InsertTextSnippet InsertTextFormat = 2
)

// MarkupContent is text with a kind, Markdown or plain text. A server may
// send a plain string where MarkupContent is expected, which reads as
// plain text.
type MarkupContent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// UnmarshalJSON reads a string or a {kind, value} object.
func (m *MarkupContent) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		*m = MarkupContent{}
		return nil
	}
	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		m.Kind, m.Value = "plaintext", s
		return nil
	}
	var v struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v.Kind == "" {
		v.Kind = "plaintext"
	}
	m.Kind, m.Value = v.Kind, v.Value
	return nil
}

// HoverContents is a hover's contents: a MarkupContent or a list of
// marked strings, as older servers send.
type HoverContents []MarkupContent

// UnmarshalJSON reads a MarkupContent, a marked string, or a list of them.
func (h *HoverContents) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		*h = nil
		return nil
	}
	if data[0] != '[' {
		m, err := markedString(data)
		if err != nil {
			return err
		}
		*h = []MarkupContent{m}
		return nil
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	out := make([]MarkupContent, 0, len(raw))
	for _, item := range raw {
		m, err := markedString(item)
		if err != nil {
			return err
		}
		out = append(out, m)
	}
	*h = out
	return nil
}

// markedString reads a string or a {language, value} marked string.
func markedString(data []byte) (MarkupContent, error) {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		return MarkupContent{Kind: "plaintext", Value: unquote(string(data))}, nil
	}
	var v struct {
		Language string `json:"language"`
		Value    string `json:"value"`
		Kind     string `json:"kind"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return MarkupContent{}, err
	}
	if v.Language != "" {
		return MarkupContent{Kind: "markdown", Value: "```" + v.Language + "\n" + v.Value + "\n```"}, nil
	}
	if v.Kind == "" {
		v.Kind = "plaintext"
	}
	return MarkupContent{Kind: v.Kind, Value: v.Value}, nil
}

func unquote(s string) string {
	var out string
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return strings.Trim(s, `"`)
	}
	return out
}

// Hover is what a server says about the text at a position.
type Hover struct {
	Contents HoverContents `json:"contents"`
	Range    *Range        `json:"range,omitempty"`
}

// Text joins the hover's contents, one part after another.
func (h *Hover) Text() string {
	if h == nil {
		return ""
	}
	parts := make([]string, 0, len(h.Contents))
	for _, c := range h.Contents {
		if v := strings.TrimSpace(c.Value); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, "\n\n")
}

// TextEdit replaces a range of a document.
type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

// CompletionItem is one completion a server offers.
type CompletionItem struct {
	Label               string                  `json:"label"`
	LabelDetails        *CompletionLabelDetails `json:"labelDetails,omitempty"`
	Kind                CompletionItemKind      `json:"kind,omitempty"`
	Tags                []int                   `json:"tags,omitempty"`
	Detail              string                  `json:"detail,omitempty"`
	Documentation       MarkupContent           `json:"documentation,omitempty"`
	Deprecated          bool                    `json:"deprecated,omitempty"`
	Preselect           bool                    `json:"preselect,omitempty"`
	SortText            string                  `json:"sortText,omitempty"`
	FilterText          string                  `json:"filterText,omitempty"`
	InsertText          string                  `json:"insertText,omitempty"`
	InsertTextFormat    InsertTextFormat        `json:"insertTextFormat,omitempty"`
	InsertTextMode      int                     `json:"insertTextMode,omitempty"`
	TextEdit            *TextEdit               `json:"textEdit,omitempty"`
	CommitCharacters    []string                `json:"commitCharacters,omitempty"`
	AdditionalTextEdits []TextEdit              `json:"additionalTextEdits,omitempty"`
}

// CompletionLabelDetails is the dimmed part after a completion's label.
type CompletionLabelDetails struct {
	Detail      string `json:"detail,omitempty"`
	Description string `json:"description,omitempty"`
}

// CompletionList is a completion result, with more to come when
// IsIncomplete.
type CompletionList struct {
	IsIncomplete bool             `json:"isIncomplete"`
	Items        []CompletionItem `json:"items"`
}

// CompletionParams asks for the completions at a position.
type CompletionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
	Context      *CompletionContext     `json:"context,omitempty"`
}

// CompletionContext says how a completion was asked for.
type CompletionContext struct {
	TriggerKind      int    `json:"triggerKind"`
	TriggerCharacter string `json:"triggerCharacter,omitempty"`
}

// HoverParams asks what the text at a position is.
type HoverParams = TextDocumentPositionParams

// DefinitionParams asks where the symbol at a position is defined.
type DefinitionParams = TextDocumentPositionParams

// ImplementationParams asks where the symbol at a position is implemented.
type ImplementationParams = TextDocumentPositionParams

// ReferenceContext says what a references request includes.
type ReferenceContext struct {
	IncludeDeclaration bool `json:"includeDeclaration"`
}

// ReferenceParams asks where the symbol at a position is referenced.
type ReferenceParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
	Context      ReferenceContext       `json:"context"`
}

// FormattingOptions are the editor's formatting preferences.
type FormattingOptions struct {
	TabSize                int            `json:"tabSize"`
	InsertSpaces           bool           `json:"insertSpaces"`
	TrimTrailingWhitespace bool           `json:"trimTrailingWhitespace,omitempty"`
	InsertFinalNewline     bool           `json:"insertFinalNewline,omitempty"`
	TrimFinalNewlines      bool           `json:"trimFinalNewlines,omitempty"`
	Properties             map[string]any `json:"-"`
}

// DocumentFormattingParams asks a server to format a document.
type DocumentFormattingParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Options      FormattingOptions      `json:"options"`
}

// ConfigurationItem is a settings section a server asks for.
type ConfigurationItem struct {
	ScopeURI string `json:"scopeUri,omitempty"`
	Section  string `json:"section,omitempty"`
}

// ConfigurationParams asks for settings.
type ConfigurationParams struct {
	Items []ConfigurationItem `json:"items"`
}

// ApplyWorkspaceEditParams asks a client to apply edits.
type ApplyWorkspaceEditParams struct {
	Label string          `json:"label,omitempty"`
	Edit  json.RawMessage `json:"edit"`
}

// ApplyWorkspaceEditResponse says whether the edits applied.
type ApplyWorkspaceEditResponse struct {
	Applied       bool   `json:"applied"`
	FailureReason string `json:"failureReason,omitempty"`
}

// ShowDocumentParams asks a client to show a document.
type ShowDocumentParams struct {
	URI       string `json:"uri"`
	External  bool   `json:"external,omitempty"`
	TakeFocus bool   `json:"takeFocus,omitempty"`
	Selection *Range `json:"selection,omitempty"`
}

// ShowDocumentResult says whether the document showed.
type ShowDocumentResult struct {
	Success bool `json:"success"`
}

// ResponseError is an error a request failed with.
type ResponseError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *ResponseError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == 0 {
		return e.Message
	}
	return fmt.Sprintf("%s (%d)", e.Message, e.Code)
}
