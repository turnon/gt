package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// sessionInfo is one session file found on disk, as the session panel lists it.
type sessionInfo struct {
	Path         string
	ID           string
	Name         string
	FirstMessage string
	Cwd          string
	Created      time.Time
	Modified     time.Time
	Messages     int
}

// sessionsDirForCwd returns the pi session directory whose files belong to
// this project. PI_CODING_AGENT_SESSION_DIR overrides storage altogether (pi
// then keeps every session in that one directory), otherwise pi stores each
// project under its agent dir in a directory named after the cwd.
func sessionsDirForCwd(cwd string) string {
	dir := ""
	if custom := os.Getenv("PI_CODING_AGENT_SESSION_DIR"); custom != "" {
		dir = expandUserPath(custom)
	} else {
		agentDir := os.Getenv("PI_CODING_AGENT_DIR")
		if agentDir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return ""
			}
			agentDir = filepath.Join(home, ".pi", "agent")
		}
		dir = filepath.Join(expandUserPath(agentDir), "sessions", encodeSessionCwd(cwd))
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

func expandUserPath(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

// encodeSessionCwd mirrors pi's directory name for a project:
// /Users/z/Projects/pig becomes --Users-z-Projects-pig--.
func encodeSessionCwd(cwd string) string {
	if abs, err := filepath.Abs(cwd); err == nil {
		cwd = abs
	}
	safe := filepath.ToSlash(cwd)
	safe = strings.TrimLeft(safe, "/\\")
	safe = strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(safe)
	return "--" + safe + "--"
}

// listSessions reads the session headers and summaries in dir, newest first.
// A file that is not a session (or cannot be read) is skipped.
func listSessions(dir string) []sessionInfo {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	sessions := make([]sessionInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		if info, ok := readSessionInfo(filepath.Join(dir, entry.Name())); ok {
			sessions = append(sessions, info)
		}
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].Modified.After(sessions[j].Modified)
	})
	return sessions
}

func readSessionInfo(path string) (sessionInfo, bool) {
	file, err := os.Open(path)
	if err != nil {
		return sessionInfo{}, false
	}
	defer file.Close()

	info := sessionInfo{Path: path}
	var header bool
	var lastActivity time.Time

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var entry struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Timestamp string          `json:"timestamp"`
			Cwd       string          `json:"cwd"`
			Name      string          `json:"name"`
			Message   json.RawMessage `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}

		switch entry.Type {
		case "session":
			if header {
				continue
			}
			header = true
			info.ID = entry.ID
			info.Cwd = entry.Cwd
			info.Created = parseEntryTime(entry.Timestamp)

		case "session_info":
			if header {
				info.Name = strings.TrimSpace(entry.Name)
			}

		case "message":
			if !header {
				continue
			}
			msg := decodeMessage(entry.Message)
			if msg == nil {
				continue
			}
			info.Messages++
			if msg.Role != "user" && msg.Role != "assistant" {
				continue
			}
			if activity := messageTime(msg, entry.Timestamp); activity.After(lastActivity) {
				lastActivity = activity
			}
			if msg.Role == "user" && info.FirstMessage == "" {
				info.FirstMessage = firstLine(msg.Text())
			}
		}
	}
	if !header {
		return sessionInfo{}, false
	}

	info.Modified = lastActivity
	if info.Modified.IsZero() {
		info.Modified = info.Created
	}
	if info.Modified.IsZero() {
		if stat, err := os.Stat(path); err == nil {
			info.Modified = stat.ModTime()
		}
	}
	return info, true
}

func parseEntryTime(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return t
}

func messageTime(msg *Message, entryTime string) time.Time {
	if msg.Timestamp > 0 {
		return time.UnixMilli(int64(msg.Timestamp))
	}
	return parseEntryTime(entryTime)
}

func firstLine(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	return truncate(strings.TrimSpace(text), 120)
}

// sessionTitle is the heading of a session row: the name pi knows, else what
// the conversation started with.
func sessionTitle(s sessionInfo) string {
	if s.Name != "" {
		return truncate(s.Name, 60)
	}
	if s.FirstMessage != "" {
		return truncate(s.FirstMessage, 60)
	}
	if s.ID != "" {
		return "Session " + shortSession(s.ID)
	}
	return "New session"
}

func sessionMeta(s sessionInfo) string {
	parts := make([]string, 0, 2)
	if !s.Modified.IsZero() {
		parts = append(parts, humanAgo(s.Modified))
	}
	if s.Messages > 0 {
		parts = append(parts, fmt.Sprintf("%d msgs", s.Messages))
	}
	if len(parts) == 0 {
		return "empty"
	}
	return strings.Join(parts, " · ")
}

// currentSessionTitle is the status bar's session button: the title of
// the session in use, its first prompt while pi has not written a session
// file yet, and "New session" when nothing has been said.
func (g *agent) currentSessionTitle() string {
	id := g.sessionID.Get()
	path := g.sessionPath.Get()
	for _, s := range g.sessions.Get() {
		if id != "" && s.ID == id || path != "" && s.Path == path {
			if s.FirstMessage != "" {
				return truncate(s.FirstMessage, 60)
			}
			if s.Name != "" {
				return truncate(s.Name, 60)
			}
			break
		}
	}
	for _, e := range g.entries.Get() {
		if e.kind != entryUser {
			continue
		}
		if text := firstLine(e.text.Peek()); text != "" {
			return truncate(text, 60)
		}
	}
	if name := g.sessionName.Get(); name != "" {
		return truncate(name, 60)
	}
	return "New session"
}

func humanAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	default:
		return t.Format("Jan 2")
	}
}

// refreshSessions reloads the session panel from disk off the main thread.
func (g *agent) refreshSessions() {
	if !g.a.autoStart || g.sessionsDir == "" {
		return
	}
	dir := g.sessionsDir
	go func() {
		list := listSessions(dir)
		g.a.post(func() {
			g.sessions.Set(g.withCurrentSession(list))
		})
	}()
}

// withCurrentSession keeps the session in use in the list, even before pi has
// written its first message to disk.
func (g *agent) withCurrentSession(list []sessionInfo) []sessionInfo {
	id := g.sessionID.Peek()
	if id == "" {
		return list
	}
	name := g.sessionName.Peek()
	for i := range list {
		if list[i].ID != id {
			continue
		}
		if name != "" {
			list[i].Name = name
		}
		return list
	}
	current := sessionInfo{
		Path:     g.sessionPath.Peek(),
		ID:       id,
		Name:     name,
		Modified: time.Now(),
	}
	return append([]sessionInfo{current}, list...)
}

// switchSession opens a session from the session panel, then draws its
// history, which RPC does not replay as events.
func (g *agent) switchSession(s sessionInfo) {
	if s.Path == "" || s.Path == g.sessionPath.Peek() {
		return
	}
	g.exec("switch_session", map[string]any{"sessionPath": s.Path}, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "switch_session")
		if !ok {
			return
		}
		if cancelled, _ := data["cancelled"].(bool); cancelled {
			g.pushNotice("Session switch cancelled")
			return
		}

		g.clearConversation()
		g.busy.Set(false)
		g.runStart = time.Time{}
		g.sessionID.Set(s.ID)
		g.sessionPath.Set(s.Path)
		g.sessionName.Set(s.Name)
		g.pushNotice("Opened session %s", sessionTitle(s))
		g.loadHistory()
		g.refreshState()
		g.refreshThinkingLevels()
		g.refreshStats()
		g.refreshSessions()
	})
}

// loadHistory asks pi for the conversation it now has, and renders it as the
// rows a live run would have made.
func (g *agent) loadHistory() {
	g.exec("get_messages", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_messages")
		if !ok {
			return
		}
		raw, _ := data["messages"].([]any)
		g.renderHistory(raw)
		if g.list != nil && g.list.Valid() {
			g.list.ScrollToEnd()
		}
	})
}

func (g *agent) renderHistory(items []any) {
	g.toolEntries = map[string]*entry{}

	for _, item := range items {
		payload, err := json.Marshal(item)
		if err != nil {
			continue
		}
		var msg Message
		if err := json.Unmarshal(payload, &msg); err != nil {
			continue
		}

		switch msg.Role {
		case "user":
			if text := strings.TrimSpace(msg.Text()); text != "" {
				e := g.newEntry(entryUser)
				e.text.Set(text)
				g.appendEntry(e)
			}

		case "assistant":
			for _, block := range msg.Blocks() {
				switch block.Type {
				case "thinking":
					if block.Thinking == "" {
						continue
					}
					e := g.newEntry(entryThinking)
					e.text.Set(block.Thinking)
					e.done.Set(true)
					g.appendEntry(e)

				case "text":
					if strings.TrimSpace(block.Text) == "" {
						continue
					}
					e := g.newEntry(entryAssistant)
					e.text.Set(block.Text)
					e.done.Set(true)
					g.appendEntry(e)

				case "toolCall":
					e := g.toolEntry(block.ID)
					e.name = block.Name
					e.args = strings.TrimSpace(formatArgs(block.Arguments))
					e.status.Set("done")
					e.done.Set(true)
					g.appendEntry(e)
				}
			}

		case "toolResult":
			e := g.toolEntries[msg.ToolCallID]
			if e == nil {
				e = g.newEntry(entryTool)
				e.name = msg.ToolName
				g.appendEntry(e)
			}
			if text := strings.TrimSpace(msg.Text()); text != "" {
				e.text.Set(truncateLines(text, 200))
			}
			e.failed.Set(msg.IsError)
			if msg.IsError {
				e.status.Set("failed")
			} else {
				e.status.Set("done")
			}
			e.done.Set(true)

		case "bashExecution":
			e := g.newEntry(entryCommand)
			e.name = "bash"
			e.args = msg.Command
			if msg.Output != "" {
				e.text.Set(truncateLines(msg.Output, 200))
			}
			switch {
			case msg.Cancelled:
				e.status.Set("cancelled")
			case msg.ExitCode != nil && *msg.ExitCode != 0:
				e.failed.Set(true)
				e.status.Set(fmt.Sprintf("exit %d", *msg.ExitCode))
			case msg.ExitCode != nil:
				e.status.Set("exit 0")
			default:
				e.status.Set("done")
			}
			e.done.Set(true)
			g.appendEntry(e)

		case "compactionSummary":
			g.pushNotice("Compacted conversation (%s tokens before)", humanTokens(msg.TokensBefore))

		case "branchSummary":
			if msg.Summary != "" {
				g.pushNotice("Branch summary: %s", truncate(firstLine(msg.Summary), 120))
			}
		}
	}
}
