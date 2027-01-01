package tui

import (
	"os"
	"path/filepath"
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
	if screen := h.screen(); !strings.Contains(screen, "Snooze app#1 until when?\nh 1 hour · d until 09:00 tomorrow · w 1 week · any other key cancels") {
		t.Fatalf("no question about the time:\n%s", screen)
	}
	h.press("h")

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

func TestSnoozeOffersThreeTimes(t *testing.T) {
	for key, want := range map[string]string{
		"h": "app#1 is snoozed until Tue 10 Mar 15:02",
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

	h.press("s", "esc")

	screen := h.screen()
	if !strings.Contains(screen, "app#1 is not snoozed") || !strings.Contains(screen, "Attention 3 ") {
		t.Errorf("the snooze was not cancelled:\n%s", screen)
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

	h.press("s", "h", "S")
	if screen := h.screen(); strings.Contains(screen, "fix the login page") {
		t.Errorf("the second S does not hide the snoozed rows again:\n%s", screen)
	}
}

func TestATabThatIsNotAttentionKeepsASnoozedRowWithAMark(t *testing.T) {
	h := start(t, 120, 30, attentionAndMine())
	h.press("tab", "s", "h")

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

	h.press("s", "h")

	if screen := h.screen(); !strings.Contains(screen, "app#1 is snoozed until Tue 10 Mar 15:02, but only until sitrep stops:") {
		t.Errorf("no word that the snooze is not kept:\n%s", screen)
	}
}
