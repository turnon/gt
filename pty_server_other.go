//go:build !((darwin && !ios) || (linux && !android))

package main

import "errors"

type serverPTY interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
	Resize(cols, rows, cellW, cellH int) error
	Wait() (int, error)
}

func startServerShell(dir string, cols, rows int) (serverPTY, error) {
	return nil, errors.New("remote terminals are not supported on this server platform")
}
