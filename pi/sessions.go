package pi

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SessionInfo is one session file found on disk, as the session panel lists it.
type SessionInfo struct {
	Path         string
	ID           string
	Name         string
	FirstMessage string
	// LastMessage is the whole text of the last user prompt in the session.
	LastMessage string
	Cwd         string
	Created     time.Time
	Modified    time.Time
	Messages    int
}

// SessionTag is a session picked from the session menu: the tag in the
// conversation header that shows its last prompt. Key identifies the tag
// across updates, including a new session that has no id or path yet.
type SessionTag struct {
	Key  string
	Info SessionInfo
	// Streaming says the tag's agent is in the middle of a run.
	Streaming bool
	// Done says a live run has settled since the tag's session was opened.
	Done bool
}

// sessionsDirForCwd returns the pi session directory whose files belong to
// this project. PI_CODING_AGENT_SESSION_DIR overrides storage altogether (pi
// then keeps every session in that one directory), otherwise pi stores each
// project under its agent dir in a directory named after the cwd.
func SessionsDirForCwd(cwd string) string {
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

// ListSessions reads the session headers and summaries in dir, newest first.
// A file that is not a session (or cannot be read) is skipped.
func ListSessions(dir string) []SessionInfo {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	sessions := make([]SessionInfo, 0, len(entries))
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

func readSessionInfo(path string) (SessionInfo, bool) {
	file, err := os.Open(path)
	if err != nil {
		return SessionInfo{}, false
	}
	defer file.Close()

	info := SessionInfo{Path: path}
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
			if msg.Role == "user" {
				text := strings.TrimSpace(msg.Text())
				if text == "" {
					continue
				}
				if info.FirstMessage == "" {
					info.FirstMessage = firstLine(text)
				}
				info.LastMessage = text
			}
		}
	}
	if !header {
		return SessionInfo{}, false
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
	return strings.TrimSpace(text)
}

// SessionPrompt is the full prompt a session tag shows: the session's last
// prompt, falling back to its first prompt, then its name.
func SessionPrompt(s SessionInfo) string {
	if s.LastMessage != "" {
		return s.LastMessage
	}
	if s.FirstMessage != "" {
		return s.FirstMessage
	}
	if s.Name != "" {
		return s.Name
	}
	return SessionTitle(s)
}

// SessionTitle is the heading of a session row: the name pi knows, else what
// the conversation started with, whole, so the row shows as much as its room
// lets it.
func SessionTitle(s SessionInfo) string {
	if s.Name != "" {
		return s.Name
	}
	if s.FirstMessage != "" {
		return s.FirstMessage
	}
	if s.ID != "" {
		return "Session " + shortSession(s.ID)
	}
	return "New session"
}

// sessionTimeFormat is how a session row shows when it last changed: the
// exact point in local time, so sessions from one day can be told apart.
const sessionTimeFormat = "2006-01-02 15:04:05"

// SessionMeta is what sits beside a session's title: when it last changed,
// and how many messages it holds.
func SessionMeta(s SessionInfo) string {
	parts := make([]string, 0, 2)
	if !s.Modified.IsZero() {
		parts = append(parts, s.Modified.Local().Format(sessionTimeFormat))
	}
	if s.Messages > 0 {
		parts = append(parts, fmt.Sprintf("%d msgs", s.Messages))
	}
	if len(parts) == 0 {
		return "empty"
	}
	return strings.Join(parts, " · ")
}

// newSessionTagKey is the tag key of a session that has no id or path yet.
const newSessionTagKey = "\x00new"

func sessionTagKey(id, path string) string {
	if id != "" {
		return id
	}
	if path != "" {
		return path
	}
	return newSessionTagKey
}

func sessionTagKeyOf(s SessionInfo) string { return sessionTagKey(s.ID, s.Path) }

// sameSession reports whether two session infos name the same session, by id
// or by file path when one has no id yet.
func sameSession(a, b SessionInfo) bool {
	if a.ID != "" && a.ID == b.ID {
		return true
	}
	return a.Path != "" && a.Path == b.Path
}

// SameSession reports whether two session infos name the same session, by id
// or by file path when one has no id yet.
func SameSession(a, b SessionInfo) bool { return sameSession(a, b) }

// MergeSessionInfo fills the fields one session info lacks from another.
func MergeSessionInfo(old, next SessionInfo) SessionInfo { return mergeSessionInfo(old, next) }

// SessionTagEqual compares two tag lists for the view's memo.
func SessionTagEqual(a, b []SessionTag) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mergeSessionInfo(old, next SessionInfo) SessionInfo {
	if next.ID != "" {
		old.ID = next.ID
	}
	if next.Path != "" {
		old.Path = next.Path
	}
	if next.Name != "" {
		old.Name = next.Name
	}
	if next.FirstMessage != "" {
		old.FirstMessage = next.FirstMessage
	}
	if next.LastMessage != "" {
		old.LastMessage = next.LastMessage
	}
	if next.Cwd != "" {
		old.Cwd = next.Cwd
	}
	if !next.Created.IsZero() {
		old.Created = next.Created
	}
	if !next.Modified.IsZero() {
		old.Modified = next.Modified
	}
	if next.Messages > old.Messages {
		old.Messages = next.Messages
	}
	return old
}

// addSessionTag adds or updates the header tag of a session picked from the
// session menu.
func (g *Agent) addSessionTag(s SessionInfo) {
	if s.ID == "" && s.Path == "" && s.Name == "" &&
		s.FirstMessage == "" && s.LastMessage == "" {
		return
	}
	key := sessionTagKeyOf(s)
	tags := append([]SessionTag(nil), g.SessionTags.Peek()...)
	idx := -1
	for i := range tags {
		if tags[i].Key == key || sameSession(tags[i].Info, s) {
			idx = i
			break
		}
	}
	if idx < 0 && key != newSessionTagKey {
		for i := range tags {
			if tags[i].Key == newSessionTagKey {
				idx = i
				break
			}
		}
	}
	next := make([]SessionTag, 0, len(tags)+1)
	pos := -1
	for i, tag := range tags {
		if i == idx {
			if g.dismissedTags != nil {
				delete(g.dismissedTags, tag.Key)
			}
			pos = len(next)
			next = append(next, SessionTag{Key: key, Info: mergeSessionInfo(tag.Info, s)})
			continue
		}
		if tag.Key == key || sameSession(tag.Info, s) {
			// A second tag for the same session is the same tag: fold it in.
			if g.dismissedTags != nil {
				delete(g.dismissedTags, tag.Key)
			}
			if pos >= 0 {
				next[pos].Info = mergeSessionInfo(next[pos].Info, tag.Info)
			}
			continue
		}
		next = append(next, tag)
	}
	if pos < 0 {
		next = append(next, SessionTag{Key: key, Info: s})
	}
	if g.dismissedTags != nil {
		delete(g.dismissedTags, key)
		delete(g.dismissedTags, newSessionTagKey)
	}
	g.SessionTags.Set(next)
}

// touchCurrentSessionTag updates the tag of the session in use with the
// state pi reports, without adding a tag for a session still unknown.
func (g *Agent) touchCurrentSessionTag() {
	info := g.currentTagInfoPeek()
	if info.ID == "" && info.Path == "" && info.Name == "" &&
		info.FirstMessage == "" && info.LastMessage == "" {
		return
	}
	g.addSessionTag(info)
}

// syncSessionTags refreshes the tags whose sessions changed on disk.
func (g *Agent) syncSessionTags(list []SessionInfo) {
	tags := append([]SessionTag(nil), g.SessionTags.Peek()...)
	changed := false
	for i := range tags {
		for _, s := range list {
			if sameSession(tags[i].Info, s) {
				merged := mergeSessionInfo(tags[i].Info, s)
				if merged != tags[i].Info {
					tags[i].Info = merged
					changed = true
				}
				if key := sessionTagKeyOf(tags[i].Info); key != newSessionTagKey && key != tags[i].Key {
					tags[i].Key = key
					changed = true
				}
				break
			}
		}
	}
	if !changed {
		return
	}
	next := make([]SessionTag, 0, len(tags))
	for _, tag := range tags {
		dup := false
		for i := range next {
			if next[i].Key == tag.Key || sameSession(next[i].Info, tag.Info) {
				next[i].Info = mergeSessionInfo(next[i].Info, tag.Info)
				dup = true
				break
			}
		}
		if !dup {
			next = append(next, tag)
		}
	}
	g.SessionTags.Set(next)
}

func (g *Agent) lastUserPromptPeek() string {
	entries := g.Entries.Peek()
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Kind != EntryUser {
			continue
		}
		if text := strings.TrimSpace(e.Text.Peek()); text != "" {
			return text
		}
	}
	return ""
}

func (g *Agent) lastUserPromptGet() string {
	entries := g.Entries.Get()
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Kind != EntryUser {
			continue
		}
		if text := strings.TrimSpace(e.Text.Get()); text != "" {
			return text
		}
	}
	return ""
}

func (g *Agent) currentTagInfoPeek() SessionInfo {
	id, path, name := g.SessionID.Peek(), g.SessionPath.Peek(), g.SessionName.Peek()
	var info SessionInfo
	for _, s := range g.Sessions.Peek() {
		if id != "" && s.ID == id || path != "" && s.Path == path {
			info = s
			break
		}
	}
	if info.ID == "" {
		info.ID = id
	}
	if info.Path == "" {
		info.Path = path
	}
	if info.Name == "" {
		info.Name = name
	}
	if prompt := g.lastUserPromptPeek(); prompt != "" {
		info.LastMessage = prompt
		if info.FirstMessage == "" {
			info.FirstMessage = firstLine(prompt)
		}
	}
	return info
}

// isConversationEntry reports whether a row is part of the conversation's
// messages and runs, rather than a notice or error about them.
func isConversationEntry(kind EntryKind) bool {
	switch kind {
	case EntryUser, EntryAssistant, EntryThinking, EntryTool, EntryCommand:
		return true
	}
	return false
}

// HasConversation reports whether anything has been said or run in this
// agent's conversation yet, ignoring connection notices.
func (g *Agent) HasConversation() bool {
	for _, e := range g.Entries.Peek() {
		if isConversationEntry(e.Kind) {
			return true
		}
	}
	return false
}

// LastMessageTime is the time of the latest conversation message this agent
// shows, or zero when it has no message yet.
func (g *Agent) LastMessageTime() time.Time {
	entries := g.Entries.Get()
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if !isConversationEntry(e.Kind) {
			continue
		}
		if !e.At.IsZero() {
			return e.At
		}
	}
	return time.Time{}
}

// TagInfo is this agent's current session as the conversation's tag shows it,
// including the live last prompt and its saved session metadata.
func (g *Agent) TagInfo() SessionInfo { return g.currentTagInfoGet() }

// TagInfoPeek is TagInfo without subscribing to the agent's signals.
func (g *Agent) TagInfoPeek() SessionInfo { return g.currentTagInfoPeek() }

func (g *Agent) currentTagInfoGet() SessionInfo {
	id, path, name := g.SessionID.Get(), g.SessionPath.Get(), g.SessionName.Get()
	var info SessionInfo
	for _, s := range g.Sessions.Get() {
		if id != "" && s.ID == id || path != "" && s.Path == path {
			info = s
			break
		}
	}
	if info.ID == "" {
		info.ID = id
	}
	if info.Path == "" {
		info.Path = path
	}
	if info.Name == "" {
		info.Name = name
	}
	if prompt := g.lastUserPromptGet(); prompt != "" {
		info.LastMessage = prompt
		if info.FirstMessage == "" {
			info.FirstMessage = firstLine(prompt)
		}
	}
	return info
}

// DisplaySessionTags is the conversation header's tags: the sessions picked
// and the session in use, with its latest prompt from the live conversation,
// or from disk when it has no rows yet.
func (g *Agent) DisplaySessionTags() []SessionTag {
	tags := append([]SessionTag(nil), g.SessionTags.Get()...)
	list := g.Sessions.Get()
	for i := range tags {
		for _, s := range list {
			if sameSession(tags[i].Info, s) {
				tags[i].Info = mergeSessionInfo(tags[i].Info, s)
				break
			}
		}
		if key := sessionTagKeyOf(tags[i].Info); key != newSessionTagKey && key != tags[i].Key {
			tags[i].Key = key
		}
	}
	info := g.currentTagInfoGet()
	currentKey := sessionTagKeyOf(info)
	hasContent := info.LastMessage != "" || info.FirstMessage != "" || info.Name != ""
	idx := -1
	for i := range tags {
		if tags[i].Key == currentKey {
			idx = i
			break
		}
	}
	if idx < 0 && currentKey != newSessionTagKey {
		for i := range tags {
			if sameSession(tags[i].Info, info) || tags[i].Key == newSessionTagKey {
				idx = i
				tags[i].Key = currentKey
				break
			}
		}
	}
	if idx >= 0 {
		tags[idx].Key = currentKey
		tags[idx].Streaming = g.Busy.Get()
		tags[idx].Done = g.Done.Get()
		merged := mergeSessionInfo(tags[idx].Info, info)
		if prompt := g.lastUserPromptGet(); prompt != "" {
			merged.LastMessage = prompt
		}
		tags[idx].Info = merged
	} else if hasContent && !g.dismissedTags[currentKey] {
		tags = append(tags, SessionTag{Key: currentKey, Info: info})
	}
	// Keep one tag per session: an older tag keyed by path may share its
	// session with the tag keyed by id.
	next := make([]SessionTag, 0, len(tags))
	for _, tag := range tags {
		dup := false
		for i := range next {
			if next[i].Key == tag.Key || sameSession(next[i].Info, tag.Info) {
				next[i].Info = mergeSessionInfo(next[i].Info, tag.Info)
				if tag.Key == currentKey {
					next[i].Key = currentKey
				}
				dup = true
				break
			}
		}
		if !dup {
			next = append(next, tag)
		}
	}
	return next
}

// CloseSessionTag removes a session tag from the conversation header.
func (g *Agent) CloseSessionTag(key string) {
	var target SessionInfo
	foundDisplay := false
	for _, tag := range g.DisplaySessionTags() {
		if tag.Key == key {
			target = tag.Info
			foundDisplay = true
			break
		}
	}
	tags := append([]SessionTag(nil), g.SessionTags.Peek()...)
	next := make([]SessionTag, 0, len(tags))
	if g.dismissedTags == nil {
		g.dismissedTags = map[string]bool{}
	}
	g.dismissedTags[key] = true
	removed := false
	for _, tag := range tags {
		if tag.Key == key || sessionTagKeyOf(tag.Info) == key ||
			foundDisplay && sameSession(tag.Info, target) {
			removed = true
			g.dismissedTags[tag.Key] = true
			if k := sessionTagKeyOf(tag.Info); k != newSessionTagKey {
				g.dismissedTags[k] = true
			}
			continue
		}
		next = append(next, tag)
	}
	if foundDisplay {
		if k := sessionTagKeyOf(target); k != newSessionTagKey {
			g.dismissedTags[k] = true
		}
	}
	if !removed {
		// The active session's tag may not have been stored yet: let the
		// signal change so the dismissed tag goes from the header now.
		if info := g.currentTagInfoPeek(); sessionTagKeyOf(info) == key {
			tags = append(tags, SessionTag{Key: key, Info: info})
			g.SessionTags.Set(tags)
			next = next[:0]
			for _, tag := range tags {
				if tag.Key != key && sessionTagKeyOf(tag.Info) != key {
					next = append(next, tag)
				}
			}
		}
	}
	g.SessionTags.Set(next)
}

// TagPrompt is the full text a session tag shows on hover: the last prompt
// of the session it names.
func (g *Agent) TagPrompt(key string) string {
	for _, tag := range g.DisplaySessionTags() {
		if tag.Key == key {
			return SessionPrompt(tag.Info)
		}
	}
	if key == sessionTagKey(g.SessionID.Get(), g.SessionPath.Get()) {
		return SessionPrompt(g.currentTagInfoGet())
	}
	return ""
}

// TagActive reports whether the tag is the session in use.
func (g *Agent) TagActive(key string) bool {
	return key == sessionTagKey(g.SessionID.Get(), g.SessionPath.Get())
}

// ActivateSessionTag switches to the session a header tag names.
func (g *Agent) ActivateSessionTag(key string) {
	for _, tag := range g.DisplaySessionTags() {
		if tag.Key == key {
			g.SwitchSession(tag.Info)
			return
		}
	}
	if info := g.currentTagInfoPeek(); sessionTagKeyOf(info) == key {
		g.SwitchSession(info)
	}
}

// CurrentSessionTitle is the title of the session in use: its last prompt
// while pi knows one, and "New session" when nothing has been said.
func (g *Agent) CurrentSessionTitle() string {
	id := g.SessionID.Get()
	path := g.SessionPath.Get()
	for _, s := range g.Sessions.Get() {
		if id != "" && s.ID == id || path != "" && s.Path == path {
			if prompt := SessionPrompt(s); prompt != "" {
				return truncate(firstLine(prompt), 60)
			}
			break
		}
	}
	for _, e := range g.Entries.Get() {
		if e.Kind != EntryUser {
			continue
		}
		if text := firstLine(e.Text.Peek()); text != "" {
			return truncate(text, 60)
		}
	}
	if name := g.SessionName.Get(); name != "" {
		return truncate(name, 60)
	}
	return "New session"
}

// refreshSessions reloads the session panel from disk off the main thread.
func (g *Agent) refreshSessions() {
	if !g.host.AutoStart() {
		return
	}
	cwd := g.Path
	go func() {
		list := g.host.ListSessions(cwd)
		g.host.Post(func() {
			g.syncSessionTags(list)
			g.Sessions.Set(g.withCurrentSession(list))
		})
	}()
}

// withCurrentSession keeps the session in use in the list, even before pi has
// written its first message to disk.
func (g *Agent) withCurrentSession(list []SessionInfo) []SessionInfo {
	id := g.SessionID.Peek()
	if id == "" {
		return list
	}
	name := g.SessionName.Peek()
	for i := range list {
		if list[i].ID != id {
			continue
		}
		if name != "" {
			list[i].Name = name
		}
		return list
	}
	current := SessionInfo{
		Path:     g.SessionPath.Peek(),
		ID:       id,
		Name:     name,
		Modified: time.Now(),
	}
	return append([]SessionInfo{current}, list...)
}

// ForkMessage is one user prompt pi can fork from: the entry it names in
// the session file, and its text.
type ForkMessage struct {
	EntryID string
	Text    string
}

// parseForkMessages decodes the messages get_fork_messages returns.
func parseForkMessages(data map[string]any) []ForkMessage {
	raw, _ := data["messages"].([]any)
	out := make([]ForkMessage, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, _ := m["entryId"].(string)
		text, _ := m["text"].(string)
		if id != "" {
			out = append(out, ForkMessage{EntryID: id, Text: text})
		}
	}
	return out
}

// forkEntryIDForPrompt finds the pi session entry id of the user prompt
// local entry id names. pi reports forkable messages in append order, so the
// prompt's position, then its text and occurrence, identifies it.
func forkEntryIDForPrompt(entries []*Entry, entryID int, prompt string, messages []ForkMessage) string {
	if len(messages) == 0 {
		return ""
	}
	var local []string
	target := -1
	for _, e := range entries {
		if e.Kind != EntryUser || e.Text == nil {
			continue
		}
		text := strings.TrimSpace(e.Text.Peek())
		if text == "" {
			continue
		}
		if e.ID == entryID {
			target = len(local)
		}
		local = append(local, text)
	}
	if target < 0 {
		return ""
	}
	prompt = strings.TrimSpace(prompt)
	if local[target] != "" {
		prompt = local[target]
	}
	if target < len(messages) && strings.TrimSpace(messages[target].Text) == prompt {
		return messages[target].EntryID
	}
	occurrence := 0
	for i := 0; i < target && i < len(local); i++ {
		if local[i] == prompt {
			occurrence++
		}
	}
	seen := 0
	for _, m := range messages {
		if strings.TrimSpace(m.Text) != prompt {
			continue
		}
		if seen == occurrence {
			return m.EntryID
		}
		seen++
	}
	return ""
}

// ForkStart is what a freshly started pi needs to open a saved session and
// fork it at one of its user prompts.
type ForkStart struct {
	Source  SessionInfo
	EntryID string
	Text    string
}

// FindForkEntry resolves the pi session entry id of the user prompt local
// entry id names, asking pi for the messages it can fork from. done gets an
// empty string when no message matches.
func (g *Agent) FindForkEntry(entryID int, prompt string, done func(string)) {
	g.Exec("get_fork_messages", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_fork_messages")
		if !ok {
			return
		}
		messages := parseForkMessages(data)
		forkID := forkEntryIDForPrompt(g.Entries.Peek(), entryID, prompt, messages)
		if forkID == "" {
			g.pushError("fork failed: no prompt to fork from")
			return
		}
		if done != nil {
			done(forkID)
		}
	})
}

// startFork opens the source session in this pi and forks it at the prompt,
// then draws the forked history and puts the prompt back in the composer.
func (g *Agent) startFork(f ForkStart) {
	fork := func() {
		g.Exec("fork", map[string]any{"entryId": f.EntryID}, func(resp *Response, err error) {
			data, ok := g.expectData(resp, err, "fork")
			if !ok {
				return
			}
			if cancelled, _ := data["cancelled"].(bool); cancelled {
				g.pushNotice("Fork cancelled")
				return
			}
			text, _ := data["text"].(string)
			if strings.TrimSpace(text) == "" {
				text = f.Text
			}
			g.clearConversation()
			g.Busy.Set(false)
			g.runStart = time.Time{}
			g.SessionID.Set("")
			g.SessionPath.Set("")
			g.SessionName.Set("")
			g.host.SessionsChanged()
			g.Input.Set(text)
			g.pushNotice("Forked to new session")
			g.loadHistory()
			g.refreshState()
			g.refreshThinkingLevels()
			g.refreshStats()
			g.refreshSessions()
		})
	}
	if f.Source.Path == "" {
		fork()
		return
	}
	g.Exec("switch_session", map[string]any{"sessionPath": f.Source.Path}, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "switch_session")
		if !ok {
			return
		}
		if cancelled, _ := data["cancelled"].(bool); cancelled {
			g.pushNotice("Fork cancelled")
			return
		}
		fork()
	})
}

// ForkPrompt forks the session at the user prompt local entry id names:
// pi creates a new session holding the history before that prompt, which is
// redrawn here, and the prompt text goes back into the composer for editing.
func (g *Agent) ForkPrompt(entryID int, prompt string, done func(string)) {
	g.FindForkEntry(entryID, prompt, func(forkID string) {
		g.Exec("fork", map[string]any{"entryId": forkID}, func(resp *Response, err error) {
			data, ok := g.expectData(resp, err, "fork")
			if !ok {
				return
			}
			if cancelled, _ := data["cancelled"].(bool); cancelled {
				g.pushNotice("Fork cancelled")
				return
			}
			text, _ := data["text"].(string)
			if strings.TrimSpace(text) == "" {
				text = prompt
			}
			g.clearConversation()
			g.Busy.Set(false)
			g.runStart = time.Time{}
			g.SessionID.Set("")
			g.SessionPath.Set("")
			g.SessionName.Set("")
			g.host.SessionsChanged()
			g.Input.Set(text)
			g.pushNotice("Forked to new session")
			g.loadHistory()
			g.refreshState()
			g.refreshThinkingLevels()
			g.refreshStats()
			g.refreshSessions()
			if done != nil {
				done(text)
			}
		})
	})
}

// SwitchSession opens a session from the session panel, then draws its
// history, which RPC does not replay as events.
func (g *Agent) SwitchSession(s SessionInfo) {
	g.addSessionTag(s)
	if s.Path == "" || s.Path == g.SessionPath.Peek() {
		return
	}
	g.Exec("switch_session", map[string]any{"sessionPath": s.Path}, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "switch_session")
		if !ok {
			return
		}
		if cancelled, _ := data["cancelled"].(bool); cancelled {
			g.pushNotice("Session switch cancelled")
			return
		}

		g.clearConversation()
		g.Busy.Set(false)
		g.runStart = time.Time{}
		g.SessionID.Set(s.ID)
		g.SessionPath.Set(s.Path)
		g.SessionName.Set(s.Name)
		g.host.SessionsChanged()
		g.addSessionTag(s)
		g.touchCurrentSessionTag()
		g.pushNotice("Opened session %s", SessionTitle(s))
		g.loadHistory()
		g.refreshState()
		g.refreshThinkingLevels()
		g.refreshStats()
		g.refreshSessions()
	})
}

// loadHistory asks pi for the conversation it now has, and renders it as the
// rows a live run would have made.
func (g *Agent) loadHistory() {
	g.Exec("get_messages", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_messages")
		if !ok {
			return
		}
		raw, _ := data["messages"].([]any)
		g.loadHistoryTimes(func(times historyTiming) {
			g.renderHistory(raw, times)
			if g.ScrollToEnd != nil {
				g.ScrollToEnd()
			}
		})
	})
}

// historyTiming maps each message to the time its session entry was
// persisted. That is when the previous message finished, which tells a prompt
// queued while that message ran (a steering or follow-up prompt) from one
// typed after the run settled.
type historyTiming struct {
	byKey map[string][]time.Time
}

func historyTimingKey(role string, timestampMs int64) string {
	return role + "\x00" + strconv.FormatInt(timestampMs, 10)
}

func (h historyTiming) take(msg *Message) time.Time {
	if len(h.byKey) == 0 || msg.Timestamp <= 0 {
		return time.Time{}
	}
	key := historyTimingKey(msg.Role, int64(msg.Timestamp))
	times := h.byKey[key]
	if len(times) == 0 {
		return time.Time{}
	}
	h.byKey[key] = times[1:]
	return times[0]
}

// loadHistoryTimes reads the timestamps of the active session's message
// entries, falling back to none when pi cannot report entries.
func (g *Agent) loadHistoryTimes(done func(historyTiming)) {
	g.Exec("get_entries", nil, func(resp *Response, err error) {
		timing := historyTiming{byKey: map[string][]time.Time{}}
		if err == nil && resp != nil && resp.Success {
			var data struct {
				Entries []struct {
					Type      string          `json:"type"`
					Timestamp string          `json:"timestamp"`
					Message   json.RawMessage `json:"message"`
				} `json:"entries"`
			}
			if json.Unmarshal(resp.Data, &data) == nil {
				for _, entry := range data.Entries {
					at := parseEntryTime(entry.Timestamp)
					if at.IsZero() {
						continue
					}
					var role string
					var timestamp float64
					switch entry.Type {
					case "message":
						var m struct {
							Role      string  `json:"role"`
							Timestamp float64 `json:"timestamp"`
						}
						if json.Unmarshal(entry.Message, &m) != nil || m.Role == "" || m.Timestamp <= 0 {
							continue
						}
						role, timestamp = m.Role, m.Timestamp
					case "compaction":
						role, timestamp = "compactionSummary", float64(at.UnixMilli())
					case "branch_summary":
						role, timestamp = "branchSummary", float64(at.UnixMilli())
					case "custom_message":
						role, timestamp = "custom", float64(at.UnixMilli())
					default:
						continue
					}
					key := historyTimingKey(role, int64(timestamp))
					timing.byKey[key] = append(timing.byKey[key], at)
				}
			}
		}
		done(timing)
	})
}

// queuedUserPrompt reports whether a user prompt was typed while the previous
// message was still running or looping, so it belongs to the same box.
func queuedUserPrompt(prev *Message, prevAt time.Time, prevQueued bool, timestamp float64) bool {
	if prev == nil {
		return false
	}
	if prev.Role == "user" {
		return prevQueued
	}
	if prev.Role == "toolResult" {
		return true
	}
	if prev.Role != "assistant" {
		return false
	}
	if prev.StopReason == "toolUse" {
		return true
	}
	end := int64(0)
	if !prevAt.IsZero() {
		end = prevAt.UnixMilli()
	} else if prev.DurationMs > 0 {
		end = int64(prev.Timestamp) + prev.DurationMs
	}
	return end > 0 && timestamp > 0 && int64(timestamp) < end
}

func (g *Agent) renderHistory(items []any, times historyTiming) {
	g.toolEntries = map[string]*Entry{}
	g.sessionReasoning = 0
	g.group = 0
	g.loopActive = false

	var prev *Message
	var prevAt time.Time
	prevQueued := false
	for _, item := range items {
		payload, err := json.Marshal(item)
		if err != nil {
			continue
		}
		var msg Message
		if err := json.Unmarshal(payload, &msg); err != nil {
			continue
		}
		entryAt := times.take(&msg)
		if msg.Usage != nil {
			g.sessionReasoning += msg.Usage.Reasoning
		}
		at := time.Time{}
		if msg.Timestamp > 0 {
			at = time.UnixMilli(int64(msg.Timestamp))
		}
		stamp := func(e *Entry) *Entry {
			if !at.IsZero() {
				e.At = at
			}
			return e
		}

		switch msg.Role {
		case "user":
			if text := strings.TrimSpace(msg.Text()); text != "" {
				queued := queuedUserPrompt(prev, prevAt, prevQueued, msg.Timestamp)
				if !queued || g.group == 0 {
					g.group = 0
				}
				e := stamp(g.newEntry(EntryUser))
				e.Text.Set(text)
				g.appendEntry(e)
				prevQueued = queued
			} else {
				prevQueued = false
			}

		case "assistant":
			for _, block := range msg.Blocks() {
				switch block.Type {
				case "thinking":
					if block.Thinking == "" {
						continue
					}
					e := stamp(g.newEntry(EntryThinking))
					e.Text.Set(block.Thinking)
					e.Done.Set(true)
					g.appendEntry(e)

				case "text":
					if strings.TrimSpace(block.Text) == "" {
						continue
					}
					e := stamp(g.newEntry(EntryAssistant))
					e.Text.Set(block.Text)
					e.Done.Set(true)
					g.appendEntry(e)

				case "toolCall":
					e := stamp(g.toolEntry(block.ID))
					e.Name = block.Name
					e.Args = strings.TrimSpace(formatArgs(block.Arguments))
					e.FullArgs = strings.TrimSpace(formatArgsFull(block.Arguments))
					e.Done.Set(true)
					g.appendEntry(e)
				}
			}

		case "toolResult":
			e := g.toolEntries[msg.ToolCallID]
			if e == nil {
				e = stamp(g.newEntry(EntryTool))
				e.Name = msg.ToolName
				g.appendEntry(e)
			}
			if text := strings.TrimSpace(msg.Text()); text != "" {
				e.Text.Set(truncateLines(text, 200))
			}
			e.Failed.Set(msg.IsError)
			e.Done.Set(true)

		case "bashExecution":
			e := stamp(g.newEntry(EntryCommand))
			e.Name = "bash"
			e.Args = msg.Command
			e.FullArgs = msg.Command
			if msg.Output != "" {
				e.Text.Set(truncateLines(msg.Output, 200))
			}
			switch {
			case msg.Cancelled:
				e.Status.Set("cancelled")
			case msg.ExitCode != nil && *msg.ExitCode != 0:
				e.Failed.Set(true)
				e.Status.Set(fmt.Sprintf("exit %d", *msg.ExitCode))
			case msg.ExitCode != nil:
				e.Status.Set("exit 0")
			}
			e.Done.Set(true)
			g.appendEntry(e)

		case "compactionSummary":
			g.pushNotice("Compacted conversation (%s tokens before)", humanTokens(msg.TokensBefore))

		case "branchSummary":
			if msg.Summary != "" {
				g.pushNotice("Branch summary: %s", truncate(firstLine(msg.Summary), 120))
			}
		}
		if msg.Role != "user" {
			prevQueued = false
		}
		prev = &msg
		prevAt = entryAt
	}
	g.group = 0
	g.loopActive = false
	g.touchCurrentSessionTag()
}
