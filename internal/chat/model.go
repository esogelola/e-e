package chat

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sogemman/e-e/internal/agent"
	"github.com/sogemman/e-e/internal/config"
	"github.com/sogemman/e-e/internal/display"
	"github.com/sogemman/e-e/internal/log"
)

// Message types for async operations.
type agentResponseMsg struct {
	content  string
	toolUsed string
	err      error
}

type slashResultMsg struct {
	result slashResult
}

const labelPad = 14 // visual width of "  Echo-Echo  " (widest label)

var (
	youLabel = lipgloss.NewStyle().
			Foreground(display.Info).
			Bold(true)

	eeLabel = lipgloss.NewStyle().
		Foreground(display.Primary).
		Bold(true)

	toolUseStyle = lipgloss.NewStyle().
			Foreground(display.Muted).
			Italic(true)
)

// chatEntry is the schema for JSONL session log entries.
type chatEntry struct {
	Role    string `json:"role"`                // "user", "assistant", "tool", "error", "system"
	Content string `json:"content"`             // raw (unstyled) text
	CmdName string `json:"cmd_name,omitempty"`  // e.g. "markets" for slash results
}

// Model is the Bubble Tea model for the chat UI.
type Model struct {
	ctx      context.Context
	cancel   context.CancelFunc
	cfg      *config.Config
	agent    *agent.Agent
	logger   *log.Logger
	input    textarea.Model
	viewport viewport.Model
	messages []string
	status   string
	waiting  bool
	width    int
	height   int
	ready    bool
}

// New creates a new chat Model. Pass nil for logger to disable session logging.
func New(ctx context.Context, cfg *config.Config, ag *agent.Agent, logger *log.Logger) Model {
	ctx, cancel := context.WithCancel(ctx)

	ta := textarea.New()
	ta.Placeholder = "Type a message or /help..."
	ta.Prompt = "  > "
	ta.CharLimit = 500
	ta.SetHeight(1)
	ta.ShowLineNumbers = false
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.Focus()

	status := "Ready"
	if ag == nil || !ag.Available() {
		status = "No LLM — slash commands only"
	}

	return Model{
		ctx:      ctx,
		cancel:   cancel,
		cfg:      cfg,
		agent:    ag,
		logger:   logger,
		input:    ta,
		messages: []string{},
		status:   status,
	}
}

func (m Model) Init() tea.Cmd {
	return textarea.Blink
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

		// View layout (line count):
		//   header line     = 1
		//   separator       = 1
		//   viewport        = vpHeight
		//   status bar      = 1
		//   input (1 line)  = 1
		// Total chrome = 4 lines
		chrome := 4
		vpHeight := m.height - chrome
		if vpHeight < 1 {
			vpHeight = 1
		}

		if !m.ready {
			m.viewport = viewport.New(m.width, vpHeight)
			m.viewport.SetContent(m.renderMessages())
			m.ready = true
		} else {
			m.viewport.Width = m.width
			m.viewport.Height = vpHeight
		}

		m.input.SetWidth(m.width - 6)
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			m.cancel()
			return m, tea.Quit
		case "esc":
			if m.waiting {
				return m, nil
			}
			m.cancel()
			return m, tea.Quit
		case "enter":
			if m.waiting {
				return m, nil
			}
			input := strings.TrimSpace(m.input.Value())
			if input == "" {
				return m, nil
			}
			m.input.Reset()

			// Check for slash command.
			result := handleSlashCommand(input, m.cfg, m.agent)
			if result != nil {
				return m.handleSlash(*result)
			}

			// Send to agent.
			m.addUserMessage(input)
			m.waiting = true
			m.status = "Thinking..."
			m.refreshViewport()

			return m, m.sendToAgent(input)
		}

	case agentResponseMsg:
		m.waiting = false
		if msg.err != nil {
			m.addErrorMessage(msg.err.Error())
			m.status = "Error"
		} else {
			if msg.toolUsed != "" {
				m.addToolUseMessage(msg.toolUsed)
			}
			m.addAssistantMessage(msg.content)
			m.status = "Ready"
		}
		m.refreshViewport()
		return m, nil

	case slashResultMsg:
		m.waiting = false
		r := msg.result
		if r.Quit {
			m.cancel()
			return m, tea.Quit
		}
		if r.CmdName == "clear" {
			m.messages = nil
			if m.agent != nil {
				m.agent.ClearHistory()
			}
			m.status = "Cleared"
			m.refreshViewport()
			return m, nil
		}
		if r.Err != nil {
			m.addErrorMessage(r.Err.Error())
		} else if r.Content != "" {
			m.addSlashResultMessage(r.CmdName, r.Content)
		}
		m.status = "Ready"
		m.refreshViewport()
		return m, nil
	}

	// Pass remaining messages to textarea and viewport.
	if !m.waiting {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		cmds = append(cmds, cmd)
	}

	if m.ready {
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m Model) View() string {
	if !m.ready {
		return "Initializing..."
	}

	// Header.
	header := lipgloss.NewStyle().Foreground(display.Primary).Bold(true).Render("  Echo-Echo") +
		lipgloss.NewStyle().Foreground(display.Muted).Render("  chat")

	sep := lipgloss.NewStyle().Foreground(display.Muted).
		Render(strings.Repeat("─", m.width))

	// Status bar: "  Ready  │  ● llama3.2"
	var llmIndicator string
	if m.agent != nil && m.agent.Available() {
		llmIndicator = display.SuccessStyle.Render("●") +
			lipgloss.NewStyle().Foreground(display.Muted).Render(" "+m.cfg.Agent.Model)
	} else {
		llmIndicator = display.ErrorStyle.Render("○") +
			lipgloss.NewStyle().Foreground(display.Muted).Render(" no LLM")
	}

	statusBar := fmt.Sprintf("  %s  │  %s",
		lipgloss.NewStyle().Foreground(display.Muted).Render(m.status),
		llmIndicator,
	)

	// Layout: header, sep, viewport, status, input
	return header + "\n" +
		sep + "\n" +
		m.viewport.View() + "\n" +
		statusBar + "\n" +
		m.input.View()
}

// contentWidth returns the available width for message text after label+indent.
func (m Model) contentWidth() int {
	w := m.width - labelPad - 2
	if w < 20 {
		return 20
	}
	return w
}

// formatLabeled renders a label + content with word wrapping and continuation indent.
func (m Model) formatLabeled(label string, style lipgloss.Style, content string) string {
	styledLabel := style.Render(label)
	visWidth := lipgloss.Width(styledLabel)

	// Padding between label and content to align at labelPad.
	gap := labelPad - 2 - visWidth // 2 for left margin "  "
	if gap < 1 {
		gap = 1
	}
	prefix := "  " + styledLabel + strings.Repeat(" ", gap)
	indent := strings.Repeat(" ", labelPad)

	cw := m.contentWidth()
	wrapped := lipgloss.NewStyle().Width(cw).Render(content)
	lines := strings.Split(wrapped, "\n")

	var b strings.Builder
	b.WriteString(prefix + lines[0])
	for i := 1; i < len(lines); i++ {
		b.WriteByte('\n')
		b.WriteString(indent + lines[i])
	}
	return b.String()
}

func (m *Model) addUserMessage(content string) {
	m.messages = append(m.messages, m.formatLabeled("You", youLabel, content))
	m.logMessage("user", content, "")
}

func (m *Model) addAssistantMessage(content string) {
	m.messages = append(m.messages, m.formatLabeled("Echo-Echo", eeLabel, content))
	m.logMessage("assistant", content, "")
}

func (m *Model) addToolUseMessage(toolName string) {
	indicator := toolUseStyle.Render(fmt.Sprintf("  ⏵ ran %s", toolName))
	m.messages = append(m.messages, indicator)
	m.logMessage("tool", toolName, toolName)
}

func (m *Model) addErrorMessage(content string) {
	styled := "  " + display.ErrorStyle.Render("Error: "+content)
	m.messages = append(m.messages, styled)
	m.logMessage("error", content, "")
}

func (m *Model) addSlashResultMessage(cmdName, content string) {
	label := lipgloss.NewStyle().Foreground(display.Warning).Bold(true)
	m.messages = append(m.messages, m.formatLabeled("["+cmdName+"]", label, content))
	m.logMessage("system", content, cmdName)
}

func (m *Model) logMessage(role, content, cmdName string) {
	if m.logger == nil {
		return
	}
	m.logger.LogEvent("chat_message", chatEntry{
		Role:    role,
		Content: content,
		CmdName: cmdName,
	})
}

func (m *Model) refreshViewport() {
	if m.ready {
		m.viewport.SetContent(m.renderMessages())
		m.viewport.GotoBottom()
	}
}

func (m Model) renderMessages() string {
	if len(m.messages) == 0 {
		return lipgloss.NewStyle().Foreground(display.Muted).Render(
			"  Welcome to Echo-Echo chat.\n  Type a message or /help to get started.")
	}
	return strings.Join(m.messages, "\n\n")
}

func (m Model) sendToAgent(input string) tea.Cmd {
	return func() tea.Msg {
		if m.agent == nil || !m.agent.Available() {
			return agentResponseMsg{
				err: fmt.Errorf("no LLM available — start Ollama or use slash commands"),
			}
		}
		resp, err := m.agent.Process(m.ctx, input)
		return agentResponseMsg{content: resp.Content, toolUsed: resp.ToolUsed, err: err}
	}
}

func (m Model) handleSlash(r slashResult) (tea.Model, tea.Cmd) {
	if r.Quit {
		m.cancel()
		return m, tea.Quit
	}

	// For potentially slow commands (doctor, markets), run async.
	if r.CmdName == "doctor" || r.CmdName == "markets" {
		m.waiting = true
		m.status = fmt.Sprintf("Running /%s...", r.CmdName)
		m.refreshViewport()
		cmdName := r.CmdName
		cfg := m.cfg
		return m, func() tea.Msg {
			return slashResultMsg{result: executeSlowCommand(cmdName, cfg)}
		}
	}

	// Fast commands execute inline.
	if r.CmdName == "clear" {
		m.messages = nil
		if m.agent != nil {
			m.agent.ClearHistory()
		}
		m.status = "Cleared"
		m.refreshViewport()
		return m, nil
	}

	if r.Err != nil {
		m.addErrorMessage(r.Err.Error())
	} else if r.Content != "" {
		m.addSlashResultMessage(r.CmdName, r.Content)
	}
	m.status = "Ready"
	m.refreshViewport()
	return m, nil
}
