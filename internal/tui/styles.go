package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/jigsmiths/sitrep/internal/attention"
)

// The terminal's own 16 colours, so the view follows the user's colour scheme.
var (
	red     = lipgloss.Color("1")
	green   = lipgloss.Color("2")
	yellow  = lipgloss.Color("3")
	magenta = lipgloss.Color("5")
	cyan    = lipgloss.Color("6")
)

type styles struct {
	plain              lipgloss.Style
	bold               lipgloss.Style
	faint              lipgloss.Style
	secondary          lipgloss.Style
	activeTab          lipgloss.Style
	problem            lipgloss.Style
	mark               lipgloss.Style
	selectedBackground color.Color
	states             map[attention.State]lipgloss.Style
}

func newStyles(dark bool) styles {
	pick := lipgloss.LightDark(dark)
	plain := lipgloss.NewStyle()
	faint := plain.Foreground(pick(lipgloss.Color("248"), lipgloss.Color("245")))
	return styles{
		plain:              plain,
		bold:               plain.Bold(true),
		faint:              faint,
		secondary:          plain.Foreground(pick(lipgloss.Color("244"), lipgloss.Color("251"))),
		activeTab:          plain.Bold(true).Reverse(true),
		problem:            plain.Foreground(red),
		mark:               plain.Foreground(yellow).Bold(true),
		selectedBackground: pick(lipgloss.Color("254"), lipgloss.Color("236")),
		states: map[attention.State]lipgloss.Style{
			attention.Reply:   plain.Foreground(red).Bold(true),
			attention.Fix:     plain.Foreground(yellow),
			attention.Merge:   plain.Foreground(green),
			attention.Test:    plain.Foreground(magenta),
			attention.Review:  plain.Foreground(cyan),
			attention.Waiting: faint,
			attention.Draft:   faint,
			attention.Todo:    faint,
			attention.Merged:  plain.Foreground(magenta).Faint(true),
			attention.Closed:  plain.Foreground(red).Faint(true),
		},
	}
}
