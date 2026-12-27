package main

import (
	"strings"

	"github.com/egoist/mygo"

	"github.com/turnon/gt/pi"
)

// notifySettled pops a system notification when a run settles, unless the
// agent or app is closing. Clicking it brings the window and the agent's
// session tag back.
func (a *app) notifySettled(g *pi.Agent) {
	if a.closing || g.Closing || a.systemNotify == nil {
		return
	}
	workspace := a.defaultPath
	if key, ok := a.paneOf(g); ok {
		if path := a.PaneWorkspace(key); path != "" {
			workspace = path
		}
	}
	info := g.TagInfoPeek()
	opts := mygo.NotificationOptions{
		ID:    settledNotificationID(info),
		Group: "gt:" + workspace,
		Title: "Session settled",
		Body:  settledNotificationBody(g, info),
	}
	if workspace != "" {
		opts.Title = workspaceLabel(workspace) + " · Session settled"
	}
	a.systemNotify(opts, func() { a.revealSettledAgent(g) })
}

// settledNotificationID names a session's settlement notification, so a
// later run of the same session replaces it instead of stacking another.
func settledNotificationID(info pi.SessionInfo) string {
	switch {
	case info.ID != "":
		return "gt:settled:" + info.ID
	case info.Path != "":
		return "gt:settled:" + info.Path
	default:
		return ""
	}
}

// settledNotificationBody shows what the run answered, falling back to the
// session's prompt when it left no text.
func settledNotificationBody(g *pi.Agent, info pi.SessionInfo) string {
	entries := g.Entries.Peek()
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Kind != pi.EntryAssistant {
			continue
		}
		if text := summarizeNotification(e.Text.Peek()); text != "" {
			return text
		}
	}
	if text := summarizeNotification(pi.SessionPrompt(info)); text != "" && text != "New session" {
		return text
	}
	return "Run finished."
}

// summarizeNotification folds text onto one line and keeps it short enough
// for a system notification.
func summarizeNotification(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	const maxRunes = 180
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

// revealSettledAgent brings the window forward and shows the pane and tag of
// the agent whose notification was clicked, if they are still open.
func (a *app) revealSettledAgent(g *pi.Agent) {
	if a.closing {
		return
	}
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
	key, ok := a.paneOf(g)
	if !ok {
		return
	}
	a.sidebarSection.Set(sidebarFolder)
	if key.Tab != 0 {
		tabs := a.Tabs.Peek()
		for i := range tabs {
			if tabs[i].ID == key.Tab {
				a.ActiveTab.Set(i)
				break
			}
		}
	}
	if c := a.convs[key]; c != nil {
		for _, t := range c.order {
			if t.agent == g {
				c.ActivateSessionTag(t.key)
				break
			}
		}
	}
}

// showSystemNotification shows one desktop notification off the main thread,
// since macOS waits for the user's permission answer on the first Show.
func showSystemNotification(opts mygo.NotificationOptions, onClick func()) {
	if !mygo.App.IsReady() {
		return
	}
	go func() {
		n := mygo.NewNotification(opts)
		if onClick != nil {
			n.OnClick(func() {
				onClick()
				n.Close()
			})
		}
		_ = n.Show()
	}()
}

// setupSystemNotifications clears the app's notifications when the app comes
// back to the front, so seen alerts do not linger in Notification Center.
func setupSystemNotifications() {
	mygo.App.OnDidBecomeActive(func() {
		mygo.ClearNotifications()
	})
}
