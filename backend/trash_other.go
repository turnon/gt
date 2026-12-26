//go:build !darwin && !linux && !windows

package backend

import (
	"os"
	"path/filepath"
)

// moveToTrash moves path into ~/.Trash where the platform has no trash API.
func moveToTrash(path string) error {
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	trash := filepath.Join(home, ".Trash")
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(trash, uniqueTrashName(trash, filepath.Base(path))))
}
