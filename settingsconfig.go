package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/turnon/editor/lib/backend"
)

// settingsConfig is gt's own settings, kept apart from the layout
// configuration in ~/.gt97/settings.json. Workspaces are joined to the layout
// configuration by their ID, the workspace folder path.
type settingsConfig struct {
	Workspaces []workspaceSettings `json:"workspaces"`
}

// workspaceSettings are the settings of one workspace, keyed by its ID.
type workspaceSettings struct {
	ID           string `json:"id"`
	Shell        string `json:"shell,omitempty"`
	SystemPrompt string `json:"systemPrompt,omitempty"`
}

// UnmarshalJSON reads a workspace's settings, also accepting the older
// shell list form by joining its commands with newlines.
func (w *workspaceSettings) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID           string          `json:"id"`
		Shell        json.RawMessage `json:"shell"`
		SystemPrompt string          `json:"systemPrompt"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	w.ID = raw.ID
	w.SystemPrompt = raw.SystemPrompt
	w.Shell = ""
	if len(raw.Shell) == 0 || string(raw.Shell) == "null" {
		return nil
	}
	if raw.Shell[0] == '[' {
		var commands []string
		if err := json.Unmarshal(raw.Shell, &commands); err != nil {
			return err
		}
		w.Shell = strings.Join(commands, "\n")
		return nil
	}
	return json.Unmarshal(raw.Shell, &w.Shell)
}

// loadSettings reads the settings file. A missing file is an empty
// configuration, not an error.
func loadSettings(path string) (settingsConfig, error) {
	if path == "" {
		return settingsConfig{Workspaces: []workspaceSettings{}}, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return settingsConfig{Workspaces: []workspaceSettings{}}, nil
	}
	if err != nil {
		return settingsConfig{Workspaces: []workspaceSettings{}}, err
	}
	var cfg settingsConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return settingsConfig{Workspaces: []workspaceSettings{}}, fmt.Errorf("%s: %w", path, err)
	}
	return normalizeSettings(cfg), nil
}

// writeSettings writes the settings file, creating its directory if needed.
func writeSettings(path string, cfg settingsConfig) error {
	if path == "" {
		return nil
	}
	cfg = normalizeSettings(cfg)
	if cfg.Workspaces == nil {
		cfg.Workspaces = []workspaceSettings{}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// normalizeSettings normalizes workspace IDs and keeps one entry per
// workspace.
func normalizeSettings(cfg settingsConfig) settingsConfig {
	out := make([]workspaceSettings, 0, len(cfg.Workspaces))
	index := make(map[string]int, len(cfg.Workspaces))
	for _, w := range cfg.Workspaces {
		id := backend.NormalizeWorkspacePath(w.ID)
		if id == "" {
			continue
		}
		shell := strings.TrimSpace(w.Shell)
		prompt := strings.TrimSpace(w.SystemPrompt)
		if at, ok := index[id]; ok {
			out[at].Shell = shell
			out[at].SystemPrompt = prompt
			continue
		}
		index[id] = len(out)
		out = append(out, workspaceSettings{ID: id, Shell: shell, SystemPrompt: prompt})
	}
	return settingsConfig{Workspaces: out}
}

// shell returns a workspace's shell setup commands.
func (c settingsConfig) shell(id string) string {
	id = backend.NormalizeWorkspacePath(id)
	for _, w := range c.Workspaces {
		if w.ID == id {
			return w.Shell
		}
	}
	return ""
}

// systemPrompt returns a workspace's appended system prompt.
func (c settingsConfig) systemPrompt(id string) string {
	id = backend.NormalizeWorkspacePath(id)
	for _, w := range c.Workspaces {
		if w.ID == id {
			return w.SystemPrompt
		}
	}
	return ""
}

// setShell sets a workspace's shell setup script, removing the workspace's
// entry when it and its system prompt are empty.
func (c *settingsConfig) setShell(id, shell string) {
	id = backend.NormalizeWorkspacePath(id)
	shell = strings.TrimSpace(shell)
	for i := range c.Workspaces {
		if c.Workspaces[i].ID != id {
			continue
		}
		c.Workspaces[i].Shell = shell
		if shell == "" && c.Workspaces[i].SystemPrompt == "" {
			c.Workspaces = append(c.Workspaces[:i], c.Workspaces[i+1:]...)
		}
		return
	}
	if shell != "" {
		c.Workspaces = append(c.Workspaces, workspaceSettings{ID: id, Shell: shell})
	}
}

// removeWorkspace deletes a workspace's entry, if it has one.
func (c *settingsConfig) removeWorkspace(id string) {
	id = backend.NormalizeWorkspacePath(id)
	for i := range c.Workspaces {
		if c.Workspaces[i].ID != id {
			continue
		}
		c.Workspaces = append(c.Workspaces[:i], c.Workspaces[i+1:]...)
		return
	}
}

// setSystemPrompt sets a workspace's appended system prompt, removing the
// workspace's entry when it and its shell commands are empty.
func (c *settingsConfig) setSystemPrompt(id, prompt string) {
	id = backend.NormalizeWorkspacePath(id)
	prompt = strings.TrimSpace(prompt)
	for i := range c.Workspaces {
		if c.Workspaces[i].ID != id {
			continue
		}
		c.Workspaces[i].SystemPrompt = prompt
		if prompt == "" && c.Workspaces[i].Shell == "" {
			c.Workspaces = append(c.Workspaces[:i], c.Workspaces[i+1:]...)
		}
		return
	}
	if prompt != "" {
		c.Workspaces = append(c.Workspaces, workspaceSettings{ID: id, SystemPrompt: prompt})
	}
}
