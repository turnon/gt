package lsp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// ProjectRoot is the root a server serves for a file: its Go module or Python
// project, else its workspace folder.
func ProjectRoot(path, workspace, language string) string {
	root := workspace
	if root == "" {
		root = filepath.Dir(path)
	}
	switch language {
	case "go":
		if module := GoModuleRoot(path, root); module != "" {
			return module
		}
	case "python":
		if project := PythonProjectRoot(path, root); project != "" {
			return project
		}
	}
	return root
}

// PythonProjectRoot is the nearest folder above path with a Python project
// file, inside workspace: the root ty checks the project from.
func PythonProjectRoot(path, workspace string) string {
	return markerRoot(path, workspace, []string{"pyproject.toml", "setup.py", "setup.cfg"})
}

// GoModuleRoot is the nearest folder with a go.mod above path, inside
// workspace.
func GoModuleRoot(path, workspace string) string {
	return markerRoot(path, workspace, []string{"go.mod"})
}

// markerRoot is the nearest folder above path with one of markers, inside
// workspace, or empty when there is none.
func markerRoot(path, workspace string, markers []string) string {
	dir := filepath.Dir(path)
	if workspace != "" {
		if rel, err := filepath.Rel(workspace, dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return ""
		}
	}
	for {
		for _, marker := range markers {
			if info, err := os.Stat(filepath.Join(dir, marker)); err == nil && !info.IsDir() {
				return dir
			}
		}
		if workspace != "" && filepath.Clean(dir) == filepath.Clean(workspace) {
			return ""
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
