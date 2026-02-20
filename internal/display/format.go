package display

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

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

	// Calculate column widths.
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) && len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	var b strings.Builder

	// Header row.
	for i, h := range headers {
		padded := fmt.Sprintf("%-*s", widths[i], h)
		b.WriteString(TableHeaderStyle.Render(padded))
		if i < len(headers)-1 {
			b.WriteString("  ")
		}
	}
	b.WriteString("\n")

	// Separator.
	for i, w := range widths {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(MutedStyle.Render(strings.Repeat("─", w)))
	}
	b.WriteString("\n")

	// Data rows.
	for _, row := range rows {
		for i := 0; i < len(headers); i++ {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			padded := fmt.Sprintf("%-*s", widths[i], cell)
			b.WriteString(" " + padded)
			if i < len(headers)-1 {
				b.WriteString(" ")
			}
		}
		b.WriteString("\n")
	}

	return b.String()
}
