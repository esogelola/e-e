package display

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

func FormatTag(source, event string) string {
	var srcStyle, evtStyle lipgloss.Style
	switch source {
	case "CB":
		srcStyle = lipgloss.NewStyle().Foreground(Primary).Bold(true)
	case "PM":
		srcStyle = lipgloss.NewStyle().Foreground(Info).Bold(true)
	default:
		srcStyle = MutedStyle
	}
	switch event {
	case "TRADE":
		evtStyle = lipgloss.NewStyle().Foreground(Primary).Bold(true)
	default:
		evtStyle = MutedStyle
	}
	return srcStyle.Render("["+source+"]") + evtStyle.Render("["+event+"]")
}

func FormatTimestamp(t time.Time) string {
	return MutedStyle.Render(t.Format("15:04:05.000"))
}

func FormatBid(f float64) string {
	return lipgloss.NewStyle().Foreground(Success).Render(fmt.Sprintf("%.2f", f))
}

func FormatAsk(f float64) string {
	return lipgloss.NewStyle().Foreground(Error).Render(fmt.Sprintf("%.2f", f))
}

func FormatPrice(f float64) string {
	sign := ""
	if f < 0 {
		sign = "-"
		f = -f
	}
	whole := int64(f)
	frac := f - float64(whole)
	fracStr := fmt.Sprintf("%.2f", frac)[1:] // ".23"

	// Add commas to whole part.
	s := fmt.Sprintf("%d", whole)
	n := len(s)
	if n > 3 {
		var parts []string
		for n > 0 {
			start := n - 3
			if start < 0 {
				start = 0
			}
			parts = append([]string{s[start:n]}, parts...)
			n = start
		}
		s = strings.Join(parts, ",")
	}
	return fmt.Sprintf("%s$%s%s", sign, s, fracStr)
}

func FormatAge(d time.Duration) string {
	switch {
	case d < 0:
		return WarningStyle.Render("stale!")
	case d < time.Second:
		return SuccessStyle.Render(fmt.Sprintf("%dms", d.Milliseconds()))
	case d < 10*time.Second:
		return WarningStyle.Render(fmt.Sprintf("%.1fs", d.Seconds()))
	default:
		return ErrorStyle.Render("stale!")
	}
}

func FormatStatus(ok bool, label string) string {
	if ok {
		return SuccessStyle.Render("✓ " + label)
	}
	return ErrorStyle.Render("✗ " + label)
}

func FormatEdge(bps float64) string {
	s := fmt.Sprintf("%.1f bps", bps)
	switch {
	case bps >= 50:
		return lipgloss.NewStyle().Foreground(Success).Bold(true).Render(s)
	case bps >= 20:
		return WarningStyle.Render(s)
	default:
		return MutedStyle.Render(s)
	}
}

func RenderTable(headers []string, rows [][]string) string {
	if len(headers) == 0 {
		return ""
	}

	// Calculate column widths using lipgloss.Width to handle ANSI escapes.
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = lipgloss.Width(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if w := lipgloss.Width(cell); i < len(widths) && w > widths[i] {
				widths[i] = w
			}
		}
	}

	// padCell pads content to the given width using display-aware sizing.
	padCell := func(content string, width int) string {
		pad := width - lipgloss.Width(content)
		if pad <= 0 {
			return content
		}
		return content + strings.Repeat(" ", pad)
	}

	var b strings.Builder

	// Header row.
	for i, h := range headers {
		b.WriteString(TableHeaderStyle.Render(padCell(h, widths[i])))
		if i < len(headers)-1 {
			b.WriteString("  ")
		}
	}
	b.WriteString("\n")

	// Separator — match cell padding from TableHeaderStyle (Padding 0,1).
	for i, w := range widths {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(MutedStyle.Render(" " + strings.Repeat("─", w) + " "))
	}
	b.WriteString("\n")

	// Data rows — use TableCellStyle for same padding as headers.
	for _, row := range rows {
		for i := 0; i < len(headers); i++ {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			b.WriteString(TableCellStyle.Render(padCell(cell, widths[i])))
			if i < len(headers)-1 {
				b.WriteString("  ")
			}
		}
		b.WriteString("\n")
	}

	return b.String()
}
