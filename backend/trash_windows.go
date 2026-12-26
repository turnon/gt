//go:build windows

package backend

import (
	"fmt"
	"os"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	foDelete             = 3
	fofSilent            = 0x0004
	fofNoConfirmation    = 0x0010
	fofAllowUndo         = 0x0040
	fofNoErrorUI         = 0x0400
	shFileOperationFlags = fofSilent | fofNoConfirmation | fofAllowUndo | fofNoErrorUI
)

type shFileOpStruct struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

var procSHFileOperationW = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

// moveToTrash sends path to the Windows recycle bin without prompting.
func moveToTrash(path string) error {
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	u := utf16.Encode([]rune(path))
	u = append(u, 0, 0)
	op := shFileOpStruct{
		wFunc:  foDelete,
		pFrom:  &u[0],
		fFlags: shFileOperationFlags,
	}
	r, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 || op.fAnyOperationsAborted != 0 {
		return fmt.Errorf("cannot move %s to the recycle bin (error %d)", path, r)
	}
	return nil
}
