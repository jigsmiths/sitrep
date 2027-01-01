package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/sitrep/internal/attention"
)

const twoConnections = `
connections:
  - name: code
    type: github
  - name: work
    type: linear
`

func TestLoadReadsAlerts(t *testing.T) {
	path := writeConfig(t, twoConnections+`
alerts:
  - connection: work
  - connection: code
    states: [reply, review]
    command: notify "$SITREP_ALERT_TITLE"
`)
	cfg, problems, err := Load(path)
	if err != nil || len(problems) != 0 {
		t.Fatalf("loading the config: %v, %v", err, problems)
	}

	if len(cfg.Alerts) != 2 {
		t.Fatalf("got %d alerts, want 2: %+v", len(cfg.Alerts), cfg.Alerts)
	}
	first := cfg.Alerts[0]
	if first.Connection != "work" || !slices.Equal(first.States, attention.States()) || first.Delivery != AlertBySystem {
		t.Errorf("the first alert: got %+v, want every state and the alert of the system", first)
	}
	second := cfg.Alerts[1]
	if second.Connection != "code" || second.Delivery != AlertByCommand || second.Command != `notify "$SITREP_ALERT_TITLE"` ||
		!slices.Equal(second.States, []attention.State{attention.Reply, attention.Review}) {
		t.Errorf("the second alert: got %+v", second)
	}
}

func TestLoadReadsHowAnAlertIsShown(t *testing.T) {
	path := writeConfig(t, twoConnections+`
alerts:
  - connection: work
    show: terminal
  - connection: code
    show: system
  - connection: code
    show: popup
  - connection: code
    show: terminal
    command: notify
`)
	cfg, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	if len(cfg.Alerts) != 2 || cfg.Alerts[0].Delivery != AlertByTerminal || cfg.Alerts[1].Delivery != AlertBySystem {
		t.Errorf("alerts: got %+v, want one by the terminal and one by the system", cfg.Alerts)
	}
	want := []string{
		`!  alert 3: unknown show "popup", so this entry is skipped: use system or terminal`,
		"!  alert 4: the entry has both show and command, so it is skipped: keep one of them",
	}
	if len(problems) != len(want) {
		t.Fatalf("got %d problems, want %d: %v", len(problems), len(want), problems)
	}
	for i, w := range want {
		if got := problems[i].String(); got != w {
			t.Errorf("problem %d:\n got %s\nwant %s", i+1, got, w)
		}
	}
}

func TestLoadWithoutAlertsHasNone(t *testing.T) {
	cfg, problems, err := Load(writeConfig(t, twoConnections))
	if err != nil || len(problems) != 0 || len(cfg.Alerts) != 0 {
		t.Errorf("got %+v, %v, %v", cfg.Alerts, problems, err)
	}
}

func TestLoadSkipsAWrongAlertAndKeepsTheOthers(t *testing.T) {
	path := writeConfig(t, twoConnections+`
alerts:
  - connection: chat
  - connection: code
    states: [urgent]
  - states: [reply]
  - just text
  - connection: work
`)
	cfg, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	if len(cfg.Alerts) != 1 || cfg.Alerts[0].Connection != "work" {
		t.Errorf("alerts: got %+v, want the one for work", cfg.Alerts)
	}
	want := []string{
		`!  alert 1: there is no connection "chat", so this entry is skipped: use one of code, work`,
		`!  alert 2: unknown state "urgent", so this entry is skipped: use one of closed, draft, fix, `,
		"!  alert 3: the entry has no connection: add connection: with the name of one",
		"!  alert 4: the entry is not an alert: give it a connection",
	}
	if len(problems) != len(want) {
		t.Fatalf("got %d problems, want %d: %v", len(problems), len(want), problems)
	}
	for i, w := range want {
		if got := problems[i].String(); !strings.HasPrefix(got, w) {
			t.Errorf("problem %d:\n got %s\nwant %s", i+1, got, w)
		}
	}
}

func TestLoadSaysWhenAlertsIsNotAList(t *testing.T) {
	cfg, problems, err := Load(writeConfig(t, twoConnections+"alerts: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := "!  alerts: the section is not a list, so there are no alerts: start each entry with - connection:"
	if len(cfg.Alerts) != 0 || len(problems) != 1 || problems[0].String() != want {
		t.Errorf("got %+v and %v", cfg.Alerts, problems)
	}
}
