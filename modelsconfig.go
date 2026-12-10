package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
)

// modelsConfigPath is the models.json pi reads: the one in its agent
// directory, ~/.pi/agent unless PI_CODING_AGENT_DIR says otherwise.
func modelsConfigPath() string {
	agentDir := os.Getenv("PI_CODING_AGENT_DIR")
	if agentDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		agentDir = filepath.Join(home, ".pi", "agent")
	}
	return filepath.Join(expandUserPath(agentDir), "models.json")
}

// configuredModelsFrom returns the provider/id keys models.json declares,
// in the file's order, or nil when it cannot be read.
func configuredModelsFrom(path string) []string {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return parseConfiguredModels(data)
}

// parseConfiguredModels reads the providers' models entries of a models.json
// document, with the order the file lists them in. Comments are allowed, as
// pi allows them.
func parseConfiguredModels(data []byte) []string {
	dec := json.NewDecoder(bytes.NewReader(stripJSONComments(data)))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return keys
		}
		key, _ := tok.(string)
		if key != "providers" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return keys
			}
			continue
		}
		tok, err = dec.Token()
		if err != nil || tok != json.Delim('{') {
			return keys
		}
		for dec.More() {
			tok, err := dec.Token()
			if err != nil {
				return keys
			}
			provider, _ := tok.(string)
			var p struct {
				Models []struct {
					ID string `json:"id"`
				} `json:"models"`
			}
			if err := dec.Decode(&p); err != nil {
				return keys
			}
			for _, m := range p.Models {
				if m.ID != "" {
					keys = append(keys, provider+"/"+m.ID)
				}
			}
		}
		if _, err := dec.Token(); err != nil { // closing brace
			return keys
		}
	}
	return keys
}

// stripJSONComments blanks out // and /* */ comments, leaving strings as
// they are: models.json may carry comments, as pi accepts them.
func stripJSONComments(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString, escaped := false, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			out = append(out, c)
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch {
		case c == '"':
			inString = true
			out = append(out, c)
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
			if i < len(data) {
				out = append(out, '\n')
			}
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			i += 2
			for i+1 < len(data) && !(data[i] == '*' && data[i+1] == '/') {
				i++
			}
			i++
		default:
			out = append(out, c)
		}
	}
	return out
}

// configuredFirst orders models so those models.json declares come first,
// in its order, and the rest keep the order pi gave them.
func (a *app) configuredFirst(models []modelInfo) []modelInfo {
	if len(a.configuredModels) == 0 {
		return models
	}
	rank := make(map[string]int, len(a.configuredModels))
	for i, key := range a.configuredModels {
		rank[key] = i
	}
	out := slices.Clone(models)
	sort.SliceStable(out, func(i, j int) bool {
		ri, iok := rank[out[i].key()]
		rj, jok := rank[out[j].key()]
		switch {
		case iok && jok:
			return ri < rj
		case iok:
			return true
		}
		return false
	})
	return out
}
