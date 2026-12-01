package tui

import "github.com/charmbracelet/lipgloss"

var (
	accent  = lipgloss.AdaptiveColor{Light: "#5A3FD6", Dark: "#A98BFF"}
	subtle  = lipgloss.AdaptiveColor{Light: "#8A8A8A", Dark: "#6C6C6C"}
	good    = lipgloss.AdaptiveColor{Light: "#1A8F4E", Dark: "#4ADE80"}
	bad     = lipgloss.AdaptiveColor{Light: "#C4362F", Dark: "#F87171"}
	onTitle = lipgloss.Color("#FFFFFF")
)

// styles are built per session from that session's renderer, so each SSH
// client gets colours matched to its own terminal.
type styles struct {
	frame     lipgloss.Style
	title     lipgloss.Style
	dim       lipgloss.Style
	bold      lipgloss.Style
	online    lipgloss.Style
	err       lipgloss.Style
	tab       lipgloss.Style
	activeTab lipgloss.Style
	selected  lipgloss.Style
	voted     lipgloss.Style
	footer    lipgloss.Style
}

func newStyles(r *lipgloss.Renderer) styles {
	return styles{
		frame:     r.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accent).Padding(0, 1),
		title:     r.NewStyle().Bold(true).Foreground(onTitle).Background(accent).Padding(0, 1),
		dim:       r.NewStyle().Foreground(subtle),
		bold:      r.NewStyle().Bold(true),
		online:    r.NewStyle().Foreground(good),
		err:       r.NewStyle().Foreground(bad),
		tab:       r.NewStyle().Foreground(subtle).Padding(0, 1),
		activeTab: r.NewStyle().Bold(true).Foreground(accent).Underline(true).Padding(0, 1),
		selected:  r.NewStyle().Bold(true).Foreground(accent),
		voted:     r.NewStyle().Foreground(good),
		footer:    r.NewStyle().Foreground(subtle),
	}
}
