package shellenv

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// TerminalSetup is what a terminal needs to run a workspace's shell commands
// during shell startup, after the user's own startup files: extra environment
// entries, an optional command override, and how to clean up the temporary
// startup files.
type TerminalSetup struct {
	Env     []string
	Command []string
	Cleanup func()
}

// DefaultShell is the user's shell, or the platform's default when SHELL is
// unset.
func DefaultShell() string {
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	if runtime.GOOS == "darwin" {
		return "/bin/zsh"
	}
	return "/bin/sh"
}

// SetupTerminal makes a terminal shell run command once after its startup
// files finish, before the interactive prompt. An empty command needs no
// setup.
func SetupTerminal(shell, command string) (TerminalSetup, error) {
	if strings.TrimSpace(command) == "" {
		return TerminalSetup{}, nil
	}
	if shell == "" {
		shell = DefaultShell()
	}
	switch strings.ToLower(filepath.Base(shell)) {
	case "zsh":
		return setupZsh(shell, command)
	case "bash":
		return setupBash(shell, command)
	case "fish":
		return setupFish(shell, command)
	case "sh", "dash", "ash", "ksh", "mksh":
		return setupPOSIXShell(command)
	}
	return TerminalSetup{}, nil
}

func terminalCommands(command string) string {
	return command + "\n"
}

func setupZsh(shell string, commands string) (TerminalSetup, error) {
	dir, err := os.MkdirTemp("", "gt97-zsh-")
	if err != nil {
		return TerminalSetup{}, err
	}
	cleanup := removeDirOnce(dir)
	orig, hadOrig := os.LookupEnv("ZDOTDIR")
	if orig == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			cleanup()
			return TerminalSetup{}, err
		}
		orig = home
	}
	quoteOrig := shellQuote(orig)
	source := func(name string) string {
		return fmt.Sprintf("__gt97_zdotdir=$ZDOTDIR\nZDOTDIR=%s\nif [ -r \"$ZDOTDIR/%s\" ]; then . \"$ZDOTDIR/%s\"; fi\nZDOTDIR=$__gt97_zdotdir\nunset __gt97_zdotdir\n",
			quoteOrig, name, name)
	}
	var restore string
	if hadOrig && orig != "" {
		restore = "export ZDOTDIR=" + shellQuote(orig) + "\n"
	} else {
		restore = "unset ZDOTDIR\n"
	}
	files := map[string]string{
		".zshenv":   source(".zshenv"),
		".zprofile": source(".zprofile"),
		".zshrc":    source(".zshrc") + terminalCommands(commands) + restore,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			cleanup()
			return TerminalSetup{}, err
		}
	}
	return TerminalSetup{Env: []string{"ZDOTDIR=" + dir}, Cleanup: cleanup}, nil
}

func setupBash(shell string, commands string) (TerminalSetup, error) {
	dir, err := os.MkdirTemp("", "gt97-bash-")
	if err != nil {
		return TerminalSetup{}, err
	}
	cleanup := removeDirOnce(dir)
	rc := filepath.Join(dir, "rc.bash")
	body := `if [ -r "$HOME/.bashrc" ]; then . "$HOME/.bashrc"; elif [ -r "$HOME/.bash_profile" ]; then . "$HOME/.bash_profile"; elif [ -r "$HOME/.bash_login" ]; then . "$HOME/.bash_login"; elif [ -r "$HOME/.profile" ]; then . "$HOME/.profile"; fi` + "\n" + terminalCommands(commands)
	if err := os.WriteFile(rc, []byte(body), 0o600); err != nil {
		cleanup()
		return TerminalSetup{}, err
	}
	return TerminalSetup{
		Command: []string{shell, "--rcfile", rc, "-i"},
		Cleanup: cleanup,
	}, nil
}

func setupFish(shell string, commands string) (TerminalSetup, error) {
	dir, err := os.MkdirTemp("", "gt97-fish-")
	if err != nil {
		return TerminalSetup{}, err
	}
	cleanup := removeDirOnce(dir)
	init := filepath.Join(dir, "init.fish")
	if err := os.WriteFile(init, []byte(terminalCommands(commands)), 0o600); err != nil {
		cleanup()
		return TerminalSetup{}, err
	}
	return TerminalSetup{
		Command: []string{shell, "--init-command", "source " + fishQuote(init)},
		Cleanup: cleanup,
	}, nil
}

func setupPOSIXShell(commands string) (TerminalSetup, error) {
	dir, err := os.MkdirTemp("", "gt97-shell-")
	if err != nil {
		return TerminalSetup{}, err
	}
	cleanup := removeDirOnce(dir)
	orig, hadOrig := os.LookupEnv("ENV")
	restore := "unset ENV\n"
	if hadOrig && orig != "" {
		restore = "export ENV=" + shellQuote(orig) + "\n"
	}
	file := filepath.Join(dir, "env.sh")
	if err := os.WriteFile(file, []byte(terminalCommands(commands)+restore), 0o600); err != nil {
		cleanup()
		return TerminalSetup{}, err
	}
	return TerminalSetup{Env: []string{"ENV=" + file}, Cleanup: cleanup}, nil
}

func removeDirOnce(dir string) func() {
	var once sync.Once
	return func() {
		once.Do(func() { _ = os.RemoveAll(dir) })
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func fishQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return "'" + s + "'"
}
