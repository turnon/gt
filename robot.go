package main

import (
	"fmt"
	"sort"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/turnon/gt/pi"
)

// robotSession is one live conversation tag the robot page lists.
type robotSession struct {
	Key       string
	Agent     *pi.Agent
	Prompt    string
	Workspace string
	Modified  time.Time
	Streaming bool
	Done      bool
}

var (
	robotPage = s.Of(
		s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Direction(s.Vertical), s.Padding(20, 24), s.Gap(12), s.Background(s.Palette.Background),
	)
	robotRow = s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Radius(0),
		s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Focused(s.BorderColor(s.Palette.Accent)),
	)
	robotRowInner  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Width(s.Fill), s.MinWidth(0))
	robotDot       = s.Of(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(s.Palette.TextMuted))
	robotPrompt    = s.Of(s.FontSize(13), s.Grow(1), s.MinWidth(0.01), s.MaxLines(1))
	robotWorkspace = s.Of(
		s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.MaxWidth(300), s.NoShrink(true),
	)
	robotDialog = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MaxWidth(s.Fill), s.MaxHeight(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Direction(s.Vertical), s.Padding(16), s.Gap(10), s.Radius(0), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.28)}),
	)
)

// robotBlur is how far the page behind the session dialog blurs, matching
// the layout's focused pane.
const robotBlur = 4

// robotSessions lists every live conversation agent, across all panes and
// their tags, with the prompt and workspace it belongs to. Reading the
// conversations' versions and the agents' session signals keeps the robot
// page in step with tags opening and closing, prompts arriving, and runs
// starting and settling.
func (a *app) robotSessions() []robotSession {
	keys := make([]paneKey, 0, len(a.convs))
	for key := range a.convs {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Tab != keys[j].Tab {
			return keys[i].Tab < keys[j].Tab
		}
		return keys[i].Cell < keys[j].Cell
	})
	sessions := make([]robotSession, 0)
	for _, key := range keys {
		c := a.convs[key]
		if c == nil {
			continue
		}
		c.version.Get()
		for _, t := range c.order {
			info := c.tagInfo(t)
			// A session with no message yet is still blank: hide it until it
			// has something to show.
			if !t.agent.HasConversation() && info.FirstMessage == "" && info.LastMessage == "" {
				continue
			}
			modified := info.Modified
			if at := t.agent.LastMessageTime(); at.After(modified) {
				modified = at
			}
			sessions = append(sessions, robotSession{
				Key:       fmt.Sprintf("%d:%s:%s", key.Tab, key.Cell, t.key),
				Agent:     t.agent,
				Prompt:    pi.SessionPrompt(info),
				Workspace: c.path,
				Modified:  modified,
				Streaming: t.agent.Busy.Get(),
				Done:      t.agent.Done.Get(),
			})
		}
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		return sessions[i].Modified.After(sessions[j].Modified)
	})
	return sessions
}

func robotSessionEqual(a, b []robotSession) bool {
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

// robotPage lists the live conversation sessions and opens the chosen one
// in a dialog over the page.
func (a *app) robotPage() {
	sessions := ui.NewMemoFunc(a.robotSessions, robotSessionEqual)
	ui.Column().Style(robotPage).Label("Sessions").Children(func() {
		ui.Text("Sessions").Style(dialogTitle)
		ui.Show(func() bool { return len(sessions.Get()) == 0 }, func() {
			ui.Text("No sessions yet.").Style(small)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(0, 2, 12, 0)).Children(func() {
				ui.For(sessions, func(row robotSession) string { return row.Key }, func(row robotSession) {
					a.robotSessionRow(row)
				})
			})
		})
	})
}

func (a *app) robotSessionRow(row robotSession) {
	prompt := sessionTagPromptLabel(row.Prompt)
	indicator := "Idle"
	switch {
	case row.Streaming:
		indicator = "Streaming"
	case row.Done:
		indicator = "Done"
	}
	ui.Button("").Style(robotRow).Label(prompt).Tooltip(prompt + "\n" + row.Workspace).
		OnClick(func() { a.openRobotDialog(row.Agent) }).Children(func() {
		ui.Row().Style(robotRowInner).Children(func() {
			ui.Box().Label(indicator).Style(robotDot,
				s.When(row.Streaming, s.Background(s.Palette.Warning)),
				s.When(row.Done, s.Background(s.Palette.Accent)))
			ui.Text(prompt).Style(robotPrompt)
			ui.Text(row.Workspace).Style(robotWorkspace).Tooltip(row.Workspace)
		})
	})
}

func (a *app) openRobotDialog(g *pi.Agent) {
	if g == nil {
		return
	}
	if sh := a.robotSheets; sh != nil {
		sh.model.Set(false)
		sh.query.Set("")
		sh.thinking.Set(false)
		sh.session.Set(false)
		sh.prompts.Set(false)
		sh.promptFork.Set(false)
	}
	a.robotAgent.Set(g)
	a.robotOpen.Set(true)
}

func (a *app) closeRobotDialog() {
	a.robotOpen.Set(false)
	a.robotAgent.Set(nil)
}

// robotCloseButton is the cross that closes the session dialog: it turns
// red under the pointer.
func (a *app) robotCloseButton() {
	ui.Button("").Style(tabClose).Label("Close session dialog").Tooltip("Close session").
		OnClick(a.closeRobotDialog).Children(func() {
		ui.Icon(closeIcon).Style(s.Width(14), s.Height(14))
	})
}

// robotDialog shows one session's transcript and composer raised over the
// robot page, inset like a focused layout pane, with the page behind it
// blurred. It shows the same agent its conversation tag does, so its
// messages, draft, streaming reply and controls stay in step in both places.
func (a *app) robotDialog() {
	ui.Watch(func() bool { return a.robotOpen.Get() }, func(on, _ bool) {
		if !on && a.robotAgent.Peek() != nil {
			a.robotAgent.Set(nil)
		}
	})
	ui.DialogBase(a.robotOpen, func(backdrop, panel ui.Element) {
		// Keep the popup to the right of the sidebar, inset like a focused
		// layout pane, so the sidebar stays visible and uncovered.
		backdrop.Style(s.Background(s.Transparent), s.Padding(16), s.PaddingLeft(sidebarWidth+16))
		g := a.robotAgent.Peek()
		if g == nil {
			return
		}
		key, ok := a.paneOf(g)
		if !ok {
			panel.Label("Session")
			panel.Style(robotDialog)
			ui.Text("This session is no longer open.").Style(small)
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				a.robotCloseButton()
			})
			return
		}
		workspace := ""
		if c := a.convs[key]; c != nil {
			workspace = c.path
		}
		prevList, hadList := a.lists[g]
		prevComposer, hadComposer := a.composers[g]
		prevScroll := g.ScrollToEnd
		ui.OnCleanup(func() {
			if hadList {
				a.lists[g] = prevList
			} else {
				delete(a.lists, g)
			}
			if hadComposer {
				a.composers[g] = prevComposer
			} else {
				delete(a.composers, g)
			}
			g.ScrollToEnd = prevScroll
		})
		panel.Label("Session")
		panel.Style(robotDialog)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(func() string { return sessionTagPromptLabel(pi.SessionPrompt(g.TagInfo())) }).Style(robotPrompt)
			a.robotCloseButton()
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(workspace).Style(small, s.MaxLines(1)).Tooltip(workspace)
		})
		a.body(g)
		a.widgetArea(g)
		a.composerAreaWith(g, key, panel, a.robotSheets)
		if a.autoStart {
			a.c.Post(g.Start)
		}
	})
}
