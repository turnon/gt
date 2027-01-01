package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// terminalHistoryDir is ~/.gt97/terminal-history: each terminal tag's
// scrollback, kept across restarts by the tag's id.
func terminalHistoryDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gt97", "terminal-history")
}

// terminalHistoryPath is the file holding one tag's history, in the folder
// of the pane it belongs to.
func terminalHistoryPath(cell, id string) string {
	if cell == "" || id == "" {
		return ""
	}
	dir := terminalHistoryDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, pathComponent(cell), pathComponent(id)+".vt")
}

// pathComponent keeps a layout node or tag id a single path component.
func pathComponent(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "%%%02x", r)
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

var terminalTagSeq atomic.Uint64

// newTerminalTagID identifies a terminal tag across restarts, so its
// history file follows it as tags open and close.
func newTerminalTagID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%x-%d", time.Now().UnixNano(), terminalTagSeq.Add(1))
}

// loadTerminalHistory reads one tag's saved history, nil when it has none.
func loadTerminalHistory(cell, id string) []byte {
	path := terminalHistoryPath(cell, id)
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return data
}

// writeTerminalHistory saves one tag's history, replacing what was there.
func writeTerminalHistory(cell, id string, data []byte) error {
	path := terminalHistoryPath(cell, id)
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// deleteTerminalHistory removes one tag's saved history.
func deleteTerminalHistory(cell, id string) {
	if path := terminalHistoryPath(cell, id); path != "" {
		os.Remove(path)
	}
}

// saveTerminalHistories writes the history of every live tag in the panes
// the window's tabs show. A terminal showing a full-screen program has no
// history to save and keeps the history file it had.
func (a *app) saveTerminalHistories() {
	for _, p := range a.termPanes {
		if a.terminalPaneFor(p.path, p.key.Cell) != p {
			continue
		}
		for _, t := range p.order {
			if t.term == nil || t.historyID == "" {
				continue
			}
			history := t.term.History()
			if len(history) == 0 {
				continue
			}
			_ = writeTerminalHistory(p.key.Cell, t.historyID, history)
		}
	}
}

// deleteTerminalHistories drops the saved history of every tag in the panes
// sel matches, as closing a pane or a tab does.
func (a *app) deleteTerminalHistories(sel func(paneKey) bool) {
	for key, p := range a.termPanes {
		if !sel(key) {
			continue
		}
		for _, t := range p.order {
			if t.historyID != "" {
				deleteTerminalHistory(key.Cell, t.historyID)
			}
		}
	}
}
