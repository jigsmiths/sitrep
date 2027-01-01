package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

type lineKind int

const (
	plainLine lineKind = iota
	headingLine
	faintLine
	urgentLine
	addedLine
	removedLine
	hunkLine
)

type readerLine struct {
	text   string
	kind   lineKind
	indent int
}

type reader struct {
	title   string
	lines   []readerLine
	wrapped []readerLine
	top     int
}

const (
	readerHelp      = "↑↓ scroll · space page · g top · G bottom · esc back"
	readerHeadLines = 2
	commentIndent   = 2
	tabStop         = "    "
)

func (m Model) readerRows() int {
	const footerLines = 1
	return max(1, m.height-readerHeadLines-footerLines)
}

func (m *Model) openReader(title string, lines []readerLine) {
	m.mode = reading
	m.reader = reader{title: title, lines: lines}
	m.wrapReader()
}

func (m *Model) wrapReader() {
	r := &m.reader
	r.wrapped = r.wrapped[:0]
	for _, line := range r.lines {
		room := max(1, m.width-line.indent)
		for part := range strings.SplitSeq(ansi.Wrap(line.text, room, ""), "\n") {
			r.wrapped = append(r.wrapped, readerLine{part, line.kind, line.indent})
		}
	}
	m.scrollReader(0)
}

func (m *Model) scrollReader(by int) {
	last := max(0, len(m.reader.wrapped)-m.readerRows())
	m.reader.top = max(0, min(m.reader.top+by, last))
}

func (m *Model) onReaderKey(name string) {
	switch name {
	case config.KeyLeave, config.KeyQuit:
		m.mode = browsing
		m.reader = reader{}
	case "j", "down":
		m.scrollReader(1)
	case "k", "up":
		m.scrollReader(-1)
	case "space", "pgdown":
		m.scrollReader(m.readerRows())
	case "pgup":
		m.scrollReader(-m.readerRows())
	case "g", "home":
		m.scrollReader(-len(m.reader.wrapped))
	case "G", "end":
		m.scrollReader(len(m.reader.wrapped))
	}
}

func (m Model) renderReader() string {
	r := m.reader
	rows := m.readerRows()
	end := min(len(r.wrapped), r.top+rows)
	styleOf := map[lineKind]lipgloss.Style{
		plainLine:   m.styles.plain,
		headingLine: m.styles.bold,
		faintLine:   m.styles.faint,
		urgentLine:  m.styles.problem.Bold(true),
		addedLine:   m.styles.plain.Foreground(green),
		removedLine: m.styles.plain.Foreground(red),
		hunkLine:    m.styles.plain.Foreground(cyan),
	}

	lines := []string{m.styles.bold.Render(" " + r.title), m.styles.faint.Render(strings.Repeat("─", m.width))}
	for _, line := range r.wrapped[r.top:end] {
		lines = append(lines, strings.Repeat(" ", line.indent)+styleOf[line.kind].Render(line.text))
	}

	position := fmt.Sprintf("%d-%d of %d", r.top+1, end, len(r.wrapped))
	left := ansi.Truncate(readerHelp, max(0, m.width-lipgloss.Width(position)-len(gap)), "…")
	padding := strings.Repeat(" ", max(0, m.width-lipgloss.Width(left)-lipgloss.Width(position)))
	footer := m.styles.faint.Render(left) + padding + m.styles.secondary.Render(position)
	return strings.Join(m.fitToTerminal(lines, []string{footer}), "\n")
}

func threadsTitle(key string, discussions []source.Discussion) string {
	owed := 0
	for _, d := range discussions {
		if owesReply(d) {
			owed++
		}
	}
	title := fmt.Sprintf("%s · %d unresolved %s", key, len(discussions), plural(len(discussions), "thread", "threads"))
	if owed > 0 {
		title += fmt.Sprintf(", %d %s your reply", owed, plural(owed, "needs", "need"))
	}
	return title
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

func owesReply(d source.Discussion) bool {
	return len(d.Comments) > 0 && !d.Comments[len(d.Comments)-1].Mine
}

func owedFirst(a, b source.Discussion) int {
	switch {
	case owesReply(a) == owesReply(b):
		return 0
	case owesReply(a):
		return -1
	}
	return 1
}

func threadLines(discussions []source.Discussion) []readerLine {
	ordered := slices.Clone(discussions)
	slices.SortStableFunc(ordered, owedFirst)

	var lines []readerLine
	for i, d := range ordered {
		if i > 0 {
			lines = append(lines, readerLine{})
		}
		head := readerLine{"you spoke last  " + withoutControlCodes(d.Location), headingLine, 0}
		if owesReply(d) {
			head = readerLine{"NEEDS YOUR REPLY  " + withoutControlCodes(d.Location), urgentLine, 0}
		}
		lines = append(lines, head)
		if len(d.Comments) > 0 && d.Comments[len(d.Comments)-1].URL != "" {
			lines = append(lines, readerLine{withoutControlCodes(d.Comments[len(d.Comments)-1].URL), faintLine, 0})
		}
		for _, comment := range d.Comments {
			body := strings.Join(strings.Fields(comment.Body), " ")
			lines = append(lines, readerLine{withoutControlCodes(comment.Author + ": " + body), plainLine, commentIndent})
		}
	}
	return lines
}

func diffLines(diff string) []readerLine {
	var lines []readerLine
	for text := range strings.SplitSeq(strings.TrimRight(diff, "\n"), "\n") {
		kind := plainLine
		switch {
		case strings.HasPrefix(text, "diff "):
			kind = headingLine
		case strings.HasPrefix(text, "+++"), strings.HasPrefix(text, "---"), strings.HasPrefix(text, "index "):
			kind = faintLine
		case strings.HasPrefix(text, "@@"):
			kind = hunkLine
		case strings.HasPrefix(text, "+"):
			kind = addedLine
		case strings.HasPrefix(text, "-"):
			kind = removedLine
		}
		lines = append(lines, readerLine{withoutControlCodes(text), kind, 0})
	}
	return lines
}

func withoutControlCodes(text string) string {
	text = strings.ReplaceAll(text, "\t", tabStop)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}
