package agent

import "context"

// ToolFunc executes a tool and returns plain text output for LLM consumption.
type ToolFunc func(ctx context.Context, args map[string]any) (string, error)

// ToolRegistry maps tool names to their implementations.
type ToolRegistry map[string]ToolFunc
