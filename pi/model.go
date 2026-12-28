package pi

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// EntryKind is what a row of the conversation shows.
type EntryKind int

const (
	EntryUser EntryKind = iota
	EntryAssistant
	EntryThinking
	EntryTool
	EntryCommand
	EntryNotice
	EntryError
)

// Entry is one row. What changes while it streams lives in signals, so the
// row is made once and only the parts that read them update.
type Entry struct {
	ID   int
	Kind EntryKind
	// Group is the box this row belongs to: the user prompt that started a
	// loop and the rows it produces. Zero means the row has no box of its
	// own yet, so grouping falls back to user rows.
	Group int
	// At is when this row arrived: the message time for loaded history, or
	// now for a live row.
	At time.Time

	Text *ui.Signal[string]
	Done *ui.Signal[bool]

	// Tool and command rows.
	Name     string
	Args     string
	FullArgs string
	Failed   *ui.Signal[bool]
	Status   *ui.Signal[string]
	Expanded *ui.Signal[bool]
}

type ModelInfo struct {
	Provider string
	ID       string
	Name     string
	Context  int
}

func (m ModelInfo) Key() string { return m.Provider + "/" + m.ID }

// ModelName is how a model is named: its display name, or its ID when it
// has none.
func ModelName(m ModelInfo) string {
	if m.Name != "" && m.Name != m.ID {
		return m.Name
	}
	return m.ID
}

// ModelDetail is what sits beside a model's name: its provider and context
// window.
func ModelDetail(m ModelInfo) string {
	detail := m.Provider
	if m.Context > 0 {
		detail += " · " + humanTokens(m.Context) + " ctx"
	}
	return detail
}

// PickItem is one choice in the model or thinking picker: the main label,
// some detail on the right, and what choosing it does.
type PickItem struct {
	Key     string
	Label   string
	Detail  string
	Current bool
	Choose  func()
}

type StatsInfo struct {
	Tokens  string
	Cost    string
	Context string
}

func (s StatsInfo) Line() string {
	var parts []string
	for _, p := range []string{s.Tokens, s.Cost, s.Context} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " ")
}

func (g *Agent) newEntry(kind EntryKind) *Entry {
	g.next++
	if g.group == 0 {
		g.group = g.next
	}
	e := &Entry{
		ID:       g.next,
		Kind:     kind,
		Group:    g.group,
		At:       time.Now(),
		Text:     ui.NewSignal(""),
		Done:     ui.NewSignal(true),
		Failed:   ui.NewSignal(false),
		Status:   ui.NewSignal(""),
		Expanded: ui.NewSignal(false),
	}
	if kind == EntryAssistant || kind == EntryThinking || kind == EntryTool || kind == EntryCommand {
		e.Done.Set(false)
	}
	return e
}

func (g *Agent) appendEntry(e *Entry) {
	g.Entries.Update(func(es []*Entry) []*Entry { return append(es, e) })
}

func (g *Agent) pushNotice(format string, args ...any) {
	e := g.newEntry(EntryNotice)
	e.Text.Set(fmt.Sprintf(format, args...))
	g.appendEntry(e)
}

func (g *Agent) pushError(format string, args ...any) {
	e := g.newEntry(EntryError)
	e.Text.Set(fmt.Sprintf(format, args...))
	g.appendEntry(e)
}

func (g *Agent) pushUser(text string) {
	if !g.loopActive {
		g.group = 0
		g.loopActive = true
	}
	e := g.newEntry(EntryUser)
	e.Text.Set(text)
	g.appendEntry(e)
}

// HandleEvent renders one pi session event. It runs on the main thread.
func (g *Agent) HandleEvent(ev Event) {
	switch ev.Type {
	case "agent_start":
		g.Busy.Set(true)
		g.Done.Set(false)
		if !g.loopActive {
			g.group = 0
			g.loopActive = true
		}
		g.runStart = time.Now()
		g.runUsage = Usage{}
		g.haveUse = false
		g.toolEntries = map[string]*Entry{}

	case "agent_end":
		if ev.WillRetry {
			g.pushNotice("Auto-retry queued")
		}

	case "agent_settled":
		g.Busy.Set(false)
		g.Done.Set(true)
		g.finishStreams()
		g.printRunSummary()
		g.loopActive = false
		g.group = 0
		g.refreshStats()
		g.refreshSessions()
		if g.pendingClose {
			g.pendingClose = false
			g.Closing = true
			go g.Shutdown()
		}
		g.host.AgentSettled(g)

	case "message_start":
		// A prompt joins the conversation only when pi delivers it, so
		// queued prompts (steering or follow-up) stay in the queue line
		// above the composer until then.
		if msg := decodeMessage(ev.Message); msg != nil {
			switch msg.Role {
			case "user":
				text := msg.Text()
				if len(g.localEchoes) > 0 && g.localEchoes[0] == text {
					g.localEchoes = g.localEchoes[1:]
				} else {
					g.pushUser(text)
				}
			case "assistant":
				g.textEntries = map[int]*Entry{}
				g.thinkEntries = map[int]*Entry{}
			}
		}

	case "message_update":
		g.handleMessageUpdate(ev.AssistantMessageEvt)

	case "message_end":
		g.handleMessageEnd(ev)
		// Each completed message (user, assistant, tool result) changes the
		// session totals and context estimate, so refresh the header now rather
		// than waiting for the whole run to settle.
		g.refreshStats()

	case "tool_execution_start":
		e := g.toolEntry(ev.ToolCallID)
		e.Name = ev.ToolName
		e.Args = strings.TrimSpace(formatArgs(ev.Args))
		e.FullArgs = strings.TrimSpace(formatArgsFull(ev.Args))
		e.Status.Set("running")
		g.appendEntry(e)

	case "tool_execution_update":
		if e := g.toolEntries[ev.ToolCallID]; e != nil {
			if preview := formatToolResult(ev.PartialResult); preview != "" {
				e.Text.Set(preview)
			}
		}

	case "tool_execution_end":
		e := g.toolEntry(ev.ToolCallID)
		if e.Name == "" {
			e.Name = ev.ToolName
			g.appendEntry(e)
		}
		if preview := formatToolResult(ev.Result); preview != "" {
			e.Text.Set(preview)
		}
		e.Failed.Set(ev.IsError)
		e.Done.Set(true)
		// A tool may have written files: the tree's marks follow them.
		g.host.RefreshGitStatus()
		if ev.DurationMs > 0 {
			e.Status.Set(formatDuration(time.Duration(ev.DurationMs) * time.Millisecond))
		}
		if ev.IsError {
			e.Expanded.Set(true)
		}

	case "bash_execution_update":
		if g.liveBash != nil {
			g.liveBash.Text.Update(func(s string) string { return s + ev.Delta })
		}

	case "auto_retry_start":
		g.pushNotice("Retry %d/%d in %s: %s", ev.Attempt, ev.MaxAttempts,
			formatDelay(ev.DelayMs), ev.ErrorMessage)

	case "auto_retry_end":
		if ev.Success == nil || !*ev.Success {
			g.pushError("Retries exhausted: %s", ev.FinalError)
		}

	case "summarization_retry_scheduled":
		g.pushNotice("Summarization retry %d/%d: %s", ev.Attempt, ev.MaxAttempts, ev.ErrorMessage)

	case "compaction_start":
		g.pushNotice("Compacting (%s)", ev.Reason)

	case "compaction_end":
		switch {
		case ev.Aborted:
			g.pushNotice("Compaction aborted")
		case len(ev.Result) == 0:
			g.pushError("Compaction failed: %s", ev.ErrorMessage)
		default:
			var res struct {
				TokensBefore int `json:"tokensBefore"`
				Estimated    int `json:"estimatedTokensAfter"`
			}
			_ = json.Unmarshal(ev.Result, &res)
			g.pushNotice("Compacted %s → %s tokens",
				humanTokens(res.TokensBefore), humanTokens(res.Estimated))
			g.refreshStats()
		}

	case "queue_update":
		var parts []string
		if n := len(ev.Steering); n > 0 {
			parts = append(parts, fmt.Sprintf("%d steering", n))
		}
		if n := len(ev.FollowUp); n > 0 {
			parts = append(parts, fmt.Sprintf("%d follow-up", n))
		}
		if len(parts) == 0 {
			g.QueueLine.Set("")
		} else {
			g.QueueLine.Set("queued: " + strings.Join(parts, ", "))
		}

	case "thinking_level_changed":
		g.Thinking.Set(ev.Level)

	case "session_info_changed":
		g.SessionName.Set(ev.Name)
		g.Sessions.Set(g.withCurrentSession(g.Sessions.Peek()))

	case "extension_error":
		g.pushError("Extension error (%s, %s): %s", ev.ExtensionPath, ev.EventName, ev.Error)

	case "response":
		if ev.Resp != nil && !ev.Resp.Success {
			g.pushError("%s failed: %s", ev.Resp.Command, ev.Resp.Error)
		}

	case "client_error":
		g.pushError("Client: %s", ev.Error)

	case "entry_appended", "turn_start", "turn_end":
		// Nothing user-facing.

	default:
		if g.host.Verbose() {
			g.pushNotice("· %s", ev.Type)
		}
	}
}

func (g *Agent) toolEntry(id string) *Entry {
	if g.toolEntries == nil {
		g.toolEntries = map[string]*Entry{}
	}
	if e := g.toolEntries[id]; e != nil {
		return e
	}
	e := g.newEntry(EntryTool)
	if id != "" {
		g.toolEntries[id] = e
	}
	return e
}

func (g *Agent) blockEntry(m map[int]*Entry, index int, kind EntryKind) *Entry {
	if m == nil {
		return g.newEntry(kind)
	}
	if e := m[index]; e != nil {
		return e
	}
	e := g.newEntry(kind)
	m[index] = e
	g.appendEntry(e)
	return e
}

func (g *Agent) handleMessageUpdate(ev *AssistantMessageEvent) {
	if ev == nil {
		return
	}
	switch ev.Type {
	case "text_start":
		g.blockEntry(g.textEntries, ev.ContentIndex, EntryAssistant).Done.Set(false)

	case "text_delta":
		e := g.blockEntry(g.textEntries, ev.ContentIndex, EntryAssistant)
		e.Text.Update(func(s string) string { return s + ev.Delta })
		e.Done.Set(false)

	case "text_end":
		e := g.blockEntry(g.textEntries, ev.ContentIndex, EntryAssistant)
		if ev.Content != "" {
			e.Text.Set(ev.Content)
		}
		e.Done.Set(true)

	case "thinking_start":
		g.blockEntry(g.thinkEntries, ev.ContentIndex, EntryThinking).Done.Set(false)

	case "thinking_delta":
		e := g.blockEntry(g.thinkEntries, ev.ContentIndex, EntryThinking)
		e.Text.Update(func(s string) string { return s + ev.Delta })

	case "thinking_end":
		e := g.blockEntry(g.thinkEntries, ev.ContentIndex, EntryThinking)
		if ev.Content != "" {
			e.Text.Set(ev.Content)
		}
		e.Done.Set(true)
	}
}

func (g *Agent) handleMessageEnd(ev Event) {
	msg := decodeMessage(ev.Message)
	if msg == nil || msg.Role != "assistant" {
		return
	}

	for i, b := range msg.Blocks() {
		switch b.Type {
		case "text":
			e := g.blockEntry(g.textEntries, i, EntryAssistant)
			if b.Text != "" {
				e.Text.Set(b.Text)
			}
			e.Done.Set(true)
		case "thinking":
			e := g.blockEntry(g.thinkEntries, i, EntryThinking)
			if b.Thinking != "" {
				e.Text.Set(b.Thinking)
			}
			e.Done.Set(true)
		}
	}
	g.finishStreams()

	if msg.Usage != nil {
		g.addUsage(*msg.Usage)
		g.sessionReasoning += msg.Usage.Reasoning
	}
	switch msg.StopReason {
	case "error":
		if msg.ErrorMessage != "" {
			g.pushError("%s", msg.ErrorMessage)
		}
	case "aborted":
		g.pushNotice("Aborted")
	}
}

// finishStreams closes every open text or thinking block and any tool left
// running, so a run that ends early does not leave a spinner behind.
func (g *Agent) finishStreams() {
	for _, e := range g.textEntries {
		e.Done.Set(true)
	}
	for _, e := range g.thinkEntries {
		e.Done.Set(true)
	}
	for _, e := range g.toolEntries {
		if !e.Done.Peek() {
			e.Done.Set(true)
			if e.Status.Peek() == "running" {
				e.Status.Set("interrupted")
			}
		}
	}
}

func (g *Agent) addUsage(u Usage) {
	g.haveUse = true
	g.runUsage.Input += u.Input
	g.runUsage.Output += u.Output
	g.runUsage.Reasoning += u.Reasoning
	g.runUsage.CacheRead += u.CacheRead
	g.runUsage.CacheWrite += u.CacheWrite
	g.runUsage.TotalTokens += u.TotalTokens
	if g.runUsage.TotalTokens == 0 {
		g.runUsage.TotalTokens = g.runUsage.Input + g.runUsage.Output + g.runUsage.CacheRead + g.runUsage.CacheWrite
	}
	g.runUsage.Cost.Total += u.Cost.Total
}

func (g *Agent) printRunSummary() {
	if g.runStart.IsZero() {
		return
	}
	var parts []string
	parts = append(parts, formatDuration(time.Since(g.runStart)))
	if g.haveUse && g.runUsage.TotalTokens > 0 {
		parts = append(parts, formatTokenStats(g.runUsage.Input, g.runUsage.Output, g.runUsage.Reasoning, g.runUsage.TotalTokens))
		if g.runUsage.Cost.Total > 0 {
			parts = append(parts, fmt.Sprintf("$%.4f", g.runUsage.Cost.Total))
		}
	}
	g.runStart = time.Time{}
	g.pushNotice("— %s", strings.Join(parts, " · "))
}

func decodeMessage(raw json.RawMessage) *Message {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var msg Message
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil
	}
	return &msg
}
