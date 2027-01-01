package tui

import (
	"maps"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/jigsmiths/sitrep/internal/config"
)

type helpGroup int

const (
	groupMove helpGroup = iota
	groupOpen
	groupPullRequest
	groupSnooze
	groupRefreshAndView
)

var helpGroups = []struct {
	group helpGroup
	title string
}{
	{groupMove, "Move"},
	{groupOpen, "Open"},
	{groupPullRequest, "Pull request"},
	{groupSnooze, "Snooze"},
	{groupRefreshAndView, "Refresh and view"},
}

var actionHelpInBottomLineOrder = []struct {
	action          config.Action
	group           helpGroup
	firstDefaultKey string
	short           string
	long            string
}{
	{config.ActionOpen, groupOpen, "enter", "open", "Open what needs you in the browser"},
	{config.ActionSnooze, groupSnooze, "s", "snooze", "Snooze the row, or wake a snoozed row"},
	{config.ActionRefreshTab, groupRefreshAndView, "r", "refresh", "Refresh this tab"},
	{config.ActionThreads, groupPullRequest, "t", "threads", "Show the unresolved review threads"},
	{config.ActionDiff, groupPullRequest, "d", "diff", "Show the diff"},
	{config.ActionOpenReview, groupOpen, "p", "review", "Open the pull request"},
	{config.ActionOpenTicket, groupOpen, "l", "ticket", "Open the ticket"},
	{config.ActionAutoMerge, groupPullRequest, "M", "auto-merge", "Enable auto-merge, after a question"},
	{config.ActionShowSnoozed, groupSnooze, "S", "snoozed", "Show or hide the snoozed rows"},
	{config.ActionRefreshAll, groupRefreshAndView, "R", "refresh all", "Refresh every tab"},
	{config.ActionTogglePreview, groupRefreshAndView, "P", "preview", "Show or hide the preview"},
	{config.ActionDown, groupMove, "j", "down", "Move down"},
	{config.ActionUp, groupMove, "k", "up", "Move up"},
	{config.ActionTop, groupMove, "g", "top", "Go to the first row"},
	{config.ActionBottom, groupMove, "G", "bottom", "Go to the last row"},
	{config.ActionNextTab, groupMove, "tab", "next tab", "Go to the next tab"},
	{config.ActionPreviousTab, groupMove, "shift+tab", "previous tab", "Go to the previous tab"},
}

var fixedKeyHelp = []struct{ key, short, long string }{
	{config.KeyFilter, "filter", "Filter the rows of every tab by text"},
	{config.KeyLeave, "", "Clear the filter"},
	{config.KeyHelp, "", "Show this list"},
	{config.KeyQuit, "quit", "Quit"},
	{config.KeyInterrupt, "", "Quit from any screen"},
}

const (
	helpTitle       = "Keys"
	helpSeparator   = " · "
	helpKeyColumn   = 17
	helpIndent      = 2
	helpOnTheBottom = config.KeyHelp + " help"
)

func (m Model) configuredThenDefaultKeys(action config.Action, firstDefaultKey string) []string {
	var configured, defaults []string
	for _, key := range slices.Sorted(maps.Keys(m.keys)) {
		_, fromConfig := m.options.Keys.Actions[key]
		switch {
		case m.keys[key] != action:
		case fromConfig:
			configured = append(configured, key)
		case key == firstDefaultKey:
			defaults = append([]string{key}, defaults...)
		default:
			defaults = append(defaults, key)
		}
	}
	return append(configured, defaults...)
}

func (m Model) bottomHelp(room int) string {
	var entries []string
	commands := m.options.Keys.Commands
	for _, key := range slices.Sorted(maps.Keys(commands)) {
		entries = append(entries, key+" "+commands[key].Name)
	}
	for _, help := range actionHelpInBottomLineOrder {
		if keys := m.configuredThenDefaultKeys(help.action, help.firstDefaultKey); len(keys) > 0 {
			entries = append(entries, keys[0]+" "+help.short)
		}
	}
	for _, fixed := range fixedKeyHelp {
		if fixed.short != "" {
			entries = append(entries, fixed.key+" "+fixed.short)
		}
	}

	line := ""
	for _, entry := range entries {
		longer := line + entry + helpSeparator
		if lipgloss.Width(longer+helpOnTheBottom) > room {
			break
		}
		line = longer
	}
	return line + helpOnTheBottom
}

func (m Model) helpLines() []readerLine {
	var lines []readerLine
	section := func(title string, rows [][2]string) {
		if len(rows) == 0 {
			return
		}
		if len(lines) > 0 {
			lines = append(lines, readerLine{})
		}
		lines = append(lines, readerLine{text: title, kind: headingLine})
		for _, row := range rows {
			lines = append(lines, readerLine{text: fit(row[0], helpKeyColumn) + row[1], indent: helpIndent})
		}
	}

	var rows [][2]string
	commands := m.options.Keys.Commands
	for _, key := range slices.Sorted(maps.Keys(commands)) {
		does := commands[key].Text
		if commands[key].Name != does {
			does = commands[key].Name + ": " + does
		}
		rows = append(rows, [2]string{key, does})
	}
	section("Your commands", rows)

	for _, group := range helpGroups {
		rows = nil
		for _, help := range actionHelpInBottomLineOrder {
			if keys := m.configuredThenDefaultKeys(help.action, help.firstDefaultKey); help.group == group.group && len(keys) > 0 {
				rows = append(rows, [2]string{strings.Join(keys, ", "), help.long})
			}
		}
		section(group.title, rows)
	}

	rows = nil
	for _, fixed := range fixedKeyHelp {
		rows = append(rows, [2]string{fixed.key, fixed.long})
	}
	section("Always the same", rows)
	return lines
}
