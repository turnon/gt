package layout

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Workspace is one group of panes, as a layout's configuration lists it. Its
// ID identifies the group; what the group means to the application (a
// folder, a project, a chat) is the application's concern.
type Workspace struct {
	ID     string `json:"id"`
	Layout *Node  `json:"layout,omitempty"`
}

// UnmarshalJSON reads a workspace, accepting the legacy "path" key as its
// ID when "id" is absent.
func (w *Workspace) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID     string `json:"id"`
		Path   string `json:"path"`
		Layout *Node  `json:"layout"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	id := raw.ID
	if id == "" {
		id = raw.Path
	}
	w.ID = id
	w.Layout = raw.Layout
	return nil
}

// Config is the document a layout's configuration holds: its stable ID, the
// active workspaces shown at startup, which of those tabs was active, and all
// workspaces with their layouts. The active list is joined to workspaces by
// workspace ID.
type Config struct {
	ID         string      `json:"id,omitempty"`
	Active     []string    `json:"active"`
	ActiveTab  int         `json:"activeTab,omitempty"`
	Workspaces []Workspace `json:"workspaces"`
}

// UnmarshalJSON reads a configuration, accepting the legacy "tabs" key as
// "active" when "active" is absent.
func (c *Config) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID         string      `json:"id"`
		Active     []string    `json:"active"`
		ActiveTab  int         `json:"activeTab"`
		Tabs       []string    `json:"tabs"`
		Workspaces []Workspace `json:"workspaces"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	active := raw.Active
	if active == nil {
		active = raw.Tabs
	}
	c.ID = raw.ID
	c.Active = active
	c.ActiveTab = raw.ActiveTab
	c.Workspaces = raw.Workspaces
	return nil
}

// ConfigOptions says how a configuration's workspace IDs and missing
// layouts are normalized.
type ConfigOptions struct {
	// DefaultID is the ID a new configuration gets. Empty makes a UUID7.
	DefaultID string
	// DefaultLayout makes the layout a workspace missing one gets.
	DefaultLayout func() *Node
	// NormalizeID cleans a workspace ID read from or written to the file.
	// Nil only trims it.
	NormalizeID func(string) string
}

func (o ConfigOptions) normalizeID(id string) string {
	if o.NormalizeID != nil {
		return o.NormalizeID(id)
	}
	return strings.TrimSpace(id)
}

func (o ConfigOptions) newID() string {
	if id := strings.TrimSpace(o.DefaultID); id != "" {
		return id
	}
	return NewUUID7()
}

func (o ConfigOptions) defaultLayout() *Node {
	if o.DefaultLayout != nil {
		return o.DefaultLayout()
	}
	return NewPaneLayout()
}

// LoadConfig reads a layout configuration, writing a new file with firstID
// as its workspace when the file is missing. Blank and repeated workspace
// IDs are dropped. Every tab gets a workspace entry, and every workspace
// gets a layout made by opts when it has none. A file that cannot be parsed
// is an error.
func LoadConfig(path, firstID string, opts ConfigOptions) (Config, error) {
	if path == "" {
		return NormalizeConfig(DefaultConfig(firstID, opts), opts), nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		cfg := NormalizeConfig(DefaultConfig(firstID, opts), opts)
		if err := WriteConfig(path, cfg, opts); err != nil {
			return cfg, err
		}
		return cfg, nil
	}
	if err != nil {
		return NormalizeConfig(DefaultConfig(firstID, opts), opts), err
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	missingID := strings.TrimSpace(cfg.ID) == ""
	cfg = NormalizeConfig(cfg, opts)
	if missingID {
		if err := WriteConfig(path, cfg, opts); err != nil {
			return cfg, err
		}
	}
	return cfg, nil
}

// LoadWorkspaces reads just the workspaces of the configuration, for
// callers that only browse them.
func LoadWorkspaces(path, firstID string, opts ConfigOptions) ([]Workspace, error) {
	cfg, err := LoadConfig(path, firstID, opts)
	return cfg.Workspaces, err
}

// DefaultConfig is what a new configuration holds: one tab showing the
// workspace firstID, and that workspace.
func DefaultConfig(firstID string, opts ConfigOptions) Config {
	list := DefaultWorkspaces(firstID, opts)
	return Config{ID: opts.newID(), Active: WorkspaceIDs(list), Workspaces: list}
}

// DefaultWorkspaces is what a new configuration lists: the workspace
// firstID, with the default layout.
func DefaultWorkspaces(firstID string, opts ConfigOptions) []Workspace {
	id := opts.normalizeID(firstID)
	if id == "" {
		return nil
	}
	return []Workspace{{ID: id, Layout: opts.defaultLayout()}}
}

// NewPaneLayout is what a freshly created workspace shows: one pane of type
// new, which lists the kinds it can become, so the user chooses what the new
// workspace opens with.
func NewPaneLayout() *Node {
	return &Node{ID: NewUUID7(), Type: PaneNew}
}

// WriteConfig writes path, creating its parent directory if needed.
func WriteConfig(path string, cfg Config, opts ConfigOptions) error {
	cfg = NormalizeConfig(cfg, opts)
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

// WriteWorkspaces writes a configuration with these workspaces, and a tab
// for each of them.
func WriteWorkspaces(path string, list []Workspace, opts ConfigOptions) error {
	return WriteConfig(path, Config{Active: WorkspaceIDs(list), Workspaces: list}, opts)
}

// NormalizeConfig trims workspace IDs, drops blanks and repeated
// workspaces, gives every workspace a layout, and makes a tab for every
// workspace when none is listed. Workspaces named by a tab but not listed
// are added.
func NormalizeConfig(cfg Config, opts ConfigOptions) Config {
	id := strings.TrimSpace(cfg.ID)
	if id == "" {
		id = opts.newID()
	}
	workspaces := NormalizeWorkspaces(cfg.Workspaces, opts)
	index := make(map[string]int, len(workspaces))
	for i, w := range workspaces {
		index[w.ID] = i
	}

	tabs := make([]string, 0, len(cfg.Active))
	for _, raw := range cfg.Active {
		id := opts.normalizeID(raw)
		if id == "" {
			continue
		}
		if _, ok := index[id]; !ok {
			index[id] = len(workspaces)
			workspaces = append(workspaces, Workspace{ID: id, Layout: opts.defaultLayout()})
		}
		// Repeated tabs are kept: two tabs may show one workspace.
		tabs = append(tabs, id)
	}
	if len(tabs) == 0 {
		tabs = append(tabs, WorkspaceIDs(workspaces)...)
	}
	return Config{ID: id, Active: tabs, ActiveTab: activeTabIndex(cfg.ActiveTab, len(tabs)), Workspaces: workspaces}
}

// activeTabIndex keeps an active tab index inside a tab list, choosing the
// first tab when the saved index is missing or out of range.
func activeTabIndex(i, tabs int) int {
	if i < 0 || i >= tabs {
		return 0
	}
	return i
}

// NormalizeWorkspaces drops blank and repeated IDs and gives every
// workspace a layout.
func NormalizeWorkspaces(list []Workspace, opts ConfigOptions) []Workspace {
	out := make([]Workspace, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, w := range list {
		id := opts.normalizeID(w.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, Workspace{ID: id, Layout: Normalize(w.Layout, opts.DefaultLayout)})
	}
	return out
}

// WorkspaceIDs lists the IDs of a workspace list.
func WorkspaceIDs(list []Workspace) []string {
	ids := make([]string, 0, len(list))
	for _, w := range list {
		ids = append(ids, w.ID)
	}
	return ids
}

// WorkspaceByID finds a workspace entry.
func WorkspaceByID(list []Workspace, id string) *Workspace {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}
