package alert

import (
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

func row(key, title string, needs ...attention.Need) attention.Row {
	r := attention.Row{
		Key: key, Title: title, Needs: needs,
		Subject: attention.SubjectTicket,
		Ticket:  source.Ticket{Key: key, URL: "https://work.example.test/" + key},
	}
	if len(needs) > 0 {
		r.State = needs[0].State
	}
	for _, need := range needs {
		r.Reasons = append(r.Reasons, need.Reason)
	}
	return r
}

var (
	commentFromAlice = attention.Need{State: attention.Reply, Reason: "comment from alice", Connection: "work"}
	commentFromBob   = attention.Need{State: attention.Reply, Reason: "comment from bob", Connection: "work"}
	changesRequested = attention.Need{State: attention.Fix, Reason: "changes requested", Connection: "code"}
	inProgress       = attention.Need{State: attention.Waiting, Reason: "In Progress", Connection: "work"}

	forWork = config.Alert{Connection: "work", States: attention.States()}
	forCode = config.Alert{Connection: "code", States: attention.States()}
)

func keys(alerts []Alert) []string {
	var keys []string
	for _, a := range alerts {
		keys = append(keys, a.Row.Key)
	}
	return keys
}

func TestChooseTakesOnlyNeedsThatAreNew(t *testing.T) {
	before := Seen([]attention.Row{row("T-1", "one", commentFromAlice), row("T-2", "two", inProgress)})
	now := []attention.Row{
		row("T-1", "one", commentFromAlice),
		row("T-2", "two", commentFromBob, inProgress),
		row("T-3", "three", inProgress),
	}

	alerts := Choose(forWork, before, now)

	if got := keys(alerts); !slices.Equal(got, []string{"T-2", "T-3"}) {
		t.Fatalf("alerts: got %v, want T-2 and T-3", got)
	}
	if !slices.Equal(alerts[0].NewNeeds, []attention.Need{commentFromBob}) {
		t.Errorf("the new needs of T-2: got %+v, want the new comment alone", alerts[0].NewNeeds)
	}
}

func TestChooseFollowsTheConnectionOfTheNeed(t *testing.T) {
	now := []attention.Row{row("T-1", "one", commentFromAlice, changesRequested)}
	before := Seen([]attention.Row{row("T-1", "one", commentFromAlice)})

	if alerts := Choose(forWork, before, now); len(alerts) != 0 {
		t.Errorf("a need from code alerted under work: %+v", alerts)
	}
	alerts := Choose(forCode, before, now)
	if len(alerts) != 1 || !slices.Equal(alerts[0].NewNeeds, []attention.Need{changesRequested}) {
		t.Errorf("got %+v, want one alert under code", alerts)
	}
}

func TestChooseKeepsToTheStatesOfTheEntry(t *testing.T) {
	onlyReplies := config.Alert{Connection: "work", States: []attention.State{attention.Reply}}
	now := []attention.Row{row("T-1", "one", commentFromAlice), row("T-2", "two", inProgress)}

	alerts := Choose(onlyReplies, Seen(nil), now)

	if got := keys(alerts); !slices.Equal(got, []string{"T-1"}) {
		t.Errorf("alerts: got %v, want T-1 alone", got)
	}
}

func TestNoticesNameEachRowUpToTheLimit(t *testing.T) {
	alerts := Choose(forWork, Seen(nil), []attention.Row{
		row("T-1", "fix the login page", commentFromAlice, inProgress),
		row("T-2", "export the report", inProgress),
	})

	notices := Notices(alerts)

	if len(notices) != 2 {
		t.Fatalf("got %d notices, want 2", len(notices))
	}
	first := notices[0]
	if first.Title != "REPLY T-1" || first.Body != "comment from alice, In Progress\nfix the login page" {
		t.Errorf("the first notice: got %q and %q", first.Title, first.Body)
	}
	if first.Kind != AboutOneRow || len(first.Rows) != 1 || first.Rows[0].Key != "T-1" {
		t.Errorf("the first notice has kind %v and is for %+v", first.Kind, first.Rows)
	}
}

func TestNoticesSumUpMoreRowsThanTheLimit(t *testing.T) {
	var rows []attention.Row
	for _, key := range []string{"T-1", "T-2", "T-3", "T-4"} {
		rows = append(rows, row(key, "title", inProgress))
	}
	rows = append(rows, row("T-9", "other", changesRequested))

	forWorkRows := Notices(Choose(forWork, Seen(nil), rows))
	forCodeRows := Notices(Choose(forCode, Seen(nil), rows))

	if len(forWorkRows) != 1 || len(forCodeRows) != 1 {
		t.Fatalf("got %+v and %+v, want one summary for work and one row for code", forWorkRows, forCodeRows)
	}
	summary := forWorkRows[0]
	if summary.Kind != SummaryOfRows || summary.Title != "4 rows need attention" || summary.Body != "T-1, T-2, T-3, T-4" || len(summary.Rows) != 4 {
		t.Errorf("the summary: got kind %v, %q, %q and %d rows", summary.Kind, summary.Title, summary.Body, len(summary.Rows))
	}
	if forCodeRows[0].Title != "FIX T-9" {
		t.Errorf("the notice for code: got %q", forCodeRows[0].Title)
	}
}

func TestTheTerminalSequenceHoldsTheNoticeOnOneLine(t *testing.T) {
	notice := Notice{Title: "REPLY T-1", Body: "comment from alice\nfix the login page"}

	got := TerminalSequence(notice)

	if want := "\x1b]9;REPLY T-1: comment from alice · fix the login page\x07"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTextOfANoticeCannotEndTheTerminalSequence(t *testing.T) {
	notice := Notice{Title: "REPLY app#1\x07\x1b]52;c;aWQ=\x07", Body: "a\x1b\\b\u009cc;d\te"}

	got := TerminalSequence(notice)

	if want := "\x1b]9;REPLY app#1]52,c,aWQ=: a\\bc,d e\x07"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheSystemNotifierGetsTheTextAsArgumentsNotAsScript(t *testing.T) {
	notice := Notice{Title: `REPLY app#1"; do shell script "id`, Body: "$(id)\n`id`"}

	mac, err := SystemNotifierCommand("darwin", notice)
	if err != nil {
		t.Fatal(err)
	}
	if mac[0] != "osascript" || !slices.Equal(mac[len(mac)-2:], []string{notice.Title, notice.Body}) {
		t.Errorf("macOS: got %q", mac)
	}
	for _, argument := range mac[:len(mac)-2] {
		if strings.Contains(argument, "app#1") || strings.Contains(argument, "id`") {
			t.Errorf("macOS: the script holds text of the notice: %q", argument)
		}
	}

	linux, err := SystemNotifierCommand("linux", notice)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"notify-send", "--app-name=sitrep", "--", notice.Title, notice.Body}; !slices.Equal(linux, want) {
		t.Errorf("Linux: got %q, want %q", linux, want)
	}
}

func TestASystemWithoutANotifierSaysSo(t *testing.T) {
	_, err := SystemNotifierCommand("plan9", Notice{Title: "REPLY T-1"})
	if err == nil || !strings.Contains(err.Error(), "give the alert a command") {
		t.Errorf("got %v", err)
	}
}
