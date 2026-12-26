package backend

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// TrashPath moves a file or directory to the system's trash, the recycle bin
// on Windows. A running desktop app asks MyGo's shell, which uses the
// platform's own trash API; a headless server and tests fall back to moving
// the item into the trash directory without touching the desktop.
func TrashPath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if mygo.App.IsReady() {
		return mygo.Shell.TrashItem(abs)
	}
	return moveToTrash(abs)
}

// uniqueTrashName picks a name in dir for an item called name that does not
// exist yet, appending " 2", " 3" and so on before the extension, as Finder
// does.
func uniqueTrashName(dir, name string) string {
	if !pathExists(filepath.Join(dir, name)) {
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" || (strings.HasPrefix(name, ".") && !strings.Contains(name[1:], ".")) {
		stem, ext = name, ""
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s %d%s", stem, i, ext)
		if !pathExists(filepath.Join(dir, candidate)) {
			return candidate
		}
	}
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
