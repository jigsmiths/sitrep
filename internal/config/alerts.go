package config

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/jigsmiths/sitrep/internal/attention"
)

type AlertDelivery int

const (
	AlertBySystem AlertDelivery = iota
	AlertByCommand
	AlertByTerminal
)

const (
	showBySystem   = "system"
	showByTerminal = "terminal"
)

type Alert struct {
	Connection string
	States     []attention.State
	Delivery   AlertDelivery
	Command    string // for AlertByCommand
}

func readAlerts(section yaml.Node, connections []string) ([]Alert, []Problem) {
	if section.IsZero() {
		return nil, nil
	}
	var nodes []yaml.Node
	if err := section.Decode(&nodes); err != nil {
		return nil, []Problem{{"alerts", "the section is not a list, so there are no alerts: start each entry with - connection:"}}
	}
	var alerts []Alert
	var problems []Problem
	for i, node := range nodes {
		alert, err := readAlert(node, connections)
		if err != nil {
			problems = append(problems, Problem{fmt.Sprintf("alert %d", i+1), err.Error()})
			continue
		}
		alerts = append(alerts, alert)
	}
	return alerts, problems
}

func readAlert(node yaml.Node, connections []string) (Alert, error) {
	var entry struct {
		Connection string   `yaml:"connection"`
		States     []string `yaml:"states"`
		Command    string   `yaml:"command"`
		Show       string   `yaml:"show"`
	}
	if err := node.Decode(&entry); err != nil {
		return Alert{}, fmt.Errorf("the entry is not an alert: give it a connection")
	}
	switch {
	case entry.Connection == "":
		return Alert{}, fmt.Errorf("the entry has no connection: add connection: with the name of one")
	case !slices.Contains(connections, entry.Connection):
		return Alert{}, fmt.Errorf("there is no connection %q, so this entry is skipped: use one of %s",
			entry.Connection, strings.Join(slices.Sorted(slices.Values(connections)), ", "))
	}

	alert := Alert{Connection: entry.Connection}
	command := strings.TrimSpace(entry.Command)
	switch {
	case command != "" && entry.Show != "":
		return Alert{}, fmt.Errorf("the entry has both show and command, so it is skipped: keep one of them")
	case command != "":
		alert.Delivery, alert.Command = AlertByCommand, command
	case entry.Show == showByTerminal:
		alert.Delivery = AlertByTerminal
	case entry.Show != "" && entry.Show != showBySystem:
		return Alert{}, fmt.Errorf("unknown show %q, so this entry is skipped: use %s or %s", entry.Show, showBySystem, showByTerminal)
	}
	if len(entry.States) == 0 {
		alert.States = attention.States()
	}
	for _, name := range entry.States {
		state, known := attention.StateNamed(name)
		if !known {
			return Alert{}, fmt.Errorf("unknown state %q, so this entry is skipped: use one of %s",
				name, strings.Join(attention.StateNames(), ", "))
		}
		alert.States = append(alert.States, state)
	}
	return alert, nil
}
