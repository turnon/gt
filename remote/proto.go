package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"golang.org/x/net/websocket"

	"github.com/egoist/mygo"
	"github.com/turnon/editor/lib/backend"
	"github.com/turnon/editor/lib/git"
	"github.com/turnon/editor/lib/lsp"
	"github.com/turnon/gt/pi"

	"github.com/turnon/editor/lib/search"
)

// remoteMsg is one frame of the remote protocol: a request, its answer, or an
// event the server pushes. ID is zero for notifications and events.
type remoteMsg struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
	Event  string          `json:"event,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
}

type Hello struct {
	Cwd              string   `json:"cwd"`
	Home             string   `json:"home"`
	ConfiguredModels []string `json:"configuredModels"`
	LayoutID         string   `json:"layoutId"`
}

type resolveParams struct {
	Input string `json:"input"`
}
type resolveResult struct {
	Path string `json:"path"`
}

type dirParams struct {
	Dir string `json:"dir"`
}
type dirResult struct {
	Entries []backend.Entry `json:"entries"`
}

type pathParams struct {
	Path string `json:"path"`
}
type statResult struct {
	Dir  bool  `json:"dir"`
	Size int64 `json:"size"`
}
type readFileResult struct {
	Data []byte `json:"data"`
}
type writeFileParams struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
}
type renameParams struct {
	OldPath string `json:"oldPath"`
	NewPath string `json:"newPath"`
}

type gitRootParams struct {
	Root string `json:"root"`
}
type gitStatusResult struct {
	Changes map[string]git.Change `json:"changes"`
}
type gitHeadCommitResult struct {
	Commit string `json:"commit"`
}
type gitHeadStateResult struct {
	State string `json:"state"`
}
type gitHeadTextResult struct {
	Text string `json:"text"`
	Has  bool   `json:"has"`
}
type referenceFileResult struct {
	Text string `json:"text"`
	OK   bool   `json:"ok"`
}

type filesParams struct {
	Roots []string `json:"roots"`
}
type filesResult struct {
	Files []search.File `json:"files"`
}

type searchParams struct {
	Roots     []string `json:"roots"`
	Query     string   `json:"query"`
	MatchCase bool     `json:"matchCase"`
	Regex     bool     `json:"regex"`
	SearchID  string   `json:"searchId,omitempty"`
}
type searchCancelParams struct {
	SearchID string `json:"searchId"`
}
type searchResult struct {
	Matches []search.Match `json:"matches"`
	Files   int            `json:"files"`
}
type replaceParams struct {
	Roots       []string `json:"roots"`
	Query       string   `json:"query"`
	Replacement string   `json:"replacement"`
	MatchCase   bool     `json:"matchCase"`
	Regex       bool     `json:"regex"`
}
type replaceResult struct {
	Changed []search.ReplacedFile `json:"changed"`
	Matches int                   `json:"matches"`
	Files   int                   `json:"files"`
}

type watchParams struct {
	Root string `json:"root"`
}
type fileEventsEvent struct {
	Root   string           `json:"root"`
	Events []mygo.FileEvent `json:"events"`
}
type watchErrorEvent struct {
	Root    string `json:"root"`
	Message string `json:"message"`
}
type gitEvent struct {
	Root string `json:"root"`
}

type lspPrepareParams struct {
	Path      string `json:"path"`
	Workspace string `json:"workspace"`
	Shell     string `json:"shell,omitempty"`
}
type LSPPrepareResult struct {
	OK       bool   `json:"ok"`
	Session  string `json:"session"`
	Root     string `json:"root"`
	Language string `json:"language"`
	Hint     string `json:"hint"`
}
type lspOpenParams struct {
	Session    string `json:"session"`
	Path       string `json:"path"`
	LanguageID string `json:"languageID"`
	Text       string `json:"text"`
	Revision   uint64 `json:"revision"`
}
type lspPathParams struct {
	Session string `json:"session"`
	Path    string `json:"path"`
}
type lspSaveParams struct {
	Session string `json:"session"`
	Path    string `json:"path"`
	Text    string `json:"text"`
}
type LSPFileChange struct {
	Path string             `json:"path"`
	Type lsp.FileChangeType `json:"type"`
}
type lspWatchedFilesParams struct {
	Session string          `json:"session"`
	Changes []LSPFileChange `json:"changes"`
}
type lspPositionParams struct {
	Session   string `json:"session"`
	Path      string `json:"path"`
	Offset    int    `json:"offset"`
	PrefixLen int    `json:"prefixLen,omitempty"`
}
type LSPCompletionResult struct {
	Items []lsp.CompletionItem `json:"items"`
	Start int                  `json:"start"`
}
type LSPHoverResult struct {
	Text  string `json:"text"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}
type LSPDefinitionResult struct {
	Locations []lsp.Location       `json:"locations"`
	Encoding  lsp.PositionEncoding `json:"encoding"`
	Self      bool                 `json:"self"`
}
type LSPReferencesResult struct {
	Locations []lsp.Location       `json:"locations"`
	Encoding  lsp.PositionEncoding `json:"encoding"`
}
type LSPImplementationsResult struct {
	Locations []lsp.Location       `json:"locations"`
	Encoding  lsp.PositionEncoding `json:"encoding"`
	Supported bool                 `json:"supported"`
}
type remoteDiagnostic struct {
	Start    int                    `json:"start"`
	End      int                    `json:"end"`
	Severity lsp.DiagnosticSeverity `json:"severity"`
	Message  string                 `json:"message"`
	Source   string                 `json:"source"`
}
type lspDiagnosticsEvent struct {
	Path        string             `json:"path"`
	Revision    uint64             `json:"revision"`
	Diagnostics []remoteDiagnostic `json:"diagnostics"`
}
type lspSessionParams struct {
	Session string `json:"session"`
}

type piStartParams struct {
	Dir          string `json:"dir"`
	Shell        string `json:"shell,omitempty"`
	SystemPrompt string `json:"systemPrompt,omitempty"`
}
type piStartResult struct {
	Key string `json:"key"`
}
type piCommandParams struct {
	Key    string         `json:"key"`
	Type   string         `json:"type"`
	Fields map[string]any `json:"fields"`
}
type piReplyParams struct {
	Key    string         `json:"key"`
	Record map[string]any `json:"record"`
}
type piKeyParams struct {
	Key string `json:"key"`
}
type piEventData struct {
	Key   string   `json:"key"`
	Event pi.Event `json:"event"`
}
type piUIData struct {
	Key     string                `json:"key"`
	Request pi.ExtensionUIRequest `json:"request"`
}
type piClosedData struct {
	Key   string `json:"key"`
	Error string `json:"error,omitempty"`
}
type piSessionsParams struct {
	Cwd string `json:"cwd"`
}
type piSessionsResult struct {
	Sessions []pi.SessionInfo `json:"sessions"`
}
type piSearchSessionsParams struct {
	Cwd       string   `json:"cwd"`
	Query     string   `json:"query"`
	MatchCase bool     `json:"matchCase"`
	Regex     bool     `json:"regex"`
	Roles     []string `json:"roles,omitempty"`
}
type piSearchSessionsResult struct {
	Groups  []pi.SessionGroup `json:"groups"`
	Matches int               `json:"matches"`
}

type termStartParams struct {
	Dir   string `json:"dir"`
	Shell string `json:"shell,omitempty"`
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
}
type termStartResult struct {
	ID string `json:"id"`
}
type termWriteParams struct {
	ID   string `json:"id"`
	Data []byte `json:"data"`
}
type termResizeParams struct {
	ID    string `json:"id"`
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
	CellW int    `json:"cellW"`
	CellH int    `json:"cellH"`
}
type termKeyParams struct {
	ID string `json:"id"`
}
type termDataData struct {
	ID   string `json:"id"`
	Data []byte `json:"data"`
}
type termExitData struct {
	ID   string `json:"id"`
	Code int    `json:"code"`
}

// rpcConn is the client side of the remote WebSocket: requests are correlated
// with their answers by ID, and events are dispatched to the handlers that
// registered for them.
type rpcConn struct {
	ws *websocket.Conn

	nextID atomic.Int64

	mu       sync.Mutex
	pending  map[int64]chan remoteMsg
	handlers map[string][]func(json.RawMessage)
	closed   bool
	done     chan struct{}
	closeOne sync.Once
}

func newRPCConn(ws *websocket.Conn) *rpcConn {
	c := &rpcConn{
		ws:       ws,
		pending:  map[int64]chan remoteMsg{},
		handlers: map[string][]func(json.RawMessage){},
		done:     make(chan struct{}),
	}
	go c.readLoop()
	return c
}

func (c *rpcConn) readLoop() {
	for {
		var raw string
		if err := websocket.Message.Receive(c.ws, &raw); err != nil {
			c.close()
			return
		}
		var msg remoteMsg
		if err := json.Unmarshal([]byte(raw), &msg); err != nil {
			continue
		}
		if msg.Event != "" {
			c.dispatch(msg.Event, msg.Data)
			continue
		}
		c.mu.Lock()
		ch := c.pending[msg.ID]
		delete(c.pending, msg.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- msg
		}
	}
}

func (c *rpcConn) dispatch(event string, data json.RawMessage) {
	c.mu.Lock()
	hs := append([]func(json.RawMessage){}, c.handlers[event]...)
	c.mu.Unlock()
	for _, h := range hs {
		h(data)
	}
}

func (c *rpcConn) onEvent(event string, h func(json.RawMessage)) {
	c.mu.Lock()
	c.handlers[event] = append(c.handlers[event], h)
	c.mu.Unlock()
}

func (c *rpcConn) close() {
	c.closeOne.Do(func() {
		c.mu.Lock()
		c.closed = true
		for id := range c.pending {
			delete(c.pending, id)
		}
		c.mu.Unlock()
		close(c.done)
		_ = c.ws.Close()
	})
}

func (c *rpcConn) Closed() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func (c *rpcConn) send(msg remoteMsg) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if err := websocket.Message.Send(c.ws, string(data)); err != nil {
		c.close()
		return err
	}
	return nil
}

// call sends a request and waits for its answer, decoding the result into out.
func (c *rpcConn) call(method string, params, out any) error {
	return c.callContext(context.Background(), method, params, out)
}

// callContext is call, giving up when ctx is done and dropping the answer
// that arrives later.
func (c *rpcConn) callContext(ctx context.Context, method string, params, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := marshalParams(params)
	if err != nil {
		return err
	}
	id := c.nextID.Add(1)
	ch := make(chan remoteMsg, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("connection to server closed")
	}
	c.pending[id] = ch
	c.mu.Unlock()
	if err := c.send(remoteMsg{ID: id, Method: method, Params: raw}); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return err
	}
	select {
	case msg, ok := <-ch:
		if !ok {
			return errors.New("connection to server closed")
		}
		if msg.Error != "" {
			return errors.New(msg.Error)
		}
		if out != nil && len(msg.Result) > 0 && string(msg.Result) != "null" {
			if err := json.Unmarshal(msg.Result, out); err != nil {
				return fmt.Errorf("%s: decode result: %w", method, err)
			}
		}
		return nil
	case <-c.done:
		return errors.New("connection to server closed")
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

// notify sends a message that has no answer.
func (c *rpcConn) notify(method string, params any) error {
	raw, err := marshalParams(params)
	if err != nil {
		return err
	}
	return c.send(remoteMsg{Method: method, Params: raw})
}

func marshalParams(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return b, nil
}
