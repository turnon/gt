//go:build darwin

package backend

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// moveToTrash moves path into the user's trash, or the trash of the volume
// holding it when it is on another volume.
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
	err = os.Rename(path, filepath.Join(trash, uniqueTrashName(trash, filepath.Base(path))))
	if err == nil {
		return nil
	}
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	top, err := volumeTop(filepath.Dir(path))
	if err != nil {
		return err
	}
	trash = filepath.Join(top, ".Trashes", strconv.Itoa(os.Getuid()))
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(trash, uniqueTrashName(trash, filepath.Base(path))))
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
