package agent

import (
	"fmt"
	"strings"
)

var toolDescriptions = []ToolInfo{
	{
		Name:        "doctor",
		Description: "Run health checks on all connections (DNS, WebSocket, API endpoints).",
		Args:        "{}",
	},
	{
		Name:        "markets",
		Description: "List active BTC prediction markets from Polymarket with bid/ask prices and expiry.",
		Args:        "{}",
	},
}

const systemInstructions = `You are Echo-Echo, a friendly assistant for crypto and prediction market analysis.

IMPORTANT: For greetings, questions, and general conversation, respond with plain text. Be conversational and helpful.

You have two tools you can call. ONLY use a tool when the user specifically asks about market data, prices, or connection health. Do NOT call tools for greetings or general questions.

Tools:
- doctor: check connection health
- markets: list active BTC prediction markets

To call a tool, respond with this exact JSON and nothing else:
{"tool": "doctor", "args": {}}
{"tool": "markets", "args": {}}

After receiving tool results, summarize them for the user in plain text.`

// renderPrompt builds a flat prompt string suitable for dspy-go's Generate(),
// which wraps it in a single {"role": "user"} message. We use a simple
// Instruction/Conversation format that small models handle well.
func renderPrompt(instructions string, history []Message) string {
	var b strings.Builder

	b.WriteString("### Instructions\n")
	b.WriteString(instructions)
	b.WriteString("\n\n### Conversation\n")

	for _, m := range history {
		switch m.Role {
		case "system":
			continue // instructions already included above
		case "user":
			b.WriteString(fmt.Sprintf("User: %s\n", m.Content))
		case "assistant":
			b.WriteString(fmt.Sprintf("Assistant: %s\n", m.Content))
		case "tool":
			b.WriteString(fmt.Sprintf("Tool result: %s\n", m.Content))
		}
	}

	b.WriteString("Assistant:")
	return b.String()
}
