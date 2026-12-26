package pi

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Response is the reply to a single RPC command.
type Response struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Command string          `json:"command"`
	Success bool            `json:"success"`
	Error   string          `json:"error"`
	Data    json.RawMessage `json:"data"`
}

// Usage mirrors the provider token/cost accounting block.
type Usage struct {
	Input       int `json:"input"`
	Output      int `json:"output"`
	Reasoning   int `json:"reasoning"`
	CacheRead   int `json:"cacheRead"`
	CacheWrite  int `json:"cacheWrite"`
	TotalTokens int `json:"totalTokens"`
	Cost        struct {
		Input      float64 `json:"input"`
		Output     float64 `json:"output"`
		CacheRead  float64 `json:"cacheRead"`
		CacheWrite float64 `json:"cacheWrite"`
		Total      float64 `json:"total"`
	} `json:"cost"`
}

// AssistantMessageEvent is the delta record nested inside message_update events.
type AssistantMessageEvent struct {
	Type         string          `json:"type"`
	ContentIndex int             `json:"contentIndex"`
	Delta        string          `json:"delta"`
	Content      string          `json:"content"`
	ID           string          `json:"id"`
	ToolName     string          `json:"toolName"`
	ToolCall     json.RawMessage `json:"toolCall"`
	Reason       string          `json:"reason"`
	Error        json.RawMessage `json:"error"`
}

// Event is one stdout record that is not a command response.
type Event struct {
	Type string `json:"type"`

	Message             json.RawMessage        `json:"message"`
	Usage               *Usage                 `json:"usage"`
	AssistantMessageEvt *AssistantMessageEvent `json:"assistantMessageEvent"`

	ToolCallID    string          `json:"toolCallId"`
	ToolName      string          `json:"toolName"`
	Args          json.RawMessage `json:"args"`
	Result        json.RawMessage `json:"result"`
	PartialResult json.RawMessage `json:"partialResult"`
	IsError       bool            `json:"isError"`
	DurationMs    int64           `json:"durationMs"`

	Aborted   bool `json:"aborted"`
	WillRetry bool `json:"willRetry"`

	Attempt      int    `json:"attempt"`
	MaxAttempts  int    `json:"maxAttempts"`
	DelayMs      int64  `json:"delayMs"`
	ErrorMessage string `json:"errorMessage"`
	FinalError   string `json:"finalError"`
	Success      *bool  `json:"success"`

	Steering []string `json:"steering"`
	FollowUp []string `json:"followUp"`

	Reason string `json:"reason"`

	ID            string `json:"id"`
	Delta         string `json:"delta"`
	Level         string `json:"level"`
	Name          string `json:"name"`
	Source        string `json:"source"`
	ExtensionPath string `json:"extensionPath"`
	EventName     string `json:"event"`
	Error         string `json:"error"`

	// Resp is set for unsolicited command responses (for example a JSON parse error).
	Resp *Response `json:"-"`
}

// Message is a subset of the shared AgentMessage types.
type Message struct {
	Role         string          `json:"role"`
	Content      json.RawMessage `json:"content"`
	StopReason   string          `json:"stopReason"`
	ErrorMessage string          `json:"errorMessage"`
	Usage        *Usage          `json:"usage"`
	Command      string          `json:"command"`
	Output       string          `json:"output"`
	ExitCode     *int            `json:"exitCode"`
	Cancelled    bool            `json:"cancelled"`
	Truncated    bool            `json:"truncated"`
	ToolCallID   string          `json:"toolCallId"`
	ToolName     string          `json:"toolName"`
	IsError      bool            `json:"isError"`
	Summary      string          `json:"summary"`
	TokensBefore int             `json:"tokensBefore"`
	Timestamp    float64         `json:"timestamp"`
	DurationMs   int64           `json:"durationMs"`
}

// Block is a content block inside a message.
type Block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// Blocks decodes a message content value into content blocks.
func (m *Message) Blocks() []Block {
	raw := m.Content
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return []Block{{Type: "text", Text: s}}
	}
	var blocks []Block
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil
	}
	return blocks
}

// Text returns the concatenated text content of the message.
func (m *Message) Text() string {
	var out string
	for _, b := range m.Blocks() {
		if b.Type == "text" {
			out += b.Text
		}
	}
	return out
}

// RPCConn is the connection an agent speaks pi's JSONL RPC over: a child
// process's pipes, or a remote server's WebSocket.
type RPCConn interface {
	Command(cmdType string, fields map[string]any) (*Response, error)
	Reply(record map[string]any) error
	Close()
	Closed() bool
	EventsChan() <-chan Event
	UIChan() <-chan ExtensionUIRequest
	ReadDoneChan() <-chan struct{}
}

// Client is a long-lived pi RPC child process.
type Client struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser

	writeMu sync.Mutex

	mu          sync.Mutex
	pending     map[string]chan *Response
	nextID      int
	stdinClosed bool

	Events chan Event
	UI     chan ExtensionUIRequest
	Err    chan error
	Done   chan struct{}
	// ReadDone closes once stdout has been fully drained after the process exits.
	ReadDone chan struct{}
}

// WithSystemPrompt appends prompt to pi's system prompt when it is non-empty,
// without modifying args.
func WithSystemPrompt(args []string, prompt string) []string {
	if strings.TrimSpace(prompt) == "" {
		return args
	}
	out := make([]string, 0, len(args)+2)
	out = append(out, args...)
	out = append(out, "--append-system-prompt", prompt)
	return out
}

// StartRPC launches pi in RPC mode in dir and begins reading its stdout.
func StartRPC(bin string, args []string, dir string) (*Client, error) {
	return StartRPCEnv(bin, args, dir, nil)
}

// StartRPCEnv is StartRPC with an explicit environment, as nil for the
// process's own. It runs pi with the environment a workspace's shell setup
// command left behind.
func StartRPCEnv(bin string, args []string, dir string, env []string) (*Client, error) {
	c := &Client{
		pending:  make(map[string]chan *Response),
		Events:   make(chan Event, 512),
		UI:       make(chan ExtensionUIRequest, 32),
		Err:      make(chan error, 8),
		Done:     make(chan struct{}),
		ReadDone: make(chan struct{}),
	}

	binPath := bin
	if env != nil {
		binPath = lookPathInEnv(bin, env)
	}
	cmd := exec.Command(binPath, args...)
	if binPath != bin {
		cmd.Args[0] = bin
	}
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open stdout: %w", err)
	}
	// stdout carries protocol records only; diagnostics stay on stderr.
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", bin, err)
	}

	c.cmd = cmd
	c.stdin = stdin

	go c.readLoop(stdout)
	go c.waitLoop()
	return c, nil
}

// lookPathInEnv finds a command on the PATH of an explicit environment, so
// a shell setup command that changes PATH changes the pi executable used.
func lookPathInEnv(name string, env []string) string {
	if name == "" || strings.ContainsRune(name, '/') || strings.ContainsRune(name, os.PathSeparator) {
		return name
	}
	path := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	if path == "" {
		return name
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, name)
		info, err := os.Stat(p)
		if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p
		}
	}
	return name
}

func (c *Client) waitLoop() {
	err := c.cmd.Wait()
	close(c.Done)
	if err != nil {
		select {
		case c.Err <- err:
		default:
		}
	}
}

// readLoop splits stdout strictly on LF, as required by the JSONL framing rules.
func (c *Client) readLoop(r io.Reader) {
	defer close(c.ReadDone) // runs last: after Events/UI are closed and drained
	defer close(c.Events)
	defer close(c.UI)

	br := bufio.NewReaderSize(r, 64*1024)
	for {
		line, readErr := br.ReadBytes('\n')
		line = trimLineEnd(line)
		if len(line) > 0 {
			if err := c.dispatch(line); err != nil && readErr == nil {
				select {
				case c.Events <- Event{Type: "client_error", Error: err.Error()}:
				default:
				}
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				select {
				case c.Err <- readErr:
				default:
				}
			}
			return
		}
	}
}

// dispatch decodes one record and routes it to the right consumer.
func (c *Client) dispatch(line []byte) error {
	var probe struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if err := json.Unmarshal(line, &probe); err != nil {
		return fmt.Errorf("decode record: %w", err)
	}

	switch probe.Type {
	case "response":
		var resp Response
		if err := json.Unmarshal(line, &resp); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
		if resp.ID != "" {
			c.mu.Lock()
			ch, ok := c.pending[resp.ID]
			if ok {
				delete(c.pending, resp.ID)
			}
			c.mu.Unlock()
			if ok {
				ch <- &resp
				return nil
			}
		}
		c.Events <- Event{Type: "response", Resp: &resp, ID: resp.ID}
		return nil

	case "extension_ui_request":
		var req ExtensionUIRequest
		if err := json.Unmarshal(line, &req); err != nil {
			return fmt.Errorf("decode extension_ui_request: %w", err)
		}
		c.UI <- req
		return nil
	}

	var ev Event
	if err := json.Unmarshal(line, &ev); err != nil {
		return fmt.Errorf("decode event %q: %w", probe.Type, err)
	}
	c.Events <- ev
	return nil
}

func trimLineEnd(line []byte) []byte {
	for len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
		line = line[:len(line)-1]
	}
	return line
}

func (c *Client) writeRecord(v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.Closed() {
		return errors.New("pi stdin is closed")
	}
	_, err = c.stdin.Write(payload)
	return err
}

// Command sends one command and waits for its correlated response.
func (c *Client) Command(cmdType string, fields map[string]any) (*Response, error) {
	record := make(map[string]any, len(fields)+2)
	for k, v := range fields {
		record[k] = v
	}
	record["type"] = cmdType

	c.mu.Lock()
	c.nextID++
	id := strconv.Itoa(c.nextID)
	ch := make(chan *Response, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	record["id"] = id

	if err := c.writeRecord(record); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}

	select {
	case resp := <-ch:
		return resp, nil
	case <-c.Done:
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, fmt.Errorf("pi exited before answering %q", cmdType)
	}
}

// Reply sends a record without waiting for a response (extension UI answers).
func (c *Client) Reply(record map[string]any) error {
	return c.writeRecord(record)
}

// Close asks pi to shut down and waits for a clean exit.
func (c *Client) Close() {
	c.mu.Lock()
	if !c.stdinClosed {
		c.stdinClosed = true
		_ = c.stdin.Close()
	}
	c.mu.Unlock()

	select {
	case <-c.Done:
		return
	case <-time.After(10 * time.Second):
	}

	if c.cmd.Process != nil {
		_ = c.cmd.Process.Signal(os.Interrupt)
		select {
		case <-c.Done:
			return
		case <-time.After(3 * time.Second):
			_ = c.cmd.Process.Kill()
		}
	}
	<-c.Done
}

// Closed reports whether stdin to pi has already been closed.
func (c *Client) Closed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stdinClosed
}

// EventsChan is the channel of pi's events, as RPCConn asks.
func (c *Client) EventsChan() <-chan Event { return c.Events }

// UIChan is the channel of pi's extension UI requests, as RPCConn asks.
func (c *Client) UIChan() <-chan ExtensionUIRequest { return c.UI }

// ReadDoneChan closes once stdout has been drained, as RPCConn asks.
func (c *Client) ReadDoneChan() <-chan struct{} { return c.ReadDone }

// DataMap returns resp.Data decoded into a generic map.
func (r *Response) DataMap() map[string]any {
	out := map[string]any{}
	if len(r.Data) == 0 {
		return out
	}
	_ = json.Unmarshal(r.Data, &out)
	return out
}
