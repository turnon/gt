package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/websocket"

	"github.com/egoist/mygo"
	"github.com/turnon/editor/lib/backend"
	"github.com/turnon/editor/lib/git"
	"github.com/turnon/editor/lib/lsp"
	"github.com/turnon/gt/pi"
	"github.com/turnon/gt/pty"
	layout "github.com/turnon/layout/lib"

	"github.com/turnon/editor/lib/search"
	"github.com/turnon/editor/lib/shellenv"
)

// Config is what gt's command line decides for a headless server.
type Config struct {
	Token    string
	PiBin    string
	PiArgs   []string
	LayoutID string
}

// NewServer prepares the state shared by a server's connections.
func NewServer(cfg Config, cwd string) *Server {
	layoutID := cfg.LayoutID
	if layoutID == "" {
		layoutID = layout.NewUUID7()
	}
	return &Server{
		cfg:              cfg,
		cwd:              cwd,
		token:            cfg.Token,
		configuredModels: pi.ConfiguredModelsFrom(pi.ModelsConfigPath()),
		layoutID:         layoutID,
	}
}

// Server is gt running headless, serving the remote protocol.
type Server struct {
	cfg              Config
	cwd              string
	token            string
	configuredModels []string
	layoutID         string
}

func (srv *Server) Handler() http.Handler {
	ws := websocket.Server{
		Handshake: func(config *websocket.Config, r *http.Request) error {
			if srv.token == "" {
				return nil
			}
			token := r.URL.Query().Get("token")
			if token == "" {
				if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
					token = strings.TrimPrefix(h, "Bearer ")
				}
			}
			if token != srv.token {
				return errors.New("unauthorized")
			}
			return nil
		},
		Handler: websocket.Handler(func(ws *websocket.Conn) {
			ws.MaxPayloadBytes = 64 << 20
			srv.serveConn(ws)
		}),
	}
	mux := http.NewServeMux()
	mux.Handle("/ws", ws)
	return mux
}

type serverConn struct {
	ws *websocket.Conn
}

func (c *serverConn) send(msg remoteMsg) error {
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return websocket.Message.Send(c.ws, string(raw))
}

func (c *serverConn) reply(id int64, result any, err error) {
	msg := remoteMsg{ID: id}
	if err != nil {
		msg.Error = err.Error()
	} else if result != nil {
		raw, merr := json.Marshal(result)
		if merr != nil {
			msg.Error = merr.Error()
		} else {
			msg.Result = raw
		}
	}
	_ = c.send(msg)
}

// serverSession is the state one client connection owns: the pi agents,
// language servers, terminals and file watches it started.
type serverSession struct {
	srv  *Server
	conn *serverConn
	ctx  context.Context
	stop context.CancelFunc

	nextID atomic.Int64

	mu       sync.Mutex
	agents   map[string]*serverPi
	lsps     map[string]*serverLSP
	lspKeys  map[string]string
	terms    map[string]*serverTerm
	watches  map[string]*serverWatch
	searches map[string]context.CancelFunc
}

func (srv *Server) serveConn(ws *websocket.Conn) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &serverSession{
		srv:      srv,
		conn:     &serverConn{ws: ws},
		ctx:      ctx,
		stop:     cancel,
		agents:   map[string]*serverPi{},
		lsps:     map[string]*serverLSP{},
		lspKeys:  map[string]string{},
		terms:    map[string]*serverTerm{},
		watches:  map[string]*serverWatch{},
		searches: map[string]context.CancelFunc{},
	}
	defer s.cleanup()
	for {
		var raw string
		if err := websocket.Message.Receive(ws, &raw); err != nil {
			return
		}
		var msg remoteMsg
		if err := json.Unmarshal([]byte(raw), &msg); err != nil {
			continue
		}
		if msg.ID == 0 {
			s.handleNotification(msg.Method, msg.Params)
			continue
		}
		go func(msg remoteMsg) {
			res, err := s.call(msg.Method, msg.Params)
			s.conn.reply(msg.ID, res, err)
		}(msg)
	}
}

func (s *serverSession) handleNotification(method string, params json.RawMessage) {
	switch method {
	case "term_write", "term_resize", "pi_reply", "cancel_search":
		// Notifications have no answer. Run these now, as their effect is
		// needed before the next request.
		_, _ = s.call(method, params)
	default:
		go func() {
			_, _ = s.call(method, params)
		}()
	}
}

func (s *serverSession) push(event string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	_ = s.conn.send(remoteMsg{Event: event, Data: raw})
}

func decodeParams(raw json.RawMessage, p any) error {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return nil
	}
	return json.Unmarshal(raw, p)
}

// call performs one request or notification.
func (s *serverSession) call(method string, raw json.RawMessage) (any, error) {
	switch method {
	case "hello":
		home, _ := os.UserHomeDir()
		return Hello{
			Cwd:              s.srv.cwd,
			Home:             home,
			ConfiguredModels: s.srv.configuredModels,
			LayoutID:         s.srv.layoutID,
		}, nil

	case "resolve_workspace":
		var p resolveParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		path, err := backend.ResolveWorkspace(p.Input)
		if err != nil {
			return nil, err
		}
		return resolveResult{Path: path}, nil

	case "read_dir":
		var p dirParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		entries, err := backend.ReadDirEntries(p.Dir)
		if err != nil {
			return nil, err
		}
		return dirResult{Entries: entries}, nil

	case "stat":
		var p pathParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		info, err := os.Stat(p.Path)
		if err != nil {
			return nil, err
		}
		return statResult{Dir: info.IsDir(), Size: info.Size()}, nil

	case "read_file":
		var p pathParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(p.Path)
		if err != nil {
			return nil, err
		}
		return readFileResult{Data: data}, nil

	case "write_file_atomic":
		var p writeFileParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		if err := backend.WriteFileAtomic(p.Path, p.Data); err != nil {
			return nil, err
		}
		return nil, nil

	case "rename":
		var p renameParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		if err := backend.RenamePath(p.OldPath, p.NewPath); err != nil {
			return nil, err
		}
		return nil, nil

	case "trash":
		var p pathParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		if err := backend.TrashPath(p.Path); err != nil {
			return nil, err
		}
		return nil, nil

	case "create_file":
		var p pathParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		if err := backend.CreateFile(p.Path); err != nil {
			return nil, err
		}
		return nil, nil

	case "create_dir":
		var p pathParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		if err := backend.CreateDir(p.Path); err != nil {
			return nil, err
		}
		return nil, nil

	case "git_status":
		var p gitRootParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		changes, err := git.Status(s.ctx, p.Root)
		if err != nil {
			return nil, err
		}
		return gitStatusResult{Changes: changes}, nil

	case "git_head_commit":
		var p gitRootParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		commit, err := git.HeadCommit(s.ctx, p.Root)
		if err != nil {
			return nil, err
		}
		return gitHeadCommitResult{Commit: commit}, nil

	case "git_head_state":
		var p gitRootParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		state, err := git.HeadState(s.ctx, p.Root)
		if err != nil {
			return nil, err
		}
		return gitHeadStateResult{State: state}, nil

	case "git_head_text":
		var p pathParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		text, has, err := git.HeadText(s.ctx, p.Path)
		if err != nil {
			return nil, err
		}
		return gitHeadTextResult{Text: text, Has: has}, nil

	case "list_workspace_files":
		var p filesParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return filesResult{Files: search.ListFiles(p.Roots)}, nil

	case "search_workspace":
		var p searchParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		ctx := s.ctx
		if p.SearchID != "" {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(s.ctx)
			s.mu.Lock()
			s.searches[p.SearchID] = cancel
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				delete(s.searches, p.SearchID)
				s.mu.Unlock()
				cancel()
			}()
		}
		matches, files, err := search.SearchContext(ctx, p.Roots, p.Query, search.Options{MatchCase: p.MatchCase, Regex: p.Regex})
		if err != nil {
			return nil, err
		}
		return searchResult{Matches: matches, Files: files}, nil

	case "cancel_search":
		var p searchCancelParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		cancel := s.searches[p.SearchID]
		delete(s.searches, p.SearchID)
		s.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return nil, nil

	case "replace_workspace":
		var p replaceParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		changed, matches, files, err := search.Replace(p.Roots, p.Query, p.Replacement, search.Options{MatchCase: p.MatchCase, Regex: p.Regex})
		if err != nil {
			return nil, err
		}
		return replaceResult{Changed: changed, Matches: matches, Files: files}, nil

	case "read_reference_file":
		var p pathParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		text, ok := backend.ReadReferenceFile(p.Path)
		return referenceFileResult{Text: text, OK: ok}, nil

	case "watch_start":
		var p watchParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.startWatch(p.Root)

	case "watch_stop":
		var p watchParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		s.stopWatch(p.Root)
		return nil, nil

	case "lsp_prepare":
		var p lspPrepareParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return s.prepareLSP(p)
	case "lsp_open":
		var p lspOpenParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.lspOpen(p)
	case "lsp_close_document":
		var p lspPathParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.lspCloseDocument(p)
	case "lsp_save":
		var p lspSaveParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.lspSave(p)
	case "lsp_watched_files":
		var p lspWatchedFilesParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.lspWatchedFiles(p)
	case "lsp_completion":
		var p lspPositionParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return s.lspCompletion(p)
	case "lsp_hover":
		var p lspPositionParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return s.lspHover(p)
	case "lsp_definition":
		var p lspPositionParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return s.lspDefinition(p)
	case "lsp_references":
		var p lspPositionParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return s.lspReferences(p)
	case "lsp_implementations":
		var p lspPositionParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return s.lspImplementations(p)
	case "lsp_close":
		var p lspSessionParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		s.closeLSP(p.Session)
		return nil, nil

	case "pi_start":
		var p piStartParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return s.startPi(p)
	case "pi_command":
		var p piCommandParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return s.piCommand(p)
	case "pi_reply":
		var p piReplyParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.piReply(p)
	case "pi_close":
		var p piKeyParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		s.closePi(p.Key)
		return nil, nil
	case "pi_sessions":
		var p piSessionsParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return piSessionsResult{Sessions: pi.ListSessions(pi.SessionsDirForCwd(p.Cwd))}, nil
	case "pi_search_sessions":
		var p piSearchSessionsParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		groups, matches, err := pi.SearchSessionsContext(context.Background(), pi.SessionsDirForCwd(p.Cwd), p.Query, pi.SessionSearchOptions{
			MatchCase: p.MatchCase, Regex: p.Regex, Roles: p.Roles,
		})
		if err != nil {
			return nil, err
		}
		return piSearchSessionsResult{Groups: groups, Matches: matches}, nil

	case "term_start":
		var p termStartParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return s.startTerm(p)
	case "term_write":
		var p termWriteParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.termWrite(p)
	case "term_resize":
		var p termResizeParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		return nil, s.termResize(p)
	case "term_close":
		var p termKeyParams
		if err := decodeParams(raw, &p); err != nil {
			return nil, err
		}
		s.closeTerm(p.ID)
		return nil, nil
	}
	return nil, fmt.Errorf("unknown method %q", method)
}

func (s *serverSession) cleanup() {
	s.stop()
	s.mu.Lock()
	agents := make([]*serverPi, 0, len(s.agents))
	for _, a := range s.agents {
		agents = append(agents, a)
	}
	s.agents = map[string]*serverPi{}
	lsps := make([]*serverLSP, 0, len(s.lsps))
	for _, l := range s.lsps {
		lsps = append(lsps, l)
	}
	s.lsps = map[string]*serverLSP{}
	terms := make([]*serverTerm, 0, len(s.terms))
	for _, t := range s.terms {
		terms = append(terms, t)
	}
	s.terms = map[string]*serverTerm{}
	for root, w := range s.watches {
		w.cancel()
		delete(s.watches, root)
	}
	s.mu.Unlock()

	for _, t := range terms {
		t.close()
	}
	for _, l := range lsps {
		l.close()
	}
	var wg sync.WaitGroup
	for _, a := range agents {
		wg.Add(1)
		go func(a *serverPi) {
			defer wg.Done()
			a.client.Close()
		}(a)
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}

// --- pi agents --------------------------------------------------------------

type serverPi struct {
	key    string
	client *pi.Client
}

func (s *serverSession) startPi(p piStartParams) (any, error) {
	key := fmt.Sprintf("pi-%d", s.nextID.Add(1))
	cfg := s.srv.cfg
	env, err := shellenv.Run(p.Dir, p.Shell)
	if err != nil {
		return nil, err
	}
	args := pi.WithSystemPrompt(cfg.PiArgs, p.SystemPrompt)
	client, err := pi.StartRPCEnv(cfg.PiBin, args, p.Dir, env)
	if err != nil {
		return nil, err
	}
	a := &serverPi{key: key, client: client}
	s.mu.Lock()
	s.agents[key] = a
	s.mu.Unlock()
	go func() {
		for ev := range client.Events {
			s.push("pi_event", piEventData{Key: key, Event: ev})
		}
	}()
	go func() {
		for req := range client.UI {
			s.push("pi_ui", piUIData{Key: key, Request: req})
		}
	}()
	go func() {
		<-client.ReadDone
		s.mu.Lock()
		if s.agents[key] == a {
			delete(s.agents, key)
		}
		s.mu.Unlock()
		s.push("pi_closed", piClosedData{Key: key})
	}()
	return piStartResult{Key: key}, nil
}

func (s *serverSession) piAt(key string) *serverPi {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agents[key]
}

func (s *serverSession) piCommand(p piCommandParams) (any, error) {
	a := s.piAt(p.Key)
	if a == nil {
		return nil, errors.New("pi is not running")
	}
	resp, err := a.client.Command(p.Type, p.Fields)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func (s *serverSession) piReply(p piReplyParams) error {
	a := s.piAt(p.Key)
	if a == nil {
		return errors.New("pi is not running")
	}
	return a.client.Reply(p.Record)
}

func (s *serverSession) closePi(key string) {
	s.mu.Lock()
	a := s.agents[key]
	delete(s.agents, key)
	s.mu.Unlock()
	if a != nil {
		a.client.Close()
	}
}

// --- language servers -------------------------------------------------------

type serverLSP struct {
	ready  chan struct{}
	client *lsp.Client
	err    error
}

func (l *serverLSP) wait(ctx context.Context) (*lsp.Client, error) {
	select {
	case <-l.ready:
		if l.err != nil {
			return nil, l.err
		}
		if l.client == nil {
			return nil, errors.New("language server is not running")
		}
		return l.client, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *serverLSP) close() {
	<-l.ready
	if l.client != nil {
		l.client.Close()
	}
}

func (s *serverSession) prepareLSP(p lspPrepareParams) (any, error) {
	language, ok := lsp.LanguageIDForPath(p.Path)
	if !ok || !lsp.SupportsLanguage(language) {
		return LSPPrepareResult{}, nil
	}
	root := lsp.ProjectRoot(p.Path, p.Workspace, language)
	workspace := p.Workspace
	if workspace == "" {
		workspace = root
	}
	env, err := shellenv.Run(workspace, p.Shell)
	if err != nil {
		return nil, err
	}
	if env == nil {
		env, _ = shellenv.Environment(workspace)
	}
	env = lsp.ServerEnv(language, env)
	command, args, ok := lsp.ServerCommandEnvForRoot(language, root, env)
	if !ok {
		return LSPPrepareResult{Hint: lsp.ServerHint(language)}, nil
	}
	key := command + "\x00" + root
	s.mu.Lock()
	if session := s.lspKeys[key]; session != "" {
		s.mu.Unlock()
		return LSPPrepareResult{OK: true, Session: session, Root: root, Language: language}, nil
	}
	session := fmt.Sprintf("lsp-%d", s.nextID.Add(1))
	l := &serverLSP{ready: make(chan struct{})}
	s.lsps[session] = l
	s.lspKeys[key] = session
	s.mu.Unlock()
	go func() {
		client, err := lsp.Start(s.ctx, lsp.Config{
			Command:       command,
			Args:          args,
			Dir:           root,
			Env:           env,
			Stderr:        os.Stderr,
			ClientName:    "gt",
			ClientVersion: "0.1.0",
			Timeout:       30 * time.Second,
			OnDiagnostics: func(path string, revision uint64, ds []lsp.Diagnostic) {
				out := make([]remoteDiagnostic, len(ds))
				for i, d := range ds {
					out[i] = remoteDiagnostic{
						Start: d.Start, End: d.End, Severity: d.Severity,
						Message: d.Message, Source: d.Source,
					}
				}
				s.push("lsp_diagnostics", lspDiagnosticsEvent{
					Path: path, Revision: revision, Diagnostics: out,
				})
			},
		})
		l.client = client
		l.err = err
		close(l.ready)
		if err != nil && s.ctx.Err() == nil {
			fmt.Fprintf(os.Stderr, "gt: language server for %s: %v\n", root, err)
		}
	}()
	return LSPPrepareResult{OK: true, Session: session, Root: root, Language: language}, nil
}

func (s *serverSession) lspAt(session string) (*serverLSP, error) {
	s.mu.Lock()
	l := s.lsps[session]
	s.mu.Unlock()
	if l == nil {
		return nil, errors.New("no language server session " + session)
	}
	return l, nil
}

func (s *serverSession) lspClient(session string) (*lsp.Client, error) {
	l, err := s.lspAt(session)
	if err != nil {
		return nil, err
	}
	return l.wait(s.ctx)
}

func (s *serverSession) closeLSP(session string) {
	s.mu.Lock()
	l := s.lsps[session]
	delete(s.lsps, session)
	for key, id := range s.lspKeys {
		if id == session {
			delete(s.lspKeys, key)
		}
	}
	s.mu.Unlock()
	if l != nil {
		go l.close()
	}
}

func (s *serverSession) lspOpen(p lspOpenParams) error {
	c, err := s.lspClient(p.Session)
	if err != nil {
		return err
	}
	return c.Open(p.Path, p.LanguageID, p.Text, p.Revision)
}

func (s *serverSession) lspCloseDocument(p lspPathParams) error {
	c, err := s.lspClient(p.Session)
	if err != nil {
		return err
	}
	return c.CloseDocument(p.Path)
}

func (s *serverSession) lspSave(p lspSaveParams) error {
	c, err := s.lspClient(p.Session)
	if err != nil {
		return err
	}
	return c.Save(p.Path, p.Text)
}

func (s *serverSession) lspWatchedFiles(p lspWatchedFilesParams) error {
	c, err := s.lspClient(p.Session)
	if err != nil {
		return err
	}
	changes := make([]lsp.FileEvent, len(p.Changes))
	for i, ch := range p.Changes {
		changes[i] = lsp.FileEvent{URI: lsp.PathToURI(ch.Path), Type: ch.Type}
	}
	return c.DidChangeWatchedFiles(changes)
}

func (s *serverSession) lspCompletion(p lspPositionParams) (any, error) {
	c, err := s.lspClient(p.Session)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	items, err := c.Completion(ctx, p.Path, p.Offset)
	if err != nil {
		return nil, err
	}
	start := -1
	if len(items) > 0 && items[0].TextEdit != nil {
		if off, ok := c.Offset(p.Path, items[0].TextEdit.Range.Start); ok {
			start = off
		}
	}
	return LSPCompletionResult{Items: items, Start: start}, nil
}

func (s *serverSession) lspHover(p lspPositionParams) (any, error) {
	c, err := s.lspClient(p.Session)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	h, err := c.Hover(ctx, p.Path, p.Offset)
	if err != nil || h == nil {
		return LSPHoverResult{}, nil
	}
	text := h.Text()
	if text == "" {
		return LSPHoverResult{}, nil
	}
	start, end := p.Offset, p.Offset
	if h.Range != nil {
		if off, ok := c.Offset(p.Path, h.Range.Start); ok {
			start = off
		}
		if off, ok := c.Offset(p.Path, h.Range.End); ok {
			end = off
		}
	}
	return LSPHoverResult{Text: text, Start: start, End: end}, nil
}

func (s *serverSession) lspDefinition(p lspPositionParams) (any, error) {
	c, err := s.lspClient(p.Session)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	locs, err := c.Definition(ctx, p.Path, p.Offset)
	if err != nil {
		return nil, err
	}
	res := LSPDefinitionResult{Locations: locs, Encoding: c.Encoding()}
	if len(locs) > 0 {
		res.Self = lsp.DefinitionIsSelf(c, p.Path, locs[0], p.Offset)
	}
	return res, nil
}

func (s *serverSession) lspReferences(p lspPositionParams) (any, error) {
	c, err := s.lspClient(p.Session)
	if err != nil {
		return nil, err
	}
	// jdtls builds its search index on the first cross-file reference query.
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
	defer cancel()
	locs, err := c.References(ctx, p.Path, p.Offset, false)
	if err != nil {
		return nil, err
	}
	return LSPReferencesResult{Locations: locs, Encoding: c.Encoding()}, nil
}

func (s *serverSession) lspImplementations(p lspPositionParams) (any, error) {
	c, err := s.lspClient(p.Session)
	if err != nil {
		return nil, err
	}
	if !c.Capabilities().HasImplementation() {
		return LSPImplementationsResult{Encoding: c.Encoding()}, nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
	defer cancel()
	locs, err := c.Implementation(ctx, p.Path, p.Offset)
	if err != nil {
		return nil, err
	}
	return LSPImplementationsResult{Locations: locs, Encoding: c.Encoding(), Supported: true}, nil
}

// --- terminals --------------------------------------------------------------

type serverTerm struct {
	id  string
	pty pty.ServerPTY

	mu       sync.Mutex
	closed   bool
	closeOne sync.Once
}

func (t *serverTerm) close() {
	t.closeOne.Do(func() {
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
		_ = t.pty.Close()
	})
}

func (s *serverSession) startTerm(p termStartParams) (any, error) {
	id := fmt.Sprintf("term-%d", s.nextID.Add(1))
	pty, err := pty.StartServerShellWithCommands(p.Dir, p.Shell, p.Cols, p.Rows)
	if err != nil {
		return nil, err
	}
	t := &serverTerm{id: id, pty: pty}
	s.mu.Lock()
	s.terms[id] = t
	s.mu.Unlock()
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 32*1024)
		for {
			n, err := pty.Read(buf)
			if n > 0 {
				data := append([]byte(nil), buf[:n]...)
				s.push("term_data", termDataData{ID: id, Data: data})
			}
			if err != nil {
				break
			}
		}
	}()
	go func() {
		code, _ := pty.Wait()
		// Let what the shell wrote before exiting drain to the client before
		// the exit event, as a terminal shows its last output.
		select {
		case <-readDone:
		case <-time.After(200 * time.Millisecond):
		}
		t.close()
		s.mu.Lock()
		if s.terms[id] == t {
			delete(s.terms, id)
		}
		s.mu.Unlock()
		s.push("term_exit", termExitData{ID: id, Code: code})
	}()
	return termStartResult{ID: id}, nil
}

func (s *serverSession) termAt(id string) *serverTerm {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.terms[id]
}

func (s *serverSession) termWrite(p termWriteParams) error {
	t := s.termAt(p.ID)
	if t == nil {
		return errors.New("no terminal " + p.ID)
	}
	_, err := t.pty.Write(p.Data)
	return err
}

func (s *serverSession) termResize(p termResizeParams) error {
	t := s.termAt(p.ID)
	if t == nil {
		return errors.New("no terminal " + p.ID)
	}
	return t.pty.Resize(p.Cols, p.Rows, p.CellW, p.CellH)
}

func (s *serverSession) closeTerm(id string) {
	s.mu.Lock()
	t := s.terms[id]
	delete(s.terms, id)
	s.mu.Unlock()
	if t != nil {
		t.close()
	}
}

// --- file watches -----------------------------------------------------------

type serverWatch struct {
	cancel context.CancelFunc
}

func (s *serverSession) startWatch(root string) error {
	prev, err := snapshotTree(root)
	if err != nil {
		return fmt.Errorf("Cannot watch %s: %v", root, err)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	w := &serverWatch{cancel: cancel}
	s.mu.Lock()
	if old := s.watches[root]; old != nil {
		old.cancel()
	}
	s.watches[root] = w
	s.mu.Unlock()
	go s.watchLoop(ctx, root, w, prev)
	return nil
}

func (s *serverSession) stopWatch(root string) {
	s.mu.Lock()
	w := s.watches[root]
	delete(s.watches, root)
	s.mu.Unlock()
	if w != nil {
		w.cancel()
	}
}

type watchEntry struct {
	rel  string
	dir  bool
	size int64
	mod  int64
}

func snapshotTree(root string) (map[string]watchEntry, error) {
	out := map[string]watchEntry{}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return out, err
	}
	// ancestors are the folders on the walk's path, so a link back up the
	// tree cannot loop; a link to another folder is followed as the tree and
	// search follow it, with its files under the path through the link.
	ancestors := map[string]bool{}
	var walk func(realDir, rel string)
	walk = func(realDir, rel string) {
		if ancestors[realDir] {
			return
		}
		ancestors[realDir] = true
		defer delete(ancestors, realDir)
		entries, err := os.ReadDir(realDir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			relSlash := name
			if rel != "" {
				relSlash = rel + "/" + name
			}
			full := filepath.Join(realDir, name)
			isLink := entry.Type()&os.ModeSymlink != 0
			info, err := entry.Info()
			if isLink {
				info, err = os.Stat(full)
			}
			if err != nil {
				if isLink {
					// A dangling link is still listed, as a file.
					if linfo, lerr := os.Lstat(full); lerr == nil && !search.Ignored(relSlash, false) {
						out[relSlash] = watchEntry{rel: relSlash, size: linfo.Size(), mod: linfo.ModTime().UnixNano()}
					}
				}
				continue
			}
			isDir := info.IsDir()
			if search.Ignored(relSlash, isDir) {
				continue
			}
			out[relSlash] = watchEntry{
				rel:  relSlash,
				dir:  isDir,
				size: info.Size(),
				mod:  info.ModTime().UnixNano(),
			}
			if !isDir {
				continue
			}
			if isLink {
				resolved, err := filepath.EvalSymlinks(full)
				if err != nil || ancestors[resolved] {
					continue
				}
				walk(resolved, relSlash)
				continue
			}
			if !ancestors[full] {
				walk(full, relSlash)
			}
		}
	}
	walk(realRoot, "")
	return out, nil
}

func diffTree(prev, next map[string]watchEntry) []mygo.FileEvent {
	var events []mygo.FileEvent
	for path, old := range prev {
		if _, ok := next[path]; !ok {
			events = append(events, mygo.FileEvent{Op: mygo.FileRemove, Path: old.rel, IsDir: old.dir})
		}
	}
	for path, cur := range next {
		old, ok := prev[path]
		if !ok {
			events = append(events, mygo.FileEvent{Op: mygo.FileCreate, Path: cur.rel, IsDir: cur.dir})
			continue
		}
		if !cur.dir && (old.size != cur.size || old.mod != cur.mod) {
			events = append(events, mygo.FileEvent{Op: mygo.FileWrite, Path: cur.rel})
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].Path < events[j].Path })
	return events
}

func (s *serverSession) watchLoop(ctx context.Context, root string, w *serverWatch, prev map[string]watchEntry) {
	defer func() {
		s.mu.Lock()
		if s.watches[root] == w {
			delete(s.watches, root)
		}
		s.mu.Unlock()
	}()
	lastCommit, _ := git.HeadState(ctx, root)
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	ticks := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ticks++
			next, err := snapshotTree(root)
			if err != nil {
				s.push("watch_error", watchErrorEvent{Root: root, Message: fmt.Sprintf("Watching %s stopped: %v", root, err)})
				return
			}
			if events := diffTree(prev, next); len(events) > 0 {
				prev = next
				s.push("file_events", fileEventsEvent{Root: root, Events: events})
				if commit, err := git.HeadState(ctx, root); err == nil && commit != lastCommit {
					lastCommit = commit
					s.push("git_event", gitEvent{Root: root})
				}
				continue
			}
			prev = next
			if ticks%4 == 0 {
				if commit, err := git.HeadState(ctx, root); err == nil && commit != lastCommit {
					lastCommit = commit
					s.push("git_event", gitEvent{Root: root})
				}
			}
		}
	}
}
