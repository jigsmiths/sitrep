package config

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Action int

const (
	ActionInvalid Action = iota
	ActionDown
	ActionUp
	ActionTop
	ActionBottom
	ActionNextTab
	ActionPreviousTab
	ActionRefreshTab
	ActionRefreshAll
	ActionTogglePreview
	ActionOpen
	ActionOpenReview
	ActionOpenTicket
	ActionThreads
	ActionDiff
	ActionAutoMerge
	ActionSnooze
	ActionShowSnoozed
)

var actions = map[string]Action{
	"down":           ActionDown,
	"up":             ActionUp,
	"top":            ActionTop,
	"bottom":         ActionBottom,
	"next_tab":       ActionNextTab,
	"previous_tab":   ActionPreviousTab,
	"refresh_tab":    ActionRefreshTab,
	"refresh_all":    ActionRefreshAll,
	"toggle_preview": ActionTogglePreview,
	"open":           ActionOpen,
	"open_review":    ActionOpenReview,
	"open_ticket":    ActionOpenTicket,
	"threads":        ActionThreads,
	"diff":           ActionDiff,
	"auto_merge":     ActionAutoMerge,
	"snooze":         ActionSnooze,
	"show_snoozed":   ActionShowSnoozed,
}

func ActionNames() []string {
	return slices.Sorted(maps.Keys(actions))
}

func ActionNamed(name string) (Action, bool) {
	action, known := actions[name]
	return action, known
}

// A key is named as Bubble Tea names it, such as w, G or ctrl+e.
const (
	KeyQuit      = "q"
	KeyInterrupt = "ctrl+c"
	KeyFilter    = "/"
	KeyLeave     = "esc"
	KeyConfirm   = "y"
	KeyHelp      = "?"
)

var reservedKeys = []string{KeyQuit, KeyInterrupt, KeyFilter, KeyLeave, KeyConfirm, KeyHelp}

func ReservedKey(key string) bool {
	return slices.Contains(reservedKeys, key)
}

type Command struct {
	Name string
	Text string
}

type Keys struct {
	Actions  map[string]Action
	Commands map[string]Command
}

func readKeys(section yaml.Node) (Keys, []Problem) {
	keys := Keys{Actions: map[string]Action{}, Commands: map[string]Command{}}
	if section.IsZero() {
		return keys, nil
	}
	var nodes []yaml.Node
	if err := section.Decode(&nodes); err != nil {
		return keys, []Problem{{"keys", "the section is not a list, so no key changes: start each entry with - key:"}}
	}
	var problems []Problem
	takenBy := map[string]string{}
	for i, node := range nodes {
		position := fmt.Sprintf("key %d", i+1)
		key, addTo, err := readKey(node)
		if err == nil && takenBy[key] != "" {
			err = fmt.Errorf("the key %q is already taken by %s, so this entry is skipped: give it its own key", key, takenBy[key])
		}
		if err != nil {
			problems = append(problems, Problem{position, err.Error()})
			continue
		}
		takenBy[key] = position
		addTo(keys)
	}
	return keys, problems
}

func readKey(node yaml.Node) (key string, addTo func(Keys), err error) {
	var entry struct {
		Key     string `yaml:"key"`
		Action  string `yaml:"action"`
		Name    string `yaml:"name"`
		Command string `yaml:"command"`
	}
	if err := node.Decode(&entry); err != nil {
		return "", nil, fmt.Errorf("the entry is not a key: give it a key and an action or a command")
	}
	command := strings.TrimSpace(entry.Command)
	switch {
	case entry.Key == "":
		return "", nil, fmt.Errorf("the entry has no key: add key: to it")
	case ReservedKey(entry.Key):
		return "", nil, fmt.Errorf("the key %q cannot change: use another key", entry.Key)
	case entry.Action != "" && command != "":
		return "", nil, fmt.Errorf("the entry has both an action and a command: keep one of them")
	case entry.Action == "" && command == "":
		return "", nil, fmt.Errorf("the entry has no action and no command: add one of them")
	case command != "":
		run := Command{Name: cmp.Or(entry.Name, command), Text: command}
		return entry.Key, func(keys Keys) { keys.Commands[entry.Key] = run }, nil
	}
	action, known := actions[entry.Action]
	if !known {
		return "", nil, fmt.Errorf("unknown action %q: use one of %s", entry.Action, strings.Join(ActionNames(), ", "))
	}
	return entry.Key, func(keys Keys) { keys.Actions[entry.Key] = action }, nil
}
