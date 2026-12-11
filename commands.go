package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const helpText = `Commands
  /help                      show this help
  /quit, /exit               close gt
  /abort, /stop              abort the running turn
  /new                       start a fresh session
  /clear                     clear the conversation on screen
  /state                     session state summary
  /stats                     token, cost, and context usage
  /models                    list configured models
  /model [provider/id]       choose or switch the model (⌘M)
  /thinking [level]          choose or set the thinking level (⌘⇧M)
  /compact [instructions]    compact the conversation
  /bash <command>            run a shell command through pi
  /name <name>               set the session display name
  /messages                  list conversation messages
  /last                      show the last assistant text
  /json <record>             send a raw RPC command

Anything else is sent as a prompt, so pi's own slash commands,
skills (/skill:name) and prompt templates still work.`

// submit sends what is in the composer, as a prompt or a command.
func (g *agent) submit() {
	text := strings.TrimSpace(g.input.Peek())
	if text == "" {
		return
	}
	g.input.Set("")
	if strings.HasPrefix(text, "/") && g.handleCommand(text) {
		return
	}
	g.pushUser(text)
	g.sendPrompt(text)
	if g.list != nil && g.list.Valid() {
		g.list.ScrollToEnd()
	}
}

func (g *agent) sendPrompt(text string) {
	fields := map[string]any{"message": text}
	if g.busy.Peek() {
		fields["streamingBehavior"] = g.a.cfg.streamingBehavior
	}
	g.exec("prompt", fields, func(resp *Response, err error) {
		if !g.expectOK(resp, err, "prompt") {
			return
		}
		if g.a.cfg.verbose {
			if d, _ := resp.DataMap()["disposition"].(string); d != "" {
				g.pushNotice("prompt %s", d)
			}
		}
	})
}

// handleCommand runs a local slash command, and reports whether it was one.
func (g *agent) handleCommand(line string) bool {
	name, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	rest = strings.TrimSpace(rest)

	switch name {
	case "/help", "/h", "/?":
		g.showInfo("Help", helpText)

	case "/quit", "/exit", "/q":
		g.quit()

	case "/abort", "/stop":
		g.abort()

	case "/new":
		g.newSession()

	case "/clear":
		g.clearConversation()
		g.pushNotice("Conversation cleared on screen")

	case "/state":
		g.showState()

	case "/stats":
		g.showStats()

	case "/models":
		g.showModels()

	case "/model":
		g.setModel(rest)

	case "/thinking":
		g.setThinking(rest)

	case "/compact":
		g.compact(rest)

	case "/bash", "/sh":
		if rest == "" {
			g.pushError("usage: /bash <command>")
			return true
		}
		g.runBash(rest)

	case "/name":
		if rest == "" {
			g.pushError("usage: /name <name>")
			return true
		}
		g.setName(rest)

	case "/messages":
		g.showMessages()

	case "/last":
		g.showLast()

	case "/json":
		g.rawCommand(rest)

	default:
		return false
	}
	return true
}

func (g *agent) abort() {
	g.exec("abort", nil, func(resp *Response, err error) {
		g.expectOK(resp, err, "abort")
	})
}

func (g *agent) quit() {
	if g.a.win != nil {
		g.a.win.Close()
	}
}

func (g *agent) clearConversation() {
	g.entries.Set(nil)
	g.textEntries = map[int]*entry{}
	g.thinkEntries = map[int]*entry{}
	g.toolEntries = map[string]*entry{}
	g.liveBash = nil
	g.queueLine.Set("")
}

func (g *agent) newSession() {
	g.exec("new_session", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "new_session")
		if !ok {
			return
		}
		if cancelled, _ := data["cancelled"].(bool); cancelled {
			g.pushNotice("New session cancelled")
			return
		}
		g.clearConversation()
		g.busy.Set(false)
		g.runStart = time.Time{}
		g.pushNotice("Started a new session")
		g.refreshState()
		g.refreshStats()
		g.refreshSessions()
	})
}

func (g *agent) showInfo(title, body string) {
	g.a.infoTitle.Set(title)
	g.a.infoBody.Set(body)
	g.a.infoOpen.Set(true)
}

func (g *agent) toast(msg string) {
	g.a.toast(msg)
}

func (g *agent) showState() {
	g.exec("get_state", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_state")
		if !ok {
			return
		}
		name, _ := data["sessionName"].(string)
		if name == "" {
			name = "(unnamed)"
		}
		model := "none"
		if m, ok := data["model"].(map[string]any); ok {
			model = fmt.Sprintf("%v/%v", m["provider"], m["id"])
		}
		var b strings.Builder
		fmt.Fprintf(&b, "model       %s\n", model)
		fmt.Fprintf(&b, "thinking    %v\n", data["thinkingLevel"])
		fmt.Fprintf(&b, "streaming   %v   compacting %v\n", data["isStreaming"], data["isCompacting"])
		fmt.Fprintf(&b, "messages    %v   pending %v\n", data["messageCount"], data["pendingMessageCount"])
		fmt.Fprintf(&b, "session     %s %s\n", shortSession(data["sessionId"]), name)
		fmt.Fprintf(&b, "steering    %v   follow-up %v\n", data["steeringMode"], data["followUpMode"])
		g.showInfo("Session state", b.String())
	})
}

func (g *agent) showStats() {
	g.exec("get_session_stats", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_session_stats")
		if !ok {
			return
		}
		tokens, _ := data["tokens"].(map[string]any)
		var b strings.Builder
		fmt.Fprintf(&b, "messages    %v user, %v assistant, %v tool calls\n",
			asInt(data["userMessages"]), asInt(data["assistantMessages"]), asInt(data["toolCalls"]))
		fmt.Fprintf(&b, "tokens      %s in, %s out, %s cache read, %s cache write (%s total)\n",
			humanTokens(asInt(tokens["input"])), humanTokens(asInt(tokens["output"])),
			humanTokens(asInt(tokens["cacheRead"])), humanTokens(asInt(tokens["cacheWrite"])),
			humanTokens(asInt(tokens["total"])))
		fmt.Fprintf(&b, "cost        $%.4f\n", asFloat(data["cost"]))
		if usage, ok := data["contextUsage"].(map[string]any); ok {
			fmt.Fprintf(&b, "context     %s / %s (%.0f%%)\n", humanTokens(asInt(usage["tokens"])),
				humanTokens(asInt(usage["contextWindow"])), asFloat(usage["percent"]))
		}
		g.showInfo("Session stats", b.String())
	})
}

func (g *agent) showModels() {
	g.exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		g.showInfo("Models", modelListText(data["models"], g.modelKey.Peek()))
	})
}

// showModelSheet raises the model chooser from the status bar, loading the
// models first if pi's list has not arrived yet.
func (g *agent) showModelSheet() {
	g.a.sheetAgent = g
	g.a.modelQuery.Set("")
	g.ensureModels(func([]modelInfo) { g.a.modelOpen.Set(true) })
}

// showModelPicker opens the model chooser, loading the models first if pi's
// list has not arrived yet.
func (g *agent) showModelPicker() {
	g.ensureModels(g.openModelPicker)
}

// ensureModels gives fn pi's models, asking pi for them if they have not
// arrived yet.
func (g *agent) ensureModels(fn func([]modelInfo)) {
	if models := g.models.Peek(); len(models) > 0 {
		fn(models)
		return
	}
	g.exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		models := g.a.configuredFirst(parseModels(data))
		g.models.Set(models)
		fn(models)
	})
}

func (g *agent) openModelPicker(models []modelInfo) {
	current := g.modelKey.Peek()
	items := make([]pickItem, 0, len(models))
	for _, mi := range models {
		mi := mi
		items = append(items, pickItem{
			key:     mi.key(),
			label:   modelName(mi),
			detail:  modelDetail(mi),
			current: mi.key() == current,
			choose:  func() { g.applyModel(mi.Provider, mi.ID) },
		})
	}
	g.openPicker("Model", items)
}

// showThinkingSheet raises the thinking-level chooser from the status bar,
// loading the levels pi offers for the current model if they have not
// arrived yet.
func (g *agent) showThinkingSheet() {
	g.a.sheetAgent = g
	g.ensureThinkingLevels(func([]string) { g.a.thinkingOpen.Set(true) })
}

// showThinkingPicker opens the thinking chooser, loading the levels pi offers
// for the current model if they have not arrived yet.
func (g *agent) showThinkingPicker() {
	g.ensureThinkingLevels(g.openThinkingPicker)
}

// showSessionSheet raises the session panel from the status bar and asks
// for the sessions on disk again, so a session started elsewhere shows.
func (g *agent) showSessionSheet() {
	g.a.sheetAgent = g
	g.refreshSessions()
	g.a.sessionOpen.Set(true)
}

// ensureThinkingLevels gives fn pi's thinking levels, asking pi for them if
// they have not arrived yet.
func (g *agent) ensureThinkingLevels(fn func([]string)) {
	if levels := g.thinkingLevels.Peek(); len(levels) > 0 {
		fn(levels)
		return
	}
	g.exec("get_available_thinking_levels", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_thinking_levels")
		if !ok {
			return
		}
		levels := parseThinkingLevels(data)
		g.thinkingLevels.Set(levels)
		fn(levels)
	})
}

func (g *agent) openThinkingPicker(levels []string) {
	current := g.thinking.Peek()
	items := make([]pickItem, 0, len(levels))
	for _, level := range levels {
		level := level
		items = append(items, pickItem{
			key: level, label: level, current: level == current,
			choose: func() { g.setThinking(level) },
		})
	}
	g.openPicker("Thinking", items)
}

func (g *agent) openPicker(title string, items []pickItem) {
	g.a.pickTitle.Set(title)
	g.a.pickItems.Set(items)
	g.a.pickOpen.Set(true)
}

func modelListText(raw any, current string) string {
	models, _ := raw.([]any)
	if len(models) == 0 {
		return "(no models configured)"
	}
	lines := make([]string, 0, len(models))
	for _, item := range models {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		key := fmt.Sprintf("%v/%v", m["provider"], m["id"])
		label := key
		if name, _ := m["name"].(string); name != "" && name != m["id"] {
			label += "  " + name
		}
		label += "  (" + humanTokens(asInt(m["contextWindow"])) + " ctx)"
		if key == current {
			label += "  ←"
		}
		lines = append(lines, label)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func (g *agent) setModel(target string) {
	if target == "" {
		g.showModelPicker()
		return
	}

	if provider, id, ok := strings.Cut(target, "/"); ok {
		g.applyModel(provider, id)
		return
	}

	g.exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		models, _ := data["models"].([]any)
		var matches []modelInfo
		lower := strings.ToLower(target)
		for _, item := range models {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id, _ := m["id"].(string)
			name, _ := m["name"].(string)
			prov, _ := m["provider"].(string)
			if strings.Contains(strings.ToLower(id), lower) || strings.Contains(strings.ToLower(name), lower) {
				matches = append(matches, modelInfo{Provider: prov, ID: id, Name: name, Context: asInt(m["contextWindow"])})
			}
		}
		switch len(matches) {
		case 0:
			g.pushError("No model matches %q", target)
		case 1:
			g.applyModel(matches[0].Provider, matches[0].ID)
		default:
			lines := make([]string, 0, len(matches))
			for _, m := range matches {
				lines = append(lines, m.key())
			}
			g.showInfo("Matching models", fmt.Sprintf("%d models match %q:\n\n%s", len(matches), target, strings.Join(lines, "\n")))
		}
	})
}

func (g *agent) applyModel(provider, id string) {
	g.exec("set_model", map[string]any{"provider": provider, "modelId": id}, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "set_model")
		if !ok {
			return
		}
		name, _ := data["name"].(string)
		if p, _ := data["provider"].(string); p != "" {
			provider = p
		}
		if mid, _ := data["id"].(string); mid != "" {
			id = mid
		}
		g.modelKey.Set(provider + "/" + id)
		if name != "" {
			g.modelLabel.Set(name)
		} else {
			g.modelLabel.Set(provider + "/" + id)
		}
		g.pushNotice("Model → %s/%s", provider, id)
		g.refreshThinkingLevels()
	})
}

func (g *agent) setThinking(level string) {
	if level == "" {
		g.showThinkingPicker()
		return
	}

	g.exec("set_thinking_level", map[string]any{"level": level}, func(resp *Response, err error) {
		if g.expectOK(resp, err, "set_thinking_level") {
			g.thinking.Set(level)
			g.pushNotice("Thinking → %s", level)
		}
	})
}

func (g *agent) compact(instructions string) {
	fields := map[string]any{}
	if instructions != "" {
		fields["customInstructions"] = instructions
	}
	g.pushNotice("Compacting…")
	g.exec("compact", fields, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "compact")
		if !ok {
			return
		}
		before := asInt(data["tokensBefore"])
		after := asInt(data["estimatedTokensAfter"])
		g.pushNotice("Compacted %s → %s tokens", humanTokens(before), humanTokens(after))
		g.refreshStats()
	})
}

func (g *agent) runBash(command string) {
	e := g.newEntry(entryCommand)
	e.name = "bash"
	e.args = command
	e.status.Set("running")
	e.expanded.Set(true)
	g.liveBash = e
	g.appendEntry(e)

	g.exec("bash", map[string]any{"command": command}, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "bash")
		if !ok {
			e.failed.Set(true)
			e.done.Set(true)
			e.status.Set("failed")
			g.liveBash = nil
			return
		}
		if out, _ := data["output"].(string); out != "" && e.text.Peek() == "" {
			e.text.Set(out)
		}
		status := "exit 0"
		if code := asInt(data["exitCode"]); code != 0 {
			status = fmt.Sprintf("exit %d", code)
		}
		if cancelled, _ := data["cancelled"].(bool); cancelled {
			status = "cancelled"
		}
		if truncated, _ := data["truncated"].(bool); truncated {
			status += ", truncated"
		}
		e.status.Set(status)
		e.failed.Set(asInt(data["exitCode"]) != 0)
		e.done.Set(true)
		g.liveBash = nil
	})
}

func (g *agent) setName(name string) {
	g.exec("set_session_name", map[string]any{"name": name}, func(resp *Response, err error) {
		if g.expectOK(resp, err, "set_session_name") {
			g.sessionName.Set(name)
			g.a.nameOpen.Set(false)
			g.pushNotice("Session name set to %q", name)
			g.a.toast("Session renamed")
			g.refreshSessions()
		}
	})
}

func (g *agent) showMessages() {
	g.exec("get_messages", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_messages")
		if !ok {
			return
		}
		raw, _ := data["messages"].([]any)
		if len(raw) == 0 {
			g.showInfo("Messages", "(no messages)")
			return
		}
		var b strings.Builder
		for i, item := range raw {
			payload, err := json.Marshal(item)
			if err != nil {
				continue
			}
			var msg Message
			if err := json.Unmarshal(payload, &msg); err != nil {
				continue
			}
			label := msg.Role
			if msg.Role == "toolResult" {
				label += ":" + msg.ToolName
			} else if msg.Role == "bashExecution" {
				label += ":" + truncate(msg.Command, 40)
			}
			fmt.Fprintf(&b, "%3d  %-16s %s\n", i+1, label,
				truncate(strings.ReplaceAll(msg.Text(), "\n", " ⏎ "), 100))
		}
		g.showInfo("Messages", b.String())
	})
}

func (g *agent) showLast() {
	g.exec("get_last_assistant_text", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_last_assistant_text")
		if !ok {
			return
		}
		text, _ := data["text"].(string)
		if text == "" {
			g.showInfo("Last assistant text", "(no assistant text yet)")
			return
		}
		g.showInfo("Last assistant text", text)
	})
}

func (g *agent) rawCommand(input string) {
	if input == "" {
		g.pushError(`usage: /json {"type":"get_state"}`)
		return
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(input), &record); err != nil {
		g.pushError("Invalid JSON: %v", err)
		return
	}
	cmdType, _ := record["type"].(string)
	if cmdType == "" {
		g.pushError(`Raw command needs a "type" field`)
		return
	}
	delete(record, "type")
	delete(record, "id")

	g.exec(cmdType, record, func(resp *Response, err error) {
		if err != nil {
			g.pushError("%s: %v", cmdType, err)
			return
		}
		if !resp.Success {
			g.pushError("%s failed: %s", cmdType, resp.Error)
			return
		}
		if len(resp.Data) == 0 {
			g.showInfo(cmdType, "ok")
			return
		}
		var pretty any
		if err := json.Unmarshal(resp.Data, &pretty); err != nil {
			g.showInfo(cmdType, string(resp.Data))
			return
		}
		out, err := json.MarshalIndent(pretty, "", "  ")
		if err != nil {
			g.showInfo(cmdType, string(resp.Data))
			return
		}
		g.showInfo(cmdType, string(out))
	})
}

func (g *agent) refreshState() {
	g.exec("get_state", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_state")
		if !ok {
			return
		}
		g.applyState(data)
	})
}

func (g *agent) applyState(data map[string]any) {
	if m, ok := data["model"].(map[string]any); ok {
		provider, _ := m["provider"].(string)
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		if provider != "" && id != "" {
			g.modelKey.Set(provider + "/" + id)
			if name != "" {
				g.modelLabel.Set(name)
			} else {
				g.modelLabel.Set(id)
			}
		}
	}
	if level, _ := data["thinkingLevel"].(string); level != "" {
		g.thinking.Set(level)
	}
	if id, _ := data["sessionId"].(string); id != "" {
		g.sessionID.Set(id)
	}
	if path, _ := data["sessionFile"].(string); path != "" {
		g.sessionPath.Set(path)
	}
	if name, _ := data["sessionName"].(string); name != "" {
		g.sessionName.Set(name)
	}
	g.sessions.Set(g.withCurrentSession(g.sessions.Peek()))
	// A run's start and settle events own this signal; refresh only
	// catches a run that was already going.
	if streaming, ok := data["isStreaming"].(bool); ok && streaming {
		g.busy.Set(true)
	}
}

func (g *agent) refreshModels() {
	g.exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		g.models.Set(g.a.configuredFirst(parseModels(data)))
	})
}

func parseModels(data map[string]any) []modelInfo {
	raw, _ := data["models"].([]any)
	models := make([]modelInfo, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		provider, _ := m["provider"].(string)
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		models = append(models, modelInfo{
			Provider: provider,
			ID:       id,
			Name:     name,
			Context:  asInt(m["contextWindow"]),
		})
	}
	return models
}

func (g *agent) refreshThinkingLevels() {
	g.exec("get_available_thinking_levels", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_thinking_levels")
		if !ok {
			return
		}
		g.thinkingLevels.Set(parseThinkingLevels(data))
	})
}

func parseThinkingLevels(data map[string]any) []string {
	raw, _ := data["levels"].([]any)
	levels := make([]string, 0, len(raw))
	for _, l := range raw {
		if s, ok := l.(string); ok {
			levels = append(levels, s)
		}
	}
	return levels
}

func (g *agent) refreshStats() {
	g.exec("get_session_stats", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_session_stats")
		if !ok {
			return
		}
		g.applyStatsData(data)
	})
}

func (g *agent) applyStatsData(data map[string]any) {
	var st statsInfo
	if tokens, ok := data["tokens"].(map[string]any); ok {
		st.Tokens = humanTokens(asInt(tokens["total"]))
	}
	if cost := asFloat(data["cost"]); cost > 0 {
		st.Cost = fmt.Sprintf("$%.4f", cost)
	}
	if usage, ok := data["contextUsage"].(map[string]any); ok {
		pct := asFloat(usage["percent"])
		st.Context = fmt.Sprintf("%.0f%% ctx", pct)
	}
	g.stats.Set(st)
}

func (g *agent) expectOK(resp *Response, err error, cmdType string) bool {
	if err != nil {
		g.pushError("%s: %v", cmdType, err)
		return false
	}
	if resp == nil || !resp.Success {
		msg := "no response"
		if resp != nil {
			msg = resp.Error
		}
		g.pushError("%s failed: %s", cmdType, msg)
		return false
	}
	return true
}

func (g *agent) expectData(resp *Response, err error, cmdType string) (map[string]any, bool) {
	if !g.expectOK(resp, err, cmdType) {
		return nil, false
	}
	return resp.DataMap(), true
}
