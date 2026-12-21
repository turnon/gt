package lsp

import (
	"os"
	"os/exec"
	"path/filepath"
)

// ServerCommand is the server of a language, when it is on PATH. GT_GOPLS
// names the gopls to run, and GT_TY the ty.
func ServerCommand(language string) (string, []string, bool) {
	var command, env string
	var args []string
	switch language {
	case "go":
		command, env = "gopls", "GT_GOPLS"
	case "python":
		command, env, args = "ty", "GT_TY", []string{"server"}
	default:
		return "", nil, false
	}
	if v := os.Getenv(env); v != "" {
		command = v
	}
	if _, err := exec.LookPath(command); err != nil {
		return "", nil, false
	}
	return command, args, true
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
