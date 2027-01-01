package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/config"
)

func keysWithOneCommandAndOneRemap() config.Keys {
	return config.Keys{
		Actions:  map[string]config.Action{"x": config.ActionDiff},
		Commands: map[string]config.Command{"J": {Name: "jump", Text: "~/bin/jump.sh"}},
	}
}

func helpRow(keys, does string) string {
	const keyColumn = 17
	return keys + strings.Repeat(" ", keyColumn-len(keys)) + does
}

func lastLine(screen string) string {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	return lines[len(lines)-1]
}

func TestTheBottomLineStartsWithYourCommandsAndShowsTheKeysInEffect(t *testing.T) {
	noError := error(nil)
	h, _ := startWithKeys(t, keysWithOneCommandAndOneRemap(), &noError, twoTabs())
	h.send(tea.WindowSizeMsg{Width: 260, Height: 30})

	bottom := lastLine(h.screen())

	if !strings.HasPrefix(bottom, "J jump · enter open · s snooze · r refresh · t threads · x diff · ") {
		t.Errorf("the line does not start with the command and the keys in effect:\n%s", bottom)
	}
	if strings.Contains(bottom, "d diff") || !strings.Contains(bottom, " · / filter · q quit · ? help") {
		t.Errorf("the line shows a default key that was remapped, or does not end with the fixed keys:\n%s", bottom)
	}
}

func TestANarrowBottomLineDropsWholeEntriesAndKeepsHelp(t *testing.T) {
	noError := error(nil)
	h, _ := startWithKeys(t, keysWithOneCommandAndOneRemap(), &noError, twoTabs())
	h.send(tea.WindowSizeMsg{Width: 60, Height: 30})

	bottom := lastLine(h.screen())

	if !strings.HasPrefix(bottom, "J jump · enter open · s snooze · ") || !strings.Contains(bottom, " · ? help ") || strings.Contains(bottom, "…") {
		t.Errorf("the narrow line cuts an entry or loses the help key:\n%s", bottom)
	}
	if strings.Contains(bottom, "q quit") {
		t.Errorf("the narrow line still has its last entries:\n%s", bottom)
	}
}

func TestQuestionMarkShowsEveryKeyAndEscGoesBack(t *testing.T) {
	noError := error(nil)
	h, _ := startWithKeys(t, keysWithOneCommandAndOneRemap(), &noError, twoTabs())

	h.send(tea.WindowSizeMsg{Width: 120, Height: 50})
	h.press("?")

	screen := h.screen()
	for _, want := range []string{
		" Keys",
		"Your commands",
		helpRow("J", "jump: ~/bin/jump.sh"),
		"Move",
		helpRow("j, down", "Move down"),
		helpRow("shift+tab, left", "Go to the previous tab"),
		"Open",
		helpRow("enter", "Open what needs you in the browser"),
		"Pull request",
		helpRow("x, d", "Show the diff"),
		"Snooze",
		helpRow("s", "Snooze the row, or wake a snoozed row"),
		"Refresh and view",
		"Always the same",
		helpRow("?", "Show this list"),
		helpRow("q", "Quit"),
	} {
		if !strings.Contains(screen, want) {
			t.Errorf("the list has no %q:\n%s", want, screen)
		}
	}

	h.press("esc")
	if screen := h.screen(); !strings.Contains(screen, "STATE") || strings.Contains(screen, "Your commands") {
		t.Errorf("esc does not go back to the table:\n%s", screen)
	}
}

func TestTheListLeavesOutCommandsWhenThereAreNone(t *testing.T) {
	h := start(t, 120, 40, twoTabs())

	h.press("?")

	if screen := h.screen(); strings.Contains(screen, "Your commands") || !strings.Contains(screen, "  "+helpRow("d", "Show the diff")) {
		t.Errorf("the list without commands is wrong:\n%s", screen)
	}
}

func TestEveryBuiltInActionIsInTheHelp(t *testing.T) {
	described := map[config.Action]bool{}
	for _, entry := range actionHelpInBottomLineOrder {
		described[entry.action] = true
	}
	for _, name := range config.ActionNames() {
		if action, _ := config.ActionNamed(name); !described[action] {
			t.Errorf("the action %s is not in the help", name)
		}
	}
}
