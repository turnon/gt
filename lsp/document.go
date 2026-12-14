package lsp

import (
	"bytes"
	"encoding/json"
	"net/url"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

// Document is one text document a client has open with its server: the
// text it last sent, in the version the server knows, and the revision
// the caller gave that text, as its editor's buffer version, so that the
// diagnostics of a version can be shown where the text was then.
type Document struct {
	Path       string
	URI        string
	LanguageID string
	Version    int    // the protocol's version, from 1
	Revision   uint64 // the caller's version of the text

	mu         sync.RWMutex
	text       string
	lineStarts []int
	encoding   PositionEncoding
	history    []documentRevision
}

type documentRevision struct {
	version  int
	revision uint64
}

// maxRevisionHistory is how many versions a document remembers, to map
// the diagnostics of an old version to its revision.
const maxRevisionHistory = 128

func newDocument(path, uri, languageID, text string, revision uint64, enc PositionEncoding) *Document {
	d := &Document{
		Path:       path,
		URI:        uri,
		LanguageID: languageID,
		Version:    1,
		Revision:   revision,
		text:       text,
		lineStarts: lineStarts(text),
		encoding:   normalizeEncoding(enc),
	}
	d.rememberVersion()
	return d
}

// Text is the document's text, as last sent to the server.
func (d *Document) Text() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.text
}

// Position is the protocol position of a byte offset of the text.
func (d *Document) Position(offset int) Position {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return positionAt(d.text, d.lineStarts, offset, d.encoding)
}

// Offset is the byte offset of a protocol position, clamps included.
func (d *Document) Offset(pos Position) int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return offsetAt(d.text, d.lineStarts, pos, d.encoding)
}

// update replaces the text, and returns the range of the old text it
// replaced, for an incremental change, and whether it changed.
func (d *Document) update(text string, revision uint64) (start, end int, changed bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if text == d.text {
		if revision > d.Revision {
			d.Revision = revision
			d.rememberVersion()
		}
		return 0, 0, false
	}
	start, end = changedRange(d.text, text)
	d.text = text
	d.lineStarts = lineStarts(text)
	d.Version++
	d.Revision = revision
	d.rememberVersion()
	return start, end, true
}

// rememberVersion records the revision of the current version, keeping
// the most recent ones.
func (d *Document) rememberVersion() {
	d.history = append(d.history, documentRevision{version: d.Version, revision: d.Revision})
	if len(d.history) > maxRevisionHistory {
		copy(d.history, d.history[len(d.history)-maxRevisionHistory:])
		d.history = d.history[:maxRevisionHistory]
	}
}

// revisionFor is the caller's revision of a protocol version: the one
// it was given, the oldest kept, or the current one when the version is
// unknown or absent.
func (d *Document) revisionFor(version int) uint64 {
	if version <= 0 || len(d.history) == 0 {
		return d.Revision
	}
	for i := len(d.history) - 1; i >= 0; i-- {
		if d.history[i].version == version {
			return d.history[i].revision
		}
	}
	if version < d.history[0].version {
		return d.history[0].revision
	}
	return d.Revision
}

// PathToURI is the file URI of a path, absolute.
func PathToURI(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// URIToPath is the path of a file URI.
func URIToPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	if u.Scheme != "" && u.Scheme != "file" {
		return uri
	}
	p := u.Path
	if u.Host != "" && u.Host != "localhost" {
		p = "//" + u.Host + p
	}
	if runtime.GOOS == "windows" {
		p = strings.TrimPrefix(p, "/")
	}
	return filepath.FromSlash(p)
}

func normalizeEncoding(enc PositionEncoding) PositionEncoding {
	switch enc {
	case UTF8, UTF16, UTF32:
		return enc
	default:
		return UTF16
	}
}

// lineStarts are the byte offsets at which the lines of text start.
func lineStarts(text string) []int {
	starts := make([]int, 1, strings.Count(text, "\n")+1)
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// PositionAt is the protocol position of a byte offset of text.
func PositionAt(text string, enc PositionEncoding, offset int) Position {
	return positionAt(text, lineStarts(text), offset, normalizeEncoding(enc))
}

// OffsetAt is the byte offset of a protocol position of text.
func OffsetAt(text string, enc PositionEncoding, pos Position) int {
	return offsetAt(text, lineStarts(text), pos, normalizeEncoding(enc))
}

func positionAt(text string, starts []int, offset int, enc PositionEncoding) Position {
	if offset < 0 {
		offset = 0
	}
	if offset > len(text) {
		offset = len(text)
	}
	line := sort.Search(len(starts), func(i int) bool { return starts[i] > offset }) - 1
	if line < 0 {
		line = 0
	}
	start := starts[line]
	segment := text[start:offset]
	character := 0
	switch enc {
	case UTF8:
		character = len(segment)
	case UTF32:
		character = utf8.RuneCountInString(segment)
	default:
		for _, r := range segment {
			if r > 0xFFFF {
				character += 2
			} else {
				character++
			}
		}
	}
	return Position{Line: line, Character: character}
}

func offsetAt(text string, starts []int, pos Position, enc PositionEncoding) int {
	if pos.Line < 0 {
		return 0
	}
	if pos.Line >= len(starts) {
		return len(text)
	}
	start := starts[pos.Line]
	end := len(text)
	if pos.Line+1 < len(starts) {
		end = starts[pos.Line+1] - 1 // the \n
	}
	if start > end {
		return start
	}
	if pos.Character <= 0 {
		return start
	}
	switch enc {
	case UTF8:
		off := start + pos.Character
		if off > end {
			off = end
		}
		for off > start && off < len(text) && !utf8.RuneStart(text[off]) {
			off--
		}
		return off
	case UTF32:
		units := 0
		off := start
		for off < end {
			_, size := utf8.DecodeRuneInString(text[off:end])
			if units+1 > pos.Character {
				break
			}
			units++
			off += size
			if units == pos.Character {
				break
			}
		}
		return off
	default:
		units := 0
		off := start
		for off < end {
			r, size := utf8.DecodeRuneInString(text[off:end])
			width := 1
			if r > 0xFFFF {
				width = 2
			}
			if units+width > pos.Character {
				break
			}
			units += width
			off += size
			if units == pos.Character {
				break
			}
		}
		return off
	}
}

// changedRange is the range of old that new replaces: the bytes the two
// have in common at the start and the end, backed off to rune
// boundaries, so that an edit never splits a character.
func changedRange(old, new string) (start, end int) {
	start = 0
	for start < len(old) && start < len(new) && old[start] == new[start] {
		start++
	}
	for start > 0 {
		if start < len(old) && !utf8.RuneStart(old[start]) {
			start--
			continue
		}
		if start < len(new) && !utf8.RuneStart(new[start]) {
			start--
			continue
		}
		break
	}

	suffix := 0
	for suffix < len(old)-start && suffix < len(new)-start &&
		old[len(old)-1-suffix] == new[len(new)-1-suffix] {
		suffix++
	}
	for suffix > 0 {
		oi, ni := len(old)-suffix, len(new)-suffix
		if !utf8.RuneStart(old[oi]) || !utf8.RuneStart(new[ni]) {
			suffix--
			continue
		}
		break
	}
	end = len(old) - suffix
	if end < start {
		end = start
	}
	return start, end
}

// decodeCompletionResult reads a completion result, either a list or an
// array of items.
func decodeCompletionResult(raw json.RawMessage) ([]CompletionItem, error) {
	raw = trimJSON(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if raw[0] == '[' {
		var items []CompletionItem
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		return items, nil
	}
	var list CompletionList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list.Items, nil
}

// decodeLocations reads a definition or references result: a Location, an
// array of Locations, or LocationLinks.
func decodeLocations(raw json.RawMessage) ([]Location, error) {
	raw = trimJSON(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if raw[0] == '[' {
		var links []LocationLink
		if err := json.Unmarshal(raw, &links); err == nil {
			out := make([]Location, 0, len(links))
			for _, l := range links {
				if l.TargetURI != "" {
					r := l.TargetSelectionRange
					if r == (Range{}) {
						r = l.TargetRange
					}
					out = append(out, Location{URI: l.TargetURI, Range: r})
				}
			}
			if len(out) > 0 || len(links) == 0 {
				return out, nil
			}
		}
		var locs []Location
		if err := json.Unmarshal(raw, &locs); err != nil {
			return nil, err
		}
		return locs, nil
	}
	var link LocationLink
	if err := json.Unmarshal(raw, &link); err == nil && link.TargetURI != "" {
		r := link.TargetSelectionRange
		if r == (Range{}) {
			r = link.TargetRange
		}
		return []Location{{URI: link.TargetURI, Range: r}}, nil
	}
	var loc Location
	if err := json.Unmarshal(raw, &loc); err != nil {
		return nil, err
	}
	if loc.URI == "" {
		return nil, nil
	}
	return []Location{loc}, nil
}

func trimJSON(raw json.RawMessage) json.RawMessage {
	return bytes.TrimSpace(raw)
}
