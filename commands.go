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
func (a *app) submit() {
	text := strings.TrimSpace(a.input.Peek())
	if text == "" {
		return
	}
	a.input.Set("")
	if strings.HasPrefix(text, "/") && a.handleCommand(text) {
		return
	}
	a.pushUser(text)
	a.sendPrompt(text)
	if a.list != nil && a.list.Valid() {
		a.list.ScrollToEnd()
	}
}

func (a *app) sendPrompt(text string) {
	fields := map[string]any{"message": text}
	if a.busy.Peek() {
		fields["streamingBehavior"] = a.cfg.streamingBehavior
	}
	a.exec("prompt", fields, func(resp *Response, err error) {
		if !a.expectOK(resp, err, "prompt") {
			return
		}
		if a.cfg.verbose {
			if d, _ := resp.DataMap()["disposition"].(string); d != "" {
				a.pushNotice("prompt %s", d)
			}
		}
	})
}

// handleCommand runs a local slash command, and reports whether it was one.
func (a *app) handleCommand(line string) bool {
	name, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	rest = strings.TrimSpace(rest)

	switch name {
	case "/help", "/h", "/?":
		a.showInfo("Help", helpText)

	case "/quit", "/exit", "/q":
		a.quit()

	case "/abort", "/stop":
		a.abort()

	case "/new":
		a.newSession()

	case "/clear":
		a.clearConversation()
		a.pushNotice("Conversation cleared on screen")

	case "/state":
		a.showState()

	case "/stats":
		a.showStats()

	case "/models":
		a.showModels()

	case "/model":
		a.setModel(rest)

	case "/thinking":
		a.setThinking(rest)

	case "/compact":
		a.compact(rest)

	case "/bash", "/sh":
		if rest == "" {
			a.pushError("usage: /bash <command>")
			return true
		}
		a.runBash(rest)

	case "/name":
		if rest == "" {
			a.pushError("usage: /name <name>")
			return true
		}
		a.setName(rest)

	case "/messages":
		a.showMessages()

	case "/last":
		a.showLast()

	case "/json":
		a.rawCommand(rest)

	default:
		return false
	}
	return true
}

func (a *app) abort() {
	a.exec("abort", nil, func(resp *Response, err error) {
		a.expectOK(resp, err, "abort")
	})
}

func (a *app) quit() {
	if a.win != nil {
		a.win.Close()
	}
}

func (a *app) clearConversation() {
	a.entries.Set(nil)
	a.textEntries = map[int]*entry{}
	a.thinkEntries = map[int]*entry{}
	a.toolEntries = map[string]*entry{}
	a.liveBash = nil
	a.queueLine.Set("")
}

func (a *app) newSession() {
	a.exec("new_session", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "new_session")
		if !ok {
			return
		}
		if cancelled, _ := data["cancelled"].(bool); cancelled {
			a.pushNotice("New session cancelled")
			return
		}
		a.clearConversation()
		a.busy.Set(false)
		a.runStart = time.Time{}
		a.pushNotice("Started a new session")
		a.refreshState()
		a.refreshStats()
		a.refreshSessions()
	})
}

func (a *app) showInfo(title, body string) {
	a.infoTitle.Set(title)
	a.infoBody.Set(body)
	a.infoOpen.Set(true)
}

func (a *app) toast(msg string) {
	if a.c != nil {
		a.c.Toast(msg)
	}
}

func (a *app) showState() {
	a.exec("get_state", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_state")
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
		a.showInfo("Session state", b.String())
	})
}

func (a *app) showStats() {
	a.exec("get_session_stats", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_session_stats")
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
		a.showInfo("Session stats", b.String())
	})
}

func (a *app) showModels() {
	a.exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		a.showInfo("Models", modelListText(data["models"], a.modelKey.Peek()))
	})
}

// showModelSheet raises the model chooser from the status bar, loading the
// models first if pi's list has not arrived yet.
func (a *app) showModelSheet() {
	a.modelQuery.Set("")
	a.ensureModels(func([]modelInfo) { a.modelOpen.Set(true) })
}

// showModelPicker opens the model chooser, loading the models first if pi's
// list has not arrived yet.
func (a *app) showModelPicker() {
	a.ensureModels(a.openModelPicker)
}

// ensureModels gives fn pi's models, asking pi for them if they have not
// arrived yet.
func (a *app) ensureModels(fn func([]modelInfo)) {
	if models := a.models.Peek(); len(models) > 0 {
		fn(models)
		return
	}
	a.exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		models := a.configuredFirst(parseModels(data))
		a.models.Set(models)
		fn(models)
	})
}

func (a *app) openModelPicker(models []modelInfo) {
	current := a.modelKey.Peek()
	items := make([]pickItem, 0, len(models))
	for _, mi := range models {
		mi := mi
		items = append(items, pickItem{
			key:     mi.key(),
			label:   modelName(mi),
			detail:  modelDetail(mi),
			current: mi.key() == current,
			choose:  func() { a.applyModel(mi.Provider, mi.ID) },
		})
	}
	a.openPicker("Model", items)
}

// showThinkingSheet raises the thinking-level chooser from the status bar,
// loading the levels pi offers for the current model if they have not
// arrived yet.
func (a *app) showThinkingSheet() {
	a.ensureThinkingLevels(func([]string) { a.thinkingOpen.Set(true) })
}

// showThinkingPicker opens the thinking chooser, loading the levels pi offers
// for the current model if they have not arrived yet.
func (a *app) showThinkingPicker() {
	a.ensureThinkingLevels(a.openThinkingPicker)
}

// ensureThinkingLevels gives fn pi's thinking levels, asking pi for them if
// they have not arrived yet.
func (a *app) ensureThinkingLevels(fn func([]string)) {
	if levels := a.thinkingLevels.Peek(); len(levels) > 0 {
		fn(levels)
		return
	}
	a.exec("get_available_thinking_levels", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_available_thinking_levels")
		if !ok {
			return
		}
		levels := parseThinkingLevels(data)
		a.thinkingLevels.Set(levels)
		fn(levels)
	})
}

func (a *app) openThinkingPicker(levels []string) {
	current := a.thinking.Peek()
	items := make([]pickItem, 0, len(levels))
	for _, level := range levels {
		level := level
		items = append(items, pickItem{
			key: level, label: level, current: level == current,
			choose: func() { a.setThinking(level) },
		})
	}
	a.openPicker("Thinking", items)
}

func (a *app) openPicker(title string, items []pickItem) {
	a.pickTitle.Set(title)
	a.pickItems.Set(items)
	a.pickOpen.Set(true)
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

func (a *app) setModel(target string) {
	if target == "" {
		a.showModelPicker()
		return
	}

	if provider, id, ok := strings.Cut(target, "/"); ok {
		a.applyModel(provider, id)
		return
	}

	a.exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_available_models")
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
			a.pushError("No model matches %q", target)
		case 1:
			a.applyModel(matches[0].Provider, matches[0].ID)
		default:
			lines := make([]string, 0, len(matches))
			for _, m := range matches {
				lines = append(lines, m.key())
			}
			a.showInfo("Matching models", fmt.Sprintf("%d models match %q:\n\n%s", len(matches), target, strings.Join(lines, "\n")))
		}
	})
}

func (a *app) applyModel(provider, id string) {
	a.exec("set_model", map[string]any{"provider": provider, "modelId": id}, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "set_model")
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
		a.modelKey.Set(provider + "/" + id)
		if name != "" {
			a.modelLabel.Set(name)
		} else {
			a.modelLabel.Set(provider + "/" + id)
		}
		a.pushNotice("Model → %s/%s", provider, id)
		a.refreshThinkingLevels()
	})
}

func (a *app) setThinking(level string) {
	if level == "" {
		a.showThinkingPicker()
		return
	}

	a.exec("set_thinking_level", map[string]any{"level": level}, func(resp *Response, err error) {
		if a.expectOK(resp, err, "set_thinking_level") {
			a.thinking.Set(level)
			a.pushNotice("Thinking → %s", level)
		}
	})
}

func (a *app) compact(instructions string) {
	fields := map[string]any{}
	if instructions != "" {
		fields["customInstructions"] = instructions
	}
	a.pushNotice("Compacting…")
	a.exec("compact", fields, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "compact")
		if !ok {
			return
		}
		before := asInt(data["tokensBefore"])
		after := asInt(data["estimatedTokensAfter"])
		a.pushNotice("Compacted %s → %s tokens", humanTokens(before), humanTokens(after))
		a.refreshStats()
	})
}

func (a *app) runBash(command string) {
	e := a.newEntry(entryCommand)
	e.name = "bash"
	e.args = command
	e.status.Set("running")
	e.expanded.Set(true)
	a.liveBash = e
	a.appendEntry(e)

	a.exec("bash", map[string]any{"command": command}, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "bash")
		if !ok {
			e.failed.Set(true)
			e.done.Set(true)
			e.status.Set("failed")
			a.liveBash = nil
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
		a.liveBash = nil
	})
}

func (a *app) setName(name string) {
	a.exec("set_session_name", map[string]any{"name": name}, func(resp *Response, err error) {
		if a.expectOK(resp, err, "set_session_name") {
			a.sessionName.Set(name)
			a.nameOpen.Set(false)
			a.pushNotice("Session name set to %q", name)
			a.toast("Session renamed")
			a.refreshSessions()
		}
	})
}

func (a *app) showMessages() {
	a.exec("get_messages", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_messages")
		if !ok {
			return
		}
		raw, _ := data["messages"].([]any)
		if len(raw) == 0 {
			a.showInfo("Messages", "(no messages)")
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
		a.showInfo("Messages", b.String())
	})
}

func (a *app) showLast() {
	a.exec("get_last_assistant_text", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_last_assistant_text")
		if !ok {
			return
		}
		text, _ := data["text"].(string)
		if text == "" {
			a.showInfo("Last assistant text", "(no assistant text yet)")
			return
		}
		a.showInfo("Last assistant text", text)
	})
}

func (a *app) rawCommand(input string) {
	if input == "" {
		a.pushError(`usage: /json {"type":"get_state"}`)
		return
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(input), &record); err != nil {
		a.pushError("Invalid JSON: %v", err)
		return
	}
	cmdType, _ := record["type"].(string)
	if cmdType == "" {
		a.pushError(`Raw command needs a "type" field`)
		return
	}
	delete(record, "type")
	delete(record, "id")

	a.exec(cmdType, record, func(resp *Response, err error) {
		if err != nil {
			a.pushError("%s: %v", cmdType, err)
			return
		}
		if !resp.Success {
			a.pushError("%s failed: %s", cmdType, resp.Error)
			return
		}
		if len(resp.Data) == 0 {
			a.showInfo(cmdType, "ok")
			return
		}
		var pretty any
		if err := json.Unmarshal(resp.Data, &pretty); err != nil {
			a.showInfo(cmdType, string(resp.Data))
			return
		}
		out, err := json.MarshalIndent(pretty, "", "  ")
		if err != nil {
			a.showInfo(cmdType, string(resp.Data))
			return
		}
		a.showInfo(cmdType, string(out))
	})
}

func (a *app) refreshState() {
	a.exec("get_state", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_state")
		if !ok {
			return
		}
		a.applyState(data)
	})
}

func (a *app) applyState(data map[string]any) {
	if m, ok := data["model"].(map[string]any); ok {
		provider, _ := m["provider"].(string)
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		if provider != "" && id != "" {
			a.modelKey.Set(provider + "/" + id)
			if name != "" {
				a.modelLabel.Set(name)
			} else {
				a.modelLabel.Set(id)
			}
		}
	}
	if level, _ := data["thinkingLevel"].(string); level != "" {
		a.thinking.Set(level)
	}
	if id, _ := data["sessionId"].(string); id != "" {
		a.sessionID.Set(id)
	}
	if path, _ := data["sessionFile"].(string); path != "" {
		a.sessionPath.Set(path)
	}
	if name, _ := data["sessionName"].(string); name != "" {
		a.sessionName.Set(name)
	}
	a.selectCurrentSession()
	a.sessions.Set(a.withCurrentSession(a.sessions.Peek()))
	// A run's start and settle events own this signal; refresh only
	// catches a run that was already going.
	if streaming, ok := data["isStreaming"].(bool); ok && streaming {
		a.busy.Set(true)
	}
}

func (a *app) refreshModels() {
	a.exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		a.models.Set(a.configuredFirst(parseModels(data)))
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

func (a *app) refreshThinkingLevels() {
	a.exec("get_available_thinking_levels", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_available_thinking_levels")
		if !ok {
			return
		}
		a.thinkingLevels.Set(parseThinkingLevels(data))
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

func (a *app) refreshStats() {
	a.exec("get_session_stats", nil, func(resp *Response, err error) {
		data, ok := a.expectData(resp, err, "get_session_stats")
		if !ok {
			return
		}
		applyStatsData(a, data)
	})
}

func applyStatsData(a *app, data map[string]any) {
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
	a.stats.Set(st)
}

func (a *app) expectOK(resp *Response, err error, cmdType string) bool {
	if err != nil {
		a.pushError("%s: %v", cmdType, err)
		return false
	}
	if resp == nil || !resp.Success {
		msg := "no response"
		if resp != nil {
			msg = resp.Error
		}
		a.pushError("%s failed: %s", cmdType, msg)
		return false
	}
	return true
}

func (a *app) expectData(resp *Response, err error, cmdType string) (map[string]any, bool) {
	if !a.expectOK(resp, err, cmdType) {
		return nil, false
	}
	return resp.DataMap(), true
}
