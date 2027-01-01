package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/board"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

type ran struct {
	command string
	env     []string
}

func startWithKeys(t *testing.T, keys config.Keys, commandErr *error, snapshots ...board.Snapshot) (*harness, *[]ran) {
	t.Helper()
	h := newHarness(t, nil, snapshots...)
	var runs []ran
	options := h.model.options
	options.Keys = keys
	options.RunCommand = func(command string, env []string, done func(error) tea.Msg) tea.Cmd {
		runs = append(runs, ran{command, env})
		return func() tea.Msg { return done(*commandErr) }
	}
	h.model = New(t.Context(), options)
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.run(h.model.Init())
	return h, &runs
}

func TestAKeyCanTakeABuiltInAction(t *testing.T) {
	keys := config.Keys{Actions: map[string]config.Action{
		"o": config.ActionOpenReview,
		"j": config.ActionOpenTicket,
		"n": config.ActionDown,
	}}
	var noErr error
	h, _ := startWithKeys(t, keys, &noErr, twoTabs())

	h.press("o", "p")
	if want := []string{"https://code.example.test/acme/app#1", "https://code.example.test/acme/app#1"}; !slices.Equal(h.opened, want) {
		t.Errorf("o and p opened %q, want the review twice", h.opened)
	}

	first := h.selectedKey()
	h.press("j")
	if h.selectedKey() != first || !strings.Contains(h.screen(), "This row has no ticket") {
		t.Errorf("j still moves the cursor, or does not open the ticket:\n%s", h.screen())
	}
	h.press("n")
	if h.selectedKey() == first {
		t.Error("n does not move the cursor down")
	}
	h.press("k", "down")
	if h.selectedKey() == first {
		t.Error("the down arrow no longer moves the cursor")
	}
}

func TestAKeyRunsACommandWithTheRowInItsEnvironment(t *testing.T) {
	review := source.Review{
		URL: "https://code.example.test/acme/app/pull/1", Key: "app#1", Repo: "acme/app", Number: 1, HeadBranch: "fix/$(rm -rf ~)",
	}
	ticket := source.Ticket{Key: "T-7", URL: "https://work.example.test/T-7"}
	both := attention.Row{Key: "T-7", Title: "both", State: attention.Waiting, Subject: attention.SubjectTicketWithReview, Review: review, Ticket: ticket}
	snapshot := board.Snapshot{Tabs: []board.Tab{tab("Attention", both, ticketRow(attention.Todo, "T-8", "alone")), tab("Empty")}}
	keys := config.Keys{Commands: map[string]config.Command{"w": {Name: "worktree", Text: `wt switch "$SITREP_BRANCH"`}}}
	var commandErr error
	h, runs := startWithKeys(t, keys, &commandErr, snapshot)

	h.press("w")

	want := []string{
		"SITREP_KEY=app#1",
		"SITREP_REPO=acme/app",
		"SITREP_NUMBER=1",
		"SITREP_BRANCH=fix/$(rm -rf ~)",
		"SITREP_URL=https://code.example.test/acme/app/pull/1",
		"SITREP_TICKET_KEY=T-7",
		"SITREP_TICKET_URL=https://work.example.test/T-7",
	}
	if len(*runs) != 1 || (*runs)[0].command != `wt switch "$SITREP_BRANCH"` || !slices.Equal((*runs)[0].env, want) {
		t.Fatalf("ran %+v, want the command as written with the environment %q", *runs, want)
	}
	if screen := h.screen(); !strings.Contains(screen, "worktree is done") {
		t.Errorf("the view does not say that the command is done:\n%s", screen)
	}

	h.press("j", "w")
	if got, want := (*runs)[1].env, []string{"SITREP_TICKET_KEY=T-8", "SITREP_TICKET_URL=https://work.example.test/T-8"}; !slices.Equal(got, want) {
		t.Errorf("on a row without a review the environment is %q, want %q", got, want)
	}

	commandErr = errors.New("exit status 3")
	h.press("tab", "w")
	if got := (*runs)[2].env; len(got) != 0 {
		t.Errorf("on an empty tab the environment is %q, want none", got)
	}
	if screen := h.screen(); !strings.Contains(screen, "worktree failed: exit status 3") {
		t.Errorf("the view does not show that the command failed:\n%s", screen)
	}
}

func TestACustomKeyDoesNothingInTheReaderOrTheFilter(t *testing.T) {
	keys := config.Keys{Commands: map[string]config.Command{"w": {Name: "worktree", Text: "true"}}}
	var noErr error
	h, runs := startWithKeys(t, keys, &noErr, twoTabs())
	h.diff = "diff --git a/a b/a\n+w\n"

	h.press("d", "w", "q", "/", "w", "enter")

	if len(*runs) != 0 {
		t.Errorf("ran %+v, want nothing", *runs)
	}
	if h.model.filter != "w" {
		t.Errorf("the filter is %q, want w", h.model.filter)
	}
}

func TestACommandTakesItsKeyFromTheAction(t *testing.T) {
	keys := config.Keys{Commands: map[string]config.Command{"j": {Name: "hello", Text: "true"}}}
	var noErr error
	h, runs := startWithKeys(t, keys, &noErr, twoTabs())
	first := h.selectedKey()

	h.press("j")

	if len(*runs) != 1 || h.selectedKey() != first {
		t.Errorf("j ran %d commands and the cursor is on %s, want one command and the cursor on %s", len(*runs), h.selectedKey(), first)
	}
}

func TestEveryBuiltInActionHasADefaultKey(t *testing.T) {
	bound := map[config.Action]bool{}
	for _, action := range defaultKeys {
		bound[action] = true
	}
	for _, name := range config.ActionNames() {
		if action, _ := config.ActionNamed(name); !bound[action] {
			t.Errorf("the action %s has no default key", name)
		}
	}
	for key := range defaultKeys {
		if config.ReservedKey(key) {
			t.Errorf("the default key %q is one that cannot change", key)
		}
	}
}

func TestRunInShellSetsOnlyTheGivenRowVariables(t *testing.T) {
	t.Setenv("SITREP_BRANCH", "stale")
	t.Setenv("SITREP_OTHER", "kept")
	t.Setenv("SHELL", "/bin/sh")

	cmd := shellCommand("echo hi", []string{"SITREP_REPO=acme/app"})

	if want := []string{"/bin/sh", "-c", "echo hi"}; !slices.Equal(cmd.Args, want) {
		t.Errorf("arguments: got %q, want %q", cmd.Args, want)
	}
	for _, unwanted := range []string{"SITREP_BRANCH=stale"} {
		if slices.Contains(cmd.Env, unwanted) {
			t.Errorf("the environment keeps %s from outside", unwanted)
		}
	}
	for _, wanted := range []string{"SITREP_REPO=acme/app", "SITREP_OTHER=kept", "SHELL=/bin/sh"} {
		if !slices.Contains(cmd.Env, wanted) {
			t.Errorf("the environment lacks %s", wanted)
		}
	}
}
