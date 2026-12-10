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

func (a *app) newEntry(kind entryKind) *entry {
	a.next++
	e := &entry{
		id:       a.next,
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

func (a *app) appendEntry(e *entry) {
	a.entries.Update(func(es []*entry) []*entry { return append(es, e) })
}

func (a *app) pushNotice(format string, args ...any) {
	e := a.newEntry(entryNotice)
	e.text.Set(fmt.Sprintf(format, args...))
	a.appendEntry(e)
}

func (a *app) pushError(format string, args ...any) {
	e := a.newEntry(entryError)
	e.text.Set(fmt.Sprintf(format, args...))
	a.appendEntry(e)
}

func (a *app) pushUser(text string) {
	e := a.newEntry(entryUser)
	e.text.Set(text)
	a.appendEntry(e)
}

// handleEvent renders one pi session event. It runs on the main thread.
func (a *app) handleEvent(ev Event) {
	switch ev.Type {
	case "agent_start":
		a.busy.Set(true)
		a.runStart = time.Now()
		a.runUsage = Usage{}
		a.haveUse = false
		a.toolEntries = map[string]*entry{}

	case "agent_end":
		if ev.WillRetry {
			a.pushNotice("Auto-retry queued")
		}

	case "agent_settled":
		a.busy.Set(false)
		a.finishStreams()
		a.printRunSummary()
		a.refreshStats()
		a.refreshSessions()

	case "message_start":
		if msg := decodeMessage(ev.Message); msg != nil && msg.Role == "assistant" {
			a.textEntries = map[int]*entry{}
			a.thinkEntries = map[int]*entry{}
		}

	case "message_update":
		a.handleMessageUpdate(ev.AssistantMessageEvt)

	case "message_end":
		a.handleMessageEnd(ev)

	case "tool_execution_start":
		e := a.toolEntry(ev.ToolCallID)
		e.name = ev.ToolName
		e.args = strings.TrimSpace(formatArgs(ev.Args))
		e.status.Set("running")
		a.appendEntry(e)

	case "tool_execution_update":
		if e := a.toolEntries[ev.ToolCallID]; e != nil {
			if preview := formatToolResult(ev.PartialResult); preview != "" {
				e.text.Set(preview)
			}
		}

	case "tool_execution_end":
		e := a.toolEntry(ev.ToolCallID)
		if e.name == "" {
			e.name = ev.ToolName
			a.appendEntry(e)
		}
		if preview := formatToolResult(ev.Result); preview != "" {
			e.text.Set(preview)
		}
		e.failed.Set(ev.IsError)
		e.done.Set(true)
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
		if a.liveBash != nil {
			a.liveBash.text.Update(func(s string) string { return s + ev.Delta })
		}

	case "auto_retry_start":
		a.pushNotice("Retry %d/%d in %s: %s", ev.Attempt, ev.MaxAttempts,
			formatDelay(ev.DelayMs), ev.ErrorMessage)

	case "auto_retry_end":
		if ev.Success == nil || !*ev.Success {
			a.pushError("Retries exhausted: %s", ev.FinalError)
		}

	case "summarization_retry_scheduled":
		a.pushNotice("Summarization retry %d/%d: %s", ev.Attempt, ev.MaxAttempts, ev.ErrorMessage)

	case "compaction_start":
		a.pushNotice("Compacting (%s)", ev.Reason)

	case "compaction_end":
		switch {
		case ev.Aborted:
			a.pushNotice("Compaction aborted")
		case len(ev.Result) == 0:
			a.pushError("Compaction failed: %s", ev.ErrorMessage)
		default:
			var res struct {
				TokensBefore int `json:"tokensBefore"`
				Estimated    int `json:"estimatedTokensAfter"`
			}
			_ = json.Unmarshal(ev.Result, &res)
			a.pushNotice("Compacted %s → %s tokens",
				humanTokens(res.TokensBefore), humanTokens(res.Estimated))
			a.refreshStats()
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
			a.queueLine.Set("")
		} else {
			a.queueLine.Set("queued: " + strings.Join(parts, ", "))
		}

	case "thinking_level_changed":
		a.thinking.Set(ev.Level)

	case "session_info_changed":
		a.sessionName.Set(ev.Name)
		a.sessions.Set(a.withCurrentSession(a.sessions.Peek()))

	case "extension_error":
		a.pushError("Extension error (%s, %s): %s", ev.ExtensionPath, ev.EventName, ev.Error)

	case "response":
		if ev.Resp != nil && !ev.Resp.Success {
			a.pushError("%s failed: %s", ev.Resp.Command, ev.Resp.Error)
		}

	case "client_error":
		a.pushError("Client: %s", ev.Error)

	case "entry_appended", "turn_start", "turn_end":
		// Nothing user-facing.

	default:
		if a.cfg.verbose {
			a.pushNotice("· %s", ev.Type)
		}
	}
}

func (a *app) toolEntry(id string) *entry {
	if a.toolEntries == nil {
		a.toolEntries = map[string]*entry{}
	}
	if e := a.toolEntries[id]; e != nil {
		return e
	}
	e := a.newEntry(entryTool)
	if id != "" {
		a.toolEntries[id] = e
	}
	return e
}

func (a *app) blockEntry(m map[int]*entry, index int, kind entryKind) *entry {
	if m == nil {
		return a.newEntry(kind)
	}
	if e := m[index]; e != nil {
		return e
	}
	e := a.newEntry(kind)
	m[index] = e
	a.appendEntry(e)
	return e
}

func (a *app) handleMessageUpdate(ev *AssistantMessageEvent) {
	if ev == nil {
		return
	}
	switch ev.Type {
	case "text_start":
		a.blockEntry(a.textEntries, ev.ContentIndex, entryAssistant).done.Set(false)

	case "text_delta":
		e := a.blockEntry(a.textEntries, ev.ContentIndex, entryAssistant)
		e.text.Update(func(s string) string { return s + ev.Delta })
		e.done.Set(false)

	case "text_end":
		e := a.blockEntry(a.textEntries, ev.ContentIndex, entryAssistant)
		if ev.Content != "" {
			e.text.Set(ev.Content)
		}
		e.done.Set(true)

	case "thinking_start":
		a.blockEntry(a.thinkEntries, ev.ContentIndex, entryThinking).done.Set(false)

	case "thinking_delta":
		e := a.blockEntry(a.thinkEntries, ev.ContentIndex, entryThinking)
		e.text.Update(func(s string) string { return s + ev.Delta })

	case "thinking_end":
		e := a.blockEntry(a.thinkEntries, ev.ContentIndex, entryThinking)
		if ev.Content != "" {
			e.text.Set(ev.Content)
		}
		e.done.Set(true)
	}
}

func (a *app) handleMessageEnd(ev Event) {
	msg := decodeMessage(ev.Message)
	if msg == nil || msg.Role != "assistant" {
		return
	}

	for i, b := range msg.Blocks() {
		switch b.Type {
		case "text":
			e := a.blockEntry(a.textEntries, i, entryAssistant)
			if b.Text != "" {
				e.text.Set(b.Text)
			}
			e.done.Set(true)
		case "thinking":
			e := a.blockEntry(a.thinkEntries, i, entryThinking)
			if b.Thinking != "" {
				e.text.Set(b.Thinking)
			}
			e.done.Set(true)
		}
	}
	a.finishStreams()

	if msg.Usage != nil {
		a.addUsage(*msg.Usage)
	}
	switch msg.StopReason {
	case "error":
		if msg.ErrorMessage != "" {
			a.pushError("%s", msg.ErrorMessage)
		}
	case "aborted":
		a.pushNotice("Aborted")
	}
}

// finishStreams closes every open text or thinking block and any tool left
// running, so a run that ends early does not leave a spinner behind.
func (a *app) finishStreams() {
	for _, e := range a.textEntries {
		e.done.Set(true)
	}
	for _, e := range a.thinkEntries {
		e.done.Set(true)
	}
	for _, e := range a.toolEntries {
		if !e.done.Peek() {
			e.done.Set(true)
			if e.status.Peek() == "running" {
				e.status.Set("interrupted")
			}
		}
	}
}

func (a *app) addUsage(u Usage) {
	a.haveUse = true
	a.runUsage.Input += u.Input
	a.runUsage.Output += u.Output
	a.runUsage.CacheRead += u.CacheRead
	a.runUsage.CacheWrite += u.CacheWrite
	a.runUsage.TotalTokens += u.TotalTokens
	if a.runUsage.TotalTokens == 0 {
		a.runUsage.TotalTokens = a.runUsage.Input + a.runUsage.Output + a.runUsage.CacheRead + a.runUsage.CacheWrite
	}
	a.runUsage.Cost.Total += u.Cost.Total
}

func (a *app) printRunSummary() {
	if a.runStart.IsZero() {
		return
	}
	var parts []string
	parts = append(parts, formatDuration(time.Since(a.runStart)))
	if a.haveUse && a.runUsage.TotalTokens > 0 {
		parts = append(parts, humanTokens(a.runUsage.TotalTokens)+" tokens")
		if a.runUsage.Cost.Total > 0 {
			parts = append(parts, fmt.Sprintf("$%.4f", a.runUsage.Cost.Total))
		}
	}
	a.runStart = time.Time{}
	a.pushNotice("— %s", strings.Join(parts, " · "))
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
