package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// entryKind is what a row of the conversation shows.
type entryKind int

const (
	entryUser entryKind = iota
	entryAssistant
	entryThinking
	entryTool
	entryCommand
	entryNotice
	entryError
)

// entry is one row. What changes while it streams lives in signals, so the
// row is made once and only the parts that read them update.
type entry struct {
	id   int
	kind entryKind

	text *ui.Signal[string]
	done *ui.Signal[bool]

	// Tool and command rows.
	name     string
	args     string
	failed   *ui.Signal[bool]
	status   *ui.Signal[string]
	expanded *ui.Signal[bool]
}

type modelInfo struct {
	Provider string
	ID       string
	Name     string
	Context  int
}

func (m modelInfo) key() string { return m.Provider + "/" + m.ID }

// modelName is how a model is named: its display name, or its ID when it
// has none.
func modelName(m modelInfo) string {
	if m.Name != "" && m.Name != m.ID {
		return m.Name
	}
	return m.ID
}

// modelDetail is what sits beside a model's name: its provider and context
// window.
func modelDetail(m modelInfo) string {
	detail := m.Provider
	if m.Context > 0 {
		detail += " · " + humanTokens(m.Context) + " ctx"
	}
	return detail
}

// pickItem is one choice in the model or thinking picker: the main label,
// some detail on the right, and what choosing it does.
type pickItem struct {
	key     string
	label   string
	detail  string
	current bool
	choose  func()
}

type statsInfo struct {
	Tokens  string
	Cost    string
	Context string
}

func (s statsInfo) line() string {
	var parts []string
	for _, p := range []string{s.Tokens, s.Cost, s.Context} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " · ")
}

func (g *agent) newEntry(kind entryKind) *entry {
	g.next++
	e := &entry{
		id:       g.next,
		kind:     kind,
		text:     ui.NewSignal(""),
		done:     ui.NewSignal(true),
		failed:   ui.NewSignal(false),
		status:   ui.NewSignal(""),
		expanded: ui.NewSignal(false),
	}
	if kind == entryAssistant || kind == entryThinking || kind == entryTool || kind == entryCommand {
		e.done.Set(false)
	}
	return e
}

func (g *agent) appendEntry(e *entry) {
	g.entries.Update(func(es []*entry) []*entry { return append(es, e) })
}

func (g *agent) pushNotice(format string, args ...any) {
	e := g.newEntry(entryNotice)
	e.text.Set(fmt.Sprintf(format, args...))
	g.appendEntry(e)
}

func (g *agent) pushError(format string, args ...any) {
	e := g.newEntry(entryError)
	e.text.Set(fmt.Sprintf(format, args...))
	g.appendEntry(e)
}

func (g *agent) pushUser(text string) {
	e := g.newEntry(entryUser)
	e.text.Set(text)
	g.appendEntry(e)
}

// handleEvent renders one pi session event. It runs on the main thread.
func (g *agent) handleEvent(ev Event) {
	switch ev.Type {
	case "agent_start":
		g.busy.Set(true)
		g.runStart = time.Now()
		g.runUsage = Usage{}
		g.haveUse = false
		g.toolEntries = map[string]*entry{}

	case "agent_end":
		if ev.WillRetry {
			g.pushNotice("Auto-retry queued")
		}

	case "agent_settled":
		g.busy.Set(false)
		g.finishStreams()
		g.printRunSummary()
		g.refreshStats()
		g.refreshSessions()

	case "message_start":
		if msg := decodeMessage(ev.Message); msg != nil && msg.Role == "assistant" {
			g.textEntries = map[int]*entry{}
			g.thinkEntries = map[int]*entry{}
		}

	case "message_update":
		g.handleMessageUpdate(ev.AssistantMessageEvt)

	case "message_end":
		g.handleMessageEnd(ev)

	case "tool_execution_start":
		e := g.toolEntry(ev.ToolCallID)
		e.name = ev.ToolName
		e.args = strings.TrimSpace(formatArgs(ev.Args))
		e.status.Set("running")
		g.appendEntry(e)

	case "tool_execution_update":
		if e := g.toolEntries[ev.ToolCallID]; e != nil {
			if preview := formatToolResult(ev.PartialResult); preview != "" {
				e.text.Set(preview)
			}
		}

	case "tool_execution_end":
		e := g.toolEntry(ev.ToolCallID)
		if e.name == "" {
			e.name = ev.ToolName
			g.appendEntry(e)
		}
		if preview := formatToolResult(ev.Result); preview != "" {
			e.text.Set(preview)
		}
		e.failed.Set(ev.IsError)
		e.done.Set(true)
		// A tool may have written files: the tree's marks follow them.
		g.a.refreshGitStatus()
		if ev.DurationMs > 0 {
			e.status.Set(formatDuration(time.Duration(ev.DurationMs) * time.Millisecond))
		} else if ev.IsError {
			e.status.Set("failed")
		} else {
			e.status.Set("done")
		}
		if ev.IsError {
			e.expanded.Set(true)
		}

	case "bash_execution_update":
		if g.liveBash != nil {
			g.liveBash.text.Update(func(s string) string { return s + ev.Delta })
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
			g.queueLine.Set("")
		} else {
			g.queueLine.Set("queued: " + strings.Join(parts, ", "))
		}

	case "thinking_level_changed":
		g.thinking.Set(ev.Level)

	case "session_info_changed":
		g.sessionName.Set(ev.Name)
		g.sessions.Set(g.withCurrentSession(g.sessions.Peek()))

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
		if g.a.cfg.verbose {
			g.pushNotice("· %s", ev.Type)
		}
	}
}

func (g *agent) toolEntry(id string) *entry {
	if g.toolEntries == nil {
		g.toolEntries = map[string]*entry{}
	}
	if e := g.toolEntries[id]; e != nil {
		return e
	}
	e := g.newEntry(entryTool)
	if id != "" {
		g.toolEntries[id] = e
	}
	return e
}

func (g *agent) blockEntry(m map[int]*entry, index int, kind entryKind) *entry {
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

func (g *agent) handleMessageUpdate(ev *AssistantMessageEvent) {
	if ev == nil {
		return
	}
	switch ev.Type {
	case "text_start":
		g.blockEntry(g.textEntries, ev.ContentIndex, entryAssistant).done.Set(false)

	case "text_delta":
		e := g.blockEntry(g.textEntries, ev.ContentIndex, entryAssistant)
		e.text.Update(func(s string) string { return s + ev.Delta })
		e.done.Set(false)

	case "text_end":
		e := g.blockEntry(g.textEntries, ev.ContentIndex, entryAssistant)
		if ev.Content != "" {
			e.text.Set(ev.Content)
		}
		e.done.Set(true)

	case "thinking_start":
		g.blockEntry(g.thinkEntries, ev.ContentIndex, entryThinking).done.Set(false)

	case "thinking_delta":
		e := g.blockEntry(g.thinkEntries, ev.ContentIndex, entryThinking)
		e.text.Update(func(s string) string { return s + ev.Delta })

	case "thinking_end":
		e := g.blockEntry(g.thinkEntries, ev.ContentIndex, entryThinking)
		if ev.Content != "" {
			e.text.Set(ev.Content)
		}
		e.done.Set(true)
	}
}

func (g *agent) handleMessageEnd(ev Event) {
	msg := decodeMessage(ev.Message)
	if msg == nil || msg.Role != "assistant" {
		return
	}

	for i, b := range msg.Blocks() {
		switch b.Type {
		case "text":
			e := g.blockEntry(g.textEntries, i, entryAssistant)
			if b.Text != "" {
				e.text.Set(b.Text)
			}
			e.done.Set(true)
		case "thinking":
			e := g.blockEntry(g.thinkEntries, i, entryThinking)
			if b.Thinking != "" {
				e.text.Set(b.Thinking)
			}
			e.done.Set(true)
		}
	}
	g.finishStreams()

	if msg.Usage != nil {
		g.addUsage(*msg.Usage)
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
func (g *agent) finishStreams() {
	for _, e := range g.textEntries {
		e.done.Set(true)
	}
	for _, e := range g.thinkEntries {
		e.done.Set(true)
	}
	for _, e := range g.toolEntries {
		if !e.done.Peek() {
			e.done.Set(true)
			if e.status.Peek() == "running" {
				e.status.Set("interrupted")
			}
		}
	}
}

func (g *agent) addUsage(u Usage) {
	g.haveUse = true
	g.runUsage.Input += u.Input
	g.runUsage.Output += u.Output
	g.runUsage.CacheRead += u.CacheRead
	g.runUsage.CacheWrite += u.CacheWrite
	g.runUsage.TotalTokens += u.TotalTokens
	if g.runUsage.TotalTokens == 0 {
		g.runUsage.TotalTokens = g.runUsage.Input + g.runUsage.Output + g.runUsage.CacheRead + g.runUsage.CacheWrite
	}
	g.runUsage.Cost.Total += u.Cost.Total
}

func (g *agent) printRunSummary() {
	if g.runStart.IsZero() {
		return
	}
	var parts []string
	parts = append(parts, formatDuration(time.Since(g.runStart)))
	if g.haveUse && g.runUsage.TotalTokens > 0 {
		parts = append(parts, humanTokens(g.runUsage.TotalTokens)+" tokens")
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
