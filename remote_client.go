package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/net/websocket"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/turnon/gt/lsp"
	"github.com/turnon/gt/pi"
)

// remoteClient is a window's connection to a server. It implements backend by
// asking the server for files, git and search, and keeps the client ends of
// the server's agents, language servers and terminals.
type remoteClient struct {
	conn  *rpcConn
	hello helloResult

	nextID atomic.Int64

	mu       sync.Mutex
	watches  map[string]remoteWatchCallbacks
	pis      map[string]*remotePiClient
	terms    map[string]*remoteTermConn
	lspDiags func(path string, revision uint64, ds []lsp.Diagnostic)
	closed   bool
}

type remoteWatchCallbacks struct {
	onFile func([]mygo.FileEvent)
	onGit  func()
	onErr  func(error)
}

func newRemoteClient(conn *rpcConn) *remoteClient {
	rc := &remoteClient{
		conn:    conn,
		watches: map[string]remoteWatchCallbacks{},
		pis:     map[string]*remotePiClient{},
		terms:   map[string]*remoteTermConn{},
	}
	conn.onEvent("file_events", rc.handleFileEvents)
	conn.onEvent("git_event", rc.handleGitEvent)
	conn.onEvent("watch_error", rc.handleWatchError)
	conn.onEvent("lsp_diagnostics", rc.handleLSPDiagnostics)
	conn.onEvent("pi_event", rc.handlePiEvent)
	conn.onEvent("pi_ui", rc.handlePiUI)
	conn.onEvent("pi_closed", rc.handlePiClosed)
	conn.onEvent("term_data", rc.handleTermData)
	conn.onEvent("term_exit", rc.handleTermExit)
	return rc
}

// dialRemote connects to a server's WebSocket and asks it for its workspace
// folder and configured models.
func dialRemote(rawURL, token string) (*remoteClient, helloResult, error) {
	u, err := remoteURL(rawURL, token)
	if err != nil {
		return nil, helloResult{}, err
	}
	origin := "http://localhost"
	if strings.HasPrefix(u, "wss://") {
		origin = "https://localhost"
	}
	ws, err := websocket.Dial(u, "", origin)
	if err != nil {
		return nil, helloResult{}, fmt.Errorf("connect %s: %w", u, err)
	}
	ws.MaxPayloadBytes = 64 << 20
	conn := newRPCConn(ws)
	rc := newRemoteClient(conn)
	var hello helloResult
	if err := conn.call("hello", nil, &hello); err != nil {
		conn.close()
		return nil, helloResult{}, err
	}
	rc.hello = hello
	return rc, hello, nil
}

func remoteURL(raw, token string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("no server address")
	}
	if !strings.Contains(raw, "://") {
		raw = "ws://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("bad server address %q: %w", raw, err)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("unsupported server address scheme %q", u.Scheme)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/ws"
	}
	if token != "" {
		q := u.Query()
		q.Set("token", token)
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// Close ends the connection: local ends of agents and terminals stop, and
// the server cleans up what the connection owned.
func (rc *remoteClient) Close() {
	rc.mu.Lock()
	if rc.closed {
		rc.mu.Unlock()
		return
	}
	rc.closed = true
	pis := make([]*remotePiClient, 0, len(rc.pis))
	for _, p := range rc.pis {
		pis = append(pis, p)
	}
	terms := make([]*remoteTermConn, 0, len(rc.terms))
	for _, t := range rc.terms {
		terms = append(terms, t)
	}
	rc.mu.Unlock()
	for _, p := range pis {
		p.closeLocal()
	}
	for _, t := range terms {
		t.closeLocal()
	}
	rc.conn.close()
}

// --- backend ---------------------------------------------------------------

func (rc *remoteClient) ResolveWorkspace(input string) (string, error) {
	var res resolveResult
	if err := rc.conn.call("resolve_workspace", resolveParams{Input: input}, &res); err != nil {
		return "", err
	}
	return res.Path, nil
}

func (rc *remoteClient) ReadDir(dir string) ([]dirEntry, error) {
	var res dirResult
	if err := rc.conn.call("read_dir", dirParams{Dir: dir}, &res); err != nil {
		return nil, err
	}
	return res.Entries, nil
}

func (rc *remoteClient) Stat(path string) (fileStat, error) {
	var res statResult
	if err := rc.conn.call("stat", pathParams{Path: path}, &res); err != nil {
		return fileStat{}, err
	}
	return fileStat{Dir: res.Dir, Size: res.Size}, nil
}

func (rc *remoteClient) ReadFile(path string) ([]byte, error) {
	var res readFileResult
	if err := rc.conn.call("read_file", pathParams{Path: path}, &res); err != nil {
		return nil, err
	}
	return res.Data, nil
}

func (rc *remoteClient) WriteFileAtomic(path string, data []byte) error {
	return rc.conn.call("write_file_atomic", writeFileParams{Path: path, Data: data}, nil)
}

func (rc *remoteClient) GitStatus(root string) map[string]fileChange {
	var res gitStatusResult
	if err := rc.conn.call("git_status", gitRootParams{Root: root}, &res); err != nil {
		return nil
	}
	return res.Changes
}

func (rc *remoteClient) GitHeadCommit(root string) string {
	var res gitHeadCommitResult
	if err := rc.conn.call("git_head_commit", gitRootParams{Root: root}, &res); err != nil {
		return ""
	}
	return res.Commit
}

func (rc *remoteClient) GitHeadText(path string) (string, bool) {
	var res gitHeadTextResult
	if err := rc.conn.call("git_head_text", pathParams{Path: path}, &res); err != nil {
		return "", false
	}
	return res.Text, res.Has
}

func (rc *remoteClient) SearchWorkspace(roots []string, query string, opts treeSearchOptions) ([]treeSearchMatch, int, error) {
	var res searchResult
	err := rc.conn.call("search_workspace", searchParams{
		Roots: roots, Query: query, MatchCase: opts.MatchCase, Regex: opts.Regex,
	}, &res)
	if err != nil {
		return nil, 0, err
	}
	return res.Matches, res.Files, nil
}

func (rc *remoteClient) ReplaceWorkspace(roots []string, query, replacement string, opts treeSearchOptions) ([]replacedFile, int, int, error) {
	var res replaceResult
	err := rc.conn.call("replace_workspace", replaceParams{
		Roots: roots, Query: query, Replacement: replacement,
		MatchCase: opts.MatchCase, Regex: opts.Regex,
	}, &res)
	if err != nil {
		return nil, 0, 0, err
	}
	return res.Changed, res.Matches, res.Files, nil
}

func (rc *remoteClient) ReadReferenceFile(path string) (string, bool) {
	var res referenceFileResult
	if err := rc.conn.call("read_reference_file", pathParams{Path: path}, &res); err != nil {
		return "", false
	}
	return res.Text, res.OK
}

func (rc *remoteClient) ListSessions(cwd string) []pi.SessionInfo {
	var res piSessionsResult
	if err := rc.conn.call("pi_sessions", piSessionsParams{Cwd: cwd}, &res); err != nil {
		return nil
	}
	return res.Sessions
}

// --- watches ---------------------------------------------------------------

func (rc *remoteClient) Watch(root string, onFile func([]mygo.FileEvent), onGit func(), onErr func(error)) error {
	rc.mu.Lock()
	rc.watches[root] = remoteWatchCallbacks{onFile: onFile, onGit: onGit, onErr: onErr}
	rc.mu.Unlock()
	if err := rc.conn.call("watch_start", watchParams{Root: root}, nil); err != nil {
		rc.mu.Lock()
		delete(rc.watches, root)
		rc.mu.Unlock()
		return err
	}
	return nil
}

func (rc *remoteClient) StopWatch(root string) {
	rc.mu.Lock()
	delete(rc.watches, root)
	rc.mu.Unlock()
	_ = rc.conn.notify("watch_stop", watchParams{Root: root})
}

func (rc *remoteClient) handleFileEvents(raw json.RawMessage) {
	var ev fileEventsEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return
	}
	rc.mu.Lock()
	cb := rc.watches[ev.Root]
	rc.mu.Unlock()
	if cb.onFile != nil {
		cb.onFile(ev.Events)
	}
}

func (rc *remoteClient) handleGitEvent(raw json.RawMessage) {
	var ev gitEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return
	}
	rc.mu.Lock()
	cb := rc.watches[ev.Root]
	rc.mu.Unlock()
	if cb.onGit != nil {
		cb.onGit()
	}
}

func (rc *remoteClient) handleWatchError(raw json.RawMessage) {
	var ev watchErrorEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return
	}
	rc.mu.Lock()
	cb := rc.watches[ev.Root]
	delete(rc.watches, ev.Root)
	rc.mu.Unlock()
	if cb.onErr != nil {
		cb.onErr(errors.New(ev.Message))
	}
}

// --- lsp events ------------------------------------------------------------

func (rc *remoteClient) SetLSPDiagnosticsHandler(fn func(path string, revision uint64, ds []lsp.Diagnostic)) {
	rc.mu.Lock()
	rc.lspDiags = fn
	rc.mu.Unlock()
}

func (rc *remoteClient) handleLSPDiagnostics(raw json.RawMessage) {
	var ev lspDiagnosticsEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return
	}
	ds := make([]lsp.Diagnostic, len(ev.Diagnostics))
	for i, d := range ev.Diagnostics {
		ds[i] = lsp.Diagnostic{
			Start:    d.Start,
			End:      d.End,
			Severity: d.Severity,
			Message:  d.Message,
			Source:   d.Source,
		}
	}
	rc.mu.Lock()
	h := rc.lspDiags
	rc.mu.Unlock()
	if h != nil {
		h(ev.Path, ev.Revision, ds)
	}
}

// --- pi --------------------------------------------------------------------

func (rc *remoteClient) StartPi(dir string) (pi.RPCConn, error) {
	var res piStartResult
	if err := rc.conn.call("pi_start", piStartParams{Dir: dir}, &res); err != nil {
		return nil, err
	}
	p := newRemotePiClient(rc, res.Key)
	rc.mu.Lock()
	rc.pis[res.Key] = p
	rc.mu.Unlock()
	return p, nil
}

func (rc *remoteClient) forgetPi(key string) {
	rc.mu.Lock()
	delete(rc.pis, key)
	rc.mu.Unlock()
}

func (rc *remoteClient) piClient(key string) *remotePiClient {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.pis[key]
}

func (rc *remoteClient) handlePiEvent(raw json.RawMessage) {
	var d piEventData
	if err := json.Unmarshal(raw, &d); err != nil {
		return
	}
	if p := rc.piClient(d.Key); p != nil {
		p.event(d.Event)
	}
}

func (rc *remoteClient) handlePiUI(raw json.RawMessage) {
	var d piUIData
	if err := json.Unmarshal(raw, &d); err != nil {
		return
	}
	if p := rc.piClient(d.Key); p != nil {
		p.deliverUI(d.Request)
	}
}

func (rc *remoteClient) handlePiClosed(raw json.RawMessage) {
	var d piClosedData
	if err := json.Unmarshal(raw, &d); err != nil {
		return
	}
	rc.mu.Lock()
	p := rc.pis[d.Key]
	delete(rc.pis, d.Key)
	rc.mu.Unlock()
	if p != nil {
		p.closed(d.Error)
	}
}

// --- terminals -------------------------------------------------------------

func (rc *remoteClient) NewTerminal(dir string) (*terminal.Terminal, error) {
	var res termStartResult
	if err := rc.conn.call("term_start", termStartParams{Dir: dir}, &res); err != nil {
		return nil, err
	}
	tc := newRemoteTermConn(rc, res.ID)
	rc.mu.Lock()
	rc.terms[res.ID] = tc
	rc.mu.Unlock()
	term, err := terminal.New(terminal.Options{
		Conn: tc,
		Font: terminal.Font{Size: 12},
	})
	if err != nil {
		_ = tc.Close()
		return nil, err
	}
	return term, nil
}

func (rc *remoteClient) forgetTerm(id string) {
	rc.mu.Lock()
	delete(rc.terms, id)
	rc.mu.Unlock()
}

func (rc *remoteClient) termConn(id string) *remoteTermConn {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.terms[id]
}

func (rc *remoteClient) handleTermData(raw json.RawMessage) {
	var d termDataData
	if err := json.Unmarshal(raw, &d); err != nil {
		return
	}
	if t := rc.termConn(d.ID); t != nil {
		t.push(d.Data)
	}
}

func (rc *remoteClient) handleTermExit(raw json.RawMessage) {
	var d termExitData
	if err := json.Unmarshal(raw, &d); err != nil {
		return
	}
	rc.mu.Lock()
	t := rc.terms[d.ID]
	delete(rc.terms, d.ID)
	rc.mu.Unlock()
	if t != nil {
		t.exit(d.Code)
	}
}
