package pi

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
func (g *Agent) Submit() {
	text := strings.TrimSpace(g.Input.Peek())
	if text == "" {
		return
	}
	g.Input.Set("")
	if strings.HasPrefix(text, "/") && g.HandleCommand(text) {
		return
	}
	g.pushUser(text)
	g.sendPrompt(text)
	if g.ScrollToEnd != nil {
		g.ScrollToEnd()
	}
}

func (g *Agent) sendPrompt(text string) {
	fields := map[string]any{"message": text}
	if g.Busy.Peek() {
		fields["streamingBehavior"] = g.host.StreamingBehavior()
	}
	g.Exec("prompt", fields, func(resp *Response, err error) {
		if !g.expectOK(resp, err, "prompt") {
			return
		}
		if g.host.Verbose() {
			if d, _ := resp.DataMap()["disposition"].(string); d != "" {
				g.pushNotice("prompt %s", d)
			}
		}
	})
}

// handleCommand runs a local slash command, and reports whether it was one.
func (g *Agent) HandleCommand(line string) bool {
	name, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	rest = strings.TrimSpace(rest)

	switch name {
	case "/help", "/h", "/?":
		g.showInfo("Help", helpText)

	case "/quit", "/exit", "/q":
		g.quit()

	case "/abort", "/stop":
		g.Abort()

	case "/new":
		g.NewSession()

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
		g.SetThinking(rest)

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
		g.SetName(rest)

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

func (g *Agent) Abort() {
	g.Exec("abort", nil, func(resp *Response, err error) {
		g.expectOK(resp, err, "abort")
	})
}

func (g *Agent) quit() {
	g.host.Quit()
}

func (g *Agent) clearConversation() {
	g.Entries.Set(nil)
	g.textEntries = map[int]*Entry{}
	g.thinkEntries = map[int]*Entry{}
	g.toolEntries = map[string]*Entry{}
	g.liveBash = nil
	g.QueueLine.Set("")
}

func (g *Agent) NewSession() {
	g.Exec("new_session", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "new_session")
		if !ok {
			return
		}
		if cancelled, _ := data["cancelled"].(bool); cancelled {
			g.pushNotice("New session cancelled")
			return
		}
		g.clearConversation()
		g.Busy.Set(false)
		g.runStart = time.Time{}
		g.pushNotice("Started a new session")
		g.refreshState()
		g.refreshStats()
		g.refreshSessions()
	})
}

func (g *Agent) showInfo(title, body string) {
	g.host.ShowInfo(title, body)
}

func (g *Agent) toast(msg string) {
	g.host.Toast(msg)
}

func (g *Agent) showState() {
	g.Exec("get_state", nil, func(resp *Response, err error) {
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

func (g *Agent) showStats() {
	g.Exec("get_session_stats", nil, func(resp *Response, err error) {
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

func (g *Agent) showModels() {
	g.Exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		g.showInfo("Models", modelListText(data["models"], g.ModelKey.Peek()))
	})
}

// showModelSheet raises the model chooser from the status bar, loading the
// models first if pi's list has not arrived yet.
func (g *Agent) ShowModelSheet() {
	g.host.SetSheetAgent(g)
	g.ensureModels(func([]ModelInfo) { g.host.OpenModelSheet(g) })
}

// showModelPicker opens the model chooser, loading the models first if pi's
// list has not arrived yet.
func (g *Agent) ShowModelPicker() {
	g.ensureModels(g.openModelPicker)
}

// ensureModels gives fn pi's models, asking pi for them if they have not
// arrived yet.
func (g *Agent) ensureModels(fn func([]ModelInfo)) {
	if models := g.Models.Peek(); len(models) > 0 {
		fn(models)
		return
	}
	g.Exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		models := ConfiguredFirst(parseModels(data), g.host.ConfiguredModels())
		g.Models.Set(models)
		fn(models)
	})
}

func (g *Agent) openModelPicker(models []ModelInfo) {
	current := g.ModelKey.Peek()
	items := make([]PickItem, 0, len(models))
	for _, mi := range models {
		mi := mi
		items = append(items, PickItem{
			Key:     mi.Key(),
			Label:   ModelName(mi),
			Detail:  ModelDetail(mi),
			Current: mi.Key() == current,
			Choose:  func() { g.ApplyModel(mi.Provider, mi.ID) },
		})
	}
	g.openPicker("Model", items)
}

// showThinkingSheet raises the thinking-level chooser from the status bar,
// loading the levels pi offers for the current model if they have not
// arrived yet.
func (g *Agent) ShowThinkingSheet() {
	g.host.SetSheetAgent(g)
	g.ensureThinkingLevels(func([]string) { g.host.OpenThinkingSheet(g) })
}

// showThinkingPicker opens the thinking chooser, loading the levels pi offers
// for the current model if they have not arrived yet.
func (g *Agent) ShowThinkingPicker() {
	g.ensureThinkingLevels(g.openThinkingPicker)
}

// showSessionSheet raises the session panel from the status bar and asks
// for the sessions on disk again, so a session started elsewhere shows.
func (g *Agent) ShowSessionSheet() {
	g.host.SetSheetAgent(g)
	g.refreshSessions()
	g.host.OpenSessionSheet(g)
}

// ensureThinkingLevels gives fn pi's thinking levels, asking pi for them if
// they have not arrived yet.
func (g *Agent) ensureThinkingLevels(fn func([]string)) {
	if levels := g.ThinkingLevels.Peek(); len(levels) > 0 {
		fn(levels)
		return
	}
	g.Exec("get_available_thinking_levels", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_thinking_levels")
		if !ok {
			return
		}
		levels := parseThinkingLevels(data)
		g.ThinkingLevels.Set(levels)
		fn(levels)
	})
}

func (g *Agent) openThinkingPicker(levels []string) {
	current := g.Thinking.Peek()
	items := make([]PickItem, 0, len(levels))
	for _, level := range levels {
		level := level
		items = append(items, PickItem{
			Key: level, Label: level, Current: level == current,
			Choose: func() { g.SetThinking(level) },
		})
	}
	g.openPicker("Thinking", items)
}

func (g *Agent) openPicker(title string, items []PickItem) {
	g.host.OpenPicker(title, items)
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

func (g *Agent) setModel(target string) {
	if target == "" {
		g.ShowModelPicker()
		return
	}

	if provider, id, ok := strings.Cut(target, "/"); ok {
		g.ApplyModel(provider, id)
		return
	}

	g.Exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		models, _ := data["models"].([]any)
		var matches []ModelInfo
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
				matches = append(matches, ModelInfo{Provider: prov, ID: id, Name: name, Context: asInt(m["contextWindow"])})
			}
		}
		switch len(matches) {
		case 0:
			g.pushError("No model matches %q", target)
		case 1:
			g.ApplyModel(matches[0].Provider, matches[0].ID)
		default:
			lines := make([]string, 0, len(matches))
			for _, m := range matches {
				lines = append(lines, m.Key())
			}
			g.showInfo("Matching models", fmt.Sprintf("%d models match %q:\n\n%s", len(matches), target, strings.Join(lines, "\n")))
		}
	})
}

func (g *Agent) ApplyModel(provider, id string) {
	g.Exec("set_model", map[string]any{"provider": provider, "modelId": id}, func(resp *Response, err error) {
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
		g.ModelKey.Set(provider + "/" + id)
		if name != "" {
			g.ModelLabel.Set(name)
		} else {
			g.ModelLabel.Set(provider + "/" + id)
		}
		g.pushNotice("Model → %s/%s", provider, id)
		g.refreshThinkingLevels()
	})
}

func (g *Agent) SetThinking(level string) {
	if level == "" {
		g.ShowThinkingPicker()
		return
	}

	g.Exec("set_thinking_level", map[string]any{"level": level}, func(resp *Response, err error) {
		if g.expectOK(resp, err, "set_thinking_level") {
			g.Thinking.Set(level)
			g.pushNotice("Thinking → %s", level)
		}
	})
}

func (g *Agent) compact(instructions string) {
	fields := map[string]any{}
	if instructions != "" {
		fields["customInstructions"] = instructions
	}
	g.pushNotice("Compacting…")
	g.Exec("compact", fields, func(resp *Response, err error) {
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

func (g *Agent) runBash(command string) {
	e := g.newEntry(EntryCommand)
	e.Name = "bash"
	e.Args = command
	e.Status.Set("running")
	e.Expanded.Set(true)
	g.liveBash = e
	g.appendEntry(e)

	g.Exec("bash", map[string]any{"command": command}, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "bash")
		if !ok {
			e.Failed.Set(true)
			e.Done.Set(true)
			e.Status.Set("failed")
			g.liveBash = nil
			return
		}
		if out, _ := data["output"].(string); out != "" && e.Text.Peek() == "" {
			e.Text.Set(out)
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
		e.Status.Set(status)
		e.Failed.Set(asInt(data["exitCode"]) != 0)
		e.Done.Set(true)
		g.liveBash = nil
	})
}

func (g *Agent) SetName(name string) {
	g.Exec("set_session_name", map[string]any{"name": name}, func(resp *Response, err error) {
		if g.expectOK(resp, err, "set_session_name") {
			g.SessionName.Set(name)
			g.host.CloseNameDialog()
			g.pushNotice("Session name set to %q", name)
			g.host.Toast("Session renamed")
			g.refreshSessions()
		}
	})
}

func (g *Agent) showMessages() {
	g.Exec("get_messages", nil, func(resp *Response, err error) {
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

func (g *Agent) showLast() {
	g.Exec("get_last_assistant_text", nil, func(resp *Response, err error) {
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

func (g *Agent) rawCommand(input string) {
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

	g.Exec(cmdType, record, func(resp *Response, err error) {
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

func (g *Agent) refreshState() {
	g.Exec("get_state", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_state")
		if !ok {
			return
		}
		g.applyState(data)
	})
}

func (g *Agent) applyState(data map[string]any) {
	if m, ok := data["model"].(map[string]any); ok {
		provider, _ := m["provider"].(string)
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		if provider != "" && id != "" {
			g.ModelKey.Set(provider + "/" + id)
			if name != "" {
				g.ModelLabel.Set(name)
			} else {
				g.ModelLabel.Set(id)
			}
		}
	}
	if level, _ := data["thinkingLevel"].(string); level != "" {
		g.Thinking.Set(level)
	}
	if id, _ := data["sessionId"].(string); id != "" {
		g.SessionID.Set(id)
	}
	if path, _ := data["sessionFile"].(string); path != "" {
		g.SessionPath.Set(path)
	}
	if name, _ := data["sessionName"].(string); name != "" {
		g.SessionName.Set(name)
	}
	g.Sessions.Set(g.withCurrentSession(g.Sessions.Peek()))
	// A run's start and settle events own this signal; refresh only
	// catches a run that was already going.
	if streaming, ok := data["isStreaming"].(bool); ok && streaming {
		g.Busy.Set(true)
	}
}

func (g *Agent) refreshModels() {
	g.Exec("get_available_models", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_models")
		if !ok {
			return
		}
		g.Models.Set(ConfiguredFirst(parseModels(data), g.host.ConfiguredModels()))
	})
}

func parseModels(data map[string]any) []ModelInfo {
	raw, _ := data["models"].([]any)
	models := make([]ModelInfo, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		provider, _ := m["provider"].(string)
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		models = append(models, ModelInfo{
			Provider: provider,
			ID:       id,
			Name:     name,
			Context:  asInt(m["contextWindow"]),
		})
	}
	return models
}

func (g *Agent) refreshThinkingLevels() {
	g.Exec("get_available_thinking_levels", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_available_thinking_levels")
		if !ok {
			return
		}
		g.ThinkingLevels.Set(parseThinkingLevels(data))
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

func (g *Agent) refreshStats() {
	g.Exec("get_session_stats", nil, func(resp *Response, err error) {
		data, ok := g.expectData(resp, err, "get_session_stats")
		if !ok {
			return
		}
		g.applyStatsData(data)
	})
}

func (g *Agent) applyStatsData(data map[string]any) {
	var st StatsInfo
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
	g.Stats.Set(st)
}

func (g *Agent) expectOK(resp *Response, err error, cmdType string) bool {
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

func (g *Agent) expectData(resp *Response, err error, cmdType string) (map[string]any, bool) {
	if !g.expectOK(resp, err, cmdType) {
		return nil, false
	}
	return resp.DataMap(), true
}
