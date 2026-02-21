package agent

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/XiaoConstantine/dspy-go/pkg/core"
	"github.com/XiaoConstantine/dspy-go/pkg/llms"
	"github.com/sogemman/e-e/internal/app"
	"github.com/sogemman/e-e/internal/config"
)

const (
	maxHistory     = 20
	llmCallTimeout = 60 * time.Second  // per LLM Generate call
	toolTimeout    = 30 * time.Second  // per tool execution
)

// Message represents a conversation turn.
type Message struct {
	Role    string // "user", "assistant", "tool"
	Content string
}

// Response is returned by Process with structured info about what happened.
type Response struct {
	Content  string // The final text to show the user.
	ToolUsed string // Non-empty if a tool was called (e.g. "doctor", "markets").
}

// Agent orchestrates LLM calls and tool execution.
type Agent struct {
	llm       core.LLM
	tools     ToolRegistry
	history   []Message
	available bool
}

// New creates an Agent. If Ollama is unreachable, returns an Agent with available=false
// (slash commands still work).
func New(ctx context.Context, cfg *config.Config) *Agent {
	a := &Agent{
		tools: make(ToolRegistry),
	}

	// Register tools.
	a.tools["doctor"] = func(ctx context.Context, args map[string]any) (string, error) {
		results := app.RunDoctor(ctx, cfg)
		return app.FormatDoctorText(results), nil
	}
	a.tools["markets"] = func(ctx context.Context, args map[string]any) (string, error) {
		markets, err := app.ListMarkets(ctx, cfg)
		if err != nil {
			return "", err
		}
		return app.FormatMarketsText(markets), nil
	}

	// Resolve Ollama URL: config > env > default.
	ollamaURL := cfg.Agent.OllamaURL
	if ollamaURL == "" {
		ollamaURL = os.Getenv("EE_OLLAMA_URL")
	}
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}

	// Ping Ollama to check availability.
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(pingCtx, "GET", ollamaURL+"/api/tags", nil)
	if err != nil {
		slog.Warn("agent: failed to create ping request", "err", err)
		return a
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("agent: ollama unreachable", "url", ollamaURL, "err", err)
		return a
	}
	resp.Body.Close()

	// Create LLM client.
	llm, err := llms.NewOllamaLLM(
		core.ModelID(cfg.Agent.Model),
		llms.WithBaseURL(ollamaURL),
		llms.WithTimeout(120),
	)
	if err != nil {
		slog.Warn("agent: failed to create LLM client", "err", err)
		return a
	}

	a.llm = llm
	a.available = true

	slog.Info("agent ready", "model", cfg.Agent.Model, "url", ollamaURL)
	return a
}

// Available reports whether the LLM backend is reachable.
func (a *Agent) Available() bool {
	return a.available
}

// ToolNames returns the registered tool names.
func (a *Agent) ToolNames() []string {
	names := make([]string, 0, len(a.tools))
	for name := range a.tools {
		names = append(names, name)
	}
	return names
}

// ClearHistory resets conversation history.
func (a *Agent) ClearHistory() {
	a.history = nil
}

// Process handles a user message: appends to history, calls LLM, handles tool calls.
func (a *Agent) Process(ctx context.Context, userMsg string) (Response, error) {
	if !a.available {
		return Response{}, fmt.Errorf("no LLM available — start Ollama or use slash commands")
	}

	a.appendMessage("user", userMsg)

	// Call LLM with timeout.
	raw, err := a.generate(ctx)
	if err != nil {
		return Response{}, err
	}

	// Check for tool call.
	tc := ParseToolCall(raw)
	if tc == nil {
		// Plain text response.
		a.appendMessage("assistant", raw)
		return Response{Content: raw}, nil
	}

	// Store tool call in history for context.
	a.appendMessage("assistant", fmt.Sprintf("[called %s]", tc.Tool))

	toolFn, ok := a.tools[tc.Tool]
	if !ok {
		errMsg := fmt.Sprintf("Unknown tool %q.", tc.Tool)
		a.appendMessage("tool", errMsg)
		summary, err := a.generate(ctx)
		if err != nil {
			return Response{Content: errMsg, ToolUsed: tc.Tool}, nil
		}
		a.appendMessage("assistant", summary)
		return Response{Content: summary, ToolUsed: tc.Tool}, nil
	}

	// Execute tool with its own timeout.
	toolCtx, toolCancel := context.WithTimeout(ctx, toolTimeout)
	defer toolCancel()

	toolResult, err := toolFn(toolCtx, tc.Args)
	if err != nil {
		toolResult = fmt.Sprintf("Error running %s: %s", tc.Tool, err.Error())
	}

	// Return tool output directly — no second LLM call.
	// The result is already human-readable from FormatMarketsText/FormatDoctorText.
	// Keeping it in history gives the LLM context for follow-up questions.
	a.appendMessage("tool", toolResult)
	return Response{Content: toolResult, ToolUsed: tc.Tool}, nil
}

// generate calls the LLM with a timeout and the current conversation.
func (a *Agent) generate(ctx context.Context) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, llmCallTimeout)
	defer cancel()

	prompt := renderPrompt(systemInstructions, a.history)

	resp, err := a.llm.Generate(callCtx, prompt, core.WithTemperature(0.7), core.WithMaxTokens(512))
	if err != nil {
		return "", fmt.Errorf("LLM error: %w", err)
	}

	return resp.Content, nil
}

func (a *Agent) appendMessage(role, content string) {
	a.history = append(a.history, Message{Role: role, Content: content})

	// Sliding window: keep last N messages.
	if len(a.history) > maxHistory {
		a.history = a.history[len(a.history)-maxHistory:]
	}
}
