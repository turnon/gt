package main

import (
	"github.com/egoist/mygo"

	"github.com/turnon/editor/lib"
	"github.com/turnon/editor/lib/lsp"
	"github.com/turnon/gt/remote"
)

// remoteEditor adapts the remote client to the editor library's Remote
// interface: watches and language servers live on the server.
type remoteEditor struct{ c *remote.Client }

func (r remoteEditor) Watch(root string, onFile func([]mygo.FileEvent), onGit func(), onErr func(error)) error {
	return r.c.Watch(root, onFile, onGit, onErr)
}

func (r remoteEditor) StopWatch(root string) { r.c.StopWatch(root) }

func (r remoteEditor) PrepareLSPWithShell(path, workspace, shell string) (lib.LSPPrepareResult, error) {
	res, err := r.c.PrepareLSPWithShell(path, workspace, shell)
	return lib.LSPPrepareResult{
		OK: res.OK, Session: res.Session, Root: res.Root, Language: res.Language, Hint: res.Hint,
	}, err
}

func (r remoteEditor) LSPOpen(session, path, languageID, text string, revision uint64) error {
	return r.c.LSPOpen(session, path, languageID, text, revision)
}

func (r remoteEditor) LSPCloseDocument(session, path string) error {
	return r.c.LSPCloseDocument(session, path)
}

func (r remoteEditor) LSPSave(session, path, text string) error {
	return r.c.LSPSave(session, path, text)
}

func (r remoteEditor) LSPCompletion(session, path string, offset, prefixLen int) (lib.LSPCompletionResult, error) {
	res, err := r.c.LSPCompletion(session, path, offset, prefixLen)
	return lib.LSPCompletionResult{Items: res.Items, Start: res.Start}, err
}

func (r remoteEditor) LSPHover(session, path string, offset int) (lib.LSPHoverResult, error) {
	res, err := r.c.LSPHover(session, path, offset)
	return lib.LSPHoverResult{Text: res.Text, Start: res.Start, End: res.End}, err
}

func (r remoteEditor) LSPDefinition(session, path string, offset int) (lib.LSPDefinitionResult, error) {
	res, err := r.c.LSPDefinition(session, path, offset)
	return lib.LSPDefinitionResult{Locations: res.Locations, Encoding: res.Encoding, Self: res.Self}, err
}

func (r remoteEditor) LSPReferences(session, path string, offset int) (lib.LSPReferencesResult, error) {
	res, err := r.c.LSPReferences(session, path, offset)
	return lib.LSPReferencesResult{Locations: res.Locations, Encoding: res.Encoding}, err
}

func (r remoteEditor) LSPImplementations(session, path string, offset int) (lib.LSPImplementationsResult, error) {
	res, err := r.c.LSPImplementations(session, path, offset)
	return lib.LSPImplementationsResult{Locations: res.Locations, Encoding: res.Encoding, Supported: res.Supported}, err
}

func (r remoteEditor) LSPWatchedFiles(session string, changes []lib.LSPFileChange) error {
	converted := make([]remote.LSPFileChange, len(changes))
	for i, ch := range changes {
		converted[i] = remote.LSPFileChange{Path: ch.Path, Type: lsp.FileChangeType(ch.Type)}
	}
	return r.c.LSPWatchedFiles(session, converted)
}

func (r remoteEditor) LSPClose(session string) { r.c.LSPClose(session) }
