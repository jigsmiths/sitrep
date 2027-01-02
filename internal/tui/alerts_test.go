package tui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/alert"
	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/board"
	"github.com/jigsmiths/sitrep/internal/config"
)

type alertRun struct {
	command string
	env     []string
}

type alerted struct {
	notices []alert.Notice
	runs    []alertRun
	err     error
}

func alertFor(connection string) config.Alert {
	return config.Alert{Connection: connection, States: attention.States()}
}

func needing(row attention.Row, connection string) attention.Row {
	row.Needs = nil
	for _, reason := range row.Reasons {
		row.Needs = append(row.Needs, attention.Need{State: row.State, Reason: reason, Connection: connection})
	}
	return row
}

func attentionOf(rows ...attention.Row) board.Snapshot {
	snapshot := board.Snapshot{Tabs: []board.Tab{tab("Attention", rows...)}}
	snapshot.Tabs[0].Kind = config.TabAttention
	return snapshot
}

func startWithAlerts(t *testing.T, rules []config.Alert, snapshots ...board.Snapshot) (*harness, *alerted) {
	t.Helper()
	h := newHarness(t, nil, snapshots...)
	sent := &alerted{}
	options := h.model.options
	options.Alerts = rules
	options.Notify = func(notice alert.Notice) error {
		sent.notices = append(sent.notices, notice)
		return sent.err
	}
	options.RunAlertCommand = func(command string, env []string) error {
		sent.runs = append(sent.runs, alertRun{command, env})
		return sent.err
	}
	h.model = New(t.Context(), options)
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.run(h.model.Init())
	return h, sent
}

func titles(notices []alert.Notice) []string {
	var titles []string
	for _, notice := range notices {
		titles = append(titles, notice.Title)
	}
	return titles
}

var (
	waitingTicket = needing(ticketRow(attention.Waiting, "T-7", "export the report", "In Progress"), "work")
	repliedTicket = needing(ticketRow(attention.Reply, "T-7", "export the report", "comment from alice"), "work")
	failingReview = needing(reviewRow(attention.Fix, "app#1", "fix the login page", "CI failing"), "code")
)

func TestARefreshAlertsForWhatIsNewOnAConnectionWithAnEntry(t *testing.T) {
	h, sent := startWithAlerts(t, []config.Alert{alertFor("work")},
		attentionOf(waitingTicket),
		attentionOf(repliedTicket, failingReview),
	)
	if len(sent.notices) != 0 {
		t.Fatalf("the first load alerted: %+v", sent.notices)
	}

	h.press("R")

	if got := titles(sent.notices); !slices.Equal(got, []string{"REPLY T-7"}) {
		t.Errorf("notices: got %q, want the ticket's reply alone", got)
	}

	h.press("R")
	if len(sent.notices) != 1 {
		t.Errorf("a refresh without a change alerted again: %q", titles(sent.notices))
	}
}

func TestASnoozedRowDoesNotAlert(t *testing.T) {
	changed := needing(ticketRow(attention.Waiting, "T-7", "export the report", "In Review"), "work")
	h, sent := startWithAlerts(t, []config.Alert{alertFor("work")},
		attentionOf(waitingTicket, failingReview),
		attentionOf(waitingTicket, needing(reviewRow(attention.Fix, "app#1", "fix the login page", "conflicts"), "work")),
		attentionOf(changed, failingReview),
	)
	h.press("s", "w")

	h.press("R")
	if got := titles(sent.notices); !slices.Equal(got, []string{"FIX app#1"}) {
		t.Fatalf("notices: got %q, want only the row that is awake", got)
	}

	h.press("R")
	if got := titles(sent.notices); !slices.Equal(got, []string{"FIX app#1", "WAITING T-7"}) {
		t.Errorf("notices: got %q, want the snoozed row too once it changed and woke", got)
	}
}

func TestAnEntryWithACommandRunsItWithTheRowInItsEnvironment(t *testing.T) {
	byCommand := alertFor("code")
	byCommand.Delivery, byCommand.Command = config.AlertByCommand, "~/bin/notify.sh"
	h, sent := startWithAlerts(t, []config.Alert{byCommand},
		attentionOf(waitingTicket),
		attentionOf(waitingTicket, failingReview),
	)

	h.press("R")

	if len(sent.notices) != 0 || len(sent.runs) != 1 || sent.runs[0].command != "~/bin/notify.sh" {
		t.Fatalf("got notices %+v and runs %+v, want one run of the command", sent.notices, sent.runs)
	}
	want := []string{
		"SITREP_KEY=app#1",
		"SITREP_NUMBER=0",
		"SITREP_URL=https://code.example.test/acme/app#1",
		"SITREP_ALERT_TITLE=FIX app#1",
		"SITREP_ALERT_BODY=CI failing\nfix the login page",
		"SITREP_STATE=FIX",
		"SITREP_REASON=CI failing",
		"SITREP_TITLE=fix the login page",
	}
	if !slices.Equal(sent.runs[0].env, want) {
		t.Errorf("environment:\n got %q\nwant %q", sent.runs[0].env, want)
	}
}

func TestAnAlertThatCannotBeSentSaysSoAndTheRefreshStillShows(t *testing.T) {
	h, sent := startWithAlerts(t, []config.Alert{alertFor("work")},
		attentionOf(waitingTicket),
		attentionOf(repliedTicket),
	)
	sent.err = errors.New("no notification service")

	h.press("R")

	screen := h.screen()
	if !strings.Contains(screen, "An alert could not be sent: no notification service") || !strings.Contains(screen, "comment from alice") {
		t.Errorf("the failure is not on screen next to the new rows:\n%s", screen)
	}
}

func TestRunAlertCommandGivesTheCommandItsVariablesAndReportsAFailure(t *testing.T) {
	t.Setenv("SITREP_STATE", "left over")
	out := filepath.Join(t.TempDir(), "out")

	err := RunAlertCommand(`printf '%s|%s' "$SITREP_ALERT_TITLE" "$SITREP_STATE" > '`+out+`'`, []string{"SITREP_ALERT_TITLE=REPLY app#1"})

	if err != nil {
		t.Fatalf("RunAlertCommand: %v", err)
	}
	if got, _ := os.ReadFile(out); string(got) != "REPLY app#1|" {
		t.Errorf("the command saw %q, want the title and no state", got)
	}
	if err := RunAlertCommand("exit 3", nil); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("a failing command: got %v", err)
	}
}

func startWithATerminalAlert(t *testing.T, snapshots ...board.Snapshot) *harness {
	t.Helper()
	byTerminal := alertFor("work")
	byTerminal.Delivery = config.AlertByTerminal
	h, _ := startWithAlerts(t, []config.Alert{byTerminal}, snapshots...)
	return h
}

func withOtherTab(attentionRows ...attention.Row) board.Snapshot {
	snapshot := attentionOf(attentionRows...)
	snapshot.Tabs = append(snapshot.Tabs, tab("Mine", failingReview))
	return snapshot
}

func TestAnEntryShownByTheTerminalWritesTheSequenceAndAsksForFocusReports(t *testing.T) {
	h := startWithATerminalAlert(t, attentionOf(waitingTicket), attentionOf(repliedTicket))
	if !h.model.View().ReportFocus {
		t.Error("the view does not ask for focus reports")
	}

	h.press("R")

	want := []string{"\x1b]9;REPLY T-7: comment from alice · export the report\x07"}
	if !slices.Equal(h.rawOutput, want) {
		t.Errorf("raw output: got %q, want %q", h.rawOutput, want)
	}
}

func TestWithoutATerminalEntryTheViewDoesNotAskForFocusReports(t *testing.T) {
	h, _ := startWithAlerts(t, []config.Alert{alertFor("work")}, attentionOf(waitingTicket))

	if h.model.View().ReportFocus {
		t.Error("the view asks for focus reports")
	}
}

func TestComingBackAfterATerminalAlertGoesToItsRow(t *testing.T) {
	h := startWithATerminalAlert(t,
		withOtherTab(failingReview, waitingTicket),
		withOtherTab(failingReview, repliedTicket),
	)
	h.press("tab", "/", "l", "o", "g", "i", "n", "enter", "?")
	h.send(tea.BlurMsg{})
	h.send(tickMsg{})

	h.send(tea.FocusMsg{})

	if h.model.tab != 0 || h.model.mode != browsing || h.model.filter != "" || h.selectedKey() != "T-7" {
		t.Fatalf("got tab %d, mode %v, filter %q and row %q, want the attention tab on T-7 without filter or help",
			h.model.tab, h.model.mode, h.model.filter, h.selectedKey())
	}

	h.press("tab")
	h.send(tea.BlurMsg{})
	h.send(tea.FocusMsg{})
	if h.model.tab != 1 {
		t.Errorf("coming back a second time moved to tab %d, want the view left alone", h.model.tab)
	}
}

func TestASitrepThatStartedInTheBackgroundAlsoGoesToTheRow(t *testing.T) {
	h := startWithATerminalAlert(t,
		withOtherTab(failingReview, waitingTicket),
		withOtherTab(failingReview, repliedTicket),
	)
	h.press("tab", "R")

	h.send(tea.FocusMsg{})

	if h.model.tab != 0 || h.selectedKey() != "T-7" {
		t.Errorf("got tab %d and row %q, want the attention tab on T-7", h.model.tab, h.selectedKey())
	}
}

func TestAnAlertBeforeTheFirstFocusReportOfAPaneInFrontLeavesTheCursor(t *testing.T) {
	h := startWithATerminalAlert(t,
		withOtherTab(failingReview, waitingTicket),
		withOtherTab(failingReview, repliedTicket),
	)
	h.press("tab", "R")

	h.send(tea.BlurMsg{})
	h.send(tea.FocusMsg{})

	if h.model.tab != 1 {
		t.Errorf("got tab %d, want the view left alone", h.model.tab)
	}
}

func TestAnAlertWhileSitrepHasFocusLeavesTheCursor(t *testing.T) {
	h := startWithATerminalAlert(t,
		withOtherTab(failingReview, waitingTicket),
		withOtherTab(failingReview, repliedTicket),
	)
	h.send(tea.FocusMsg{})
	h.press("tab", "R")
	if len(h.rawOutput) != 1 {
		t.Fatalf("got %d terminal alerts, want 1", len(h.rawOutput))
	}

	h.send(tea.BlurMsg{})
	h.send(tea.FocusMsg{})

	if h.model.tab != 1 {
		t.Errorf("got tab %d, want the view left alone", h.model.tab)
	}
}

func TestComingBackAfterAnAlertWhoseRowIsGoneSaysSo(t *testing.T) {
	h := startWithATerminalAlert(t,
		withOtherTab(failingReview, waitingTicket),
		withOtherTab(failingReview, repliedTicket),
		withOtherTab(failingReview),
	)
	h.press("tab")
	h.send(tea.BlurMsg{})
	h.press("R", "R")

	h.send(tea.FocusMsg{})

	if h.model.tab != 0 || !strings.Contains(h.screen(), "T-7 is no longer in this tab") {
		t.Errorf("got tab %d and screen:\n%s", h.model.tab, h.screen())
	}
}

func TestComingBackAfterASummaryAlertGoesToTheAttentionTab(t *testing.T) {
	var fresh []attention.Row
	for _, key := range []string{"T-1", "T-2", "T-3", "T-4"} {
		fresh = append(fresh, needing(ticketRow(attention.Waiting, key, "title", "In Progress"), "work"))
	}
	h := startWithATerminalAlert(t, withOtherTab(failingReview), withOtherTab(append(fresh, failingReview)...))
	h.press("tab")
	h.send(tea.BlurMsg{})
	h.press("R")

	h.send(tea.FocusMsg{})

	if h.model.tab != 0 || h.model.notice != "" {
		t.Errorf("got tab %d and notice %q, want the attention tab", h.model.tab, h.model.notice)
	}
}

func TestAConnectionThatFailedSendsNoAlertsInTheRefreshWhereItAnswersAgain(t *testing.T) {
	withoutCode := attentionOf(waitingTicket)
	withoutCode.Problems = []config.Problem{{Connection: "code", Message: "no answer in time"}}
	conflicting := needing(reviewRow(attention.Fix, "app#1", "fix the login page", "conflicts"), "code")
	h, sent := startWithAlerts(t, []config.Alert{alertFor("code"), alertFor("work")},
		withoutCode,
		attentionOf(repliedTicket, failingReview),
		attentionOf(repliedTicket, conflicting),
	)

	h.press("R")
	if got := titles(sent.notices); !slices.Equal(got, []string{"REPLY T-7"}) {
		t.Fatalf("notices: got %q, want only the ticket's reply, because code answered for the first time", got)
	}

	h.press("R")
	if got := titles(sent.notices); !slices.Equal(got, []string{"REPLY T-7", "FIX app#1"}) {
		t.Errorf("notices: got %q, want the review's change too once code had answered before", got)
	}
}

func TestWithoutEntriesNothingAlerts(t *testing.T) {
	h, sent := startWithAlerts(t, nil, attentionOf(waitingTicket), attentionOf(repliedTicket))

	h.press("R")

	if len(sent.notices)+len(sent.runs) != 0 {
		t.Errorf("got %+v and %+v", sent.notices, sent.runs)
	}
}
