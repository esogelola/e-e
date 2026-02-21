package agent

import "context"

// ToolFunc executes a tool and returns plain text output for LLM consumption.
type ToolFunc func(ctx context.Context, args map[string]any) (string, error)

// ToolRegistry maps tool names to their implementations.
type ToolRegistry map[string]ToolFunc

// ToolInfo describes a tool for the system prompt.
type ToolInfo struct {
	Name        string
	Description string
	Args        string // JSON schema fragment, e.g. `{}`
}
