package shellenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRunExecutesScriptAndExportsEnvironment(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	command := `echo first > marker; export GT97_SHELL_TEST="hello world"
echo second >> marker`
	env, err := Run(dir, command)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "marker"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "first\nsecond\n" {
		t.Fatalf("marker = %q", data)
	}
	if !slices.Contains(env, `GT97_SHELL_TEST=hello world`) {
		t.Fatalf("GT97_SHELL_TEST missing from %d entries", len(env))
	}
}

func TestRunEmptyCommandDoesNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, command := range []string{"", "  \n\t"} {
		env, err := Run(t.TempDir(), command)
		if err != nil || env != nil {
			t.Fatalf("Run(%q) = %v, %v", command, env, err)
		}
	}
}

func TestEnvironmentReadsShellStartupExports(t *testing.T) {
	shell := os.Getenv("SHELL")
	name := ""
	switch filepath.Base(shell) {
	case "zsh":
		name = ".zshrc"
	case "bash":
		name = ".bashrc"
	case "sh", "dash", "ash", "ksh", "mksh":
		name = ".profile"
	default:
		if runtime.GOOS == "darwin" {
			shell = "/bin/zsh"
			name = ".zshrc"
		} else {
			t.Skip("no zsh, bash, or POSIX shell to test shell startup environment")
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", shell)
	t.Setenv("ZDOTDIR", home)
	rc := "export GT97_SHELL_ENV_TEST=from-rc\nexport PATH=\"$HOME/from-rc-bin:$PATH\"\n"
	if err := os.WriteFile(filepath.Join(home, name), []byte(rc), 0o644); err != nil {
		t.Fatal(err)
	}
	if env, err := Run(t.TempDir(), ""); err != nil || env != nil {
		t.Fatalf("Run with empty command = %v, %v; want nil, nil", env, err)
	}
	env, err := Environment(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, "GT97_SHELL_ENV_TEST=from-rc") {
		t.Fatalf("Environment missing rc export")
	}
	path := ""
	for _, entry := range env {
		if v, ok := strings.CutPrefix(entry, "PATH="); ok {
			path = v
		}
	}
	if !strings.Contains(path, filepath.Join(home, "from-rc-bin")) {
		t.Fatalf("Environment PATH = %q, want rc addition", path)
	}
}

func TestRunReportsFailedCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, err := Run(t.TempDir(), `echo boom >&2; false`)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Run(failing) err = %v", err)
	}
}

func TestRunSupportsArbitraryShellCommands(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	source := filepath.Join(dir, "source.txt")
	if err := os.WriteFile(source, []byte("downloaded\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`mkdir -p nested/inside`,
		`export ABC=42`,
		`echo "abc=$ABC" > nested/inside/env.txt`,
	}
	if _, err := exec.LookPath("curl"); err == nil {
		lines = append(lines, `curl -fsS -o nested/inside/fetched.txt "file://`+source+`"`)
	}
	env, err := Run(dir, strings.Join(lines, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "nested", "inside", "env.txt")); err != nil || string(data) != "abc=42\n" {
		t.Fatalf("mkdir/export command result = %q, %v", data, err)
	}
	if _, err := exec.LookPath("curl"); err == nil {
		data, err := os.ReadFile(filepath.Join(dir, "nested", "inside", "fetched.txt"))
		if err != nil || string(data) != "downloaded\n" {
			t.Fatalf("curl command result = %q, %v", data, err)
		}
	}
	if !slices.Contains(env, "ABC=42") {
		t.Fatalf("exported ABC=42 missing from environment")
	}
}

func TestRunLoadsShellStartupFunctions(t *testing.T) {
	shell := os.Getenv("SHELL")
	name := ""
	switch filepath.Base(shell) {
	case "zsh":
		name = ".zshrc"
	case "bash":
		name = ".bashrc"
	default:
		if runtime.GOOS == "darwin" {
			shell = "/bin/zsh"
			name = ".zshrc"
		} else {
			t.Skip("no zsh or bash to test shell startup functions")
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", shell)
	if err := os.WriteFile(filepath.Join(home, name), []byte("gt97_setup() { export GT97_FROM_RC=yes; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env, err := Run(t.TempDir(), "gt97_setup")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, "GT97_FROM_RC=yes") {
		t.Fatalf("GT97_FROM_RC missing from environment")
	}
}

func TestRunLoadsPOSIXProfile(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte("gt97_profile_setup() { export GT97_FROM_PROFILE=yes; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env, err := Run(t.TempDir(), "gt97_profile_setup")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, "GT97_FROM_PROFILE=yes") {
		t.Fatalf("GT97_FROM_PROFILE missing from environment")
	}
}

func TestFishScriptBuildsValidStructure(t *testing.T) {
	got := buildScript("/opt/homebrew/bin/fish", "echo one\necho two")
	for _, want := range []string{"source", "echo one", "echo two", "set __gt97_status $status", "env -0"} {
		if !strings.Contains(got, want) {
			t.Errorf("fish script missing %q:\n%s", want, got)
		}
	}
}

func TestSetupTerminalRunsCommandsAfterShellRC(t *testing.T) {
	if _, err := os.Stat("/bin/zsh"); err != nil {
		t.Skip("no /bin/zsh")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	rc := "export GT97_TERM_TEST=default\n"
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte(rc), 0o644); err != nil {
		t.Fatal(err)
	}
	command := "export GT97_TERM_TEST=from-workspace\necho ran >> " + marker
	setup, err := SetupTerminal("/bin/zsh", command)
	if err != nil {
		t.Fatal(err)
	}
	defer setup.Cleanup()
	if len(setup.Env) != 1 || !strings.HasPrefix(setup.Env[0], "ZDOTDIR=") {
		t.Fatalf("zsh setup env = %v", setup.Env)
	}
	cmd := exec.Command("/bin/zsh", "-i", "-c", `printf '%s\n%s\n' "$GT97_TERM_TEST" "${ZDOTDIR-unset}"`)
	cmd.Env = append(os.Environ(), setup.Env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("zsh: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "from-workspace") || !strings.Contains(string(out), "unset") {
		t.Fatalf("commands did not run after rc or ZDOTDIR was not restored: %s", out)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "ran\n" {
		t.Fatalf("marker = %q, %v", data, err)
	}
	zdot := strings.TrimPrefix(setup.Env[0], "ZDOTDIR=")
	setup.Cleanup()
	if _, err := os.Stat(zdot); !os.IsNotExist(err) {
		t.Fatalf("cleanup left %s: %v", zdot, err)
	}
}
