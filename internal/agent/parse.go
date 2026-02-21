package agent

import (
	"encoding/json"
	"regexp"
)

// ToolCall represents a parsed tool invocation from LLM output.
type ToolCall struct {
	Tool string         `json:"tool"`
	Args map[string]any `json:"args"`
}

var toolNameRe = regexp.MustCompile(`"tool"\s*:\s*"([^"]+)"`)

// ParseToolCall attempts to extract a JSON tool call from LLM output.
// Returns nil if the output is plain text (not a tool call).
func ParseToolCall(raw string) *ToolCall {
	// Find the first '{' and last '}' to extract JSON.
	first := -1
	for i, c := range raw {
		if c == '{' {
			first = i
			break
		}
	}
	if first == -1 {
		return nil
	}

	last := -1
	for i := len(raw) - 1; i >= first; i-- {
		if raw[i] == '}' {
			last = i
			break
		}
	}
	if last == -1 {
		return nil
	}

	candidate := raw[first : last+1]

	var tc ToolCall
	if err := json.Unmarshal([]byte(candidate), &tc); err != nil {
		// Fallback: LLMs often produce malformed JSON like {"tool": "doctor", {}}
		// Extract tool name via regex.
		return extractToolName(candidate)
	}

	if tc.Tool == "" {
		return nil
	}

	return &tc
}

// extractToolName pulls the tool name from malformed JSON via regex.
func extractToolName(s string) *ToolCall {
	m := toolNameRe.FindStringSubmatch(s)
	if len(m) < 2 {
		return nil
	}
	return &ToolCall{Tool: m[1], Args: map[string]any{}}
}
