//go:build linux

package backend

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// trashDir is a freedesktop.org trash directory, with its files and info
// folders, and the top directory of its volume for relative Path entries.
type trashDir struct {
	dir  string
	top  string
	name string
}

// moveToTrash moves path to the freedesktop.org trash of its volume and
// writes the .trashinfo entry that records where it came from.
func moveToTrash(path string) error {
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" || !filepath.IsAbs(dataHome) {
		dataHome = filepath.Join(home, ".local", "share")
	}
	homeTrash := filepath.Join(dataHome, "Trash")
	if err := os.MkdirAll(filepath.Join(homeTrash, "files"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(homeTrash, "info"), 0o700); err != nil {
		return err
	}
	td := trashDir{dir: homeTrash}
	if !sameDevice(path, homeTrash) {
		top, err := volumeTop(filepath.Dir(path))
		if err != nil {
			return err
		}
		uid := strconv.Itoa(os.Getuid())
		// The per-volume .Trash/<uid> is used when .Trash is a sticky
		// directory; otherwise the shared .Trash-<uid> is.
		trash := filepath.Join(top, ".Trash-"+uid)
		if info, err := os.Stat(filepath.Join(top, ".Trash")); err == nil && info.IsDir() && info.Mode()&os.ModeSticky != 0 {
			trash = filepath.Join(top, ".Trash", uid)
		}
		td = trashDir{dir: trash, top: top}
	}
	if err := os.MkdirAll(filepath.Join(td.dir, "files"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(td.dir, "info"), 0o700); err != nil {
		return err
	}
	name := uniqueTrashInfoName(td.dir, filepath.Base(path))
	orig := path
	if td.top != "" {
		if rel, err := filepath.Rel(td.top, path); err == nil {
			orig = rel
		}
	}
	escaped := (&url.URL{Path: orig}).EscapedPath()
	if escaped == "" {
		escaped = url.PathEscape(orig)
	}
	infoPath := filepath.Join(td.dir, "info", name+".trashinfo")
	body := "[Trash Info]\nPath=" + escaped + "\nDeletionDate=" + time.Now().Format("2006-01-02T15:04:05") + "\n"
	if err := os.WriteFile(infoPath, []byte(body), 0o600); err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(td.dir, "files", name)); err != nil {
		_ = os.Remove(infoPath)
		return err
	}
	return nil
}

// uniqueTrashInfoName picks a name in a freedesktop trash that collides
// with neither a file nor an info file, appending ".2", ".3" and so on.
func uniqueTrashInfoName(trash, name string) string {
	unique := func(n string) bool {
		return !pathExists(filepath.Join(trash, "files", n)) && !pathExists(filepath.Join(trash, "info", n+".trashinfo"))
	}
	if unique(name) {
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" || (strings.HasPrefix(name, ".") && !strings.Contains(name[1:], ".")) {
		stem, ext = name, ""
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s.%d%s", stem, i, ext)
		if unique(candidate) {
			return candidate
		}
	}
}

// sameDevice reports whether a and b are on the same file system.
func sameDevice(a, b string) bool {
	ia, err := os.Lstat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false
	}
	sa, ok1 := ia.Sys().(*syscall.Stat_t)
	sb, ok2 := ib.Sys().(*syscall.Stat_t)
	return ok1 && ok2 && sa.Dev == sb.Dev
}

// volumeTop returns the top directory of the volume holding dir.
func volumeTop(dir string) (string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "/", nil
	}
	for dir != "/" {
		parent := filepath.Dir(dir)
		pinfo, err := os.Stat(parent)
		if err != nil {
			return "", err
		}
		pst, ok := pinfo.Sys().(*syscall.Stat_t)
		if !ok || pst.Dev != st.Dev {
			return dir, nil
		}
		dir = parent
	}
	return dir, nil
}
