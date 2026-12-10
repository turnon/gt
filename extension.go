package main

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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

func (r ExtensionUIRequest) isDialog() bool {
	switch r.Method {
	case "select", "confirm", "input", "editor":
		return true
	}
	return false
}

// handleUI serves one extension UI request on the main thread.
func (a *app) handleUI(req ExtensionUIRequest) {
	switch req.Method {
	case "notify":
		kind := ""
		switch req.NotifyType {
		case "error", "warning":
			kind = req.NotifyType
		}
		if a.c != nil {
			a.c.AddToast(ui.Toast{Title: req.Message, Type: kind})
		}

	case "setStatus":
		m := map[string]string{}
		for k, v := range a.statuses.Peek() {
			m[k] = v
		}
		if req.StatusText == "" {
			delete(m, req.StatusKey)
		} else {
			m[req.StatusKey] = req.StatusText
		}
		a.statuses.Set(m)

	case "setWidget":
		a.widgets.Set(req.WidgetLines)

	case "setTitle":
		if a.win != nil && req.Title != "" {
			a.win.SetTitle(req.Title)
		}

	case "set_editor_text":
		a.input.Set(req.Text)

	default:
		if req.isDialog() {
			a.askUI(req)
			return
		}
		if a.cfg.verbose {
			a.pushNotice("Unsupported extension UI method: %s", req.Method)
		}
		a.replyUI(req.ID, map[string]any{"cancelled": true})
	}
}

// askUI shows a dialog now, or queues it behind the one showing.
func (a *app) askUI(req ExtensionUIRequest) {
	if a.pending.Peek() == nil {
		a.pending.Set(&req)
		return
	}
	a.uiQueue = append(a.uiQueue, req)
}

func (a *app) nextUI() {
	if len(a.uiQueue) == 0 {
		return
	}
	req := a.uiQueue[0]
	a.uiQueue = a.uiQueue[1:]
	a.pending.Set(&req)
}

// finishUI answers a request and shows the next one queued.
func (a *app) finishUI(id string, payload map[string]any) {
	a.replyUI(id, payload)
	if cur := a.pending.Peek(); cur != nil && cur.ID == id {
		a.pending.Set(nil)
	}
	// Closing with Escape releases the signal before this cleanup runs, and
	// a queued request still needs its turn.
	if a.pending.Peek() == nil {
		a.nextUI()
	}
}

func (a *app) replyUI(id string, payload map[string]any) {
	if a.replyHook != nil {
		a.replyHook(id, payload)
	}
	if a.client == nil {
		return
	}
	record := map[string]any{
		"type": "extension_ui_response",
		"id":   id,
	}
	for k, v := range payload {
		record[k] = v
	}
	if err := a.client.Reply(record); err != nil && !a.client.Closed() {
		a.pushError("Failed to answer extension UI: %v", err)
	}
}

// extensionDialog makes the content of the dialog for one extension request.
func (a *app) extensionDialog(req *ExtensionUIRequest, panel ui.Element) {
	answered := false
	reply := func(payload map[string]any) {
		if answered {
			return
		}
		answered = true
		a.finishUI(req.ID, payload)
	}
	ui.OnCleanup(func() {
		if !answered {
			answered = true
			a.finishUI(req.ID, map[string]any{"cancelled": true})
		}
	})

	panel.Label(firstNonEmpty(req.Title, "Extension"))
	ui.Text(firstNonEmpty(req.Title, req.Method)).Style(s.FontSize(18), s.FontWeight(s.Bold))
	if req.Message != "" {
		ui.Text(req.Message).Selectable()
	}
	if req.Placeholder != "" {
		ui.Text(req.Placeholder).Style(s.TextColor(s.Palette.TextMuted))
	}
	if req.Timeout > 0 {
		ui.Text("Auto-cancels in "+formatDelay(req.Timeout)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	}

	switch req.Method {
	case "select":
		ui.Column().Style(s.Gap(6), s.Padding(8, 0)).Children(func() {
			for _, opt := range req.Options {
				opt := opt
				ui.Button(opt).OnClick(func() { reply(map[string]any{"value": opt}) })
			}
		})
		ui.Row().Style(s.Justify(s.End)).Children(func() {
			ui.Button("Cancel").OnClick(func() { reply(map[string]any{"cancelled": true}) })
		})

	case "confirm":
		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Padding(8, 0, 0, 0)).Children(func() {
			ui.Button("Cancel").OnClick(func() { reply(map[string]any{"cancelled": true}) })
			ui.Button("No").OnClick(func() { reply(map[string]any{"confirmed": false}) })
			ui.PrimaryButton("Yes").OnClick(func() { reply(map[string]any{"confirmed": true}) })
		})

	case "input":
		draft := ui.NewSignal(req.Prefill)
		submit := func() {
			v := strings.TrimSpace(draft.Peek())
			if v == "" {
				reply(map[string]any{"cancelled": true})
				return
			}
			reply(map[string]any{"value": v})
		}
		field := ui.TextInput(draft).Placeholder(firstNonEmpty(req.Placeholder, "Type a value")).
			OnSubmit(submit)
		field.Style(s.Width(s.Fill))
		field.Label("Value")
		field.Focus()
		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Padding(8, 0, 0, 0)).Children(func() {
			ui.Button("Cancel").OnClick(func() { reply(map[string]any{"cancelled": true}) })
			ui.PrimaryButton("OK").OnClick(submit)
		})

	case "editor":
		draft := ui.NewSignal(req.Prefill)
		submit := func() {
			v := draft.Peek()
			if strings.TrimSpace(v) == "" {
				reply(map[string]any{"cancelled": true})
				return
			}
			reply(map[string]any{"value": v})
		}
		ui.TextArea(draft).Lines(6, 14).
			Style(s.Width(s.Fill), s.MinHeight(140)).Label("Editor")
		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Padding(8, 0, 0, 0)).Children(func() {
			ui.Button("Cancel").OnClick(func() { reply(map[string]any{"cancelled": true}) })
			ui.PrimaryButton("OK").OnClick(submit)
		})
	}
}
