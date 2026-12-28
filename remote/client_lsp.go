package remote

import (
	"sync"
)

// Client's language server operations. The server owns the actual
// language server process and its document state; the client keeps the
// editor logic and calls these in the order its queue asks.
func (rc *Client) PrepareLSP(path, workspace string) (LSPPrepareResult, error) {
	return rc.PrepareLSPWithShell(path, workspace, "")
}

// PrepareLSPWithShell prepares a language server on the server after running
// the workspace's shell setup commands there.
func (rc *Client) PrepareLSPWithShell(path, workspace, shell string) (LSPPrepareResult, error) {
	var res LSPPrepareResult
	err := rc.conn.call("lsp_prepare", lspPrepareParams{Path: path, Workspace: workspace, Shell: shell}, &res)
	return res, err
}

func (rc *Client) LSPOpen(session, path, languageID, text string, revision uint64) error {
	return rc.conn.call("lsp_open", lspOpenParams{
		Session: session, Path: path, LanguageID: languageID, Text: text, Revision: revision,
	}, nil)
}

func (rc *Client) LSPCloseDocument(session, path string) error {
	return rc.conn.call("lsp_close_document", lspPathParams{Session: session, Path: path}, nil)
}

func (rc *Client) LSPSave(session, path, text string) error {
	return rc.conn.call("lsp_save", lspSaveParams{Session: session, Path: path, Text: text}, nil)
}

func (rc *Client) LSPCompletion(session, path string, offset, prefixLen int) (LSPCompletionResult, error) {
	var res LSPCompletionResult
	err := rc.conn.call("lsp_completion", lspPositionParams{
		Session: session, Path: path, Offset: offset, PrefixLen: prefixLen,
	}, &res)
	return res, err
}

func (rc *Client) LSPHover(session, path string, offset int) (LSPHoverResult, error) {
	var res LSPHoverResult
	err := rc.conn.call("lsp_hover", lspPositionParams{
		Session: session, Path: path, Offset: offset,
	}, &res)
	return res, err
}

func (rc *Client) LSPDefinition(session, path string, offset int) (LSPDefinitionResult, error) {
	var res LSPDefinitionResult
	err := rc.conn.call("lsp_definition", lspPositionParams{
		Session: session, Path: path, Offset: offset,
	}, &res)
	return res, err
}

func (rc *Client) LSPReferences(session, path string, offset int) (LSPReferencesResult, error) {
	var res LSPReferencesResult
	err := rc.conn.call("lsp_references", lspPositionParams{
		Session: session, Path: path, Offset: offset,
	}, &res)
	return res, err
}

func (rc *Client) LSPImplementations(session, path string, offset int) (LSPImplementationsResult, error) {
	var res LSPImplementationsResult
	err := rc.conn.call("lsp_implementations", lspPositionParams{
		Session: session, Path: path, Offset: offset,
	}, &res)
	return res, err
}

func (rc *Client) LSPWatchedFiles(session string, changes []LSPFileChange) error {
	return rc.conn.call("lsp_watched_files", lspWatchedFilesParams{Session: session, Changes: changes}, nil)
}

func (rc *Client) LSPClose(session string) {
	_ = rc.conn.notify("lsp_close", lspSessionParams{Session: session})
}

// LSPQueue serializes a remote language server's operations, as the
// local languageServer's queue does, so a document opens before it is asked
// about and changes after it opened.
type LSPQueue struct {
	rc      *Client
	session string

	mu    sync.Mutex
	queue []func(*Client, string)
	wake  chan struct{}
	stop  chan struct{}
	once  sync.Once
}

func NewLSPQueue(rc *Client, session string) *LSPQueue {
	r := &LSPQueue{
		rc:      rc,
		session: session,
		wake:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
	}
	go r.run()
	return r
}

func (r *LSPQueue) Enqueue(op func(*Client, string)) {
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

func (r *LSPQueue) run() {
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

func (r *LSPQueue) Close() {
	if r == nil {
		return
	}
	r.once.Do(func() { close(r.stop) })
	r.rc.LSPClose(r.session)
}
