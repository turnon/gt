package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrClosed is what a request made on a closed connection fails with.
var ErrClosed = errors.New("lsp: connection closed")

// maxMessageSize bounds the body of one protocol message: a server that
// sends more is broken, and the client must not follow it into memory.
const maxMessageSize = 128 << 20

// ProcessConfig starts a language server as a child process.
type ProcessConfig struct {
	Command string
	Args    []string
	Dir     string
	Env     []string
	Stderr  io.Writer
}

// Conn is a JSON-RPC 2.0 connection with LSP's Content-Length framing,
// over a child process's stdio, or any reader and writer a test gives it.
type Conn struct {
	proc   *exec.Cmd
	stdin  io.WriteCloser
	stdout io.Reader

	writeMu sync.Mutex

	mu       sync.Mutex
	nextID   int64
	pending  map[int64]chan rpcResult
	stopping bool
	err      error

	handlersMu    sync.RWMutex
	requests      map[string]RequestHandler
	notifications map[string]NotificationHandler

	done      chan struct{}
	doneOnce  sync.Once
	closeOnce sync.Once
}

// RequestHandler answers a request a server makes of the client.
type RequestHandler func(params json.RawMessage) (any, error)

// NotificationHandler sees a notification a server sends.
type NotificationHandler func(params json.RawMessage)

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *ResponseError  `json:"error,omitempty"`
}

type rpcResult struct {
	result json.RawMessage
	err    error
}

// startProcess starts a language server and the connection to it.
func startProcess(cfg ProcessConfig) (*Conn, error) {
	if cfg.Command == "" {
		return nil, errors.New("lsp: no server command")
	}
	cmd := exec.Command(cfg.Command, cfg.Args...)
	cmd.Dir = cfg.Dir
	if len(cfg.Env) > 0 {
		cmd.Env = append(os.Environ(), cfg.Env...)
	}
	if cfg.Stderr != nil {
		cmd.Stderr = cfg.Stderr
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("lsp: open stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("lsp: open stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("lsp: start %s: %w", cfg.Command, err)
	}
	c := newConn(stdout, stdin)
	c.proc = cmd
	go c.readLoop()
	go c.wait()
	return c, nil
}

// newConn makes a connection over r and w, which tests use with pipes.
func newConn(r io.Reader, w io.WriteCloser) *Conn {
	return &Conn{
		stdout:        r,
		stdin:         w,
		pending:       map[int64]chan rpcResult{},
		requests:      map[string]RequestHandler{},
		notifications: map[string]NotificationHandler{},
		done:          make(chan struct{}),
	}
}

// SetRequestHandler answers requests of method. A server request without
// a handler gets method-not-found.
func (c *Conn) SetRequestHandler(method string, h RequestHandler) {
	c.handlersMu.Lock()
	defer c.handlersMu.Unlock()
	if h == nil {
		delete(c.requests, method)
		return
	}
	c.requests[method] = h
}

// SetNotificationHandler sees notifications of method. They are called in
// order, on the read loop, so a handler must not block.
func (c *Conn) SetNotificationHandler(method string, h NotificationHandler) {
	c.handlersMu.Lock()
	defer c.handlersMu.Unlock()
	if h == nil {
		delete(c.notifications, method)
		return
	}
	c.notifications[method] = h
}

// Done closes when the server exits, or the connection closes.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why the connection closed, when it was not asked to.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *Conn) closed() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func (c *Conn) readLoop() {
	r := bufio.NewReaderSize(c.stdout, 64*1024)
	for {
		body, err := readMessage(r)
		if err != nil {
			if !errors.Is(err, io.EOF) && !c.isStopping() {
				c.fail(fmt.Errorf("lsp: read: %w", err))
			}
			c.finish()
			return
		}
		var m rpcMessage
		if err := json.Unmarshal(body, &m); err != nil {
			c.fail(fmt.Errorf("lsp: decode message: %w", err))
			c.finish()
			return
		}
		c.dispatch(m)
	}
}

func (c *Conn) dispatch(m rpcMessage) {
	hasID := len(m.ID) > 0 && !bytes.Equal(bytes.TrimSpace(m.ID), []byte("null"))
	if m.Method != "" {
		if hasID {
			go c.handleRequest(m)
			return
		}
		c.handlersMu.RLock()
		h := c.notifications[m.Method]
		c.handlersMu.RUnlock()
		if h != nil {
			h(m.Params)
		}
		return
	}
	if !hasID {
		return
	}
	id, err := strconv.ParseInt(string(bytes.TrimSpace(m.ID)), 10, 64)
	if err != nil {
		return
	}
	c.mu.Lock()
	ch := c.pending[id]
	if ch != nil {
		delete(c.pending, id)
	}
	c.mu.Unlock()
	if ch == nil {
		return
	}
	var resErr error
	if m.Error != nil {
		resErr = m.Error
	}
	ch <- rpcResult{result: m.Result, err: resErr}
}

func (c *Conn) handleRequest(m rpcMessage) {
	c.handlersMu.RLock()
	h := c.requests[m.Method]
	c.handlersMu.RUnlock()
	if h == nil {
		c.reply(m.ID, nil, &ResponseError{Code: -32601, Message: "method not found: " + m.Method})
		return
	}
	result, err := h(m.Params)
	if err != nil {
		c.reply(m.ID, nil, &ResponseError{Code: -32603, Message: err.Error()})
		return
	}
	c.reply(m.ID, result, nil)
}

func (c *Conn) reply(id json.RawMessage, result any, rerr *ResponseError) {
	msg := map[string]any{"jsonrpc": JSONRPCVersion, "id": id}
	if rerr != nil {
		msg["error"] = rerr
	} else if result == nil {
		msg["result"] = nil
	} else {
		msg["result"] = result
	}
	_ = c.writeMessage(msg)
}

// Request sends a request and waits for its response.
func (c *Conn) Request(ctx context.Context, method string, params, result any) error {
	if c.closed() {
		return ErrClosed
	}
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan rpcResult, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	msg := map[string]any{"jsonrpc": JSONRPCVersion, "id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	if err := c.writeMessage(msg); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return err
	}

	select {
	case res := <-ch:
		if res.err != nil {
			return res.err
		}
		if result != nil && len(res.result) > 0 && !bytes.Equal(bytes.TrimSpace(res.result), []byte("null")) {
			if err := json.Unmarshal(res.result, result); err != nil {
				return fmt.Errorf("lsp: decode %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	case <-c.done:
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		if err := c.Err(); err != nil {
			return err
		}
		return ErrClosed
	}
}

// Notify sends a notification, which has no response.
func (c *Conn) Notify(method string, params any) error {
	if c.closed() {
		return ErrClosed
	}
	msg := map[string]any{"jsonrpc": JSONRPCVersion, "method": method}
	if params != nil {
		msg["params"] = params
	}
	return c.writeMessage(msg)
}

func (c *Conn) writeMessage(v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("lsp: encode message: %w", err)
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	payload := make([]byte, 0, len(header)+len(body))
	payload = append(payload, header...)
	payload = append(payload, body...)
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed() {
		return ErrClosed
	}
	for len(payload) > 0 {
		n, err := c.stdin.Write(payload)
		if err != nil {
			return fmt.Errorf("lsp: write: %w", err)
		}
		payload = payload[n:]
	}
	return nil
}

func readMessage(r *bufio.Reader) ([]byte, error) {
	length := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimSuffix(line, "\n")
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 {
			return nil, fmt.Errorf("lsp: bad Content-Length %q", value)
		}
		length = n
	}
	if length < 0 {
		return nil, errors.New("lsp: message without Content-Length")
	}
	if length > maxMessageSize {
		return nil, fmt.Errorf("lsp: message of %d bytes is too large", length)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

func (c *Conn) wait() {
	var err error
	if c.proc != nil {
		err = c.proc.Wait()
	}
	c.mu.Lock()
	stopping := c.stopping
	c.mu.Unlock()
	if err != nil && !stopping {
		c.fail(fmt.Errorf("lsp: server exited: %w", err))
	}
	c.finish()
}

func (c *Conn) isStopping() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopping
}

func (c *Conn) fail(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	c.mu.Unlock()
}

func (c *Conn) finish() {
	c.doneOnce.Do(func() {
		close(c.done)
		c.mu.Lock()
		pending := c.pending
		c.pending = map[int64]chan rpcResult{}
		err := c.err
		c.mu.Unlock()
		if err == nil {
			err = ErrClosed
		}
		for _, ch := range pending {
			select {
			case ch <- rpcResult{err: err}:
			default:
			}
		}
	})
}

// Close shuts the server down: it asks shutdown, sends exit, and waits
// for the process, killing it as the context ends.
func (c *Conn) Close(ctx context.Context) error {
	var err error
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.stopping = true
		c.mu.Unlock()

		if c.proc != nil && !c.closed() {
			reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = c.Request(reqCtx, "shutdown", nil, nil)
			cancel()
			_ = c.Notify("exit", nil)
		}
		_ = c.stdin.Close()

		select {
		case <-c.done:
		case <-ctx.Done():
			if c.proc != nil && c.proc.Process != nil {
				_ = c.proc.Process.Kill()
			}
			<-c.done
			err = ctx.Err()
		case <-time.After(5 * time.Second):
			if c.proc != nil && c.proc.Process != nil {
				_ = c.proc.Process.Kill()
			}
			<-c.done
		}
	})
	if err != nil {
		return err
	}
	return c.Err()
}
