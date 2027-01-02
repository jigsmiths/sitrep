package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/board"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/snooze"
	"github.com/jigsmiths/sitrep/internal/source"
)

var clock = time.Date(2026, 3, 10, 14, 2, 5, 0, time.UTC)

type harness struct {
	t            *testing.T
	model        Model
	queue        []board.Snapshot // what each load answers, in order. The last one repeats.
	loads        []board.Snapshot // the snapshot each load started from, for one tab or all
	tabLoads     []int
	opened       []string
	openErr      error
	quit         bool
	clockAdvance time.Duration
	rawOutput    []string

	discussions []source.Discussion
	diff        string
	actionErr   error
	asked       []string
}

func newHarness(t *testing.T, problems []config.Problem, snapshots ...board.Snapshot) *harness {
	t.Helper()
	h := &harness{t: t, queue: snapshots}
	var titles []string
	for _, tab := range snapshots[0].Tabs {
		titles = append(titles, tab.Title)
	}
	h.model = New(context.Background(), Options{
		Load: func(_ context.Context, previous board.Snapshot) board.Snapshot {
			h.loads = append(h.loads, previous)
			next := h.queue[0]
			if len(h.queue) > 1 {
				h.queue = h.queue[1:]
			}
			return next
		},
		LoadTab: func(_ context.Context, previous board.Snapshot, tab int) board.Snapshot {
			h.loads = append(h.loads, previous)
			h.tabLoads = append(h.tabLoads, tab)
			next := h.queue[0]
			if len(h.queue) > 1 {
				h.queue = h.queue[1:]
			}
			return next
		},
		Open: func(url string) error {
			h.opened = append(h.opened, url)
			return h.openErr
		},
		Threads: func(_ context.Context, r source.Review) ([]source.Discussion, error) {
			h.asked = append(h.asked, "threads "+r.Key)
			return h.discussions, h.actionErr
		},
		Diff: func(_ context.Context, r source.Review) (string, error) {
			h.asked = append(h.asked, "diff "+r.Key)
			return h.diff, h.actionErr
		},
		EnableAutoMerge: func(_ context.Context, r source.Review) error {
			h.asked = append(h.asked, "merge "+r.Key)
			return h.actionErr
		},
		Snoozes:  snooze.InMemory(),
		Now:      func() time.Time { return clock.Add(h.clockAdvance) },
		Refresh:  time.Millisecond,
		Titles:   titles,
		Problems: problems,
	})
	return h
}

func start(t *testing.T, width, height int, snapshots ...board.Snapshot) *harness {
	t.Helper()
	h := newHarness(t, nil, snapshots...)
	h.send(tea.WindowSizeMsg{Width: width, Height: height})
	h.run(h.model.Init())
	return h
}

func (h *harness) send(msg tea.Msg) {
	model, cmd := h.model.Update(msg)
	h.model = model.(Model)
	h.run(cmd)
}

func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, each := range msg {
			h.run(each)
		}
	case tickMsg, nil:
		// A tick fed back would start the next tick, without end.
	case tea.QuitMsg:
		h.quit = true
	case tea.RawMsg:
		h.rawOutput = append(h.rawOutput, fmt.Sprint(msg.Msg))
	default:
		h.send(msg)
	}
}

func (h *harness) press(keys ...string) {
	for _, name := range keys {
		h.send(key(name))
	}
}

func (h *harness) screen() string {
	return ansi.Strip(h.model.View().Content)
}

func (h *harness) selectedKey() string {
	row, _ := h.model.selected()
	return row.Key
}

func key(name string) tea.KeyPressMsg {
	special := map[string]tea.Key{
		"tab":       {Code: tea.KeyTab},
		"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift},
		"enter":     {Code: tea.KeyEnter},
		"esc":       {Code: tea.KeyEscape},
		"backspace": {Code: tea.KeyBackspace},
		"up":        {Code: tea.KeyUp},
		"down":      {Code: tea.KeyDown},
		"left":      {Code: tea.KeyLeft},
		"right":     {Code: tea.KeyRight},
		"ctrl+c":    {Code: 'c', Mod: tea.ModCtrl},
		"space":     {Code: tea.KeySpace, Text: " "},
	}
	if k, known := special[name]; known {
		return tea.KeyPressMsg(k)
	}
	return tea.KeyPressMsg(tea.Key{Code: []rune(name)[0], Text: name})
}

func reviewRow(state attention.State, key, title string, reasons ...string) attention.Row {
	url := "https://code.example.test/acme/" + key
	status := source.StatusOpen
	if state == attention.Merged {
		status = source.StatusMerged
	}
	return attention.Row{
		State: state, Key: key, Title: title, Reasons: reasons, Needs: needsOf(state, reasons), OpenURL: url + "#thread",
		Subject: attention.SubjectReview,
		Review:  source.Review{URL: url, Key: key, Title: title, Status: status, Updated: clock.Add(-49 * time.Hour)},
		Preview: key + "  " + title + "\nreview: approved  CI: passing  merge: clean\n" + url,
	}
}

func needsOf(state attention.State, reasons []string) []attention.Need {
	needs := make([]attention.Need, len(reasons))
	for i, reason := range reasons {
		needs[i] = attention.Need{State: state, Reason: reason}
	}
	return needs
}

func ticketRow(state attention.State, key, title string, reasons ...string) attention.Row {
	url := "https://work.example.test/" + key
	return attention.Row{
		State: state, Key: key, Title: title, Reasons: reasons, Needs: needsOf(state, reasons), OpenURL: url,
		Subject: attention.SubjectTicket,
		Ticket:  source.Ticket{URL: url, Key: key, Title: title},
		Preview: key + "  In Progress\n" + title + "\n" + url,
	}
}

func tab(title string, rows ...attention.Row) board.Tab {
	return board.Tab{Title: title, Rows: rows, Total: len(rows), Taken: clock}
}

func twoTabs() board.Snapshot {
	return board.Snapshot{
		Tabs: []board.Tab{
			tab("Attention",
				reviewRow(attention.Reply, "app#1", "fix the login page", "1 thread"),
				ticketRow(attention.Test, "T-7", "export the report", "QA"),
				reviewRow(attention.Waiting, "lib#4", "bump the parser", "waiting on review"),
			),
			tab("Merged", reviewRow(attention.Merged, "app#9", "old work", "merged")),
		},
	}
}

func TestShowsLoadingUntilTheFirstSnapshot(t *testing.T) {
	h := newHarness(t, nil, twoTabs())
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})

	before := h.screen()
	for _, want := range []string{"Attention", "Merged", "Loading"} {
		if !strings.Contains(before, want) {
			t.Errorf("before the first snapshot the screen lacks %q:\n%s", want, before)
		}
	}

	h.run(h.model.Init())

	if len(h.loads) != 1 || len(h.loads[0].Tabs) != 0 {
		t.Fatalf("loads: got %d, want one that starts from an empty snapshot", len(h.loads))
	}
	after := h.screen()
	for _, want := range []string{"Attention 3", "Merged 1", "REPLY", "app#1", "fix the login page", "1 thread", "T-7", "lib#4", "14:02:05"} {
		if !strings.Contains(after, want) {
			t.Errorf("after the first snapshot the screen lacks %q:\n%s", want, after)
		}
	}
	if strings.Contains(after, "Loading") || strings.Contains(after, "app#9") {
		t.Errorf("the screen still loads, or shows a row of another tab:\n%s", after)
	}
}

func TestMovesTheCursor(t *testing.T) {
	h := start(t, 120, 30, twoTabs())
	steps := []struct{ key, want string }{
		{"j", "T-7"}, {"down", "lib#4"}, {"j", "lib#4"}, {"k", "T-7"}, {"up", "app#1"}, {"k", "app#1"},
		{"G", "lib#4"}, {"g", "app#1"},
	}
	for _, step := range steps {
		h.press(step.key)
		if got := h.selectedKey(); got != step.want {
			t.Fatalf("after %q the cursor is on %q, want %q", step.key, got, step.want)
		}
	}
}

func TestSwitchesTabsAndRemembersEachCursor(t *testing.T) {
	h := start(t, 120, 30, twoTabs())
	h.press("j")

	for _, step := range []struct {
		key  string
		tab  int
		want string
	}{
		{"tab", 1, "app#9"}, {"tab", 0, "T-7"}, {"shift+tab", 1, "app#9"}, {"left", 0, "T-7"}, {"right", 1, "app#9"},
	} {
		h.press(step.key)
		if h.model.tab != step.tab || h.selectedKey() != step.want {
			t.Fatalf("after %q: tab %d with the cursor on %q, want tab %d on %q", step.key, h.model.tab, h.selectedKey(), step.tab, step.want)
		}
	}
	if screen := h.screen(); !strings.Contains(screen, "old work") || strings.Contains(screen, "fix the login page") {
		t.Errorf("the screen does not show the second tab alone:\n%s", screen)
	}
}

func TestARefreshKeepsTheCursorOnItsRow(t *testing.T) {
	first := twoTabs()
	second := twoTabs()
	second.Tabs[0] = tab("Attention",
		reviewRow(attention.Reply, "new#1", "brand new", "2 threads"),
		first.Tabs[0].Rows[0], first.Tabs[0].Rows[1], first.Tabs[0].Rows[2],
	)
	third := twoTabs()
	third.Tabs[0] = tab("Attention", first.Tabs[0].Rows[0])
	h := start(t, 120, 30, first, second, third)
	h.press("j")

	h.press("r")
	if got := h.selectedKey(); got != "T-7" {
		t.Errorf("after a row arrived above, the cursor is on %q, want T-7", got)
	}
	if len(h.loads) != 2 || len(h.loads[1].Tabs) != 2 {
		t.Errorf("the refresh did not pass the snapshot on screen to Load: %d loads", len(h.loads))
	}

	h.press("r")
	if got := h.selectedKey(); got != "app#1" {
		t.Errorf("after its row left, the cursor is on %q, want the last row app#1", got)
	}
}

func TestTheTimerRefreshesUnlessARefreshIsRunning(t *testing.T) {
	h := newHarness(t, nil, twoTabs())

	h.send(tickMsg{})
	if len(h.loads) != 0 {
		t.Fatalf("a tick during the first load started %d more loads", len(h.loads))
	}
	if h.model.phase != firstLoad {
		t.Fatal("the model is not in its first load at the start")
	}

	h.run(h.model.Init())
	h.send(tickMsg{})
	if len(h.loads) != 2 {
		t.Errorf("after the first load and one tick: %d loads, want 2", len(h.loads))
	}
	h.press("r")
	if len(h.loads) != 3 || h.model.phase != idle {
		t.Errorf("after r: %d loads and phase %v, want 3 and idle", len(h.loads), h.model.phase)
	}
}

func TestRRefreshesTheTabAndCapitalRRefreshesEverything(t *testing.T) {
	later := twoTabs()
	later.Tabs[1].Taken = clock.Add(time.Hour)
	h := start(t, 120, 30, twoTabs(), later)

	h.press("r", "tab", "r")
	if !slices.Equal(h.tabLoads, []int{0, 1}) {
		t.Fatalf("r loaded the tabs %v, want the active one each time: 0, then 1", h.tabLoads)
	}
	if screen := h.screen(); !strings.Contains(screen, "15:02:05") || strings.Contains(screen, "14:02:05") {
		t.Errorf("the clock is not the active tab's:\n%s", screen)
	}
	h.press("shift+tab")
	if screen := h.screen(); !strings.Contains(screen, "14:02:05") {
		t.Errorf("the clock did not follow the tab:\n%s", screen)
	}

	loads := len(h.loads)
	h.press("R")
	if len(h.tabLoads) != 2 || len(h.loads) != loads+1 {
		t.Errorf("R: %d loads of one tab and %d loads in all, want 2 and %d", len(h.tabLoads), len(h.loads), loads+1)
	}

	h.press("tab")
	oneTab, _ := h.model.Update(key("r"))
	if screen := ansi.Strip(oneTab.(Model).View().Content); !strings.Contains(screen, "refreshing Merged…") {
		t.Errorf("r does not name the tab it refreshes:\n%s", screen)
	}
	everything, _ := h.model.Update(key("R"))
	if screen := ansi.Strip(everything.(Model).View().Content); !strings.Contains(screen, "refreshing…") {
		t.Errorf("R does not say it refreshes:\n%s", screen)
	}
	_, second := oneTab.Update(key("R"))
	if second != nil {
		t.Error("R started a load while r's was running")
	}
}

func TestARefreshTheUserAskedForSaysWhenItIsDone(t *testing.T) {
	changed := twoTabs()
	changed.Tabs[0].Rows[2] = reviewRow(attention.Merge, "lib#4", "bump the parser", "approved")
	changed.Tabs[1].Rows = append(changed.Tabs[1].Rows, reviewRow(attention.Merged, "app#8", "older work", "merged"))
	failed := twoTabs()
	failed.Tabs[1].Problem = "no route to host; showing the rows from 14:02"
	h := start(t, 120, 30, twoTabs(), twoTabs(), changed, twoTabs(), changed, failed)

	h.press("r")
	if screen := h.screen(); !strings.Contains(screen, "Attention refreshed: no changes") {
		t.Errorf("r without changes does not say so:\n%s", screen)
	}
	h.press("r")
	if screen := h.screen(); !strings.Contains(screen, "Attention refreshed: 1 row changed") {
		t.Errorf("r does not count the changed row of its tab alone:\n%s", screen)
	}
	h.press("j")
	if strings.Contains(h.screen(), "refreshed") {
		t.Errorf("the notice stays after the next key:\n%s", h.screen())
	}

	h.press("R")
	h.press("R")
	if screen := h.screen(); !strings.Contains(screen, "Everything refreshed: 2 rows changed") {
		t.Errorf("R does not count the changed rows of every tab:\n%s", screen)
	}

	h.press("tab", "r")
	if screen := h.screen(); strings.Contains(screen, "refreshed") || !strings.Contains(screen, "no route to host") {
		t.Errorf("a refresh that failed says it refreshed, or hides its problem:\n%s", screen)
	}

	h.send(tickMsg{})
	if strings.Contains(h.screen(), "refreshed") {
		t.Errorf("the timer's refresh left a notice:\n%s", h.screen())
	}
}

func TestATickSchedulesTheNextOne(t *testing.T) {
	h := newHarness(t, nil, twoTabs())
	_, cmd := h.model.Update(tickMsg{})
	if cmd == nil {
		t.Fatal("a tick gave no command, so the timer stops")
	}
	if _, isTick := cmd().(tickMsg); !isTick {
		t.Errorf("a tick during a load gave %T, want only the next tick", cmd())
	}
}

func TestMarksRowsThatChanged(t *testing.T) {
	first := twoTabs()
	second := twoTabs()
	second.Tabs[0].Rows[2] = reviewRow(attention.Merge, "lib#4", "bump the parser", "approved")
	h := start(t, 120, 30, first, second)

	if strings.Contains(h.screen(), "•") {
		t.Fatalf("the first snapshot has marks:\n%s", h.screen())
	}
	h.press("r")

	screen := h.screen()
	if !strings.Contains(screen, "Attention 3 •") || strings.Contains(screen, "Merged 1 •") {
		t.Errorf("the tab bar does not mark only the tab with the change:\n%s", screen)
	}
	var marked []string
	for line := range strings.SplitSeq(screen, "\n") {
		if strings.HasPrefix(line, "• ") {
			marked = append(marked, strings.Fields(line)[2])
		}
	}
	if !slices.Equal(marked, []string{"lib#4"}) {
		t.Errorf("marked rows: got %q, want lib#4 alone:\n%s", marked, screen)
	}

	h.press("G")
	if !strings.Contains(h.screen(), "• ") {
		t.Errorf("the mark left when the cursor arrived, before the user could see it:\n%s", h.screen())
	}
	h.press("k")
	if strings.Contains(h.screen(), "•") {
		t.Errorf("the mark stays after the cursor left the row:\n%s", h.screen())
	}
}

func TestFiltersRows(t *testing.T) {
	h := start(t, 120, 30, twoTabs())

	h.press("/", "P", "A", "R")
	if screen := h.screen(); !strings.Contains(screen, "/ PAR") {
		t.Errorf("the screen does not show what is typed:\n%s", screen)
	}
	h.press("backspace", "backspace", "backspace", "p", "a", "r", "s")
	screen := h.screen()
	if !strings.Contains(screen, "lib#4") || strings.Contains(screen, "app#1") || strings.Contains(screen, "T-7") {
		t.Errorf("filter pars: want lib#4 alone:\n%s", screen)
	}
	if !strings.Contains(screen, "Attention 1") || h.selectedKey() != "lib#4" {
		t.Errorf("filter pars: want a count of 1 and the cursor on lib#4, got %q:\n%s", h.selectedKey(), screen)
	}

	h.press("enter", "q")
	if !h.quit {
		t.Error("after enter ended the typing, q did not quit")
	}
}

func TestAFilterStaysAfterEnterAndGoesWithEsc(t *testing.T) {
	h := start(t, 120, 30, twoTabs())
	h.press("/", "q", "a", "enter")

	if h.quit {
		t.Fatal("typing q in the filter quit")
	}
	screen := h.screen()
	if !strings.Contains(screen, "filter: qa") || !strings.Contains(screen, "T-7") || strings.Contains(screen, "app#1") {
		t.Errorf("after enter the filter qa is not kept:\n%s", screen)
	}

	h.press("/", "z", "z")
	if screen := h.screen(); !strings.Contains(screen, `Nothing matches "qazz"`) {
		t.Errorf("a filter without matches does not say so:\n%s", screen)
	}
	h.press("esc")
	if screen := h.screen(); !strings.Contains(screen, "app#1") || strings.Contains(screen, "filter:") {
		t.Errorf("esc did not clear the filter:\n%s", screen)
	}
}

func TestOpensLinks(t *testing.T) {
	h := start(t, 120, 30, twoTabs())

	h.press("enter", "p", "l")
	want := []string{"https://code.example.test/acme/app#1#thread", "https://code.example.test/acme/app#1"}
	if !slices.Equal(h.opened, want) {
		t.Errorf("opened %q, want %q", h.opened, want)
	}
	if screen := h.screen(); !strings.Contains(screen, "This row has no ticket") {
		t.Errorf("l on a row without a ticket does not say so:\n%s", screen)
	}

	h.press("j")
	if strings.Contains(h.screen(), "This row has no ticket") {
		t.Errorf("the notice stays after the next key:\n%s", h.screen())
	}
	h.opened = nil
	h.press("l", "p")
	if !slices.Equal(h.opened, []string{"https://work.example.test/T-7"}) {
		t.Errorf("on the ticket row, opened %q, want the ticket alone", h.opened)
	}
	if screen := h.screen(); !strings.Contains(screen, "This row has no review") {
		t.Errorf("p on a row without a review does not say so:\n%s", screen)
	}

	h.openErr = errors.New("no browser")
	h.press("enter")
	if screen := h.screen(); !strings.Contains(screen, "Cannot open the link: no browser") {
		t.Errorf("a failed open does not show:\n%s", screen)
	}
}

func TestShowsProblems(t *testing.T) {
	snapshot := twoTabs()
	snapshot.Problems = []config.Problem{{Connection: "work", Message: "the key was rejected: check LINEAR_API_KEY"}}
	snapshot.Tabs[1].Problem = "no route to host; showing the rows from 13:58"
	h := newHarness(t, []config.Problem{{Connection: "refresh", Message: "\"soon\" is not a duration"}}, snapshot)
	h.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h.run(h.model.Init())

	screen := h.screen()
	for _, want := range []string{`!  refresh: "soon" is not a duration`, "!  work: the key was rejected: check LINEAR_API_KEY", "Merged 1 !"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "no route to host") {
		t.Errorf("the problem of another tab shows:\n%s", screen)
	}

	h.press("tab")
	if screen := h.screen(); !strings.Contains(screen, "!  Merged: no route to host; showing the rows from 13:58") || !strings.Contains(screen, "app#9") {
		t.Errorf("the tab's problem and its kept rows do not both show:\n%s", screen)
	}
}

func TestQuits(t *testing.T) {
	for _, name := range []string{"q", "ctrl+c"} {
		h := start(t, 120, 30, twoTabs())
		h.press(name)
		if !h.quit {
			t.Errorf("%s did not quit", name)
		}
	}
	h := start(t, 120, 30, twoTabs())
	h.press("/", "ctrl+c")
	if !h.quit {
		t.Error("ctrl+c did not quit while typing a filter")
	}
}
