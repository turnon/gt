package main

import (
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

var suggestions = []string{
	"Explain this repository",
	"Review my changes",
	"Run the tests and fix failures",
}

var (
	page         = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background))
	topBar       = s.Of(s.Direction(s.Horizontal), s.Gap(10), s.Align(s.Center), s.Padding(10, 16), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
	title        = s.Of(s.FontSize(18), s.FontWeight(s.Bold))
	muted        = s.TextColor(s.Palette.TextMuted)
	small        = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	toolButton   = s.Of(s.FontSize(13), s.Padding(6, 10), s.Radius(8))
	body         = s.Of(s.Grow(1), s.MinHeight(0))
	welcome      = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(40, 24))
	greeting     = s.Of(s.FontSize(30), s.FontWeight(s.Bold))
	chips        = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.Center), s.Padding(16, 0, 0, 0))
	chip         = s.Of(s.Padding(9, 14), s.Radius(999), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(13), s.Hover(s.Background(s.Palette.SurfaceHover)))
	listStyle    = s.Of(s.Grow(1), s.Padding(18, 20, 8, 20), s.Gap(14))
	rowStyle     = s.Of(s.Width(s.Fill))
	columnStyle  = s.Of(s.Width(s.Fill), s.MaxWidth(760), s.Gap(6))
	userBubble   = s.Of(s.Padding(9, 13), s.Radius(14), s.Background(s.Palette.Surface), s.MaxWidth(560))
	noticeText   = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	errorText    = s.Of(s.FontSize(13), s.TextColor(s.Palette.Danger))
	thinkingBox  = s.Of(s.Padding(8, 10), s.Radius(10), s.Background(s.Palette.Surface), s.Gap(6))
	thinkingTxt  = s.Of(s.FontSize(13), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
	card         = s.Of(s.Padding(8, 10), s.Radius(10), s.Background(s.Palette.Surface), s.Gap(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	toolName     = s.Of(s.FontSize(13), s.FontWeight(s.Bold))
	outputTxt    = s.Of(s.Font("monospace"), s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.Text), s.Background(s.Palette.Background), s.Padding(8), s.Radius(6))
	linkButton   = s.Of(s.FontSize(12), s.Padding(2, 6), s.Radius(6))
	composerWrap = s.Of(s.Direction(s.Horizontal), s.Justify(s.Center), s.Padding(0, 20, 8, 20))
	composerBox  = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.End), s.Width(s.Fill), s.MaxWidth(860), s.Padding(8, 10), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12), s.Background(s.Palette.Surface))
	inputStyle   = s.Of(s.Grow(1), s.MinHeight(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Padding(4, 6), s.Focused(s.BorderColor(s.Transparent)))
	statusBar    = s.Of(s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center), s.Padding(6, 16), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
	widgetBar    = s.Of(s.Padding(4, 20), s.Gap(2))
	dialogTitle  = s.Of(s.FontSize(18), s.FontWeight(s.Bold))
	infoText     = s.Of(s.FontSize(13), s.LineHeight(1.5))
)

func (a *app) view() {
	a.c = ui.Current()

	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.newSession() })
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		if a.composer != nil {
			a.composer.Focus()
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.busy.Peek() {
			a.abort()
		}
	})

	ui.Column().Style(page).Children(func() {
		a.topBar()
		a.body()
		a.widgetArea()
		a.composerArea()
		a.statusArea()
		a.infoDialog()
		a.nameDialog()
		ui.DialogFor(a.pending, func(req *ExtensionUIRequest, panel ui.Element) {
			a.extensionDialog(req, panel)
		})
	})

	// Start after the view is made: starting writes signals, which a view's
	// own body may not do.
	if a.autoStart {
		a.c.Post(a.start)
	}
}

func (a *app) topBar() {
	ui.Row().Style(topBar).Children(func() {
		ui.Text("gt").Style(title)
		ui.Text("pi agent").Style(small)
		ui.Spacer()

		ui.Button(a.modelLabel).Style(toolButton).Tooltip("Switch model").Menu(func(m *ui.Menu) {
			models := a.models.Peek()
			current := a.modelKey.Peek()
			if len(models) == 0 {
				m.Item("No models configured").Disabled(true)
			}
			for _, mi := range models {
				mi := mi
				label := mi.key()
				if mi.Name != "" && mi.Name != mi.ID {
					label += "  " + mi.Name
				}
				if mi.Context > 0 {
					label += "  (" + humanTokens(mi.Context) + " ctx)"
				}
				m.Item(label).Checked(mi.key() == current).OnClick(func() {
					a.applyModel(mi.Provider, mi.ID)
				})
			}
			m.Separator()
			m.Item("All models…").OnClick(a.showModels)
		})

		ui.Button(func() string {
			if t := a.thinking.Get(); t != "" {
				return "thinking: " + t
			}
			return "thinking"
		}).Style(toolButton).Tooltip("Thinking level").Menu(func(m *ui.Menu) {
			levels := a.thinkingLevels.Peek()
			current := a.thinking.Peek()
			if len(levels) == 0 {
				m.Item("No levels available").Disabled(true)
			}
			for _, level := range levels {
				level := level
				m.Item(level).Checked(level == current).OnClick(func() { a.setThinking(level) })
			}
		})

		ui.Button("Session").Style(toolButton).Menu(func(m *ui.Menu) {
			m.Item("New session").Shortcut(ui.Cmd, ui.KeyN).OnClick(a.newSession)
			m.Item("Rename session…").OnClick(func() {
				a.nameDraft.Set(a.sessionName.Peek())
				a.nameOpen.Set(true)
			})
			m.Separator()
			m.Item("Session stats…").OnClick(a.showStats)
			m.Item("Conversation messages…").OnClick(a.showMessages)
			m.Separator()
			m.Item("Help").OnClick(func() { a.showInfo("Help", helpText) })
			m.Item("Quit").OnClick(a.quit)
		})
	})
}

func (a *app) body() {
	ui.Column().Style(body).Children(func() {
		ui.Show(func() bool { return len(a.entries.Get()) == 0 }, a.welcome, a.conversation)
	})
}

func (a *app) welcome() {
	ui.Column().Style(welcome).Children(func() {
		ui.Text("How can I help?").Style(greeting)
		ui.Text("gt is a window for pi's agent. Ask below, or start with one of these.").Style(muted)
		ui.Row().Style(chips).Children(func() {
			for _, q := range suggestions {
				q := q
				ui.Button(q).Style(chip).OnClick(func() {
					a.input.Set(q)
					if a.composer != nil {
						a.composer.Focus()
					}
				})
			}
		})
		ui.Text("⌘K focuses the composer · /help lists commands").Style(small)
	})
}

func (a *app) conversation() {
	a.list = ui.List(a.entries, func(e *entry) int { return e.id }, func(e *entry, _ ui.ListRow) {
		a.entryRow(e)
	}).Style(listStyle).RowStyle(rowStyle).FollowEnd().Label("Conversation")
	a.list.ScrollToEnd()
}

func (a *app) entryRow(e *entry) {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Column().Style(columnStyle).Children(func() {
			switch e.kind {
			case entryUser:
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
					ui.Text(e.text).Selectable().Style(userBubble)
				})

			case entryAssistant:
				markdown.Stream(e.text, e.done, &a.md)

			case entryThinking:
				a.thinkingRow(e)

			case entryTool:
				a.toolRow(e, "⚙")

			case entryCommand:
				a.toolRow(e, "$")

			case entryError:
				ui.Text(e.text).Selectable().Style(errorText)

			default:
				ui.Text(e.text).Selectable().Style(noticeText)
			}
		})
	})
}

func (a *app) thinkingRow(e *entry) {
	ui.Column().Style(thinkingBox).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if e.done.Get() {
					return "Thinking"
				}
				return "Thinking…"
			}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			ui.Button(func() string {
				if e.expanded.Get() {
					return "Hide"
				}
				return "Show"
			}).Style(linkButton).OnClick(func() { e.expanded.Set(!e.expanded.Get()) })
		})
		ui.Show(e.expanded, func() {
			ui.ScrollView().Style(s.MaxHeight(280), s.Width(s.Fill)).Children(func() {
				ui.Text(e.text).Selectable().Style(thinkingTxt)
			})
		})
	})
}

func (a *app) toolRow(e *entry, icon string) {
	ui.Column().Style(card).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if e.failed.Get() {
					return "✗"
				}
				if e.done.Get() {
					return "✓"
				}
				return icon
			}).Style(s.FontSize(13), s.TextColor(s.Palette.Accent))

			ui.Text(e.name).Style(toolName)

			if e.args != "" {
				ui.Text(e.args).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0.01))
			} else {
				ui.Spacer()
			}

			ui.Text(e.status).Style(small)

			ui.Show(func() bool { return strings.TrimSpace(e.text.Get()) != "" }, func() {
				ui.Button(func() string {
					if e.expanded.Get() {
						return "Hide output"
					}
					return "Output"
				}).Style(linkButton).OnClick(func() { e.expanded.Set(!e.expanded.Get()) })
			})
		})
		ui.Show(e.expanded, func() {
			ui.ScrollView().Style(s.MaxHeight(360), s.Width(s.Fill)).Children(func() {
				ui.Text(e.text).Selectable().Style(outputTxt)
			})
		})
	})
}

func (a *app) widgetArea() {
	ui.Show(func() bool { return len(a.widgets.Get()) > 0 }, func() {
		ui.Column().Style(widgetBar).Children(func() {
			ui.Text(func() string { return strings.Join(a.widgets.Get(), "\n") }).Style(small)
		})
	})
}

func (a *app) composerArea() {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(composerWrap).Children(func() {
			ui.Row().Style(composerBox).Children(func() {
				area := ui.TextArea(a.input).
					Placeholder("Message gt…  (/help for commands)").
					Lines(1, 8).
					OnSubmit(func() { a.submit() })
				area.Style(inputStyle)
				area.Label("Message")
				area.Focus()
				a.composer = area

				ui.Show(a.busy, func() {
					ui.Button("Stop").Tooltip("Abort the running turn").OnClick(func() { a.abort() })
				})
				ui.PrimaryButton("Send").
					Disabled(func() bool { return strings.TrimSpace(a.input.Get()) == "" }).
					OnClick(func() { a.submit() })
			})
		})
		ui.Text("⌘↩ to send · ⌘K to focus · /help for commands").Style(s.AlignSelf(s.Center))
	})
}

func (a *app) statusArea() {
	ui.Row().Style(statusBar).Children(func() {
		ui.Text(func() string {
			var parts []string
			if !a.connected.Get() && a.autoStart {
				parts = append(parts, "offline")
			}
			if a.busy.Get() {
				parts = append(parts, "working…")
			}
			if id := a.sessionID.Get(); id != "" {
				parts = append(parts, "session "+shortSession(id))
			}
			if name := a.sessionName.Get(); name != "" {
				parts = append(parts, name)
			}
			if q := a.queueLine.Get(); q != "" {
				parts = append(parts, q)
			}
			if st := a.statuses.Get(); len(st) > 0 {
				keys := make([]string, 0, len(st))
				for k := range st {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					parts = append(parts, k+": "+st[k])
				}
			}
			return strings.Join(parts, " · ")
		}).Style(small)
		ui.Spacer()
		ui.Show(func() bool { return a.fatal.Get() != "" }, func() {
			ui.Text(a.fatal).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
		ui.Text(func() string { return a.stats.Get().line() }).Style(small)
	})
}

func (a *app) infoDialog() {
	ui.Dialog(a.infoOpen, func(panel ui.Element) {
		panel.Label(a.infoTitle.Peek())
		panel.Style(s.Width(620), s.MaxWidth(720))
		ui.Text(a.infoTitle).Style(dialogTitle)
		ui.ScrollView().Style(s.MaxHeight(420), s.Width(s.Fill)).Children(func() {
			ui.Text(a.infoBody).Selectable().Style(infoText)
		})
		ui.Row().Style(s.Justify(s.End), s.Padding(4, 0, 0, 0)).Children(func() {
			ui.PrimaryButton("Close").OnClick(func() { a.infoOpen.Set(false) })
		})
	})
}

func (a *app) nameDialog() {
	ui.Dialog(a.nameOpen, func(panel ui.Element) {
		panel.Label("Rename session")
		ui.Text("Rename session").Style(dialogTitle)
		name := ui.TextInput(a.nameDraft).Placeholder("A short name").
			OnSubmit(func() { a.setName(strings.TrimSpace(a.nameDraft.Peek())) })
		name.Label("Session name")
		name.Focus()
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("Cancel").OnClick(func() { a.nameOpen.Set(false) })
			ui.PrimaryButton("Save").OnClick(func() { a.setName(strings.TrimSpace(a.nameDraft.Peek())) })
		})
	})
}
