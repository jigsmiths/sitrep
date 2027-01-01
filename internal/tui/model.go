// Package tui is the interactive view.
package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/alert"
	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/board"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/snooze"
	"github.com/jigsmiths/sitrep/internal/source"
)

type Options struct {
	Load    func(ctx context.Context, previous board.Snapshot) board.Snapshot
	LoadTab func(ctx context.Context, previous board.Snapshot, tab int) board.Snapshot
	Open    func(url string) error

	Threads         func(ctx context.Context, r source.Review) ([]source.Discussion, error)
	Diff            func(ctx context.Context, r source.Review) (string, error)
	EnableAutoMerge func(ctx context.Context, r source.Review) error

	Keys       config.Keys
	RunCommand func(command string, rowEnv []string, done func(error) tea.Msg) tea.Cmd

	Snoozes *snooze.Set

	Alerts          []config.Alert
	Notify          func(alert.Notice) error
	RunAlertCommand func(command string, env []string) error

	Now      func() time.Time
	Refresh  time.Duration
	Titles   []string         // shown before the first snapshot
	Problems []config.Problem // from startup, so no refresh mends them
}

type phase int

const (
	firstLoad phase = iota
	idle
	refreshing
	refreshingOnRequest
	refreshingOneTab
)

type mode int

const (
	browsing mode = iota
	reading
	confirmingAutoMerge
	choosingSnooze
)

type Model struct {
	ctx     context.Context
	options Options
	keys    map[string]config.Action
	styles  styles
	width   int
	height  int

	mode     mode
	reader   reader
	toMerge  source.Review // only while mode is confirmingAutoMerge
	toSnooze attention.Row

	snapshot      board.Snapshot
	phase         phase
	refreshingTab int

	tab          int
	cursors      []cursor
	filter       string
	typingFilter bool
	showPreview  bool
	showSnoozed  bool
	notice       string // the answer to the last key, until the next key

	needsOfAwakeAttentionRows     alert.NeedsByRowID
	connectionsThatFailedLastTime []string
	paneFocus                     paneFocus
	terminalAlertsWhileAway       []alert.Notice

	seen    map[string]string // each row's state and reasons in the snapshot, by row id
	changed map[string]bool   // rows that differ from the snapshot before, until the cursor has left them
}

type cursor struct {
	index int
	id    string // the row under the cursor, so a refresh that moves the row moves the cursor
	top   int
}

func New(ctx context.Context, options Options) Model {
	tabs := make([]board.Tab, len(options.Titles))
	for i, title := range options.Titles {
		tabs[i].Title = title
	}
	return Model{
		ctx:         ctx,
		options:     options,
		keys:        actionKeys(options.Keys),
		styles:      newStyles(true),
		snapshot:    board.Snapshot{Tabs: tabs},
		cursors:     make([]cursor, len(tabs)),
		showPreview: true,
		changed:     map[string]bool{},
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.load(), m.tick(), tea.RequestBackgroundColor)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	updated, cmd := m.update(msg)
	next := updated.(Model)
	next.leaveATabThatGotHidden()
	return next, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scroll()
		m.wrapReader()
	case tea.BackgroundColorMsg:
		m.styles = newStyles(msg.IsDark())
	case tickMsg:
		if m.phase != idle {
			return m, m.tick()
		}
		m.phase = refreshing
		return m, tea.Batch(m.tick(), m.load())
	case snapshotMsg:
		asked, tab := m.phase, m.refreshingTab
		fresh := m.apply(msg.snapshot)
		switch asked {
		case refreshingOneTab:
			m.notice = refreshedNotice(msg.snapshot.Tabs[tab].Title, msg.snapshot, []board.Tab{msg.snapshot.Tabs[tab]}, fresh)
		case refreshingOnRequest:
			m.notice = refreshedNotice("Everything", msg.snapshot, msg.snapshot.Tabs, fresh)
		}
		if asked == firstLoad {
			return m, m.announce(firstSnapshot)
		}
		return m, m.announce(laterSnapshot)
	case alertsSentMsg:
		if msg.err != nil {
			m.notice = "An alert could not be sent: " + msg.err.Error()
		}
	case tea.BlurMsg:
		m.onBlur()
	case tea.FocusMsg:
		m.onFocus()
	case openedMsg:
		if msg.err != nil {
			m.notice = "Cannot open the link: " + msg.err.Error()
		}
	case threadsMsg:
		switch {
		case msg.err != nil:
			m.notice = fmt.Sprintf("Cannot show the threads of %s: %v", msg.key, msg.err)
		case len(msg.discussions) == 0:
			m.notice = msg.key + " has no unresolved threads"
		default:
			m.notice = ""
			m.openReader(threadsTitle(msg.key, msg.discussions), threadLines(msg.discussions))
		}
	case diffMsg:
		switch {
		case msg.err != nil:
			m.notice = fmt.Sprintf("Cannot show the diff of %s: %v", msg.key, msg.err)
		case strings.TrimSpace(msg.diff) == "":
			m.notice = msg.key + " has an empty diff"
		default:
			m.notice = ""
			m.openReader(msg.key+" · diff", diffLines(msg.diff))
		}
	case autoMergeMsg:
		if msg.err != nil {
			m.notice = fmt.Sprintf("Cannot enable auto-merge for %s: %v", msg.key, msg.err)
			return m, nil
		}
		m.notice = "Auto-merge is enabled for " + msg.key
		if m.phase == idle {
			m.phase = refreshing
			return m, m.load()
		}
	case commandDoneMsg:
		if msg.err != nil {
			m.notice = fmt.Sprintf("%s failed: %v", msg.name, msg.err)
			return m, nil
		}
		m.notice = msg.name + " is done"
	case tea.KeyPressMsg:
		return m.onKey(msg)
	}
	return m, nil
}

func (m Model) onKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.notice = ""
	name := msg.String()
	switch {
	case name == config.KeyInterrupt:
		return m, tea.Quit
	case m.mode == reading:
		m.onReaderKey(name)
		return m, nil
	case m.mode == confirmingAutoMerge:
		m.mode = browsing
		if name != config.KeyConfirm {
			m.notice = "Auto-merge is not enabled for " + m.toMerge.Key
			return m, nil
		}
		m.notice = "Enabling auto-merge for " + m.toMerge.Key + "…"
		return m, m.enableAutoMerge(m.toMerge)
	case m.mode == choosingSnooze:
		return m.onSnoozeKey(name)
	case m.typingFilter:
		m.onFilterKey(name, tea.Key(msg).Text)
		return m, nil
	}

	switch name {
	case config.KeyQuit:
		return m, tea.Quit
	case config.KeyFilter:
		m.typingFilter = true
		return m, nil
	case config.KeyLeave:
		m.filter = ""
		m.restoreCursors()
		return m, nil
	case config.KeyHelp:
		m.openReader(helpTitle, m.helpLines())
		return m, nil
	}

	row, onRow := m.selected()
	if command, configured := m.options.Keys.Commands[name]; configured {
		return m, m.options.RunCommand(command.Text, rowEnvironment(row, onRow), func(err error) tea.Msg {
			return commandDoneMsg{command.Name, err}
		})
	}
	action := m.keys[name]
	switch action {
	case config.ActionDown:
		m.moveTo(m.index() + 1)
	case config.ActionUp:
		m.moveTo(m.index() - 1)
	case config.ActionTop:
		m.moveTo(0)
	case config.ActionBottom:
		m.moveTo(len(m.visible(m.tab)) - 1)
	case config.ActionNextTab:
		m.switchTab(1)
	case config.ActionPreviousTab:
		m.switchTab(-1)
	case config.ActionRefreshTab:
		if m.phase == idle && m.tab < len(m.snapshot.Tabs) {
			m.phase, m.refreshingTab = refreshingOneTab, m.tab
			return m, m.loadTab(m.tab)
		}
	case config.ActionRefreshAll:
		if m.phase == idle {
			m.phase = refreshingOnRequest
			return m, m.load()
		}
	case config.ActionTogglePreview:
		m.showPreview = !m.showPreview
		m.scroll()
	case config.ActionOpen:
		if onRow {
			return m.follow(row, row.OpenURL, "link")
		}
	case config.ActionOpenReview:
		if onRow {
			return m.follow(row, row.Review.URL, "review")
		}
	case config.ActionOpenTicket:
		if onRow {
			return m.follow(row, row.Ticket.URL, "ticket")
		}
	case config.ActionThreads, config.ActionDiff, config.ActionAutoMerge:
		if onRow {
			return m.act(action, row)
		}
	case config.ActionSnooze:
		if onRow {
			return m.snoozeOrWake(row), nil
		}
	case config.ActionShowSnoozed:
		m.showSnoozed = !m.showSnoozed
		m.restoreCursors()
	}
	return m, nil
}

func (m Model) act(action config.Action, row attention.Row) (tea.Model, tea.Cmd) {
	review := row.Review
	if !row.HasReview() {
		m.notice = "This row has no review"
		return m, nil
	}
	switch action {
	case config.ActionThreads:
		m.notice = "Loading the threads of " + review.Key + "…"
		return m, m.threads(review)
	case config.ActionDiff:
		m.notice = "Loading the diff of " + review.Key + "…"
		return m, m.diff(review)
	}
	switch review.Status {
	case source.StatusMerged:
		m.notice = review.Key + " is merged"
	case source.StatusClosed:
		m.notice = review.Key + " is closed"
	default:
		m.mode, m.toMerge = confirmingAutoMerge, review
	}
	return m, nil
}

func (m Model) follow(row attention.Row, url, what string) (tea.Model, tea.Cmd) {
	if url == "" {
		m.notice = "This row has no " + what
		return m, nil
	}
	delete(m.changed, row.ID())
	return m, m.open(url)
}

func (m *Model) onFilterKey(name, text string) {
	switch name {
	case "enter":
		m.typingFilter = false
	case config.KeyLeave:
		m.typingFilter = false
		m.filter = ""
	case "backspace":
		_, size := utf8.DecodeLastRuneInString(m.filter)
		m.filter = m.filter[:len(m.filter)-size]
	default:
		m.filter += text
	}
	m.restoreCursors()
}

// A refresh with a problem gets no notice, because the problem is on screen.
func refreshedNotice(subject string, snapshot board.Snapshot, refreshed []board.Tab, fresh map[string]bool) string {
	if len(snapshot.Problems) > 0 {
		return ""
	}
	counted := map[string]bool{}
	for _, tab := range refreshed {
		if tab.Problem != "" {
			return ""
		}
		for _, row := range tab.Rows {
			if fresh[row.ID()] {
				counted[row.ID()] = true
			}
		}
	}
	if len(counted) == 0 {
		return subject + " refreshed: no changes"
	}
	return fmt.Sprintf("%s refreshed: %d %s changed", subject, len(counted), plural(len(counted), "row", "rows"))
}

// apply gives the rows that differ from the snapshot before, by row id.
func (m *Model) apply(snapshot board.Snapshot) (fresh map[string]bool) {
	fresh = map[string]bool{}
	seen := map[string]string{}
	for _, tab := range snapshot.Tabs {
		for _, row := range tab.Rows {
			seen[row.ID()] = row.StateAndReasons()
		}
	}
	if m.phase != firstLoad {
		for id, now := range seen {
			if before, known := m.seen[id]; !known || before != now {
				m.changed[id], fresh[id] = true, true
			}
		}
	}
	for id := range m.changed {
		if _, present := seen[id]; !present {
			delete(m.changed, id)
		}
	}
	m.seen, m.snapshot, m.phase = seen, snapshot, idle
	if len(m.cursors) != len(snapshot.Tabs) {
		m.cursors = make([]cursor, len(snapshot.Tabs))
		m.tab = max(0, min(m.tab, len(snapshot.Tabs)-1))
	}
	m.restoreCursors()
	return fresh
}

func (m Model) visible(tab int) []attention.Row {
	if tab >= len(m.snapshot.Tabs) {
		return nil
	}
	rows := m.snapshot.Tabs[tab].Rows
	switch {
	case m.listsOnlySnoozed(tab):
		_, rows = m.options.Snoozes.Split(rows, m.options.Now())
	case m.hidesSnoozed(tab):
		rows, _ = m.options.Snoozes.Split(rows, m.options.Now())
	}
	if m.filter == "" {
		return rows
	}
	wanted := strings.ToLower(m.filter)
	var matching []attention.Row
	for _, row := range rows {
		text := []string{row.State.String(), row.Key, row.Title, row.Review.Repo, row.Review.Author, row.Ticket.Status}
		if strings.Contains(strings.ToLower(strings.Join(append(text, row.Reasons...), "\n")), wanted) {
			matching = append(matching, row)
		}
	}
	return matching
}

func (m Model) index() int {
	if m.tab >= len(m.cursors) {
		return 0
	}
	return m.cursors[m.tab].index
}

func (m Model) selected() (attention.Row, bool) {
	rows := m.visible(m.tab)
	if m.index() >= len(rows) {
		return attention.Row{}, false
	}
	return rows[m.index()], true
}

func (m *Model) moveTo(index int) {
	rows := m.visible(m.tab)
	index = max(0, min(index, len(rows)-1))
	if len(rows) == 0 || index == m.index() {
		return
	}
	m.leaveRow()
	m.cursors[m.tab].index, m.cursors[m.tab].id = index, rows[index].ID()
	m.scroll()
}

func (m *Model) switchTab(step int) {
	count := len(m.snapshot.Tabs)
	if count < 2 {
		return
	}
	m.leaveRow()
	for range count {
		m.tab = (m.tab + step + count) % count
		if !m.isHiddenTab(m.tab) {
			break
		}
	}
	m.scroll()
}

func (m *Model) leaveATabThatGotHidden() {
	if !m.isHiddenTab(m.tab) {
		return
	}
	isAttention := func(tab board.Tab) bool { return tab.Kind == config.TabAttention }
	m.tab = max(0, slices.IndexFunc(m.snapshot.Tabs, isAttention))
	m.scroll()
}

func (m *Model) leaveRow() {
	if row, onRow := m.selected(); onRow {
		delete(m.changed, row.ID())
	}
}

// A cursor whose row is gone goes to the nearest row.
func (m *Model) restoreCursors() {
	for i := range m.cursors {
		rows := m.visible(i)
		c := &m.cursors[i]
		if at := slices.IndexFunc(rows, func(row attention.Row) bool { return row.ID() == c.id }); at >= 0 {
			c.index = at
		}
		c.index = max(0, min(c.index, len(rows)-1))
		c.id = ""
		if len(rows) > 0 {
			c.id = rows[c.index].ID()
		}
	}
	m.scroll()
}

func (m *Model) scroll() {
	if m.tab >= len(m.cursors) {
		return
	}
	c := &m.cursors[m.tab]
	fits := max(1, m.layout().tableRows)
	c.top = max(c.index-fits+1, min(c.top, c.index))
}
