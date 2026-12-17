package main

import (
	"sync"
)

// remoteClient's language server operations. The server owns the actual
// language server process and its document state; the client keeps the
// editor logic and calls these in the order its queue asks.
func (rc *remoteClient) PrepareLSP(path, workspace string) (lspPrepareResult, error) {
	var res lspPrepareResult
	err := rc.conn.call("lsp_prepare", lspPrepareParams{Path: path, Workspace: workspace}, &res)
	return res, err
}

func (rc *remoteClient) LSPOpen(session, path, languageID, text string, revision uint64) error {
	return rc.conn.call("lsp_open", lspOpenParams{
		Session: session, Path: path, LanguageID: languageID, Text: text, Revision: revision,
	}, nil)
}

func (rc *remoteClient) LSPCloseDocument(session, path string) error {
	return rc.conn.call("lsp_close_document", lspPathParams{Session: session, Path: path}, nil)
}

func (rc *remoteClient) LSPSave(session, path, text string) error {
	return rc.conn.call("lsp_save", lspSaveParams{Session: session, Path: path, Text: text}, nil)
}

func (rc *remoteClient) LSPCompletion(session, path string, offset, prefixLen int) (lspCompletionResult, error) {
	var res lspCompletionResult
	err := rc.conn.call("lsp_completion", lspPositionParams{
		Session: session, Path: path, Offset: offset, PrefixLen: prefixLen,
	}, &res)
	return res, err
}

func (rc *remoteClient) LSPHover(session, path string, offset int) (lspHoverResult, error) {
	var res lspHoverResult
	err := rc.conn.call("lsp_hover", lspPositionParams{
		Session: session, Path: path, Offset: offset,
	}, &res)
	return res, err
}

func (rc *remoteClient) LSPDefinition(session, path string, offset int) (lspDefinitionResult, error) {
	var res lspDefinitionResult
	err := rc.conn.call("lsp_definition", lspPositionParams{
		Session: session, Path: path, Offset: offset,
	}, &res)
	return res, err
}

func (rc *remoteClient) LSPReferences(session, path string, offset int) (lspReferencesResult, error) {
	var res lspReferencesResult
	err := rc.conn.call("lsp_references", lspPositionParams{
		Session: session, Path: path, Offset: offset,
	}, &res)
	return res, err
}

func (rc *remoteClient) LSPClose(session string) {
	_ = rc.conn.notify("lsp_close", lspSessionParams{Session: session})
}

// remoteLSPServer serializes a remote language server's operations, as the
// local languageServer's queue does, so a document opens before it is asked
// about and changes after it opened.
type remoteLSPServer struct {
	rc      *remoteClient
	session string

	mu    sync.Mutex
	queue []func(*remoteClient, string)
	wake  chan struct{}
	stop  chan struct{}
	once  sync.Once
}

func newRemoteLSPServer(rc *remoteClient, session string) *remoteLSPServer {
	r := &remoteLSPServer{
		rc:      rc,
		session: session,
		wake:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
	}
	go r.run()
	return r
}

func (r *remoteLSPServer) enqueue(op func(*remoteClient, string)) {
	if r == nil || op == nil {
		return
	}
	r.mu.Lock()
	r.queue = append(r.queue, op)
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *remoteLSPServer) run() {
	for {
		select {
		case <-r.stop:
			return
		case <-r.wake:
			for {
				r.mu.Lock()
				if len(r.queue) == 0 {
					r.mu.Unlock()
					break
				}
				op := r.queue[0]
				r.queue = r.queue[1:]
				r.mu.Unlock()
				op(r.rc, r.session)
			}
		}
	}
}

func (r *remoteLSPServer) close() {
	if r == nil {
		return
	}
	r.once.Do(func() { close(r.stop) })
	r.rc.LSPClose(r.session)
}
