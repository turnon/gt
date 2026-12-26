package lsp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// SupportsLanguage reports whether a language has a language server gt knows
// how to start.
func SupportsLanguage(language string) bool {
	switch language {
	case "go", "python":
		return true
	}
	return false
}

// ServerCommand is the server of a language, when it is on PATH. GT_GOPLS
// names the gopls to run, and GT_TY the ty.
func ServerCommand(language string) (string, []string, bool) {
	return ServerCommandEnv(language, nil)
}

// ServerCommandEnv is ServerCommand with an explicit environment, such as
// one a workspace's shell setup commands leave behind. Its PATH and GT_GOPLS
// / GT_TY decide where the server is found.
func ServerCommandEnv(language string, env []string) (string, []string, bool) {
	var command, envKey string
	var args []string
	switch language {
	case "go":
		command, envKey = "gopls", "GT_GOPLS"
	case "python":
		command, envKey, args = "ty", "GT_TY", []string{"server"}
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
	}
	return "No language server for these files."
}

// ProjectRoot is the root a server serves for a file: the nearest Go module
// or Python project at its folder or any ancestor, else its workspace folder.
// The marker search is not limited to the workspace, so a file opened from a
// subfolder still finds the project above it and shares that server.
func ProjectRoot(path, workspace, language string) string {
	marker := ""
	switch language {
	case "go":
		marker = GoModuleRoot(path, workspace)
	case "python":
		marker = PythonProjectRoot(path, workspace)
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

// GoModuleRoot is the nearest folder at or above path's folder with a go.mod.
func GoModuleRoot(path, workspace string) string {
	return markerRoot(path, []string{"go.mod"})
}

// markerRoot is the nearest folder at or above path's folder with one of
// markers, or empty when there is none.
func markerRoot(path string, markers []string) string {
	dir := filepath.Dir(path)
	for {
		for _, marker := range markers {
			if info, err := os.Stat(filepath.Join(dir, marker)); err == nil && !info.IsDir() {
				return dir
			}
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
	if URIToPath(loc.URI) != path {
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
