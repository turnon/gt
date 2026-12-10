package main

import (
	"slices"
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

// sidebarWidth is the width of the sessions sidebar. The model sheet spans
// the main column, the width the status bar has.
const sidebarWidth = 244

var (
	page             = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background))
	sidebar          = s.Of(s.Direction(s.Vertical), s.Width(sidebarWidth), s.Height(s.Fill), s.Gap(8), s.Padding(12), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border))
	sidebarHead      = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Padding(2, 4, 6, 4))
	newSessionButton = s.Of(s.FontSize(13), s.Padding(7, 10), s.Radius(8), s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.BorderColor(s.Palette.Border)))
	sessionList      = s.Of(s.Grow(1), s.MinHeight(0), s.Gap(2))
	sessionRowStyle  = s.Of(s.Width(s.Fill), s.Padding(7, 8), s.Gap(2), s.Radius(8))
	sessionHead      = s.Of(s.FontSize(13), s.MaxLines(1))
	sessionSub       = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
	mainColumn       = s.Of(s.Grow(1), s.MinWidth(0.01), s.Height(s.Fill), s.MinHeight(0), s.Direction(s.Vertical))
	title            = s.Of(s.FontSize(18), s.FontWeight(s.Bold))
	muted            = s.TextColor(s.Palette.TextMuted)
	small            = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	toolButton       = s.Of(s.FontSize(13), s.Padding(6, 10), s.Radius(8), s.Width(s.Fill))
	body             = s.Of(s.Grow(1), s.MinHeight(0))
	welcome          = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(40, 24))
	greeting         = s.Of(s.FontSize(30), s.FontWeight(s.Bold))
	chips            = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.Center), s.Padding(16, 0, 0, 0))
	chip             = s.Of(s.Padding(9, 14), s.Radius(999), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(13), s.Hover(s.Background(s.Palette.SurfaceHover)))
	listStyle        = s.Of(s.Grow(1), s.Padding(18, 20, 8, 20), s.Gap(14))
	rowStyle         = s.Of(s.Width(s.Fill))
	columnStyle      = s.Of(s.Width(s.Fill), s.MaxWidth(760), s.Gap(6))
	userBubble       = s.Of(s.Padding(9, 13), s.Radius(14), s.Background(s.Palette.Surface), s.MaxWidth(560))
	noticeText       = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	errorText        = s.Of(s.FontSize(13), s.TextColor(s.Palette.Danger))
	thinkingBox      = s.Of(s.Padding(8, 10), s.Radius(10), s.Background(s.Palette.Surface), s.Gap(6))
	thinkingTxt      = s.Of(s.FontSize(13), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
	card             = s.Of(s.Padding(8, 10), s.Radius(10), s.Background(s.Palette.Surface), s.Gap(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	toolName         = s.Of(s.FontSize(13), s.FontWeight(s.Bold))
	outputTxt        = s.Of(s.Font("monospace"), s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.Text), s.Background(s.Palette.Background), s.Padding(8), s.Radius(6))
	linkButton       = s.Of(s.FontSize(12), s.Padding(2, 6), s.Radius(6))
	composerWrap     = s.Of(s.Direction(s.Horizontal), s.Justify(s.Center), s.Padding(0, 20, 8, 20))
	composerBox      = s.Of(s.Direction(s.Vertical), s.Gap(6), s.Width(s.Fill), s.MaxWidth(860), s.Padding(8, 10), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12), s.Background(s.Palette.Surface))
	composerRow      = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.End), s.Width(s.Fill))
	inputStyle       = s.Of(s.Grow(1), s.MinHeight(0), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Padding(4, 6), s.Focused(s.BorderColor(s.Transparent)))
	statusChip       = s.Of(s.FontSize(12), s.Padding(2, 8), s.Radius(999), s.TextColor(s.Palette.TextMuted), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.BorderColor(s.Palette.Border)))
	pickRow          = s.Of(s.Width(s.Fill), s.Padding(6, 8), s.Radius(8), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.BorderColor(s.Palette.Border)))
	choiceSheetStyle = s.Of(s.Width(s.Fill), s.Padding(14, 16, 16, 16), s.Gap(10), s.Background(s.Palette.Background), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), ui.Animate(&ui.Transition{Animation: ui.Snappy}), s.Enter(s.Y(600)), s.Exit(s.Y(600)))
	sheetInput       = s.Of(s.Width(s.Fill), s.Padding(7, 10), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Focused(s.BorderColor(s.Palette.Accent)))
	statusBar        = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Padding(4, 16), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
	widgetBar        = s.Of(s.Padding(4, 20), s.Gap(2))
	dialogTitle      = s.Of(s.FontSize(18), s.FontWeight(s.Bold))
	infoText         = s.Of(s.FontSize(13), s.LineHeight(1.5))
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
	ui.Shortcut(ui.Cmd, ui.KeyM, a.showModelPicker)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyM, a.showThinkingPicker)

	ui.Column().Style(page).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			a.sidebar()
			ui.Column().Style(mainColumn).Children(func() {
				a.body()
				a.widgetArea()
				a.composerArea()
				a.statusArea()
			})
		})
		a.infoDialog()
		a.nameDialog()
		a.pickerDialog()
		a.modelSheet()
		a.thinkingSheet()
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

func (a *app) sidebar() {
	ui.Column().Style(sidebar).Children(func() {
		ui.Row().Style(sidebarHead).Children(func() {
			ui.Text("gt").Style(title)
			ui.Spacer()
			ui.Text("sessions").Style(small)
		})

		ui.Button("New session").Style(newSessionButton).Label("New session").OnClick(a.newSession)

		ui.List(a.sessions, func(s sessionInfo) string { return s.ID }, func(s sessionInfo, r ui.ListRow) {
			a.sessionRow(s, r)
		}).Style(sessionList).RowStyle(sessionRowStyle).Select(a.sessionSel).Label("Sessions")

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

func (a *app) sessionRow(s sessionInfo, r ui.ListRow) {
	ui.Column().Style(sessionRowStyle).Children(func() {
		ui.Text(sessionTitle(s)).Style(sessionHead)
		ui.Text(sessionMeta(s)).Style(sessionSub)
	})
	r.Element().OnClick(func() { a.switchSession(s) })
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
			ui.Column().Style(composerBox).Children(func() {
				ui.Row().Style(composerRow).Children(func() {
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
		})
	})
}

// modelSelector is the status bar's model button: it raises the model
// sheet from the bottom of the window.
func (a *app) modelSelector() {
	ui.Button(a.modelLabel).Style(statusChip).Label("Model").Tooltip("Switch model (⌘M)").OnClick(a.showModelSheet)
}

// thinkingSelector is the status bar's thinking button: it raises the
// thinking sheet from the bottom of the window.
func (a *app) thinkingSelector() {
	ui.Button(func() string {
		if t := a.thinking.Get(); t != "" {
			return "thinking: " + t
		}
		return "thinking"
	}).Style(statusChip).Label("Thinking").Tooltip("Thinking level (⌘⇧M)").OnClick(a.showThinkingSheet)
}

func (a *app) statusArea() {
	ui.Row().Style(statusBar).Children(func() {
		// Model and thinking lead the status bar, so a turn can be aimed
		// without reaching back into the composer.
		a.modelSelector()
		a.thinkingSelector()
		ui.Text(func() string {
			var parts []string
			if !a.connected.Get() && a.autoStart {
				parts = append(parts, "offline")
			}
			if a.busy.Get() {
				parts = append(parts, "working…")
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

// sheetItem is one choice in a bottom sheet: its main label, some detail
// on the right, whether it is the current one, and what choosing it does.
type sheetItem struct {
	key     string
	label   string
	detail  string
	current bool
	choose  func()
}

// choiceSheet raises a chooser from the bottom of the window, as wide as
// the status bar, listing the items with the current one marked: choosing
// one runs its choose and closes the sheet. A nil query leaves the filter
// out; given one, a field over the list filters it by name.
func (a *app) choiceSheet(open *ui.Signal[bool], query *ui.Signal[string], title, placeholder, filterLabel string, items func() []sheetItem) {
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Justify(s.End), s.Padding(0, 0, 0, sidebarWidth), s.Background(s.RGBA(0, 0, 0, 0.35)))
		panel.Label(title).Style(choiceSheetStyle)

		ui.Text(title).Style(dialogTitle)
		if query != nil {
			filter := ui.TextInput(query).Placeholder(placeholder)
			filter.Style(sheetInput)
			filter.Label(filterLabel)
			filter.Focus()
		}

		matches := ui.NewMemoFunc(func() []sheetItem {
			list := items()
			if query == nil {
				return list
			}
			return filterSheetItems(list, query.Get())
		}, func(x, y []sheetItem) bool {
			return slices.EqualFunc(x, y, func(p, q sheetItem) bool { return p.key == q.key })
		})
		if query != nil {
			ui.Show(func() bool { return len(matches.Get()) == 0 }, func() {
				ui.Text("No matches.").Style(small)
			})
		}
		ui.ScrollView().Style(s.MaxHeight(360), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.For(matches, func(it sheetItem) string { return it.key }, func(it sheetItem) {
					choiceRow(open, it)
				})
			})
		})
		hint := "Esc to close"
		if query != nil {
			hint = "Type to filter · " + hint
		}
		ui.Text(hint).Style(small)
	})
}

// choiceRow is one choice in a sheet, marked when it is the current one.
func choiceRow(open *ui.Signal[bool], it sheetItem) {
	ui.Button("").Style(pickRow).Label(it.label).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Text(func() string {
				if it.current {
					return "✓"
				}
				return ""
			}).Style(s.Width(14), s.FontSize(12), s.TextColor(s.Palette.Accent))
			ui.Text(it.label).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0.01), s.MaxLines(1))
			if it.detail != "" {
				ui.Text(it.detail).Style(small)
			}
		})
	}).OnClick(func() {
		open.Set(false)
		if it.choose != nil {
			it.choose()
		}
	})
}

// filterSheetItems returns the items matching query by label, key or
// detail, all of them when the query is blank.
func filterSheetItems(items []sheetItem, query string) []sheetItem {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return items
	}
	matches := make([]sheetItem, 0, len(items))
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.label), q) ||
			strings.Contains(strings.ToLower(it.key), q) ||
			strings.Contains(strings.ToLower(it.detail), q) {
			matches = append(matches, it)
		}
	}
	return matches
}

// modelSheet raises the model chooser, with the models models.json
// declares first.
func (a *app) modelSheet() {
	a.choiceSheet(a.modelOpen, a.modelQuery, "Switch model", "Filter models…", "Filter models", func() []sheetItem {
		models := a.models.Get()
		current := a.modelKey.Get()
		items := make([]sheetItem, 0, len(models))
		for _, mi := range models {
			mi := mi
			items = append(items, sheetItem{
				key:     mi.key(),
				label:   modelName(mi),
				detail:  modelDetail(mi),
				current: mi.key() == current,
				choose:  func() { a.applyModel(mi.Provider, mi.ID) },
			})
		}
		return items
	})
}

// thinkingSheet raises the thinking-level chooser for the current model:
// the levels are few, so it has no filter.
func (a *app) thinkingSheet() {
	a.choiceSheet(a.thinkingOpen, nil, "Thinking level", "", "", func() []sheetItem {
		levels := a.thinkingLevels.Get()
		current := a.thinking.Get()
		items := make([]sheetItem, 0, len(levels))
		for _, level := range levels {
			level := level
			items = append(items, sheetItem{
				key:     level,
				label:   level,
				current: level == current,
				choose:  func() { a.setThinking(level) },
			})
		}
		return items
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

// pickerDialog is the chooser that /model, /thinking and the ⌘M and ⌘⇧M
// shortcuts open: a scrollable list of choices, the current one marked.
func (a *app) pickerDialog() {
	ui.Dialog(a.pickOpen, func(panel ui.Element) {
		panel.Label(a.pickTitle.Peek())
		panel.Style(s.Width(560), s.MaxWidth(680))
		ui.Text(a.pickTitle).Style(dialogTitle)
		ui.ScrollView().Style(s.MaxHeight(420), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.For(a.pickItems, func(it pickItem) string { return it.key }, func(it pickItem) {
					ui.Button("").Style(pickRow).Label(it.label).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
							ui.Text(func() string {
								if it.current {
									return "✓"
								}
								return ""
							}).Style(s.Width(14), s.FontSize(12), s.TextColor(s.Palette.Accent))
							ui.Text(it.label).Style(s.FontSize(13), s.Grow(1), s.MinWidth(0.01), s.MaxLines(1))
							if it.detail != "" {
								ui.Text(it.detail).Style(small)
							}
						})
					}).OnClick(func() {
						a.pickOpen.Set(false)
						if it.choose != nil {
							it.choose()
						}
					})
				})
			})
		})
		ui.Row().Style(s.Justify(s.End), s.Padding(4, 0, 0, 0)).Children(func() {
			ui.Button("Close").OnClick(func() { a.pickOpen.Set(false) })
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
