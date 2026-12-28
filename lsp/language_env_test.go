package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServerEnvPicksNewestJava(t *testing.T) {
	home := t.TempDir()
	sdk := filepath.Join(home, ".sdkman")
	for name, version := range map[string]string{"17.0.1": "17.0.1", "25.0.2": "25.0.2", "21.0.3": "21.0.3"} {
		bin := filepath.Join(sdk, "candidates", "java", name, "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		script := "#!/bin/sh\necho 'openjdk version \"" + version + "\" 2025-01-01 LTS' >&2\n"
		if err := os.WriteFile(filepath.Join(bin, "java"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	current := filepath.Join(sdk, "candidates", "java", "17.0.1")
	env := []string{"HOME=" + home, "SDKMAN_DIR=" + sdk, "PATH=/nonexistent", "JAVA_HOME=" + current}
	got := ServerEnv("java", env)
	want := filepath.Join(sdk, "candidates", "java", "25.0.2")
	if resolved, err := filepath.EvalSymlinks(want); err == nil {
		want = resolved
	}
	if v := envValue(got, "JAVA_HOME"); v != want {
		t.Fatalf("JAVA_HOME = %q, want %q", v, want)
	}
	if got := ServerEnv("python", env); envValue(got, "JAVA_HOME") != current {
		t.Fatalf("python env changed JAVA_HOME: %v", got)
	}
}

func TestServerCommandEnvUsesEnvironment(t *testing.T) {
	dir := t.TempDir()
	gopls := filepath.Join(dir, "gopls")
	if err := os.WriteFile(gopls, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ty := filepath.Join(dir, "my-ty")
	if err := os.WriteFile(ty, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	jdtls := filepath.Join(dir, "my-jdtls")
	if err := os.WriteFile(jdtls, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + dir, "GT_TY=" + ty, "GT_JDTLS=" + jdtls}
	cmd, args, ok := ServerCommandEnv("go", env)
	if !ok || cmd != gopls {
		t.Fatalf("go server = %q, %v, %v; want %q", cmd, args, ok, gopls)
	}
	cmd, args, ok = ServerCommandEnv("python", env)
	if !ok || cmd != ty || len(args) != 1 || args[0] != "server" {
		t.Fatalf("python server = %q, %v, %v; want %q server", cmd, args, ok, ty)
	}
	cmd, args, ok = ServerCommandEnvForRoot("java", dir, env)
	if !ok || cmd != jdtls {
		t.Fatalf("java server = %q, %v, %v; want %q", cmd, args, ok, jdtls)
	}
	if len(args) != 4 || args[0] != "-data" || args[2] != "-configuration" ||
		!filepath.IsAbs(args[1]) || !filepath.IsAbs(args[3]) {
		t.Fatalf("java server args = %v, want absolute -data and -configuration", args)
	}
	_, otherArgs, ok := ServerCommandEnvForRoot("java", filepath.Join(dir, "other"), env)
	if !ok || otherArgs[1] == args[1] {
		t.Fatalf("java data directory is shared between projects: %v and %v", args, otherArgs)
	}
}
