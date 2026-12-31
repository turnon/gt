package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	layout "github.com/turnon/layout/lib"
)

// The sidebar's views.
const (
	sidebarFolder   = "folder"
	sidebarRobot    = "robot"
	sidebarSettings = "settings"
	sidebarWidth    = 44
)

// folderIcon, robotIcon and gearIcon are the sidebar's icons: the current
// layout view, the sessions page, and the settings page.
var (
	folderIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.93a2 2 0 0 1-1.66-.9l-.82-1.2A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13c0 1.1.9 2 2 2Z"/></svg>`))
	robotIcon  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 8V4H8"/><rect width="16" height="12" x="4" y="8" rx="2"/><path d="M2 14h2"/><path d="M20 14h2"/><path d="M15 13v2"/><path d="M9 13v2"/></svg>`))
	gearIcon   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/></svg>`))
)

var (
	sidebarRail = s.Of(
		s.Direction(s.Vertical), s.Align(s.Center), s.Width(sidebarWidth), s.NoShrink(true),
		s.Height(s.Fill), s.Padding(8, 0), s.Gap(4),
		s.Background(s.Transparent), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border),
	)
	sidebarButton = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
		s.Width(32), s.Height(32), s.Padding(0), s.Radius(0),
		s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Checked(s.Background(s.Palette.Surface), s.TextColor(s.Palette.Accent)),
	)
	settingsPage = s.Of(
		s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Direction(s.Vertical), s.Padding(20, 24), s.Gap(12), s.Background(s.Palette.Background),
	)
	settingsWorkspace = s.Of(
		s.Width(s.Fill), s.Direction(s.Vertical), s.Gap(8),
	)
	settingsShellInput = s.Of(sheetInput, s.Width(s.Fill), s.MinHeight(0))
	settingsDelete     = s.Of(s.TextColor(s.Palette.Danger))
)

// sidebar is the left rail outside the layout: the icons that switch the
// right side between the current layout view, the sessions page and the
// settings page.
func (a *app) sidebar() {
	ui.Column().Style(sidebarRail).Label("Sidebar").Children(func() {
		a.sidebarButton("Folder", "Layout", folderIcon, sidebarFolder)
		a.sidebarButton("Robot", "Sessions", robotIcon, sidebarRobot)
		a.sidebarButton("Settings", "Settings", gearIcon, sidebarSettings)
	})
}

func (a *app) sidebarButton(label, tooltip string, icon *ui.SVG, section string) {
	el := ui.Button("").
		Style(sidebarButton).
		Label(label).
		Tooltip(tooltip).
		OnClick(func() { a.sidebarSection.Set(section) })
	el.Style(s.When(func() bool { return a.sidebarSection.Get() == section },
		s.Background(s.Palette.Background), s.TextColor(s.Palette.Accent)))
	el.Children(func() {
		ui.Icon(icon).Style(s.Width(18), s.Height(18))
	})
}

// settingsPage edits the settings kept in ~/.gt97/settings.json: each
// workspace's shell setup commands and appended system prompt.
func (a *app) settingsPage() {
	ui.Column().Style(settingsPage).Label("Settings").Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Text("Settings").Style(dialogTitle)
			ui.Button("Save").OnClick(a.saveSettings)
		})
		ui.Text("Shell commands run in order in the user's shell in the workspace folder before a pi agent or terminal starts. A system prompt is appended to pi's system prompt whenever it starts in the workspace. Settings are stored in " + a.settingsPath() + ".").Style(small)
		ui.Show(func() bool { return a.settingsErr != "" }, func() {
			ui.Text(a.settingsErr).Style(errorText)
		})
		ui.Divider()
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(0, 2, 12, 0)).Children(func() {
				ui.Show(func() bool { return len(a.Workspaces.Get()) == 0 }, func() {
					ui.Text("No workspaces yet.").Style(small)
				})
				firstID := ""
				if list := a.Workspaces.Peek(); len(list) > 0 {
					firstID = list[0].ID
				}
				ui.Accordion(func() {
					ui.For(a.Workspaces, func(w workspace) string { return w.ID }, func(w workspace) {
						id := w.ID
						draft := a.shellDraft(id, a.settings.shell(id))
						promptDraft := a.systemPromptDraft(id, a.settings.systemPrompt(id))
						open := a.settingsOpenDraft(id)
						ui.AccordionItem(workspaceLabel(id), open, func() {
							ui.Column().Style(settingsWorkspace).Children(func() {
								ui.Text(id).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1)).Tooltip(id)
								field := ui.TextArea(draft)
								field.Lines(1, 6)
								field.Label("Shell command")
								field.Placeholder("One shell command per line")
								field.Style(settingsShellInput)
								field.OnChange(func() { a.setWorkspaceShell(id, draft.Peek()) })
								field.OnSubmit(func() { a.setWorkspaceShell(id, draft.Peek()) })
								if id == firstID {
									field.Focus()
								}
								promptField := ui.TextArea(promptDraft)
								promptField.Lines(1, 8)
								promptField.Label("System prompt")
								promptField.Placeholder("Appended to pi's system prompt")
								promptField.Style(settingsShellInput)
								promptField.OnChange(func() { a.setWorkspaceSystemPrompt(id, promptDraft.Peek()) })
								promptField.OnSubmit(func() { a.setWorkspaceSystemPrompt(id, promptDraft.Peek()) })
								ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
									ui.Button("Delete").Style(settingsDelete).Tooltip("Delete workspace").
										OnClick(func() { a.askDeleteWorkspace(id) })
								})
							})
						})
					})
				}).Style(s.Width(s.Fill))
			})
		})
	})
}

func (a *app) settingsPath() string {
	if a.settingsFile == "" || a.settingsFile == gtSettingsPath() {
		return "~/.gt97/settings.json"
	}
	return a.settingsFile
}

// shellDraft returns the settings field signal of a workspace, making it
// from the saved shell commands on first use.
func (a *app) shellDraft(id, current string) *ui.Signal[string] {
	if sig := a.shellDrafts[id]; sig != nil {
		return sig
	}
	if a.shellDrafts == nil {
		a.shellDrafts = map[string]*ui.Signal[string]{}
	}
	sig := ui.NewSignal(current)
	a.shellDrafts[id] = sig
	return sig
}

// setWorkspaceShell writes a workspace's shell commands into the settings
// file as the user edits its field.
func (a *app) setWorkspaceShell(id, shell string) {
	if strings.TrimSpace(a.settings.shell(id)) == strings.TrimSpace(shell) {
		return
	}
	a.settings.setShell(id, shell)
	a.saveSettingsFile()
}

// settingsOpenDraft returns the open signal of a workspace's accordion
// section, folded by default.
func (a *app) settingsOpenDraft(id string) *ui.Signal[bool] {
	if sig := a.settingsOpen[id]; sig != nil {
		return sig
	}
	if a.settingsOpen == nil {
		a.settingsOpen = map[string]*ui.Signal[bool]{}
	}
	sig := ui.NewSignal(false)
	a.settingsOpen[id] = sig
	return sig
}

// systemPromptDraft returns the settings field signal of a workspace's
// system prompt, making it from the saved prompt on first use.
func (a *app) systemPromptDraft(id, current string) *ui.Signal[string] {
	if sig := a.systemPromptDrafts[id]; sig != nil {
		return sig
	}
	if a.systemPromptDrafts == nil {
		a.systemPromptDrafts = map[string]*ui.Signal[string]{}
	}
	sig := ui.NewSignal(current)
	a.systemPromptDrafts[id] = sig
	return sig
}

// setWorkspaceSystemPrompt writes a workspace's system prompt into the
// settings file as the user edits its field.
func (a *app) setWorkspaceSystemPrompt(id, prompt string) {
	if strings.TrimSpace(a.settings.systemPrompt(id)) == strings.TrimSpace(prompt) {
		return
	}
	a.settings.setSystemPrompt(id, prompt)
	a.saveSettingsFile()
}

// saveSettings applies every open draft and writes the settings file.
func (a *app) saveSettings() {
	for id, draft := range a.shellDrafts {
		a.settings.setShell(id, draft.Peek())
	}
	for id, draft := range a.systemPromptDrafts {
		a.settings.setSystemPrompt(id, draft.Peek())
	}
	a.saveSettingsFile()
	a.toast("Settings saved")
}

func (a *app) saveSettingsFile() {
	if err := writeSettings(a.settingsFile, a.settings); err != nil {
		a.settingsErr = err.Error()
		a.toast("Cannot save " + a.settingsPath() + ": " + err.Error())
		return
	}
	a.settingsErr = ""
}

// askDeleteWorkspace opens the confirmation for deleting a workspace from
// gt. Deleting never removes files from the workspace folder.
func (a *app) askDeleteWorkspace(id string) {
	a.settingsDeleteID = id
	a.settingsDeleteTitle.Set(fmt.Sprintf("Delete workspace %q?", workspaceLabel(id)))
	a.settingsDeleteMessage.Set(id + "\nThe workspace is removed from gt, its tabs close, and its settings are deleted. Files in the folder are left alone.")
	a.settingsDeleteOpen.Set(true)
}

// confirmDeleteWorkspace deletes the workspace the confirmation named.
func (a *app) confirmDeleteWorkspace() {
	id := a.settingsDeleteID
	a.settingsDeleteID = ""
	if id != "" {
		a.deleteWorkspace(id)
	}
}

func (a *app) deleteWorkspaceDialog() {
	a.alertDialog(a.settingsDeleteOpen, a.settingsDeleteTitle, a.settingsDeleteMessage,
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: a.confirmDeleteWorkspace},
	)
}

// deleteWorkspace removes a workspace from the layout configuration and
// settings, closes its tabs and the processes they own, and drops the open
// files of its editor panes.
func (a *app) deleteWorkspace(id string) {
	tabs := append([]layout.Tab(nil), a.Tabs.Peek()...)
	active := a.ActiveTab.Peek()
	activeID := 0
	if active >= 0 && active < len(tabs) {
		activeID = tabs[active].ID
	}
	kept := make([]layout.Tab, 0, len(tabs))
	var closed []int
	for _, t := range tabs {
		if t.Workspace == id {
			closed = append(closed, t.ID)
			if a.PendingSwap.Tab == t.ID {
				a.PendingSwap = paneKey{}
			}
			if a.PendingCloseID == t.ID {
				a.PendingCloseID = 0
			}
			if a.FocusedPane.Peek().Tab == t.ID {
				a.FocusedPane.Set(paneKey{})
			}
			for k := range a.SplitSizes {
				if k.Tab == t.ID {
					delete(a.SplitSizes, k)
				}
			}
			continue
		}
		kept = append(kept, t)
	}
	newActive := 0
	if len(kept) > 0 {
		newActive = active
		for i, t := range kept {
			if t.ID == activeID {
				newActive = i
				break
			}
		}
		if newActive >= len(kept) {
			newActive = len(kept) - 1
		}
		if newActive < 0 {
			newActive = 0
		}
	}
	if len(kept) != len(tabs) {
		a.Tabs.Set(kept)
		a.ActiveTab.Set(newActive)
	}
	for _, tabID := range closed {
		a.closeTabProcesses(tabID)
	}

	list := append([]workspace(nil), a.Workspaces.Peek()...)
	remaining := make([]workspace, 0, len(list))
	for _, w := range list {
		if w.ID != id {
			remaining = append(remaining, w)
		}
	}
	if len(remaining) != len(list) {
		a.Workspaces.Set(remaining)
		a.rebuildRoots(remaining)
	}
	a.syncEditors()
	for k := range a.editorSplits {
		if k.path == id {
			delete(a.editorSplits, k)
		}
	}

	a.settings.removeWorkspace(id)
	delete(a.shellDrafts, id)
	delete(a.systemPromptDrafts, id)
	delete(a.settingsOpen, id)
	a.saveSettingsFile()
	a.PersistConfig()
}
