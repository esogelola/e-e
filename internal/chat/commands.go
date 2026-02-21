package chat

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/sogemman/e-e/internal/agent"
	"github.com/sogemman/e-e/internal/app"
	"github.com/sogemman/e-e/internal/config"
)

type slashResult struct {
	CmdName string
	Content string
	Err     error
	Quit    bool
}

// handleSlashCommand executes a slash command and returns the result.
// Returns nil if the input is not a slash command.
func handleSlashCommand(input string, cfg *config.Config, ag *agent.Agent) *slashResult {
	input = strings.TrimSpace(input)
	if !strings.HasPrefix(input, "/") {
		return nil
	}

	parts := strings.Fields(input)
	cmd := strings.ToLower(parts[0])

	switch cmd {
	case "/help":
		return &slashResult{
			CmdName: "help",
			Content: `Available commands:
  /help     — show this help
  /exit     — quit chat
  /quit     — quit chat
  /q        — quit chat
  /clear    — clear transcript and history
  /tools    — list available agent tools
  /doctor   — run health checks (bypasses LLM)
  /markets  — list active markets (bypasses LLM)

Type a message to chat with the AI agent.`,
		}

	case "/exit", "/quit", "/q":
		return &slashResult{CmdName: "exit", Quit: true}

	case "/clear":
		return &slashResult{CmdName: "clear"}

	case "/tools":
		if ag == nil || !ag.Available() {
			return &slashResult{
				CmdName: "tools",
				Content: "Agent not available. Tools: doctor, markets",
			}
		}
		names := ag.ToolNames()
		return &slashResult{
			CmdName: "tools",
			Content: fmt.Sprintf("Available tools: %s", strings.Join(names, ", ")),
		}

	case "/doctor":
		return &slashResult{CmdName: "doctor"} // deferred — executed async

	case "/markets":
		return &slashResult{CmdName: "markets"} // deferred — executed async

	default:
		return &slashResult{
			CmdName: cmd,
			Err:     fmt.Errorf("unknown command %s — type /help for available commands", cmd),
		}
	}
}

// executeSlowCommand runs a deferred slash command (doctor, markets) synchronously.
// Called from a goroutine via tea.Cmd to avoid blocking the UI.
func executeSlowCommand(cmdName string, cfg *config.Config) slashResult {
	switch cmdName {
	case "doctor":
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		results := app.RunDoctor(ctx, cfg)
		return slashResult{CmdName: "doctor", Content: app.FormatDoctorText(results)}
	case "markets":
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		markets, err := app.ListMarkets(ctx, cfg)
		if err != nil {
			return slashResult{CmdName: "markets", Err: err}
		}
		return slashResult{CmdName: "markets", Content: app.FormatMarketsText(markets)}
	default:
		return slashResult{CmdName: cmdName, Err: fmt.Errorf("unknown slow command: %s", cmdName)}
	}
}
