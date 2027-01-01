package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/turnon/gt/pi"
	layout "github.com/turnon/layout/lib"
)

// openedConfig is ~/.gt97/opened.json: the state of what is open in each
// sub-window, keyed by the sub-window's layout node id.
type openedConfig struct {
	List []openedEntry `json:"list"`
}

// openedEntry is one sub-window's opened state. Extra fields are kept as raw
// JSON so kinds can add their own lists without this file knowing them.
type openedEntry struct {
	ID     string
	Fields map[string]json.RawMessage
}

func (e openedEntry) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`{"id":`)
	id, err := json.Marshal(e.ID)
	if err != nil {
		return nil, err
	}
	buf.Write(id)
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		if k != "id" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		key, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.WriteByte(',')
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(e.Fields[k])
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func (e *openedEntry) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	e.ID = ""
	e.Fields = nil
	if id, ok := raw["id"]; ok {
		if err := json.Unmarshal(id, &e.ID); err != nil {
			return err
		}
		delete(raw, "id")
	}
	if len(raw) > 0 {
		e.Fields = raw
	}
	return nil
}

// openedFile is one file open in an editor sub-window: its path relative to
// the workspace, and the 1-based line its caret is on. In opened.json it is
// written as "path:lineno" in the sub-window's opened list.
type openedFile struct {
	Path   string `json:"path"`
	LineNo int    `json:"lineno"`
}

func formatOpenedFile(f openedFile) string {
	return f.Path + ":" + strconv.Itoa(max(f.LineNo, 1))
}

func parseOpenedFile(s string) (openedFile, bool) {
	if s == "" {
		return openedFile{}, false
	}
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		if line, err := strconv.Atoi(s[i+1:]); err == nil {
			return openedFile{Path: s[:i], LineNo: max(line, 1)}, true
		}
	}
	return openedFile{Path: s, LineNo: 1}, true
}

// loadOpened reads opened.json, treating a missing file as an empty list.
func loadOpened(path string) (openedConfig, error) {
	if path == "" {
		return openedConfig{List: []openedEntry{}}, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return openedConfig{List: []openedEntry{}}, nil
	}
	if err != nil {
		return openedConfig{List: []openedEntry{}}, err
	}
	var cfg openedConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return openedConfig{List: []openedEntry{}}, err
	}
	if cfg.List == nil {
		cfg.List = []openedEntry{}
	}
	return cfg, nil
}

// writeOpened writes opened.json, creating its directory if needed.
func writeOpened(path string, cfg openedConfig) error {
	if path == "" {
		return nil
	}
	if cfg.List == nil {
		cfg.List = []openedEntry{}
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

// openedPane is one live sub-window of the configured workspace layouts.
type openedPane struct {
	ID        string
	Type      string
	Workspace string
}

// openedPanes lists the sub-windows of every configured workspace, in
// reading order.
func (a *app) openedPanes() []openedPane {
	var panes []openedPane
	seen := map[string]bool{}
	for _, ws := range a.Workspaces.Peek() {
		if ws.Layout == nil {
			continue
		}
		var walk func(layout.Node)
		walk = func(n layout.Node) {
			if n.IsLeaf() {
				if n.ID != "" && !seen[n.ID] {
					seen[n.ID] = true
					panes = append(panes, openedPane{ID: n.ID, Type: n.Type, Workspace: ws.ID})
				}
				return
			}
			for _, child := range n.Children {
				walk(child)
			}
		}
		walk(*ws.Layout)
	}
	return panes
}

// openedEditorState lists the files open in one editor pane, relative to its
// workspace, with the line each file's caret is on, and the relative path of
// the file the pane shows.
func (a *app) openedEditorState(workspace, cell string) ([]openedFile, string) {
	files := []openedFile{}
	active := ""
	p := a.editors.pane(editorKey{path: workspace, cell: cell})
	if p == nil {
		return files, active
	}
	tabs := p.Tabs.Peek()
	activeIndex := p.Active.Peek()
	for i, f := range tabs {
		rel, err := filepath.Rel(workspace, f.Path)
		if err != nil {
			rel = f.Path
		}
		rel = filepath.ToSlash(rel)
		line := 1
		if f.PendingLine > 0 {
			line = f.PendingLine
		} else if f.State != nil {
			line = f.State.CursorPos().Line + 1
		}
		f.SavedLine = line
		files = append(files, openedFile{Path: rel, LineNo: line})
		if i == activeIndex {
			active = rel
		}
	}
	return files, active
}

// openedConversationState lists the session ids open in one conversation
// pane, in tag order, and the session the pane shows.
func (a *app) openedConversationState(workspace, cell string) ([]string, string) {
	var convs []*conversation
	for _, c := range a.convs {
		if c.key.Cell == cell && c.path == workspace {
			convs = append(convs, c)
		}
	}
	sort.Slice(convs, func(i, j int) bool { return convs[i].key.Tab < convs[j].key.Tab })
	sessions := []string{}
	active := ""
	seen := map[string]bool{}
	for _, c := range convs {
		for _, t := range c.order {
			info := pi.MergeSessionInfo(t.info, t.agent.TagInfoPeek())
			if info.ID == "" || seen[info.ID] {
				continue
			}
			seen[info.ID] = true
			sessions = append(sessions, info.ID)
			if active == "" && t.key == c.Active.Peek() {
				active = info.ID
			}
		}
	}
	return sessions, active
}

// terminalPaneFor finds the live terminal pane of a workspace cell, choosing
// the active tab's pane when several tabs show the workspace.
func (a *app) terminalPaneFor(workspace, cell string) *terminalPane {
	var panes []*terminalPane
	for _, p := range a.termPanes {
		if p.path == workspace && p.key.Cell == cell {
			panes = append(panes, p)
		}
	}
	if len(panes) == 0 {
		return nil
	}
	sort.Slice(panes, func(i, j int) bool { return panes[i].key.Tab < panes[j].key.Tab })
	tabs := a.Tabs.Peek()
	if i := a.ActiveTab.Peek(); i >= 0 && i < len(tabs) {
		for _, p := range panes {
			if p.key.Tab == tabs[i].ID {
				return p
			}
		}
	}
	return panes[0]
}

// terminalPaneLive reports whether some terminal pane currently holds the
// state of this layout pane.
func (a *app) terminalPaneLive(workspace, cell string) bool {
	return a.terminalPaneFor(workspace, cell) != nil
}

// openedTerminalState lists the working directories of one terminal pane's
// tags, in tag order, the active tag's directory, and the active tag index.
func (a *app) openedTerminalState(workspace, cell string) ([]string, []string, string, int) {
	p := a.terminalPaneFor(workspace, cell)
	if p == nil {
		return []string{}, []string{}, "", 0
	}
	dirs := make([]string, 0, len(p.order))
	ids := make([]string, 0, len(p.order))
	active, activeIndex := "", 0
	activeKey := p.Active.Peek()
	for _, t := range p.order {
		dir := t.dir.Peek()
		dirs = append(dirs, dir)
		ids = append(ids, t.historyID)
		if t.key == activeKey {
			active = dir
			activeIndex = len(dirs) - 1
		}
	}
	return dirs, ids, active, activeIndex
}

// restoredTerminalState reads the working directories, history ids and
// active tag index opened.json saved for a terminal pane, falling back to one
// tag in fallback.
func (a *app) restoredTerminalState(cell, fallback string) ([]string, []string, int) {
	entry, ok := a.openedEntries[cell]
	if !ok {
		return []string{fallback}, []string{newTerminalTagID()}, 0
	}
	var dirs []string
	if len(entry.Fields["opened"]) > 0 {
		if err := json.Unmarshal(entry.Fields["opened"], &dirs); err != nil {
			dirs = nil
		}
	}
	if len(dirs) == 0 {
		return []string{fallback}, []string{newTerminalTagID()}, 0
	}
	for i, dir := range dirs {
		if dir == "" {
			dirs[i] = fallback
		}
	}
	var ids []string
	if len(entry.Fields["tagIDs"]) > 0 {
		if err := json.Unmarshal(entry.Fields["tagIDs"], &ids); err != nil {
			ids = nil
		}
	}
	if len(ids) != len(dirs) {
		next := make([]string, len(dirs))
		copy(next, ids)
		ids = next
	}
	seen := make(map[string]bool, len(ids))
	for i, id := range ids {
		if id == "" || seen[id] {
			id = newTerminalTagID()
			ids[i] = id
		}
		seen[id] = true
	}
	active := -1
	if len(entry.Fields["activeIndex"]) > 0 {
		var i int
		if err := json.Unmarshal(entry.Fields["activeIndex"], &i); err == nil && i >= 0 && i < len(dirs) {
			active = i
		}
	}
	if active < 0 && len(entry.Fields["active"]) > 0 {
		var dir string
		if err := json.Unmarshal(entry.Fields["active"], &dir); err == nil {
			for i, d := range dirs {
				if d == dir {
					active = i
					break
				}
			}
		} else {
			var i int
			if err := json.Unmarshal(entry.Fields["active"], &i); err == nil && i >= 0 && i < len(dirs) {
				active = i
			}
		}
	}
	if active < 0 {
		active = 0
	}
	return dirs, ids, active
}

func mustRawJSON(v any) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

// openedEqual reports whether two opened configurations hold the same state.
func openedEqual(a, b openedConfig) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return bytes.Equal(x, y)
}

// restoreOpened loads opened.json once at startup and puts its editor files
// and conversation sessions back into the configured panes before saving.
func (a *app) restoreOpened() {
	a.openedEntries = map[string]openedEntry{}
	if path := gtOpenedPath(); path != "" {
		if cfg, err := loadOpened(path); err == nil {
			for _, e := range cfg.List {
				if e.ID != "" {
					a.openedEntries[e.ID] = e
				}
			}
		}
	}
	a.openedRestoring = true
	defer func() {
		a.openedRestoring = false
		a.saveOpened()
	}()

	// Editor panes restore every workspace, whether or not a tab shows it
	// yet; their files belong to the workspace.
	for _, ws := range a.Workspaces.Peek() {
		if ws.Layout == nil {
			continue
		}
		for _, node := range layout.PanesOf(*ws.Layout, paneEditor) {
			if node.ID == "" {
				continue
			}
			entry, ok := a.openedEntries[node.ID]
			if !ok {
				continue
			}
			var files []openedFile
			if len(entry.Fields["opened"]) > 0 {
				var encoded []string
				if err := json.Unmarshal(entry.Fields["opened"], &encoded); err != nil {
					continue
				}
				for _, item := range encoded {
					if f, ok := parseOpenedFile(item); ok {
						files = append(files, f)
					}
				}
			} else if len(entry.Fields["files"]) > 0 {
				// Older opened.json kept files as objects.
				if err := json.Unmarshal(entry.Fields["files"], &files); err != nil {
					continue
				}
			}
			if len(files) == 0 {
				continue
			}
			key := editorKey{path: ws.ID, cell: node.ID}
			for _, file := range files {
				if file.Path == "" {
					continue
				}
				path := file.Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(ws.ID, filepath.FromSlash(path))
				}
				f := a.openEditorFileIn(key, filepath.Clean(path))
				if f != nil && file.LineNo > 0 {
					f.PendingLine = file.LineNo
				}
			}
			var active string
			if len(entry.Fields["active"]) > 0 {
				_ = json.Unmarshal(entry.Fields["active"], &active)
			}
			if active != "" {
				if p := a.editors.pane(key); p != nil {
					for i, f := range p.Tabs.Peek() {
						rel, err := filepath.Rel(ws.ID, f.Path)
						if err == nil && filepath.ToSlash(rel) == active {
							p.Activate(i)
							break
						}
					}
				}
			}
		}
	}

	// Conversation panes restore for every open tab showing their workspace.
	for _, tab := range a.Tabs.Peek() {
		ws := layout.WorkspaceByID(a.Workspaces.Peek(), tab.Workspace)
		if ws == nil || ws.Layout == nil {
			continue
		}
		for _, node := range layout.PanesOf(*ws.Layout, paneConversation) {
			if node.ID == "" {
				continue
			}
			entry, ok := a.openedEntries[node.ID]
			if !ok || len(entry.Fields["opened"]) == 0 && len(entry.Fields["sessions"]) == 0 {
				continue
			}
			a.convAt(paneKey{Tab: tab.ID, Cell: node.ID})
		}
		// Terminal panes restore the working directories of their tags; their
		// shells start fresh when the pane is shown.
		for _, node := range layout.PanesOf(*ws.Layout, paneTerminal) {
			if node.ID == "" {
				continue
			}
			a.termPaneAt(paneKey{Tab: tab.ID, Cell: node.ID})
		}
	}
}

// conversationPaneLive reports whether some conversation object currently
// holds the state of this layout pane.
func (a *app) conversationPaneLive(workspace, cell string) bool {
	for _, c := range a.convs {
		if c.key.Cell == cell && c.path == workspace {
			return true
		}
	}
	return false
}

// sessionInfoByID finds the saved session of a workspace by id, falling back
// to a bare id when its file is gone.
func (a *app) sessionInfoByID(cwd, id string) pi.SessionInfo {
	if a.openedSessionCache == nil {
		a.openedSessionCache = map[string]map[string]pi.SessionInfo{}
	}
	byID, ok := a.openedSessionCache[cwd]
	if !ok {
		byID = map[string]pi.SessionInfo{}
		for _, s := range a.ListSessions(cwd) {
			if s.ID != "" {
				byID[s.ID] = s
			}
		}
		a.openedSessionCache[cwd] = byID
	}
	if s, ok := byID[id]; ok {
		return s
	}
	return pi.SessionInfo{ID: id}
}

// restoreConversationSessions fills a newly made conversation pane from
// another live tab of the same workspace, or from opened.json at startup.
func (a *app) restoreConversationSessions(c *conversation) {
	ids, active := a.openedConversationState(c.path, c.key.Cell)
	if !a.conversationPaneLive(c.path, c.key.Cell) {
		if entry, ok := a.openedEntries[c.key.Cell]; ok {
			if len(entry.Fields["opened"]) > 0 {
				_ = json.Unmarshal(entry.Fields["opened"], &ids)
			} else if len(entry.Fields["sessions"]) > 0 {
				// Older opened.json kept sessions in their own field.
				_ = json.Unmarshal(entry.Fields["sessions"], &ids)
			}
			if len(entry.Fields["active"]) > 0 {
				_ = json.Unmarshal(entry.Fields["active"], &active)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	infos := make([]pi.SessionInfo, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		infos = append(infos, a.sessionInfoByID(c.path, id))
	}
	c.RestoreSessions(infos, active)
}

// saveOpened keeps opened.json in step with the workspace layouts, editor,
// conversation, and terminal panes, retaining any fields it does not own.
// It saves each terminal tag's history first, so the tags it records keep
// theirs across restarts.
func (a *app) saveOpened() {
	if a.openedRestoring {
		return
	}
	a.saveTerminalHistories()
	path := gtOpenedPath()
	if path == "" {
		return
	}
	prev, err := loadOpened(path)
	if err != nil {
		prev = openedConfig{List: []openedEntry{}}
	}
	existing := make(map[string]map[string]json.RawMessage, len(prev.List))
	for _, e := range prev.List {
		if e.ID != "" && e.Fields != nil {
			existing[e.ID] = e.Fields
		}
	}
	panes := a.openedPanes()
	list := make([]openedEntry, 0, len(panes))
	for _, pane := range panes {
		fields := make(map[string]json.RawMessage)
		for k, v := range existing[pane.ID] {
			fields[k] = v
		}
		switch pane.Type {
		case paneEditor:
			delete(fields, "files")
			delete(fields, "sessions")
			delete(fields, "activeIndex")
			files, active := a.openedEditorState(pane.Workspace, pane.ID)
			opened := make([]string, 0, len(files))
			for _, f := range files {
				opened = append(opened, formatOpenedFile(f))
			}
			fields["opened"] = mustRawJSON(opened)
			fields["active"] = mustRawJSON(active)
			if size := a.editorSplits[editorKey{path: pane.Workspace, cell: pane.ID}]; size != nil {
				fields["filesWidth"] = mustRawJSON(size.Peek())
			}
		case paneConversation:
			delete(fields, "files")
			delete(fields, "activeIndex")
			if a.conversationPaneLive(pane.Workspace, pane.ID) {
				sessions, active := a.openedConversationState(pane.Workspace, pane.ID)
				fields["opened"] = mustRawJSON(sessions)
				fields["active"] = mustRawJSON(active)
			} else {
				if len(fields["opened"]) == 0 {
					if len(fields["sessions"]) > 0 {
						fields["opened"] = fields["sessions"]
					} else {
						fields["opened"] = mustRawJSON([]string{})
					}
				}
				if len(fields["active"]) == 0 {
					fields["active"] = mustRawJSON("")
				}
			}
			delete(fields, "sessions")
		case paneTerminal:
			delete(fields, "files")
			delete(fields, "sessions")
			if a.terminalPaneLive(pane.Workspace, pane.ID) {
				dirs, ids, active, activeIndex := a.openedTerminalState(pane.Workspace, pane.ID)
				fields["opened"] = mustRawJSON(dirs)
				fields["tagIDs"] = mustRawJSON(ids)
				fields["active"] = mustRawJSON(active)
				delete(fields, "activeIndex")
				same := 0
				for _, dir := range dirs {
					if dir == active {
						same++
					}
				}
				if same > 1 {
					fields["activeIndex"] = mustRawJSON(activeIndex)
				}
			} else {
				if len(fields["opened"]) == 0 {
					fields["opened"] = mustRawJSON([]string{})
					delete(fields, "tagIDs")
				}
				if len(fields["active"]) == 0 {
					fields["active"] = mustRawJSON("")
				}
			}
		default:
			delete(fields, "files")
			delete(fields, "sessions")
			delete(fields, "opened")
			delete(fields, "active")
			delete(fields, "activeIndex")
		}
		var kept map[string]json.RawMessage
		if len(fields) > 0 {
			kept = fields
		}
		list = append(list, openedEntry{ID: pane.ID, Fields: kept})
	}
	next := openedConfig{List: list}
	a.openedEntries = make(map[string]openedEntry, len(next.List))
	for _, e := range next.List {
		a.openedEntries[e.ID] = e
	}
	if openedEqual(prev, next) {
		return
	}
	if err := writeOpened(path, next); err != nil {
		a.toast("Cannot save opened state: " + err.Error())
	}
}
