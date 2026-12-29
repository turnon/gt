//go:build (darwin && !ios) || (linux && !android)

package pty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/turnon/gt/shellsetup"
)

// ServerPTY is a shell running in a pseudo-terminal on the server.
type ServerPTY interface {
	io.ReadWriteCloser
	Resize(cols, rows, cellW, cellH int) error
	Wait() (int, error)
}

type unixPTY struct {
	master       *os.File
	cmd          *exec.Cmd
	wakeR, wakeW *os.File
	cleanup      func()

	waitOnce sync.Once
	code     int
	waitErr  error
	exited   chan struct{}
}

func StartServerShell(dir string, cols, rows int) (ServerPTY, error) {
	return StartServerShellWithCommands(dir, "", cols, rows)
}

// StartServerShellWithCommands starts the server's shell and runs the
// workspace's shell commands once during its startup, after the user's own
// startup files.
func StartServerShellWithCommands(dir, commands string, cols, rows int) (ServerPTY, error) {
	if cols <= 0 || rows <= 0 {
		cols, rows = 80, 24
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
		if runtime.GOOS == "darwin" {
			shell = "/bin/zsh"
		}
	}
	path, err := exec.LookPath(shell)
	if err != nil {
		return nil, fmt.Errorf("no shell: %w", err)
	}
	env := os.Environ()
	setEnv := func(kv string) {
		k, _, _ := strings.Cut(kv, "=")
		for i, e := range env {
			if strings.HasPrefix(e, k+"=") {
				env[i] = kv
				return
			}
		}
		env = append(env, kv)
	}
	setEnv("TERM=xterm-256color")
	setEnv("COLORTERM=truecolor")
	hasLang := false
	for _, e := range env {
		if strings.HasPrefix(e, "LANG=") && !strings.HasSuffix(e, "=C") && !strings.HasSuffix(e, "=POSIX") {
			hasLang = true
		}
	}
	if !hasLang {
		setEnv("LANG=en_US.UTF-8")
	}
	setup, err := shellsetup.SetupTerminal(path, commands)
	if err != nil {
		return nil, err
	}
	for _, kv := range setup.Env {
		if strings.Contains(kv, "=") {
			setEnv(kv)
		}
	}
	args := []string{"-" + filepath.Base(shell)}
	if len(setup.Command) > 0 {
		path = setup.Command[0]
		args = append([]string(nil), setup.Command...)
	}
	p, err := startUnixPTY(path, args, dir, env, cols, rows)
	if err != nil {
		if setup.Cleanup != nil {
			setup.Cleanup()
		}
		return nil, err
	}
	p.cleanup = setup.Cleanup
	return p, nil
}

func startUnixPTY(path string, args []string, dir string, env []string, cols, rows int) (*unixPTY, error) {
	wakeR, wakeW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	master, slaveName, err := openMaster()
	if err != nil {
		wakeR.Close()
		wakeW.Close()
		return nil, err
	}
	slave, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		wakeR.Close()
		wakeW.Close()
		return nil, fmt.Errorf("pty: open %s: %w", slaveName, err)
	}
	defer slave.Close()
	if err := setPTYSize(master, cols, rows, cols*8, rows*16); err != nil {
		master.Close()
		wakeR.Close()
		wakeW.Close()
		return nil, err
	}
	cmd := &exec.Cmd{Path: path, Args: args, Dir: dir, Env: env, Stdin: slave, Stdout: slave, Stderr: slave}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		master.Close()
		wakeR.Close()
		wakeW.Close()
		return nil, err
	}
	p := &unixPTY{master: master, cmd: cmd, wakeR: wakeR, wakeW: wakeW, exited: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		if e, ok := err.(*exec.ExitError); ok {
			if ws, ok := e.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				p.code = 128 + int(ws.Signal())
				p.waitErr = nil
				close(p.exited)
				return
			}
			p.code = e.ExitCode()
			close(p.exited)
			return
		}
		p.waitErr = err
		close(p.exited)
	}()
	return p, nil
}

func (p *unixPTY) Read(b []byte) (int, error) {
	for {
		n, err := p.master.Read(b)
		if n > 0 {
			return n, nil
		}
		if err == nil {
			return 0, nil
		}
		if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EINTR) {
			if werr := p.waitReadable(); werr == errClosed {
				return 0, io.EOF
			} else if werr != nil {
				return 0, werr
			}
			continue
		}
		if errors.Is(err, syscall.EIO) || errors.Is(err, os.ErrClosed) {
			err = io.EOF
		}
		return 0, err
	}
}

func (p *unixPTY) Write(b []byte) (int, error) {
	n, err := p.master.Write(b)
	if errors.Is(err, os.ErrClosed) {
		err = io.ErrClosedPipe
	}
	return n, err
}

func (p *unixPTY) Resize(cols, rows, cellW, cellH int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return setPTYSize(p.master, cols, rows, cols*max(cellW, 0), rows*max(cellH, 0))
}

func (p *unixPTY) Wait() (int, error) {
	<-p.exited
	return p.code, p.waitErr
}

func (p *unixPTY) Close() error {
	// First end a wait for output, which keeps the master open meanwhile.
	p.wakeW.Close()
	err := p.master.Close()
	p.wakeR.Close()
	if p.cleanup != nil {
		p.cleanup()
		p.cleanup = nil
	}
	return err
}

var errClosed = errors.New("pty: closed while waiting")

func (p *unixPTY) waitReadable() error {
	mc, err := p.master.SyscallConn()
	if err != nil {
		return errClosed
	}
	wc, err := p.wakeR.SyscallConn()
	if err != nil {
		return errClosed
	}
	woken := true
	var werr error
	if err := mc.Read(func(m uintptr) bool {
		wc.Control(func(w uintptr) { woken, werr = waitPTY(int(m), int(w)) })
		return true
	}); err != nil || woken {
		return errClosed
	}
	return werr
}

func setPTYSize(f *os.File, cols, rows, width, height int) error {
	ws := struct{ row, col, xpixel, ypixel uint16 }{
		clampU16(rows), clampU16(cols), clampU16(width), clampU16(height),
	}
	return ptyIoctl(f, syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
}

func clampU16(v int) uint16 { return uint16(max(0, min(v, 0xFFFF))) }

func ptyIoctl(f *os.File, req uintptr, arg unsafe.Pointer) error {
	c, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var errno syscall.Errno
	err = c.Control(func(fd uintptr) {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	})
	if err != nil {
		return err
	}
	if errno != 0 {
		return errno
	}
	return nil
}
