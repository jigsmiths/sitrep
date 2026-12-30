package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/board"
	"github.com/jigsmiths/sitrep/internal/config"
)

func lineOf(screen, text string) string {
	for line := range strings.SplitSeq(screen, "\n") {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}

func TestAWideScreenPutsThePreviewBeside(t *testing.T) {
	h := start(t, 160, 30, twoTabs())

	row := lineOf(h.screen(), "fix the login page")
	if !strings.Contains(row, "│") || !strings.Contains(row, "1 thread") {
		t.Errorf("the first row does not share its line with the preview, or lacks its reason:\n%s", h.screen())
	}
	if !strings.Contains(h.screen(), "review: approved  CI: passing  merge: clean") {
		t.Errorf("the preview lacks the selected row's details:\n%s", h.screen())
	}

	h.press("j")
	if screen := h.screen(); !strings.Contains(screen, "T-7  In Progress") || strings.Contains(screen, "review: approved") {
		t.Errorf("the preview did not follow the cursor:\n%s", screen)
	}
}

func TestANarrowScreenPutsThePreviewBelow(t *testing.T) {
	h := start(t, 100, 30, twoTabs())

	screen := h.screen()
	if strings.Contains(screen, "│") {
		t.Errorf("a narrow screen has a preview at the side:\n%s", screen)
	}
	table, preview := strings.Index(screen, "bump the parser"), strings.Index(screen, "review: approved")
	if table < 0 || preview < table {
		t.Errorf("the preview is not below the table:\n%s", screen)
	}

	h.press("P")
	if screen := h.screen(); strings.Contains(screen, "review: approved") || !strings.Contains(screen, "bump the parser") {
		t.Errorf("P did not hide the preview alone:\n%s", screen)
	}
	h.press("P")
	if !strings.Contains(h.screen(), "review: approved") {
		t.Errorf("a second P did not bring the preview back:\n%s", h.screen())
	}
}

func TestAShortScreenDropsThePreviewAndASmallOneDropsColumns(t *testing.T) {
	h := start(t, 100, 10, twoTabs())
	if screen := h.screen(); strings.Contains(screen, "review: approved") || !strings.Contains(screen, "lib#4") {
		t.Errorf("a short screen does not show the rows alone:\n%s", screen)
	}

	h = start(t, 50, 10, twoTabs())
	screen := h.screen()
	if strings.Contains(screen, "AGE") || strings.Contains(screen, "WHY") || !strings.Contains(screen, "fix the login page") {
		t.Errorf("a small screen does not keep the title in place of the other columns:\n%s", screen)
	}
}

func TestTheScreenNeverOutgrowsTheTerminal(t *testing.T) {
	snapshot := twoTabs()
	long := reviewRow(attention.Fix, "a-very-long-repository-name#12345", strings.Repeat("résumé 日本語 ", 30), "changes requested", "CI failing", "conflicts")
	long.Preview = strings.Repeat("https://code.example.test/a/very/long/link/", 8)
	snapshot.Tabs[0].Rows = append(snapshot.Tabs[0].Rows, long)
	for i := range 40 {
		snapshot.Tabs[0].Rows = append(snapshot.Tabs[0].Rows, reviewRow(attention.Draft, fmt.Sprintf("app#%d", 100+i), "more work", "draft"))
	}
	for i := range 12 {
		snapshot.Tabs = append(snapshot.Tabs, tab(fmt.Sprintf("Team %d: review requested", i)))
	}
	snapshot.Problems = []config.Problem{
		{Connection: "code", Message: strings.Repeat("no route to host and a long explanation ", 6)},
		{Connection: "work", Message: "the key was rejected"},
		{Connection: "more", Message: "timed out"},
	}

	for _, size := range [][2]int{{200, 60}, {130, 40}, {100, 30}, {80, 24}, {60, 14}, {40, 8}, {20, 5}, {8, 3}, {1, 1}} {
		width, height := size[0], size[1]
		h := start(t, width, height, snapshot)
		for _, keys := range [][]string{nil, {"G"}, {"/", "d", "r", "a"}, {"enter", "tab", "tab"}, {"l"}, {"P"}} {
			h.press(keys...)
			lines := strings.Split(h.model.View().Content, "\n")
			if len(lines) > height {
				t.Fatalf("%dx%d after %q: %d lines", width, height, keys, len(lines))
			}
			for _, line := range lines {
				if got := lipgloss.Width(line); got > width {
					t.Fatalf("%dx%d after %q: a line is %d wide: %q", width, height, keys, got, line)
				}
			}
		}
	}
}

func TestTheTableScrollsWithTheCursor(t *testing.T) {
	snapshot := twoTabs()
	snapshot.Tabs[0].Rows = nil
	for i := range 50 {
		snapshot.Tabs[0].Rows = append(snapshot.Tabs[0].Rows, reviewRow(attention.Draft, fmt.Sprintf("app#%d", 100+i), "work", "draft"))
	}
	h := start(t, 100, 12, snapshot)

	if screen := h.screen(); !strings.Contains(screen, "app#100") || strings.Contains(screen, "app#149") {
		t.Fatalf("the table does not start at the first row:\n%s", screen)
	}
	h.press("G")
	if screen := h.screen(); !strings.Contains(screen, "app#149") || strings.Contains(screen, "app#100") {
		t.Errorf("the table did not scroll to the last row:\n%s", screen)
	}
	h.press("k")
	if !strings.Contains(h.screen(), "app#149") {
		t.Errorf("one step up scrolled the table, though the cursor was still on screen:\n%s", h.screen())
	}
	h.press("g")
	if !strings.Contains(h.screen(), "app#100") {
		t.Errorf("the table did not scroll back to the first row:\n%s", h.screen())
	}
}

func TestTheTabBarKeepsTheActiveTabOnScreen(t *testing.T) {
	snapshot := board.Snapshot{Taken: clock}
	for i := range 9 {
		snapshot.Tabs = append(snapshot.Tabs, tab(fmt.Sprintf("Section %d", i)))
	}
	h := start(t, 50, 20, snapshot)

	for i := range 9 {
		bar := strings.Split(h.screen(), "\n")[0]
		if !strings.Contains(bar, fmt.Sprintf("Section %d 0", i)) {
			t.Errorf("with tab %d active the bar is %q", i, bar)
		}
		// Three tabs of 13 cells fit in 50.
		if (i > 2) != strings.HasPrefix(bar, "‹") {
			t.Errorf("with tab %d active the bar's start is wrong: %q", i, bar)
		}
		h.press("tab")
	}
}

func TestShowsHowOldAReviewIs(t *testing.T) {
	ages := []struct {
		since time.Duration
		want  string
	}{
		{20 * time.Second, "now"}, {5 * time.Minute, "5m"}, {3 * time.Hour, "3h"}, {49 * time.Hour, "2d"},
		{15 * 24 * time.Hour, "2w"}, {100 * 24 * time.Hour, "3mo"}, {800 * 24 * time.Hour, "2y"},
	}
	h := start(t, 100, 30, twoTabs())
	for _, a := range ages {
		row := reviewRow(attention.Draft, "app#1", "work")
		row.Review.Updated = clock.Add(-a.since)
		if got := h.model.age(row); got != a.want {
			t.Errorf("a review changed %s ago: got %q, want %q", a.since, got, a.want)
		}
	}
	if got := h.model.age(ticketRow(attention.Test, "T-1", "work")); got != "" {
		t.Errorf("a ticket row has the age %q", got)
	}
}

func TestOpenURLRefusesWhatIsNotAWebLink(t *testing.T) {
	for _, url := range []string{"", "file:///etc/passwd", "javascript:alert(1)", "-a Calculator", "/Applications/Calculator.app"} {
		if err := OpenURL(url); err == nil {
			t.Errorf("OpenURL(%q) started a program", url)
		}
	}
}

func TestFollowsTheTerminalBackground(t *testing.T) {
	h := start(t, 100, 30, twoTabs())
	dark := h.model.View().Content

	h.send(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})

	if light := h.model.View().Content; light == dark {
		t.Error("a light background did not change the colours")
	}
}
