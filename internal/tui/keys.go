package tui

import (
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/config"
)

var defaultKeys = map[string]config.Action{
	"j":         config.ActionDown,
	"down":      config.ActionDown,
	"k":         config.ActionUp,
	"up":        config.ActionUp,
	"g":         config.ActionTop,
	"home":      config.ActionTop,
	"G":         config.ActionBottom,
	"end":       config.ActionBottom,
	"tab":       config.ActionNextTab,
	"right":     config.ActionNextTab,
	"shift+tab": config.ActionPreviousTab,
	"left":      config.ActionPreviousTab,
	"r":         config.ActionRefreshTab,
	"R":         config.ActionRefreshAll,
	"P":         config.ActionTogglePreview,
	"enter":     config.ActionOpen,
	"p":         config.ActionOpenReview,
	"l":         config.ActionOpenTicket,
	"t":         config.ActionThreads,
	"d":         config.ActionDiff,
	"M":         config.ActionAutoMerge,
	"s":         config.ActionSnooze,
	"S":         config.ActionShowSnoozed,
}

func actionKeys(configured config.Keys) map[string]config.Action {
	keys := maps.Clone(defaultKeys)
	maps.Copy(keys, configured.Actions)
	for key := range configured.Commands {
		delete(keys, key)
	}
	return keys
}

const rowVariablePrefix = "SITREP_"

var rowVariables = []string{"KEY", "REPO", "NUMBER", "BRANCH", "URL", "TICKET_KEY", "TICKET_URL"}

func rowEnvironment(row attention.Row, onRow bool) []string {
	values := map[string]string{}
	if onRow && row.HasReview() {
		values["KEY"] = row.Review.Key
		values["REPO"] = row.Review.Repo
		values["NUMBER"] = strconv.Itoa(row.Review.Number)
		values["BRANCH"] = row.Review.HeadBranch
		values["URL"] = row.Review.URL
	}
	if onRow && row.HasTicket() {
		values["TICKET_KEY"] = row.Ticket.Key
		values["TICKET_URL"] = row.Ticket.URL
	}
	var env []string
	for _, name := range rowVariables {
		if values[name] != "" {
			env = append(env, rowVariablePrefix+name+"="+values[name])
		}
	}
	return env
}

func withoutRowVariables(env []string) []string {
	return slices.DeleteFunc(env, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		rowVariable, prefixed := strings.CutPrefix(name, rowVariablePrefix)
		return prefixed && (slices.Contains(rowVariables, rowVariable) || slices.Contains(alertVariables, rowVariable))
	})
}

const fallbackShell = "/bin/sh"

func shellCommand(command string, rowEnv []string) *exec.Cmd {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = fallbackShell
	}
	cmd := exec.Command(shell, "-c", command)
	cmd.Env = append(withoutRowVariables(os.Environ()), rowEnv...)
	return cmd
}

func RunInShell(command string, rowEnv []string, done func(error) tea.Msg) tea.Cmd {
	return tea.ExecProcess(shellCommand(command, rowEnv), done)
}
