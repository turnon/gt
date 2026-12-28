package pi

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-1] + "…"
}

func truncateLines(s string, max int) string {
	s = strings.TrimRight(s, "\n")
	if max <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= max {
		return s
	}
	return strings.Join(lines[:max], "\n") + fmt.Sprintf("\n… (%d more lines)", len(lines)-max)
}

func humanTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// formatTokenStats renders input, output, and reasoning tokens separately,
// falling back to the total when the provider only reports that.
func formatTokenStats(input, output, reasoning, total int) string {
	var parts []string
	if input > 0 {
		parts = append(parts, "↑"+humanTokens(input))
	}
	if output > 0 {
		parts = append(parts, "↓"+humanTokens(output))
	}
	if reasoning > 0 {
		parts = append(parts, "R"+humanTokens(reasoning))
	}
	if len(parts) == 0 && total > 0 {
		parts = append(parts, humanTokens(total)+" tokens")
	}
	return strings.Join(parts, " ")
}

func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

func formatDelay(ms int64) string { return formatDuration(time.Duration(ms) * time.Millisecond) }

// argParts renders the most useful fields of a tool call argument object.
func argParts(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil
	}
	if len(args) == 0 {
		return nil
	}

	priority := []string{"command", "path", "file_path", "pattern", "query", "url", "task", "description"}
	var parts []string
	for _, key := range priority {
		v, ok := args[key]
		if !ok {
			continue
		}
		parts = append(parts, formatArgValue(v))
		if len(parts) == 2 {
			break
		}
	}
	if len(parts) == 0 {
		keys := make([]string, 0, len(args))
		for k := range args {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, k+"="+formatArgValue(args[k]))
			if len(parts) == 2 {
				break
			}
		}
	}
	return parts
}

// formatArgs renders the most useful fields of a tool call argument object
// as a short single-line summary.
func formatArgs(raw json.RawMessage) string {
	parts := argParts(raw)
	if len(parts) == 0 {
		return ""
	}
	s := strings.Join(parts, " ")
	return truncate(strings.ReplaceAll(s, "\n", " ⏎ "), 160)
}

// formatArgsFull renders the selected fields of a tool call argument object
// without truncating them or flattening their newlines.
func formatArgsFull(raw json.RawMessage) string {
	return strings.Join(argParts(raw), " ")
}

func formatArgValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%g", t)
	case bool:
		return fmt.Sprintf("%t", t)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return truncate(string(b), 60)
	}
}

// formatToolResult extracts the text of a tool result payload.
func formatToolResult(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var res struct {
		Content []Block `json:"content"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return ""
	}
	var parts []string
	for _, b := range res.Content {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, strings.TrimRight(b.Text, "\n"))
		}
	}
	return truncateLines(strings.Join(parts, "\n"), 200)
}

func asInt(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case int64:
		return int(t)
	case json.Number:
		n, _ := t.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(t)
		return n
	default:
		return 0
	}
}

func asFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	default:
		return 0
	}
}

func shortSession(v any) string {
	s, ok := v.(string)
	if !ok || s == "" {
		return "(ephemeral)"
	}
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// FormatDelay renders a millisecond delay the way run summaries show it.
func FormatDelay(ms int64) string { return formatDelay(ms) }

// FirstNonEmpty returns the first value that is not empty.
func FirstNonEmpty(values ...string) string { return firstNonEmpty(values...) }
