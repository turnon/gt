package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSettingsFileStoresWorkspaceShells(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := gtSettingsPath()
	if want := filepath.Join(home, ".gt97", "settings.json"); path != want {
		t.Fatalf("settings path = %q, want %q", path, want)
	}
	cfg := settingsConfig{Workspaces: []workspaceSettings{{
		ID:    "/work/project",
		Shell: "export GT97_TEST=1\necho ready",
	}}}
	if err := writeSettings(path, cfg); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Workspaces []struct {
			ID    string `json:"id"`
			Shell string `json:"shell"`
		} `json:"workspaces"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Workspaces) != 1 || raw.Workspaces[0].ID != "/work/project" ||
		raw.Workspaces[0].Shell != "export GT97_TEST=1\necho ready" {
		t.Fatalf("saved settings = %s", data)
	}

	again, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.shell("/work/project"); got != "export GT97_TEST=1\necho ready" {
		t.Fatalf("loaded shell = %v", got)
	}

	// Clearing the commands removes the workspace entry.
	again.setShell("/work/project", "  ")
	if err := writeSettings(path, again); err != nil {
		t.Fatal(err)
	}
	empty, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Workspaces) != 0 {
		t.Fatalf("cleared settings = %+v", empty.Workspaces)
	}
}

func TestSidebarShowsFolderAndSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	writeTestSettings(t, settingsConfig{Workspaces: []workspaceSettings{{ID: dir, Shell: "echo one"}}})
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: defaultLayout()}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if _, ok := tt.Find("Folder"); !ok {
		t.Fatalf("no folder icon in %q", tt.Texts())
	}
	if _, ok := tt.Find("Settings"); !ok {
		t.Fatalf("no gear icon in %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, paneTree); !ok {
		t.Fatalf("the layout is not shown with the folder selected: %q", tt.Texts())
	}

	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Settings") || !tt.HasText("Shell commands run") || !tt.HasText("Shell command") {
		t.Fatalf("the settings page is missing: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, paneTree); ok {
		t.Fatalf("the layout is still shown on the settings page")
	}

	if err := tt.Click("Folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleGroup, paneTree); !ok {
		t.Fatalf("the folder icon did not bring the layout back: %q", tt.Texts())
	}
}

func TestSettingsSavesWorkspaceShellToSettingsJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: defaultLayout()}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("Shell command"); err != nil {
		t.Fatal(err)
	}
	tt.Type("export GT97_TEST=yes")
	tt.Frame()

	cfg, err := loadSettings(gtSettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	want := "export GT97_TEST=yes"
	if got := cfg.shell(dir); got != want {
		var data any
		raw, _ := os.ReadFile(gtSettingsPath())
		_ = json.Unmarshal(raw, &data)
		t.Fatalf("shell = %v, want %v, file = %v", got, want, data)
	}
}

func TestWorkspaceShellRunsBeforePi(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	order := filepath.Join(dir, "order")
	piScript := filepath.Join(dir, "fake-pi")
	script := "#!/bin/sh\necho \"pi:$GT97_TEST\" >> " + order + "\n"
	if err := os.WriteFile(piScript, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestSettings(t, settingsConfig{Workspaces: []workspaceSettings{{
		ID: dir,
		Shell: `echo shell1 >> ` + order + `; export GT97_TEST=ready
` + `echo shell2 >> ` + order,
	}}})

	a := newTestApp()
	a.cfg.piBin = piScript
	a.cfg.piArgs = nil
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: defaultLayout()}},
	})
	client, err := a.startPi(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	deadline := time.Now().Add(5 * time.Second)
	for {
		data, _ := os.ReadFile(order)
		if string(data) == "shell1\nshell2\npi:ready\n" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("order = %q, want shell commands before pi with the export", data)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSettingsEditsShellAcrossTypingAndWorkspaces(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	one, two := t.TempDir(), t.TempDir()
	writeTestSettings(t, settingsConfig{Workspaces: []workspaceSettings{{ID: two, Shell: "first-shell"}}})
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active: []string{one},
		Workspaces: []workspace{
			{ID: one, Layout: defaultLayout()},
			{ID: two, Layout: defaultLayout()},
		},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("Shell command"); err != nil {
		t.Fatal(err)
	}
	tt.Type("export ")
	tt.Type("GT97_TEST=yes")
	tt.Frame()
	if !tt.Focused("Shell command") {
		t.Fatalf("the shell field lost focus while typing: %q", tt.Texts())
	}

	cfg, err := loadSettings(gtSettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.shell(one); got != "export GT97_TEST=yes" {
		t.Fatalf("first shell = %v", got)
	}
	if got := cfg.shell(two); got != "first-shell" {
		t.Fatalf("second shell changed: %v", got)
	}
}

func writeTestSettings(t *testing.T, cfg settingsConfig) {
	t.Helper()
	if err := writeSettings(gtSettingsPath(), cfg); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsEditsMultipleCommands(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: defaultLayout()}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	tt.Frame()
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("Shell command"); err != nil {
		t.Fatal(err)
	}
	tt.Type("echo first")
	tt.Key(0, ui.KeyEnter)
	tt.Type("echo second")
	tt.Frame()

	cfg, err := loadSettings(gtSettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.shell(dir); got != "echo first\necho second" {
		t.Fatalf("shell = %v, want two commands", got)
	}
}
