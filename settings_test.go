package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
	if _, ok := tt.AccessByRole(ui.RoleGroup, paneEditor); !ok {
		t.Fatalf("the layout is not shown with the folder selected: %q", tt.Texts())
	}

	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Settings") || !tt.HasText("Shell commands run") || !tt.HasText(workspaceLabel(dir)) {
		t.Fatalf("the settings page is missing: %q", tt.Texts())
	}
	if err := tt.Focus("Shell command"); err == nil {
		t.Fatal("the workspace section should be folded by default")
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, paneEditor); ok {
		t.Fatalf("the layout is still shown on the settings page")
	}

	if err := tt.Click("Folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleGroup, paneEditor); !ok {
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
	openSettingsWorkspace(t, tt, dir)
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

func TestSettingsFileStoresWorkspaceSystemPrompts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := gtSettingsPath()
	cfg := settingsConfig{Workspaces: []workspaceSettings{{
		ID:           "/work/project",
		Shell:        "echo ready",
		SystemPrompt: "  Be concise.\n",
	}}}
	if err := writeSettings(path, cfg); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"systemPrompt": "Be concise."`) {
		t.Fatalf("saved settings = %s", data)
	}

	again, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.systemPrompt("/work/project"); got != "Be concise." {
		t.Fatalf("loaded system prompt = %q", got)
	}
	if got := again.shell("/work/project"); got != "echo ready" {
		t.Fatalf("loaded shell = %q", got)
	}

	// Clearing the prompt keeps the workspace for its shell commands.
	again.setSystemPrompt("/work/project", " ")
	if len(again.Workspaces) != 1 || again.Workspaces[0].Shell != "echo ready" || again.Workspaces[0].SystemPrompt != "" {
		t.Fatalf("after clearing prompt = %+v", again.Workspaces)
	}
	again.setShell("/work/project", "")
	if len(again.Workspaces) != 0 {
		t.Fatalf("after clearing both = %+v", again.Workspaces)
	}
}

func TestWorkspaceSystemPromptAppendsToNewPiProcess(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	piScript := filepath.Join(dir, "fake-pi")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + argsFile + "\ncat >/dev/null\n"
	if err := os.WriteFile(piScript, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	prompt := "Always answer in haiku."
	writeTestSettings(t, settingsConfig{Workspaces: []workspaceSettings{{
		ID:           dir,
		SystemPrompt: prompt,
	}}})

	a := newTestApp()
	a.cfg.piBin = piScript
	a.cfg.piArgs = []string{"--mode", "rpc"}
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: defaultLayout()}},
	})

	for i := 0; i < 2; i++ {
		if err := os.Remove(argsFile); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		client, err := a.startPi(dir)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			data, _ := os.ReadFile(argsFile)
			if len(data) > 0 {
				want := "--mode\nrpc\n--append-system-prompt\n" + prompt + "\n"
				if string(data) != want {
					t.Fatalf("pi args = %q, want %q", data, want)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("pi did not record its arguments")
			}
			time.Sleep(10 * time.Millisecond)
		}
		client.Close()
	}
	if len(a.cfg.piArgs) != 2 || a.cfg.piArgs[0] != "--mode" {
		t.Fatalf("configured pi args changed: %v", a.cfg.piArgs)
	}
}

func TestStartPiFindsBinaryFromUserShellWhenWorkspaceHasNoShellCommand(t *testing.T) {
	shell := os.Getenv("SHELL")
	rc := ""
	switch filepath.Base(shell) {
	case "zsh":
		rc = ".zshrc"
	case "bash":
		rc = ".bashrc"
	case "sh", "dash", "ash", "ksh", "mksh":
		rc = ".profile"
	default:
		if runtime.GOOS != "darwin" {
			t.Skip("no supported shell to test shell PATH lookup")
		}
		shell = "/bin/zsh"
		rc = ".zshrc"
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", shell)
	t.Setenv("ZDOTDIR", home)
	binDir := t.TempDir()
	binName := "gt-test-fallback-pi"
	piScript := filepath.Join(binDir, binName)
	if err := os.WriteFile(piScript, []byte("#!/bin/sh\ncat >/dev/null\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, rc), []byte("export PATH=\""+binDir+":$PATH\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	a.settings = settingsConfig{}
	a.cfg.piBin = binName
	client, err := a.startPi(t.TempDir())
	if err != nil {
		t.Fatalf("startPi: %v", err)
	}
	client.Close()
}

func TestSettingsSavesWorkspaceSystemPromptFromPage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: defaultLayout()}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	openSettingsWorkspace(t, tt, dir)
	if err := tt.Focus("System prompt"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Keep answers short")
	tt.Frame()

	cfg, err := loadSettings(gtSettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.systemPrompt(dir); got != "Keep answers short" {
		t.Fatalf("system prompt = %q", got)
	}
}

func TestSettingsUsesWorkspaceAccordion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: defaultLayout()}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	openSettingsWorkspace(t, tt, dir)
	if err := tt.Focus("Shell command"); err != nil {
		t.Fatal(err)
	}

	if err := tt.Click(workspaceLabel(dir)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settingsOpen[dir].Peek() {
		t.Fatalf("the workspace section did not collapse: %q", tt.Texts())
	}
	if err := tt.Focus("Shell command"); err == nil {
		t.Fatal("the collapsed section still shows its shell field")
	}

	if err := tt.Click(workspaceLabel(dir)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen[dir].Peek() {
		t.Fatalf("the workspace section did not open again: %q", tt.Texts())
	}
	if err := tt.Focus("Shell command"); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsInputsOneLineWhenBlank(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	a := newTestApp()
	a.setConfig(workspaceConfig{
		Active:     []string{dir},
		Workspaces: []workspace{{ID: dir, Layout: defaultLayout()}},
	})

	tt := ui.NewTester(a.view, 980, 760)
	openSettingsWorkspace(t, tt, dir)
	for _, label := range []string{"Shell command", "System prompt"} {
		el, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s field", label)
		}
		if el.H <= 0 || el.H > 50 {
			t.Fatalf("%s height = %v, want one line high while blank", label, el.H)
		}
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
	openSettingsWorkspace(t, tt, one)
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

func openSettingsWorkspace(t *testing.T, tt *ui.Tester, id string) {
	t.Helper()
	tt.Frame()
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(workspaceLabel(id)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	openSettingsWorkspace(t, tt, dir)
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

func TestSettingsDeletesWorkspaceAfterConfirmation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	one, two := t.TempDir(), t.TempDir()
	writeTestSettings(t, settingsConfig{Workspaces: []workspaceSettings{
		{ID: one, Shell: "echo one", SystemPrompt: "one"},
		{ID: two, Shell: "echo two"},
	}})
	a := newTestApp()
	configPath := filepath.Join(t.TempDir(), "layout.json")
	a.ConfigPath = configPath
	a.setConfig(workspaceConfig{
		Active: []string{one, two},
		Workspaces: []workspace{
			{ID: one, Layout: defaultLayout()},
			{ID: two, Layout: defaultLayout()},
		},
	})

	tt := ui.NewTester(a.view, 980, 760)
	openSettingsWorkspace(t, tt, one)
	settle(tt)
	if r, ok := tt.Find("Delete"); ok {
		row, _ := tt.Find(workspaceLabel(one))
		if r.X > row.X+row.W/2 {
			t.Fatalf("Delete button is not at the left: %+v", r)
		}
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Delete workspace") || !tt.HasText("Files in the folder are left alone") {
		t.Fatalf("no delete confirmation: %q", tt.Texts())
	}
	if workspaceByPath(a.Workspaces.Peek(), one) == nil {
		t.Fatal("workspace deleted before confirmation")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if workspaceByPath(a.Workspaces.Peek(), one) == nil {
		t.Fatal("cancel deleted the workspace")
	}

	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if workspaceByPath(a.Workspaces.Peek(), one) != nil {
		t.Fatal("workspace stayed after confirmation")
	}
	if workspaceByPath(a.Workspaces.Peek(), two) == nil {
		t.Fatal("deleting one workspace removed another")
	}
	if got := len(a.Tabs.Peek()); got != 1 || a.Tabs.Peek()[0].Workspace != two {
		t.Fatalf("tabs after delete = %+v", a.Tabs.Peek())
	}
	if tt.HasText(workspaceLabel(one)) {
		t.Fatalf("deleted workspace still shown: %q", tt.Texts())
	}

	settings, err := loadSettings(gtSettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if settings.shell(one) != "" || settings.systemPrompt(one) != "" {
		t.Fatalf("deleted workspace settings stayed: %+v", settings.Workspaces)
	}
	if settings.shell(two) != "echo two" {
		t.Fatalf("other workspace settings changed: %+v", settings.Workspaces)
	}
	cfg, err := loadConfig(configPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if workspaceByPath(cfg.Workspaces, one) != nil {
		t.Fatalf("deleted workspace saved in config: %+v", cfg.Workspaces)
	}
	if len(cfg.Workspaces) != 1 || cfg.Workspaces[0].ID != two {
		t.Fatalf("saved workspaces = %+v", cfg.Workspaces)
	}
	if len(cfg.Active) != 1 || cfg.Active[0] != two {
		t.Fatalf("saved tabs = %v", cfg.Active)
	}
}
