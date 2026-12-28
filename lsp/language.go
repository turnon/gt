package lsp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// SupportsLanguage reports whether a language has a language server gt knows
// how to start.
func SupportsLanguage(language string) bool {
	switch language {
	case "go", "python", "java":
		return true
	}
	return false
}

// ServerCommand is the server of a language, when it is on PATH. GT_GOPLS
// names the gopls to run, GT_TY the ty, and GT_JDTLS the jdtls.
func ServerCommand(language string) (string, []string, bool) {
	return ServerCommandEnv(language, nil)
}

// ServerCommandEnv is ServerCommand with an explicit environment, such as
// one a workspace's shell setup commands leave behind. Its PATH and GT_GOPLS
// / GT_TY / GT_JDTLS decide where the server is found.
func ServerCommandEnv(language string, env []string) (string, []string, bool) {
	return ServerCommandEnvForRoot(language, "", env)
}

// ServerCommandEnvForRoot is ServerCommandEnv with the project root the
// server serves, which servers that keep workspace state, as jdtls does,
// use to pick their data directory.
func ServerCommandEnvForRoot(language, root string, env []string) (string, []string, bool) {
	var command, envKey string
	var args []string
	switch language {
	case "go":
		command, envKey = "gopls", "GT_GOPLS"
	case "python":
		command, envKey, args = "ty", "GT_TY", []string{"server"}
	case "java":
		command, envKey = "jdtls", "GT_JDTLS"
		data, config := jdtlsDirs(root)
		args = []string{"-data", data, "-configuration", config}
	default:
		return "", nil, false
	}
	if env == nil {
		if v := os.Getenv(envKey); v != "" {
			command = v
		}
		if _, err := exec.LookPath(command); err != nil {
			return "", nil, false
		}
		return command, args, true
	}
	if v := envValue(env, envKey); v != "" {
		command = v
	}
	resolved, ok := lookPathInEnv(command, env)
	if !ok {
		return "", nil, false
	}
	return resolved, args, true
}

// jdtlsDirs are the workspace data and configuration directories of jdtls
// for root, unique per project and kept in the user's cache directory.
func jdtlsDirs(root string) (data, config string) {
	if root == "" {
		if wd, err := os.Getwd(); err == nil {
			root = wd
		}
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	sum := sha256.Sum256([]byte(root))
	cache, err := os.UserCacheDir()
	if err != nil || cache == "" {
		cache = os.TempDir()
	}
	dir := filepath.Join(cache, "gt", "jdtls", hex.EncodeToString(sum[:8]))
	return filepath.Join(dir, "data"), filepath.Join(dir, "configuration")
}

// ServerEnv returns the environment a language server should start with.
// For Java it points JAVA_HOME at the newest installed JDK, since jdtls
// needs a recent runtime even when the shell's default Java is older.
func ServerEnv(language string, env []string) []string {
	if language != "java" {
		return env
	}
	home := newestJavaHome(env)
	if home == "" {
		return env
	}
	return setEnvValue(env, "JAVA_HOME", home)
}

func setEnvValue(env []string, key, value string) []string {
	if env == nil {
		return []string{key + "=" + value}
	}
	out := make([]string, 0, len(env)+1)
	prefix := key + "="
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return append(out, prefix+value)
}

func envOrOS(env []string, key string) string {
	if env != nil {
		if v := envValue(env, key); v != "" {
			return v
		}
	}
	return os.Getenv(key)
}

// newestJavaHome picks the installed JDK with the highest major version
// among JAVA_HOME, java on PATH, SDKMAN, jenv, asdf, mise and the usual
// system JDK directories.
func newestJavaHome(env []string) string {
	seen := map[string]bool{}
	var homes []string
	add := func(home string) {
		if home == "" {
			return
		}
		if abs, err := filepath.Abs(home); err == nil {
			home = abs
		}
		if resolved, err := filepath.EvalSymlinks(home); err == nil {
			home = resolved
		}
		if !executable(filepath.Join(home, "bin", "java")) || seen[home] {
			return
		}
		seen[home] = true
		homes = append(homes, home)
	}
	add(envOrOS(env, "JAVA_HOME"))
	path := envOrOS(env, "PATH")
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		java := filepath.Join(dir, "java")
		if !executable(java) {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(java); err == nil {
			add(filepath.Dir(filepath.Dir(resolved)))
		}
	}
	home := envOrOS(env, "HOME")
	sdkman := envOrOS(env, "SDKMAN_DIR")
	if sdkman == "" && home != "" {
		sdkman = filepath.Join(home, ".sdkman")
	}
	globDirs := []string{filepath.Join(sdkman, "candidates", "java", "*")}
	if home != "" {
		globDirs = append(globDirs,
			filepath.Join(home, ".jenv", "versions", "*"),
			filepath.Join(home, ".asdf", "installs", "java", "*"),
			filepath.Join(home, ".local", "share", "mise", "installs", "java", "*"),
		)
	}
	globDirs = append(globDirs,
		"/Library/Java/JavaVirtualMachines/*/Contents/Home",
		"/usr/lib/jvm/*",
	)
	for _, pattern := range globDirs {
		matches, _ := filepath.Glob(pattern)
		for _, match := range matches {
			add(match)
		}
	}

	best, bestMajor := "", 0
	for _, home := range homes {
		major := javaMajor(home)
		if major > bestMajor {
			best, bestMajor = home, major
		}
	}
	return best
}

func javaMajor(home string) int {
	java := filepath.Join(home, "bin", "java")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, java, "-version").CombinedOutput()
	if err != nil {
		return 0
	}
	const prefix = `version "`
	at := strings.Index(string(out), prefix)
	if at < 0 {
		return 0
	}
	version := string(out)[at+len(prefix):]
	if end := strings.IndexByte(version, '"'); end >= 0 {
		version = version[:end]
	}
	if strings.HasPrefix(version, "1.") {
		version = version[2:]
	}
	if end := strings.IndexAny(version, ".-_+"); end >= 0 {
		version = version[:end]
	}
	major, err := strconv.Atoi(version)
	if err != nil {
		return 0
	}
	return major
}

func envValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], key+"="); ok {
			return v
		}
	}
	return ""
}

func lookPathInEnv(command string, env []string) (string, bool) {
	if command == "" {
		return "", false
	}
	if strings.ContainsRune(command, '/') || strings.ContainsRune(command, os.PathSeparator) {
		if executable(command) {
			return command, true
		}
		return "", false
	}
	path := envValue(env, "PATH")
	if path == "" {
		return "", false
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, command)
		if executable(p) {
			return p, true
		}
	}
	return "", false
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}

// WatchedLanguage is the language a file change on disk matters to, when
// it is a source file or a project marker of a language gt has a server
// for.
func WatchedLanguage(path string) (string, bool) {
	if language, ok := LanguageIDForPath(path); ok && SupportsLanguage(language) {
		return language, true
	}
	switch strings.ToLower(filepath.Base(path)) {
	case "go.mod", "go.sum", "go.work", "go.work.sum":
		return "go", true
	case "pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "ty.toml":
		return "python", true
	case "pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts", "gradle.properties", ".classpath", ".project":
		return "java", true
	}
	return "", false
}

// ServerHint says what to install when a language has no server.
func ServerHint(language string) string {
	switch language {
	case "go":
		return "No language server for Go files: install gopls or set GT_GOPLS."
	case "python":
		return "No language server for Python files: install ty or set GT_TY."
	case "java":
		return "No language server for Java files: install jdtls or set GT_JDTLS."
	}
	return "No language server for these files."
}

// ProjectRoot is the root a server serves for a file: the nearest Go module,
// Python project or Java project at its folder or any ancestor, else its
// workspace folder. The marker search is not limited to the workspace, so a
// file opened from a subfolder still finds the project above it and shares
// that server.
func ProjectRoot(path, workspace, language string) string {
	marker := ""
	switch language {
	case "go":
		marker = GoModuleRoot(path, workspace)
	case "python":
		marker = PythonProjectRoot(path, workspace)
	case "java":
		marker = JavaProjectRoot(path, workspace)
	}
	if marker != "" {
		return filepath.Clean(marker)
	}
	root := workspace
	if root == "" {
		root = filepath.Dir(path)
	}
	return filepath.Clean(root)
}

// PythonProjectRoot is the nearest folder at or above path's folder with a
// Python project file: the root ty checks the project from.
func PythonProjectRoot(path, workspace string) string {
	return markerRoot(path, []string{"pyproject.toml", "setup.py", "setup.cfg"})
}

// javaMarkers are the build files that mark a Java project root.
var javaMarkers = []string{
	"pom.xml",
	"build.gradle", "build.gradle.kts",
	"settings.gradle", "settings.gradle.kts",
	"gradle.properties",
	".classpath", ".project",
}

// JavaProjectRoot is the outermost folder at or above path's folder with a
// Java project file, walking up through contiguous project folders so a
// multi-module Maven or Gradle build shares its root server.
func JavaProjectRoot(path, workspace string) string {
	root := markerRoot(path, javaMarkers)
	if root == "" {
		return ""
	}
	for {
		parent := filepath.Dir(root)
		if parent == root || markerRootAt(parent, javaMarkers) == "" {
			return root
		}
		root = parent
	}
}

// markerRootAt is dir when one of markers is a file in it, else empty.
func markerRootAt(dir string, markers []string) string {
	for _, marker := range markers {
		if info, err := os.Stat(filepath.Join(dir, marker)); err == nil && !info.IsDir() {
			return dir
		}
	}
	return ""
}

// GoModuleRoot is the nearest folder at or above path's folder with a go.mod.
func GoModuleRoot(path, workspace string) string {
	return markerRoot(path, []string{"go.mod"})
}

// markerRoot is the nearest folder at or above path's folder with one of
// markers, or empty when there is none.
func markerRoot(path string, markers []string) string {
	dir := filepath.Dir(path)
	for {
		if markerRootAt(dir, markers) != "" {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// DefinitionIsSelf reports whether a definition location is the symbol at
// offset itself, so that going to it would not move.
func DefinitionIsSelf(c *Client, path string, loc Location, offset int) bool {
	if canonicalPath(URIToPath(loc.URI)) != canonicalPath(path) {
		return false
	}
	start, ok := c.Offset(path, loc.Range.Start)
	if !ok {
		return false
	}
	end, ok := c.Offset(path, loc.Range.End)
	if !ok {
		return false
	}
	return start <= offset && offset <= end
}
