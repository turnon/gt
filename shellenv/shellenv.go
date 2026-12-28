// Package shellenv runs a workspace's shell setup commands and reports the
// environment the shell is left with.
package shellenv

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

const marker = "__GT97_SHELL_ENV__:"

// Run executes command in dir with the user's shell and returns the
// environment the shell has after it runs, as KEY=value entries. An empty
// command does nothing and returns a nil environment, so the child inherits
// the process's own. A failing command is reported as an error.
func Run(dir string, command string) ([]string, error) {
	if strings.TrimSpace(command) == "" {
		return nil, nil
	}
	return run(dir, command)
}

// Environment is the environment the user's shell has after its startup
// files are read, without running any workspace setup commands. It lets a
// program find tools, such as jdtls, that the shell's startup files add to
// PATH even when the workspace configures no setup commands of its own.
func Environment(dir string) ([]string, error) {
	shell := DefaultShell()
	noop := ":"
	if strings.EqualFold(filepath.Base(shell), "fish") {
		noop = "true"
	}
	return run(dir, noop)
}

func run(dir, command string) ([]string, error) {
	shell := DefaultShell()
	script := buildScript(shell, command)

	cmd := exec.Command(shell, "-c", script)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	out := stdout.Bytes()
	at := bytes.LastIndex(out, []byte("\x00"+marker))
	if at < 0 {
		if runErr != nil {
			return nil, fmt.Errorf("shell command: %w%s", runErr, stderrSuffix(stderr.String()))
		}
		return nil, errors.New("shell command did not finish" + stderrSuffix(stderr.String()))
	}
	rest := out[at+1+len(marker):]
	nul := bytes.IndexByte(rest, 0)
	if nul < 0 {
		return nil, errors.New("shell command produced no environment")
	}
	index, status, ok := strings.Cut(string(rest[:nul]), ":")
	if !ok {
		return nil, errors.New("shell command produced no status")
	}
	if status != "0" {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = "exit status " + status
		}
		if index == "" || index == "0" {
			return nil, fmt.Errorf("shell command failed: %s", msg)
		}
		return nil, fmt.Errorf("shell command %s failed: %s", index, msg)
	}
	var env []string
	for _, entry := range bytes.Split(rest[nul+1:], []byte{0}) {
		if len(entry) > 0 {
			env = append(env, string(entry))
		}
	}
	return env, nil
}

// buildScript writes the shell script that runs commands in order and then
// prints the marker and environment Run parses. Fish has its own syntax;
// the POSIX shells share one script.
func buildScript(shell string, command string) string {
	base := strings.ToLower(filepath.Base(shell))
	if base == "fish" {
		return fishScript(command)
	}
	return posixScript(base, command)
}

func posixScript(shell string, command string) string {
	var script strings.Builder
	script.WriteString(posixInit(shell))
	script.WriteString(command)
	script.WriteString("\n__gt97_status=$?\n")
	script.WriteString("printf '\\0" + marker + "1:%s\\0' \"$__gt97_status\"\n")
	script.WriteString("env -0")
	return script.String()
}

// posixInit sources the user's shell startup file, so functions and aliases
// defined there, such as gvm or nvm, are available to the setup commands.
func posixInit(shell string) string {
	switch shell {
	case "zsh":
		return `if [ -r "${ZDOTDIR:-$HOME}/.zprofile" ]; then . "${ZDOTDIR:-$HOME}/.zprofile"; fi` + "\n" +
			`if [ -r "${ZDOTDIR:-$HOME}/.zshrc" ]; then . "${ZDOTDIR:-$HOME}/.zshrc"; fi` + "\n"
	case "bash":
		return `if [ -r "$HOME/.bashrc" ]; then . "$HOME/.bashrc"; elif [ -r "$HOME/.bash_profile" ]; then . "$HOME/.bash_profile"; elif [ -r "$HOME/.profile" ]; then . "$HOME/.profile"; fi` + "\n"
	case "sh", "dash", "ash", "ksh", "mksh":
		return `if [ -r "$HOME/.profile" ]; then . "$HOME/.profile"; fi` + "\n"
	}
	return ""
}

// fishScript is the fish version of posixScript.
func fishScript(command string) string {
	var script strings.Builder
	script.WriteString(`if set -q XDG_CONFIG_HOME; and test -r "$XDG_CONFIG_HOME/fish/config.fish"` + "\n")
	script.WriteString(`  source "$XDG_CONFIG_HOME/fish/config.fish"` + "\n")
	script.WriteString(`else if test -r "$HOME/.config/fish/config.fish"` + "\n")
	script.WriteString(`  source "$HOME/.config/fish/config.fish"` + "\n")
	script.WriteString("end\n")
	script.WriteString(command)
	script.WriteString("\nset __gt97_status $status\n")
	script.WriteString("printf '\\0" + marker + "1:%s\\0' $__gt97_status\n")
	script.WriteString("env -0")
	return script.String()
}

func stderrSuffix(s string) string {
	if s = strings.TrimSpace(s); s != "" {
		return ": " + s
	}
	return ""
}
