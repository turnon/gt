package pi

// ExtensionUIRequest is an interaction request emitted by an extension in RPC mode.
type ExtensionUIRequest struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Method string `json:"method"`

	Title       string   `json:"title"`
	Message     string   `json:"message"`
	Placeholder string   `json:"placeholder"`
	Prefill     string   `json:"prefill"`
	Options     []string `json:"options"`
	Timeout     int64    `json:"timeout"`

	NotifyType string `json:"notifyType"`

	StatusKey  string `json:"statusKey"`
	StatusText string `json:"statusText"`

	WidgetKey       string   `json:"widgetKey"`
	WidgetLines     []string `json:"widgetLines"`
	WidgetPlacement string   `json:"widgetPlacement"`

	Text string `json:"text"`
}

// IsDialog reports whether the request expects an answer, so the window
// shows a dialog rather than a status update.
func (r ExtensionUIRequest) IsDialog() bool {
	switch r.Method {
	case "select", "confirm", "input", "editor":
		return true
	}
	return false
}

// HandleUI serves one extension UI request on the main thread.
func (g *Agent) HandleUI(req ExtensionUIRequest) {
	switch req.Method {
	case "notify":
		kind := ""
		switch req.NotifyType {
		case "error", "warning":
			kind = req.NotifyType
		}
		g.host.Notify(kind, req.Message)

	case "setStatus":
		m := map[string]string{}
		for k, v := range g.Statuses.Peek() {
			m[k] = v
		}
		if req.StatusText == "" {
			delete(m, req.StatusKey)
		} else {
			m[req.StatusKey] = req.StatusText
		}
		g.Statuses.Set(m)

	case "setWidget":
		g.Widgets.Set(req.WidgetLines)

	case "setTitle":
		if req.Title != "" {
			g.host.SetWindowTitle(req.Title)
		}

	case "set_editor_text":
		g.Input.Set(req.Text)

	default:
		if req.IsDialog() {
			g.host.AskUI(g, req)
			return
		}
		if g.host.Verbose() {
			g.pushNotice("Unsupported extension UI method: %s", req.Method)
		}
		g.ReplyUI(req.ID, map[string]any{"cancelled": true})
	}
}

// ReplyUI answers the agent's extension, on its own pi process.
func (g *Agent) ReplyUI(id string, payload map[string]any) {
	if g.ReplyHook != nil {
		g.ReplyHook(id, payload)
	}
	if g.client == nil {
		return
	}
	record := map[string]any{
		"type": "extension_ui_response",
		"id":   id,
	}
	for k, v := range payload {
		record[k] = v
	}
	if err := g.client.Reply(record); err != nil && !g.client.Closed() {
		g.pushError("Failed to answer extension UI: %v", err)
	}
}
