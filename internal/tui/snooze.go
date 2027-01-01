package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/config"
)

var snoozeHoursOfKey = map[string]time.Duration{"1": time.Hour, "2": 2 * time.Hour, "3": 3 * time.Hour}

const (
	keySnoozeTomorrow = "d"
	keySnoozeWeek     = "w"

	tomorrowWakeHour = 9
	week             = 7 * 24 * time.Hour
	wakeFormat       = "Mon 2 Jan 15:04"

	snoozeChoices = "1 2 3 hours · d until 09:00 tomorrow · w 1 week · any other key cancels"
	snoozedMark   = "z"
)

func snoozeUntil(key string, now time.Time) (until time.Time, chosen bool) {
	if hours, isHourKey := snoozeHoursOfKey[key]; isHourKey {
		return now.Add(hours), true
	}
	switch key {
	case keySnoozeTomorrow:
		return time.Date(now.Year(), now.Month(), now.Day()+1, tomorrowWakeHour, 0, 0, 0, now.Location()), true
	case keySnoozeWeek:
		return now.Add(week), true
	}
	return time.Time{}, false
}

func (m Model) snoozeOrWake(row attention.Row) Model {
	if _, snoozed := m.snoozedUntil(row); !snoozed {
		m.mode, m.toSnooze = choosingSnooze, row
		return m
	}
	m.notice = row.Key + " is awake"
	if err := m.options.Snoozes.Wake(row); err != nil {
		m.notice += ", but only until sitrep stops: " + err.Error()
	}
	return m
}

func (m Model) onSnoozeKey(name string) (tea.Model, tea.Cmd) {
	m.mode = browsing
	row := m.toSnooze
	until, chosen := snoozeUntil(name, m.options.Now())
	if !chosen {
		m.notice = row.Key + " is not snoozed"
		return m, nil
	}
	m.notice = row.Key + " is snoozed until " + until.Format(wakeFormat)
	if err := m.options.Snoozes.Snooze(row, until); err != nil {
		m.notice += ", but only until sitrep stops: " + err.Error()
	}
	delete(m.changed, row.ID())
	m.restoreCursors()
	return m, nil
}

func (m Model) snoozedUntil(row attention.Row) (time.Time, bool) {
	return m.options.Snoozes.Until(row, m.options.Now())
}

func (m Model) leavesOutSnoozed(tab int) bool {
	return tab < len(m.snapshot.Tabs) && m.snapshot.Tabs[tab].Kind == config.TabAttention
}

func (m Model) listsOnlySnoozed(tab int) bool {
	return tab < len(m.snapshot.Tabs) && m.snapshot.Tabs[tab].Kind == config.TabSnoozed
}

func (m Model) isHiddenTab(tab int) bool {
	if !m.listsOnlySnoozed(tab) {
		return false
	}
	_, snoozed := m.options.Snoozes.Split(m.snapshot.Tabs[tab].Rows, m.options.Now())
	return len(snoozed) == 0
}

func (m Model) hidesSnoozed(tab int) bool {
	return !m.showSnoozed && m.leavesOutSnoozed(tab)
}

func (m Model) snoozedCount(tab int) int {
	if !m.leavesOutSnoozed(tab) {
		return 0
	}
	_, snoozed := m.options.Snoozes.Split(m.snapshot.Tabs[tab].Rows, m.options.Now())
	return len(snoozed)
}
