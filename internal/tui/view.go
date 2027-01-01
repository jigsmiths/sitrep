package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jigsmiths/sitrep/internal/attention"
)

type previewPlace int

const (
	previewHidden previewPlace = iota
	previewBeside
	previewBelow
)

const (
	besideMinWidth   = 130 // below this the table would lose its reasons column to a preview at its side
	belowMinBody     = 14  // below this a preview under the table would leave too few rows
	minPreviewWidth  = 40
	maxPreviewWidth  = 70
	minPreviewHeight = 5
	maxProblemLines  = 4
	divider          = " │ "

	gap                  = "  "
	markWidth            = 2
	stateWidth           = 7
	ageWidth             = 4
	maxKeyWidth          = 22
	maxReasonsWidth      = 34
	tableWidthForAge     = 60
	tableWidthForReasons = 80
)

type layout struct {
	footer        []string
	tableWidth    int
	tableRows     int // rows that fit under the table's header
	preview       previewPlace
	previewWidth  int
	previewHeight int
}

func (m Model) layout() layout {
	l := layout{footer: m.footer(), tableWidth: m.width}
	const tabBarLines, headerLines, ruleLines = 2, 1, 1
	body := m.height - tabBarLines - len(l.footer)
	switch {
	case !m.showPreview:
	case m.width >= besideMinWidth:
		l.preview = previewBeside
		l.previewWidth = max(minPreviewWidth, min(m.width/3, maxPreviewWidth))
		l.previewHeight = body
		l.tableWidth = m.width - l.previewWidth - lipgloss.Width(divider)
	case body >= belowMinBody:
		l.preview = previewBelow
		l.previewWidth = m.width
		l.previewHeight = max(minPreviewHeight, body/3)
		body -= l.previewHeight + ruleLines
	}
	l.tableRows = max(0, body-headerLines)
	return l
}

func (m Model) View() tea.View {
	view := tea.NewView(m.render())
	view.AltScreen = true
	view.WindowTitle = "sitrep"
	view.ReportFocus = m.showsAlertsInTheTerminal()
	return view
}

func (m Model) render() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	if m.mode == reading {
		return m.renderReader()
	}
	l := m.layout()
	rule := m.styles.faint.Render(strings.Repeat("─", m.width))
	lines := []string{m.tabBar(), rule}

	table := m.table(l)
	switch l.preview {
	case previewHidden:
		lines = append(lines, table...)
	case previewBelow:
		lines = append(lines, table...)
		lines = append(lines, rule)
		lines = append(lines, m.previewLines(l)...)
	case previewBeside:
		preview := m.previewLines(l)
		bar := m.styles.faint.Render(divider)
		for i := range l.previewHeight {
			left, right := strings.Repeat(" ", l.tableWidth), ""
			if i < len(table) {
				left = table[i]
			}
			if i < len(preview) {
				right = preview[i]
			}
			lines = append(lines, left+bar+right)
		}
	}

	return strings.Join(m.fitToTerminal(lines, l.footer), "\n")
}

func (m Model) fitToTerminal(body, footer []string) []string {
	bodyHeight := max(0, m.height-len(footer))
	lines := append(body, make([]string, max(0, bodyHeight-len(body)))...)
	lines = append(lines[:min(len(lines), bodyHeight)], footer...)
	lines = lines[:min(len(lines), m.height)]
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, m.width, "…")
	}
	return lines
}

func (m Model) tabBar() string {
	labels := make([]string, len(m.snapshot.Tabs))
	for i, tab := range m.snapshot.Tabs {
		if m.isHiddenTab(i) {
			continue
		}
		label := tab.Title
		if m.phase != firstLoad {
			count := tab.Total
			if m.filter != "" || m.hidesSnoozed(i) || m.listsOnlySnoozed(i) {
				count = len(m.visible(i))
			}
			label += fmt.Sprintf(" %d", count)
		}
		rows := tab.Rows
		if m.listsOnlySnoozed(i) {
			_, rows = m.options.Snoozes.Split(rows, m.options.Now())
		}
		if slices.ContainsFunc(rows, func(row attention.Row) bool { return m.changed[row.ID()] }) {
			label += " •"
		}
		if tab.Problem != "" {
			label += " !"
		}
		labels[i] = " " + label + " "
	}

	first := m.firstTabThatKeepsTheActiveOneOnScreen(labels)
	var bar strings.Builder
	if first > 0 {
		bar.WriteString(m.styles.faint.Render("‹ "))
	}
	for i := first; i < len(labels); i++ {
		style := m.styles.secondary
		if i == m.tab {
			style = m.styles.activeTab
		}
		bar.WriteString(style.Render(labels[i]))
	}
	return bar.String()
}

func (m Model) firstTabThatKeepsTheActiveOneOnScreen(labels []string) int {
	const moreMarkWidth = 2
	first, used := m.tab, 0
	for i := m.tab; i >= 0; i-- {
		used += lipgloss.Width(labels[i])
		if used > m.width-2*moreMarkWidth && i < m.tab {
			break
		}
		first = i
	}
	return first
}

func (m Model) table(l layout) []string {
	rows := m.visible(m.tab)
	if len(rows) == 0 {
		return []string{m.styles.faint.Render(" " + m.emptyText())}
	}

	keyWidth, reasonsWidth := 0, 0
	reasons := make([]string, len(rows))
	for i, row := range rows {
		reasons[i] = strings.Join(row.Reasons, ", ")
		keyWidth = max(keyWidth, lipgloss.Width(row.Key))
		reasonsWidth = max(reasonsWidth, lipgloss.Width(reasons[i]))
	}
	keyWidth, reasonsWidth = min(keyWidth, maxKeyWidth), min(reasonsWidth, maxReasonsWidth)
	showAge, showReasons := l.tableWidth >= tableWidthForAge, l.tableWidth >= tableWidthForReasons
	titleWidth := l.tableWidth - markWidth - stateWidth - len(gap) - keyWidth - len(gap)
	if showAge {
		titleWidth -= ageWidth + len(gap)
	}
	if showReasons {
		titleWidth -= reasonsWidth + len(gap)
	}
	titleWidth = max(0, titleWidth)

	line := func(paint func(lipgloss.Style, string) string, mark, state, key, age, reason, title string, stateStyle lipgloss.Style) string {
		var b strings.Builder
		b.WriteString(paint(m.styles.mark, fit(mark, markWidth)))
		b.WriteString(paint(stateStyle, fit(state, stateWidth)))
		b.WriteString(paint(m.styles.bold, gap+fit(key, keyWidth)))
		if showAge {
			b.WriteString(paint(m.styles.faint, gap+fit(age, ageWidth)))
		}
		if showReasons {
			b.WriteString(paint(m.styles.secondary, gap+fit(reason, reasonsWidth)))
		}
		b.WriteString(paint(m.styles.plain, gap+fit(title, titleWidth)))
		return b.String()
	}

	header := func(_ lipgloss.Style, text string) string { return m.styles.faint.Render(text) }
	lines := []string{line(header, "", "STATE", "KEY", "AGE", "WHY", "TITLE", m.styles.faint)}
	c := m.cursors[m.tab]
	for i := c.top; i < len(rows) && i < c.top+l.tableRows; i++ {
		row := rows[i]
		_, snoozed := m.snoozedUntil(row)
		paint := func(style lipgloss.Style, text string) string {
			if snoozed {
				style = m.styles.faint
			}
			if i == c.index {
				style = style.Background(m.styles.selectedBackground)
			}
			return style.Render(text)
		}
		mark := ""
		switch {
		case snoozed:
			mark = snoozedMark
		case m.changed[row.ID()]:
			mark = "•"
		}
		lines = append(lines, line(paint, mark, row.State.String(), row.Key, m.age(row), reasons[i], row.Title, m.styles.states[row.State]))
	}
	return lines
}

func (m Model) emptyText() string {
	switch {
	case m.phase == firstLoad:
		return "Loading…"
	case m.filter != "":
		return fmt.Sprintf("Nothing matches %q.", m.filter)
	case m.tab < len(m.snapshot.Tabs) && m.snapshot.Tabs[m.tab].Problem != "":
		return "This tab could not load. The problem is at the bottom."
	default:
		return "Nothing here."
	}
}

func (m Model) previewLines(l layout) []string {
	row, onRow := m.selected()
	if !onRow {
		return nil
	}
	head := m.styles.states[row.State].Render(row.State.String()) + gap + m.styles.bold.Render(row.Key)
	lines := []string{ansi.Truncate(head, l.previewWidth, "…")}
	why := strings.Join(row.Reasons, ", ")
	if until, snoozed := m.snoozedUntil(row); snoozed {
		why = "snoozed until " + until.Format(wakeFormat) + "\n" + why
	}
	for _, text := range []string{why, "", row.Preview} {
		style := m.styles.plain
		if len(lines) == 1 {
			style = m.styles.secondary
		}
		for wrapped := range strings.SplitSeq(ansi.Wrap(text, l.previewWidth, ""), "\n") {
			lines = append(lines, style.Render(wrapped))
		}
	}
	return lines[:min(len(lines), l.previewHeight)]
}

func (m Model) footer() []string {
	var problems []string
	add := func(text string) {
		problems = append(problems, strings.Split(ansi.Wrap(text, m.width, ""), "\n")...)
	}
	known := map[string]bool{}
	for _, problem := range slices.Concat(m.options.Problems, m.snapshot.Problems) {
		known[problem.Message] = true
		add(problem.String())
	}
	if m.tab < len(m.snapshot.Tabs) {
		// A tab that failed with its connection would say the same thing twice.
		if tab := m.snapshot.Tabs[m.tab]; tab.Problem != "" && !known[tab.Problem] {
			add("!  " + tab.Title + ": " + tab.Problem)
		}
	}
	if len(problems) > maxProblemLines {
		problems = problems[:maxProblemLines]
		problems[maxProblemLines-1] = ansi.Truncate(problems[maxProblemLines-1], max(0, m.width-2), "") + " …"
	}

	var lines []string
	for _, line := range problems {
		lines = append(lines, m.styles.problem.Render(line))
	}
	if m.notice != "" {
		lines = append(lines, m.styles.mark.Render(m.notice))
	}

	if m.mode == choosingSnooze {
		// On a narrow pane the choices need the whole line, so the status gives way.
		question := "Snooze " + m.toSnooze.Key + " until when?"
		return append(lines, m.styles.mark.Render(question), m.styles.mark.Render(snoozeChoices))
	}

	status := m.status()
	room := m.width - lipgloss.Width(status) - len(gap)
	left := m.styles.faint.Render(m.bottomHelp(room))
	switch {
	case m.mode == confirmingAutoMerge:
		left = m.styles.mark.Render("Enable auto-merge for " + m.toMerge.Key + "? y enables it, any other key cancels")
	case m.typingFilter:
		left = "/ " + m.filter + "█" + m.styles.faint.Render("   enter keep · esc clear")
	}
	if room < lipgloss.Width("/ █") {
		return append(lines, ansi.Truncate(left, m.width, "…"))
	}
	left = ansi.Truncate(left, room, "…")
	padding := strings.Repeat(" ", m.width-lipgloss.Width(left)-lipgloss.Width(status))
	return append(lines, left+padding+m.styles.secondary.Render(status))
}

func (m Model) status() string {
	var parts []string
	if m.filter != "" && !m.typingFilter {
		parts = append(parts, "filter: "+m.filter)
	}
	if count := m.snoozedCount(m.tab); count > 0 {
		parts = append(parts, fmt.Sprintf("%d snoozed", count))
	}
	switch {
	case m.phase == refreshingOneTab:
		parts = append(parts, "refreshing "+m.snapshot.Tabs[m.refreshingTab].Title+"…")
	case m.phase != idle || m.tab >= len(m.snapshot.Tabs):
		parts = append(parts, "refreshing…")
	default:
		parts = append(parts, m.snapshot.Tabs[m.tab].Taken.Format(time.TimeOnly))
	}
	return strings.Join(parts, " · ")
}

func (m Model) age(row attention.Row) string {
	if !row.HasReview() || row.Review.Updated.IsZero() {
		return ""
	}
	const day = 24 * time.Hour
	switch since := m.options.Now().Sub(row.Review.Updated); {
	case since < time.Minute:
		return "now"
	case since < time.Hour:
		return fmt.Sprintf("%dm", since/time.Minute)
	case since < day:
		return fmt.Sprintf("%dh", since/time.Hour)
	case since < 14*day:
		return fmt.Sprintf("%dd", since/day)
	case since < 60*day:
		return fmt.Sprintf("%dw", since/(7*day))
	case since < 365*day:
		return fmt.Sprintf("%dmo", since/(30*day))
	default:
		return fmt.Sprintf("%dy", since/(365*day))
	}
}

func fit(text string, width int) string {
	text = ansi.Truncate(text, width, "…")
	return text + strings.Repeat(" ", max(0, width-lipgloss.Width(text)))
}
