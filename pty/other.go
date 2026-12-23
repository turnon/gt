//go:build !((darwin && !ios) || (linux && !android))

package pty

import "errors"

type ServerPTY interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
	Resize(cols, rows, cellW, cellH int) error
	Wait() (int, error)
}

func StartServerShell(dir string, cols, rows int) (ServerPTY, error) {
	return StartServerShellWithCommands(dir, "", cols, rows)
}

// StartServerShellWithCommands starts the server's shell with workspace shell
// commands, on platforms that support server terminals.
func StartServerShellWithCommands(dir, commands string, cols, rows int) (ServerPTY, error) {
	return nil, errors.New("remote terminals are not supported on this server platform")
}
