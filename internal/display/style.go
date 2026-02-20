package display

import "github.com/charmbracelet/lipgloss"

var (
	Primary = lipgloss.Color("#E8836B")
	Success = lipgloss.Color("#04B575")
	Warning = lipgloss.Color("#FFB224")
	Error   = lipgloss.Color("#FF6B6B")
	Muted   = lipgloss.Color("#6C6C6C")
	Info    = lipgloss.Color("#7D9FE4")

	TitleStyle = lipgloss.NewStyle().
			Foreground(Primary).
			Bold(true)

	BoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(Primary).
			Padding(1, 2)

	SuccessStyle = lipgloss.NewStyle().
			Foreground(Success)

	ErrorStyle = lipgloss.NewStyle().
			Foreground(Error)

	WarningStyle = lipgloss.NewStyle().
			Foreground(Warning)

	MutedStyle = lipgloss.NewStyle().
			Foreground(Muted)

	InfoStyle = lipgloss.NewStyle().
			Foreground(Info)

	TableHeaderStyle = lipgloss.NewStyle().
				Foreground(Primary).
				Bold(true).
				Padding(0, 1)

	TableCellStyle = lipgloss.NewStyle().
			Padding(0, 1)
)
