package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/board"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/snooze"
)

func attentionAndMine() board.Snapshot {
	snapshot := twoTabs()
	snapshot.Tabs[0].Kind = config.TabAttention
	snapshot.Tabs[1] = tab("Mine", reviewRow(attention.Reply, "app#1", "fix the login page", "1 thread"))
	snapshot.Tabs[1].Kind = config.TabMine
	return snapshot
}

func TestSnoozingHidesARowInAttentionUntilItsTime(t *testing.T) {
	h := start(t, 120, 30, attentionAndMine())

	h.press("s")
	if screen := h.screen(); !strings.Contains(screen, "Snooze app#1 until when?\n1 2 3 hours · d until 09:00 tomorrow · w 1 week · any other key cancels") {
		t.Fatalf("no question about the time:\n%s", screen)
	}
	h.press("1")

	screen := h.screen()
	if strings.Contains(screen, "fix the login page") || !strings.Contains(screen, "app#1 is snoozed until Tue 10 Mar 15:02") {
		t.Errorf("the row is not snoozed for an hour:\n%s", screen)
	}
	if !strings.Contains(screen, "Attention 2 ") || !strings.Contains(screen, "1 snoozed · ") {
		t.Errorf("the tab does not count 2 rows and 1 snoozed:\n%s", screen)
	}
	if h.selectedKey() != "T-7" {
		t.Errorf("the cursor is on %q, want the next row T-7", h.selectedKey())
	}

	h.clockAdvance = time.Hour
	h.press("j")
	if screen := h.screen(); !strings.Contains(screen, "Attention 3 ") || strings.Contains(screen, "snoozed") {
		t.Errorf("the row is not back after its time:\n%s", screen)
	}
}

func TestTheSnoozeQuestionFitsANarrowPane(t *testing.T) {
	h := start(t, 80, 30, attentionAndMine())

	h.press("s")

	if screen := h.screen(); !strings.Contains(screen, "w 1 week · any other key cancels") {
		t.Errorf("the question is cut off:\n%s", screen)
	}
}

func TestSnoozeOffersHoursTomorrowAndAWeek(t *testing.T) {
	for key, want := range map[string]string{
		"1": "app#1 is snoozed until Tue 10 Mar 15:02",
		"2": "app#1 is snoozed until Tue 10 Mar 16:02",
		"3": "app#1 is snoozed until Tue 10 Mar 17:02",
		"d": "app#1 is snoozed until Wed 11 Mar 09:00",
		"w": "app#1 is snoozed until Tue 17 Mar 14:02",
	} {
		h := start(t, 120, 30, attentionAndMine())
		h.press("s", key)
		if screen := h.screen(); !strings.Contains(screen, want) {
			t.Errorf("after %s: want %q:\n%s", key, want, screen)
		}
	}
}

func TestAnyOtherKeyCancelsTheSnooze(t *testing.T) {
	h := start(t, 120, 30, attentionAndMine())

	for _, key := range []string{"esc", "h", "4"} {
		h.press("s", key)

		screen := h.screen()
		if !strings.Contains(screen, "app#1 is not snoozed") || !strings.Contains(screen, "Attention 3 ") {
			t.Errorf("%s did not cancel the snooze:\n%s", key, screen)
		}
	}
}

func TestASnoozedRowComesBackWhenItChanges(t *testing.T) {
	first, second := attentionAndMine(), attentionAndMine()
	second.Tabs[0].Rows[0] = reviewRow(attention.Reply, "app#1", "fix the login page", "2 threads")
	h := start(t, 120, 30, first, second)
	h.press("s", "w")

	h.press("R")

	if screen := h.screen(); !strings.Contains(screen, "2 threads") || !strings.Contains(screen, "Attention 3 ") {
		t.Errorf("the changed row is still hidden:\n%s", screen)
	}
}

func TestCapitalSShowsTheSnoozedRowsAndSWakesOne(t *testing.T) {
	h := start(t, 120, 30, attentionAndMine())
	h.press("s", "d")

	h.press("S")
	screen := h.screen()
	if !strings.HasPrefix(lineOf(screen, "fix the login page"), "z ") {
		t.Fatalf("the snoozed row does not show with its mark:\n%s", screen)
	}
	h.press("g")
	if h.selectedKey() != "app#1" || !strings.Contains(h.screen(), "snoozed until Wed 11 Mar 09:00") {
		t.Fatalf("the preview does not say when the row wakes:\n%s", h.screen())
	}

	h.press("s")
	screen = h.screen()
	if !strings.Contains(screen, "app#1 is awake") || strings.Contains(screen, "1 snoozed") || strings.HasPrefix(lineOf(screen, "fix the login page"), "z ") {
		t.Errorf("the row is not awake:\n%s", screen)
	}

	h.press("s", "1", "S")
	if screen := h.screen(); strings.Contains(screen, "fix the login page") {
		t.Errorf("the second S does not hide the snoozed rows again:\n%s", screen)
	}
}

func attentionAndSnoozed() board.Snapshot {
	snapshot := twoTabs()
	snapshot.Tabs[0].Kind = config.TabAttention
	snapshot.Tabs[1] = tab("Snoozed", snapshot.Tabs[0].Rows...)
	snapshot.Tabs[1].Kind = config.TabSnoozed
	return snapshot
}

func TestASnoozedTabListsOnlyTheSnoozedRowsAndSWakesOne(t *testing.T) {
	h := start(t, 120, 30, attentionAndSnoozed())
	h.press("tab")
	if screen := h.screen(); strings.Contains(screen, "Snoozed") || h.model.tab != 0 {
		t.Fatalf("the tab shows or takes the cursor to tab %d while nothing is snoozed:\n%s", h.model.tab, screen)
	}
	h.press("s", "d", "j", "s", "1")

	h.press("tab")
	screen := h.screen()
	if !strings.Contains(screen, "Attention 1 ") || !strings.Contains(screen, "Snoozed 2 ") {
		t.Fatalf("the tabs do not count 1 awake and 2 snoozed:\n%s", screen)
	}
	if !strings.Contains(screen, "fix the login page") || !strings.Contains(screen, "bump the parser") || strings.Contains(screen, "export the report") {
		t.Fatalf("the tab does not list exactly the two snoozed rows:\n%s", screen)
	}
	if strings.Contains(screen, "2 snoozed · ") {
		t.Errorf("the status counts hidden rows on a tab that hides none:\n%s", screen)
	}

	h.press("S")
	if screen := h.screen(); strings.Contains(screen, "export the report") {
		t.Errorf("S brought an awake row into the tab:\n%s", screen)
	}

	h.press("g", "s")
	screen = h.screen()
	if !strings.Contains(screen, "app#1 is awake") || !strings.Contains(screen, "Snoozed 1 ") || h.selectedKey() != "lib#4" {
		t.Errorf("the woken row did not leave the tab, with the cursor on %q:\n%s", h.selectedKey(), screen)
	}

	h.clockAdvance = time.Hour
	h.press("j")
	if screen := h.screen(); strings.Contains(screen, "Snoozed") || h.model.tab != 0 || !strings.Contains(screen, "bump the parser") {
		t.Errorf("after the last row's time came, the view is on tab %d, want Attention without a Snoozed tab:\n%s", h.model.tab, screen)
	}
}

func TestWakingTheLastSnoozedRowGoesBackToAttention(t *testing.T) {
	h := start(t, 120, 30, attentionAndSnoozed())
	h.press("s", "1", "tab")
	if h.model.tab != 1 || h.selectedKey() != "app#1" {
		t.Fatalf("got tab %d on %q, want the Snoozed tab on app#1", h.model.tab, h.selectedKey())
	}

	h.press("s")

	screen := h.screen()
	if h.model.tab != 0 || strings.Contains(screen, "Snoozed") || !strings.Contains(screen, "app#1 is awake") || !strings.Contains(screen, "Attention 3 ") {
		t.Errorf("got tab %d, want Attention with the row back and no Snoozed tab:\n%s", h.model.tab, screen)
	}
}

func TestAFilterDoesNotBringBackASnoozedTabWithNoRows(t *testing.T) {
	h := start(t, 120, 30, attentionAndSnoozed())

	h.press("/", "a", "p", "p", "enter")

	if screen := h.screen(); strings.Contains(screen, "Snoozed") {
		t.Errorf("the tab shows while nothing is snoozed:\n%s", screen)
	}
}

func TestWithoutAnAttentionTabTheViewLeavesAnEmptySnoozedTabForTheFirstTab(t *testing.T) {
	snapshot := attentionAndSnoozed()
	snapshot.Tabs[0].Kind = config.TabMine
	h := start(t, 120, 30, snapshot)
	h.press("s", "1", "tab")
	if h.model.tab != 1 {
		t.Fatalf("got tab %d, want the Snoozed tab", h.model.tab)
	}

	h.press("s")

	if screen := h.screen(); h.model.tab != 0 || strings.Contains(screen, "Snoozed") {
		t.Errorf("got tab %d, want the first tab and no Snoozed tab:\n%s", h.model.tab, screen)
	}
}

func TestASnoozedTabIsNotMarkedForAChangeInARowThatIsAwake(t *testing.T) {
	changed := attentionAndSnoozed()
	rows := slices.Clone(changed.Tabs[0].Rows)
	rows[0].Reasons = []string{"2 threads"}
	changed.Tabs[0].Rows, changed.Tabs[1].Rows = rows, rows
	h := start(t, 120, 30, attentionAndSnoozed(), changed)

	h.press("j", "s", "1")

	h.press("R")

	if screen := h.screen(); !strings.Contains(screen, "Attention 2 •") || !strings.Contains(screen, "Snoozed 1 ") || strings.Contains(screen, "Snoozed 1 •") {
		t.Errorf("want the mark on Attention alone:\n%s", screen)
	}
}

func TestATicketsTabMarksARowThatWasSnoozedInAttention(t *testing.T) {
	snapshot := twoTabs()
	snapshot.Tabs[0].Kind = config.TabAttention
	inTickets := snapshot.Tabs[0].Rows[1]
	inTickets.Reasons = []string{"In Progress", "QA"}
	snapshot.Tabs[1] = tab("Tickets", inTickets)
	snapshot.Tabs[1].Kind = config.TabTickets
	h := start(t, 120, 30, snapshot)
	h.press("j", "s", "1")

	h.press("tab")

	if screen := h.screen(); !strings.HasPrefix(lineOf(screen, "export the report"), "z ") {
		t.Fatalf("the row has no mark in Tickets:\n%s", screen)
	}
	h.press("s")
	if screen := h.screen(); !strings.Contains(screen, "T-7 is awake") {
		t.Errorf("s in Tickets did not wake the row:\n%s", screen)
	}
}

func TestATabThatIsNotAttentionKeepsASnoozedRowWithAMark(t *testing.T) {
	h := start(t, 120, 30, attentionAndMine())
	h.press("tab", "s", "1")

	if screen := h.screen(); !strings.HasPrefix(lineOf(screen, "fix the login page"), "z ") || strings.Contains(screen, "1 snoozed · ") {
		t.Errorf("Mine does not keep the row with its mark:\n%s", screen)
	}

	h.press("tab")
	if screen := h.screen(); !strings.Contains(screen, "Attention 2 ") {
		t.Errorf("Attention still shows the row:\n%s", screen)
	}
}

func TestASnoozeThatCannotBeKeptSaysSo(t *testing.T) {
	notAFolder := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notAFolder, nil, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	h := newHarness(t, nil, attentionAndMine())
	options := h.model.options
	options.Snoozes = snooze.Empty(filepath.Join(notAFolder, "snoozed.json"))
	h.model = New(t.Context(), options)
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.run(h.model.Init())

	h.press("s", "1")

	if screen := h.screen(); !strings.Contains(screen, "app#1 is snoozed until Tue 10 Mar 15:02, but only until sitrep stops:") {
		t.Errorf("no word that the snooze is not kept:\n%s", screen)
	}
}
