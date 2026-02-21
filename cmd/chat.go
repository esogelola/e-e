package cmd

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sogemman/e-e/internal/agent"
	"github.com/sogemman/e-e/internal/chat"
	"github.com/spf13/cobra"
)

var chatCmd = &cobra.Command{
	Use:   "chat",
	Short: "Interactive chat shell with AI agent",
	Long:  "Opens an interactive chat interface powered by an LLM agent that can query markets and run diagnostics.",
	RunE:  runChat,
}

func init() {
	rootCmd.AddCommand(chatCmd)
}

func runChat(cmd *cobra.Command, args []string) error {
	ctx := context.Background()

	ag := agent.New(ctx, AppConfig)
	if !ag.Available() {
		fmt.Println("Warning: Ollama not reachable — chat will work with slash commands only.")
		fmt.Println("Start Ollama and run a model to enable AI features.")
		fmt.Println()
	}

	// Silence slog during TUI — library code (feeds, dspy-go) writes to
	// default logger which bleeds into the alt screen.
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))

	model := chat.New(ctx, AppConfig, ag)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err := p.Run()
	return err
}
