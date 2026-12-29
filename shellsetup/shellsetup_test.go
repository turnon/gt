package shellsetup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupTerminalEmptyCommandNeedsNoSetup(t *testing.T) {
	for _, command := range []string{"", "  \n\t"} {
		setup, err := SetupTerminal("/bin/zsh", command)
		if err != nil || setup.Cleanup != nil || len(setup.Env) != 0 || len(setup.Command) != 0 {
			t.Fatalf("SetupTerminal(%q) = %+v, %v", command, setup, err)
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
