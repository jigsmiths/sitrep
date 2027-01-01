package tui

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/alert"
	"github.com/jigsmiths/sitrep/internal/board"
	"github.com/jigsmiths/sitrep/internal/config"
)

type alertsSentMsg struct{ err error }

var alertVariables = []string{"ALERT_TITLE", "ALERT_BODY", "STATE", "REASON", "TITLE"}

const alertCommandTimeout = 10 * time.Second

type loadKind int

const (
	firstSnapshot loadKind = iota
	laterSnapshot
)

func (m *Model) announce(kind loadKind) tea.Cmd {
	at := slices.IndexFunc(m.snapshot.Tabs, func(tab board.Tab) bool { return tab.Kind == config.TabAttention })
	if len(m.options.Alerts) == 0 || at < 0 {
		return nil
	}
	awake, _ := m.options.Snoozes.Split(m.snapshot.Tabs[at].Rows, m.options.Now())
	before := m.needsOfAwakeAttentionRows
	m.needsOfAwakeAttentionRows = alert.Seen(awake)
	if kind == firstSnapshot {
		return nil
	}

	var sends []func() error
	notify, run := m.options.Notify, m.options.RunAlertCommand
	for _, rule := range m.options.Alerts {
		for _, notice := range alert.Notices(alert.Choose(rule, before, awake)) {
			switch rule.Delivery {
			case config.AlertBySystem:
				sends = append(sends, func() error { return notify(notice) })
			case config.AlertByCommand:
				sends = append(sends, func() error { return run(rule.Command, alertEnvironment(notice)) })
			}
		}
	}
	if len(sends) == 0 {
		return nil
	}
	return func() tea.Msg {
		var failed error
		for _, send := range sends {
			failed = cmp.Or(failed, send())
		}
		return alertsSentMsg{failed}
	}
}

func alertEnvironment(notice alert.Notice) []string {
	var env []string
	values := map[string]string{"ALERT_TITLE": notice.Title, "ALERT_BODY": notice.Body}
	if notice.Kind == alert.AboutOneRow {
		row := notice.Rows[0]
		env = rowEnvironment(row, true)
		var reasons []string
		for _, need := range notice.NewNeeds {
			reasons = append(reasons, need.Reason)
		}
		values["STATE"] = notice.NewNeeds[0].State.String()
		values["REASON"] = strings.Join(reasons, ", ")
		values["TITLE"] = row.Title
	}
	for _, name := range alertVariables {
		if values[name] != "" {
			env = append(env, rowVariablePrefix+name+"="+values[name])
		}
	}
	return env
}

func RunAlertCommand(command string, env []string) error {
	cmd := shellCommand(command, env)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(alertCommandTimeout):
		_ = cmd.Process.Kill()
		return errors.New("the alert command ran longer than " + alertCommandTimeout.String())
	}
}
