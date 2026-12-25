package pi

import (
	"fmt"
	"strings"
	"time"
)

// submit sends what is in the composer as a prompt.
func (g *Agent) Submit() {
	text := strings.TrimSpace(g.Input.Peek())
	if text == "" {
		return
	}
	g.Input.Set("")
	if !g.Busy.Peek() {
		g.pushUser(text)
		g.localEchoes = append(g.localEchoes, text)
	}
	g.touchCurrentSessionTag()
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

func (g *Agent) Abort() {
	g.Exec("abort", nil, func(resp *Response, err error) {
		g.expectOK(resp, err, "abort")
	})
}

func (g *Agent) clearConversation() {
	g.Entries.Set(nil)
	g.Done.Set(false)
	g.group = 0
	g.loopActive = false
	g.textEntries = map[int]*Entry{}
	g.thinkEntries = map[int]*Entry{}
	g.toolEntries = map[string]*Entry{}
	g.liveBash = nil
	g.QueueLine.Set("")
	g.localEchoes = nil
	g.sessionReasoning = 0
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
		g.touchCurrentSessionTag()
		g.refreshState()
		g.refreshStats()
		g.refreshSessions()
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
	sessionChanged := false
	if id, _ := data["sessionId"].(string); id != "" {
		g.SessionID.Set(id)
		sessionChanged = true
	}
	if path, _ := data["sessionFile"].(string); path != "" {
		g.SessionPath.Set(path)
		sessionChanged = true
	}
	if name, _ := data["sessionName"].(string); name != "" {
		g.SessionName.Set(name)
		sessionChanged = true
	}
	if sessionChanged {
		g.host.SessionsChanged()
	}
	g.touchCurrentSessionTag()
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
		input := asInt(tokens["input"])
		output := asInt(tokens["output"])
		total := asInt(tokens["total"])
		reasoning := g.sessionReasoning
		if r, ok := tokens["reasoning"]; ok {
			reasoning = asInt(r)
		}
		st.Tokens = formatTokenStats(input, output, reasoning, total)
	}
	if cost := asFloat(data["cost"]); cost > 0 {
		st.Cost = fmt.Sprintf("$%.4f", cost)
	}
	if usage, ok := data["contextUsage"].(map[string]any); ok {
		pct := asFloat(usage["percent"])
		st.Context = fmt.Sprintf("%.0f%%", pct)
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
