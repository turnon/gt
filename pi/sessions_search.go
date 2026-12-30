package pi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Session message categories a session search can be filtered by.
const (
	SessionRoleUser      = "user"
	SessionRoleAssistant = "assistant"
	SessionRoleThink     = "think"
)

// SessionSearchOptions are how a session search matches: case sensitively,
// the query as a regular expression, and which categories of messages to
// search. An empty Roles searches every category.
type SessionSearchOptions struct {
	MatchCase bool
	Regex     bool
	Roles     []string
}

// Compile turns query into the expression it searches with.
func (o SessionSearchOptions) Compile(query string) (*regexp.Regexp, error) {
	pattern := query
	if !o.Regex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if !o.MatchCase {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern)
}

// SessionRoleCategory maps a history line's role to the search category the
// menu offers: user, assistant, or think. Roles outside those categories are
// only matched when a search has no role filter.
func SessionRoleCategory(role string) string {
	switch role {
	case "user", "custom", "hookMessage", "name":
		return SessionRoleUser
	case "assistant", "compactionSummary", "branchSummary", "summary":
		return SessionRoleAssistant
	case "thinking":
		return SessionRoleThink
	default:
		return ""
	}
}

// allows reports whether a line with role is in the searched categories.
func (o SessionSearchOptions) allows(role string) bool {
	if len(o.Roles) == 0 {
		return true
	}
	category := SessionRoleCategory(role)
	for _, want := range o.Roles {
		if want == category {
			return true
		}
	}
	return false
}

// SessionMatch is one occurrence of the query in a saved session's history:
// the session file and entry it is in, the role of the message, the line
// within that message, byte column and length, and the line shown in the
// results.
type SessionMatch struct {
	Path      string
	EntryID   string
	Message   int
	Role      string
	Category  string
	Line      int
	Col       int
	Length    int
	Text      string
	Query     string
	MatchCase bool
	Regex     bool
}

// Key is the match's key in the results list.
func (m SessionMatch) Key() string {
	return fmt.Sprintf("%s:%d:%d:%d", m.Path, m.Message, m.Line, m.Col)
}

// SessionGroup is one session's matches in the results, in the order the
// sessions were searched.
type SessionGroup struct {
	Session SessionInfo    `json:"session"`
	Matches []SessionMatch `json:"matches"`
}

// SessionSearchLimit bounds the matches a session search keeps.
const SessionSearchLimit = 500

// sessionSearchLine is one line of searchable text pulled from a session
// file, with the entry and role it came from.
type sessionSearchLine struct {
	entryID string
	message int
	role    string
	line    int
	text    string
}

// SearchSessions finds query in the saved sessions of dir, newest first,
// grouping the matches by session. It returns the groups and how many
// matches they hold.
func SearchSessions(dir, query string, opts SessionSearchOptions) ([]SessionGroup, int, error) {
	return SearchSessionsContext(context.Background(), dir, query, opts)
}

// SearchSessionsContext is SearchSessions, stopping when ctx is done.
func SearchSessionsContext(ctx context.Context, dir, query string, opts SessionSearchOptions) ([]SessionGroup, int, error) {
	return SearchSessionFiles(ctx, ListSessions(dir), query, opts)
}

// SearchSessionFiles searches the histories of the given sessions in
// parallel, keeping their order. A session whose file cannot be read is
// matched by its saved metadata if it has any.
func SearchSessionFiles(ctx context.Context, sessions []SessionInfo, query string, opts SessionSearchOptions) ([]SessionGroup, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if query == "" {
		return nil, 0, nil
	}
	re, err := opts.Compile(query)
	if err != nil {
		return nil, 0, err
	}
	if len(sessions) == 0 {
		return nil, 0, nil
	}

	type job struct {
		index   int
		session SessionInfo
	}
	type outcome struct {
		session SessionInfo
		matches []SessionMatch
	}
	// Each session's answer has its own slot, so workers finishing out of
	// order wait there while the main goroutine commits results in session
	// order.
	results := make([]chan outcome, len(sessions))
	for i := range results {
		results[i] = make(chan outcome, 1)
	}
	jobs := make(chan job, max(1, min(runtime.GOMAXPROCS(0), sessionSearchWorkers, len(sessions)))*2)
	done := make(chan struct{})
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { close(done) }) }

	var feedWG, workWG sync.WaitGroup
	feedWG.Add(1)
	go func() {
		defer feedWG.Done()
		defer close(jobs)
		for i, s := range sessions {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			default:
			}
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case jobs <- job{index: i, session: s}:
			}
		}
	}()
	workers := max(1, min(runtime.GOMAXPROCS(0), sessionSearchWorkers, len(sessions)))
	for range workers {
		workWG.Add(1)
		go func() {
			defer workWG.Done()
			for {
				select {
				case <-done:
					return
				case <-ctx.Done():
					return
				default:
				}
				select {
				case <-done:
					return
				case <-ctx.Done():
					return
				case j, ok := <-jobs:
					if !ok {
						return
					}
					results[j.index] <- searchSessionFile(ctx, j.session, query, opts, re)
				}
			}
		}()
	}

	var groups []SessionGroup
	total := 0
	for i := range sessions {
		select {
		case <-ctx.Done():
			stop()
			workWG.Wait()
			feedWG.Wait()
			return nil, 0, ctx.Err()
		case out := <-results[i]:
			matches := out.matches
			if remaining := SessionSearchLimit - total; len(matches) > remaining {
				matches = matches[:remaining]
			}
			if len(matches) == 0 {
				continue
			}
			total += len(matches)
			groups = append(groups, SessionGroup{Session: out.session, Matches: matches})
			if total >= SessionSearchLimit {
				stop()
				workWG.Wait()
				feedWG.Wait()
				return groups, total, nil
			}
		}
	}
	workWG.Wait()
	feedWG.Wait()
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	return groups, total, nil
}

// sessionSearchWorkers bounds the sessions a search reads at once.
const sessionSearchWorkers = 8

// searchSessionFile reads one session and finds up to the search limit of
// its matches.
func searchSessionFile(ctx context.Context, s SessionInfo, query string, opts SessionSearchOptions, re *regexp.Regexp) (out struct {
	session SessionInfo
	matches []SessionMatch
}) {
	var lines []sessionSearchLine
	if s.Path != "" {
		info, found, ok := scanSessionForSearch(s.Path)
		if ok {
			s = mergeSessionInfo(s, info)
		}
		lines = found
	}
	// When a session's file cannot be read, its saved metadata still gives
	// a keyword something to match, as the session menu showed it.
	if len(lines) == 0 {
		if s.FirstMessage != "" {
			lines = append(lines, sessionSearchLine{message: 0, role: "user", text: strings.TrimSpace(s.FirstMessage)})
		}
		if s.LastMessage != "" && s.LastMessage != s.FirstMessage {
			lines = append(lines, sessionSearchLine{message: 1, role: "user", text: strings.TrimSpace(s.LastMessage)})
		}
	}
	matches := make([]SessionMatch, 0)
	if s.Name != "" && opts.allows("name") {
		matches = append(matches, matchSessionText(s, sessionSearchLine{
			message: -1,
			role:    "name",
			line:    0,
			text:    strings.TrimSpace(s.Name),
		}, query, opts, re, SessionSearchLimit)...)
	}
	for _, line := range lines {
		if err := ctx.Err(); err != nil {
			break
		}
		if len(matches) >= SessionSearchLimit {
			break
		}
		if !opts.allows(line.role) {
			continue
		}
		matches = append(matches, matchSessionText(s, line, query, opts, re, SessionSearchLimit-len(matches))...)
	}
	out.session = s
	out.matches = matches
	return out
}

// matchSessionText finds up to limit occurrences of re in one line of a
// session's text.
func matchSessionText(s SessionInfo, line sessionSearchLine, query string, opts SessionSearchOptions, re *regexp.Regexp, limit int) []SessionMatch {
	if limit <= 0 || line.text == "" {
		return nil
	}
	locs := re.FindAllStringIndex(line.text, limit)
	if len(locs) == 0 {
		return nil
	}
	matches := make([]SessionMatch, 0, len(locs))
	for _, loc := range locs {
		at, end := loc[0], loc[1]
		matches = append(matches, SessionMatch{
			Path:      s.Path,
			EntryID:   line.entryID,
			Message:   line.message,
			Role:      line.role,
			Category:  SessionRoleCategory(line.role),
			Line:      line.line,
			Col:       at,
			Length:    end - at,
			Text:      sessionSnippet(line.text, at, 160),
			Query:     query,
			MatchCase: opts.MatchCase,
			Regex:     opts.Regex,
		})
	}
	return matches
}

// sessionSnippet cuts a long line to at most limit runes around the match,
// so the query stays visible in the result.
func sessionSnippet(line string, at, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(line) <= limit {
		return line
	}
	runes := []rune(line)
	before := utf8.RuneCountInString(line[:min(at, len(line))])
	start := max(0, before-limit/3)
	if start+limit > len(runes) {
		start = max(0, len(runes)-limit)
	}
	out := string(runes[start:min(start+limit, len(runes))])
	if start > 0 {
		out = "…" + out
	}
	if start+limit < len(runes) {
		out += "…"
	}
	return out
}

// scanSessionForSearch reads a session file once, building its SessionInfo
// and the lines of its history that a keyword search can match. It reports
// whether the file held a session header.
func scanSessionForSearch(path string) (SessionInfo, []sessionSearchLine, bool) {
	file, err := os.Open(path)
	if err != nil {
		return SessionInfo{}, nil, false
	}
	defer file.Close()

	info := SessionInfo{Path: path}
	var header bool
	var lastActivity time.Time
	var messageIndex int
	var lines []sessionSearchLine

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		var entry struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Timestamp string          `json:"timestamp"`
			Cwd       string          `json:"cwd"`
			Name      string          `json:"name"`
			Summary   string          `json:"summary"`
			Content   json.RawMessage `json:"content"`
			Message   json.RawMessage `json:"message"`
		}
		if err := json.Unmarshal([]byte(raw), &entry); err != nil {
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
			msg := decodeMessage(entry.Message)
			if msg == nil {
				continue
			}
			messageIndex++
			if header {
				info.Messages++
				if msg.Role == "user" || msg.Role == "assistant" {
					if activity := messageTime(msg, entry.Timestamp); activity.After(lastActivity) {
						lastActivity = activity
					}
				}
				if msg.Role == "user" {
					text := strings.TrimSpace(msg.Text())
					if text != "" {
						if info.FirstMessage == "" {
							info.FirstMessage = firstLine(text)
						}
						info.LastMessage = text
					}
				}
			}
		}

		if entry.Type == "session" || (!header && entry.Type != "message") {
			continue
		}
		entryID := entry.ID
		switch entry.Type {
		case "message":
			msg := decodeMessage(entry.Message)
			if msg == nil {
				continue
			}
			appendSessionMessageLines(&lines, entryID, messageIndex-1, msg)
		case "compaction", "branch_summary":
			appendSessionTextLines(&lines, entryID, messageIndex, "summary", entry.Summary)
		case "custom_message":
			msg := &Message{Content: entry.Content}
			appendSessionTextLines(&lines, entryID, messageIndex, "custom", msg.Text())
		}
	}
	if !header {
		return info, lines, false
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
	return info, lines, true
}

// appendSessionMessageLines pulls the readable text out of one history
// message into search lines.
func appendSessionMessageLines(lines *[]sessionSearchLine, entryID string, index int, msg *Message) {
	switch msg.Role {
	case "user", "custom", "hookMessage":
		appendSessionTextLines(lines, entryID, index, "user", msg.Text())
	case "assistant":
		for _, block := range msg.Blocks() {
			switch block.Type {
			case "text":
				appendSessionTextLines(lines, entryID, index, "assistant", block.Text)
			case "thinking":
				appendSessionTextLines(lines, entryID, index, "thinking", block.Thinking)
			case "toolCall":
				text := strings.TrimSpace(block.Name + " " + formatArgsFull(block.Arguments))
				appendSessionTextLines(lines, entryID, index, "tool", text)
			}
		}
	case "toolResult":
		appendSessionTextLines(lines, entryID, index, "tool", msg.Text())
	case "bashExecution":
		appendSessionTextLines(lines, entryID, index, "command", msg.Command)
		appendSessionTextLines(lines, entryID, index, "command", msg.Output)
	case "compactionSummary", "branchSummary":
		appendSessionTextLines(lines, entryID, index, "summary", msg.Summary)
	default:
		appendSessionTextLines(lines, entryID, index, msg.Role, msg.Text())
	}
}

// appendSessionTextLines splits text into trimmed non-empty lines and adds
// them to the searchable history.
func appendSessionTextLines(lines *[]sessionSearchLine, entryID string, index int, role, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" {
			continue
		}
		*lines = append(*lines, sessionSearchLine{
			entryID: entryID,
			message: index,
			role:    role,
			line:    i,
			text:    line,
		})
	}
}
