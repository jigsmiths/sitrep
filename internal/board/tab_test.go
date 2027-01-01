package board

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

const (
	attentionTab = iota
	mineTab
	mergedTab
	openTab
)

func TestLoadTabOfReviewsSearchesForThatTabAlone(t *testing.T) {
	codeSource, b := fixture()
	first := b.Load(context.Background(), Snapshot{})

	approved := first.Tabs[openTab].Rows[0].Review
	codeSource.byQuery[openQuery] = source.SearchResult{Reviews: []source.Review{approved}, Total: 1}
	later := nine.Add(time.Minute)
	b.Now = func() time.Time { return later }
	second := b.LoadTab(context.Background(), first, openTab)

	if codeSource.listed != 1 {
		t.Errorf("the lists were fetched %d times, want only by the first load", codeSource.listed)
	}
	if want := []string{openQuery}; len(codeSource.queries) != 2 || !slices.Equal(codeSource.queries[1], want) {
		t.Errorf("searches: got %q, want a second one of %q", codeSource.queries, want)
	}
	open := second.Tabs[openTab]
	if got, want := summary(open.Rows), []string{"MERGE app#1 approved | pr 1"}; !slices.Equal(got, want) || open.Total != 1 {
		t.Errorf("the open tab: got %q with total %d, want %q with total 1", got, open.Total, want)
	}
	if !open.Rows[0].HasTicket() {
		t.Error("the open tab's row lost its ticket")
	}
	if !open.Taken.Equal(later) {
		t.Errorf("the open tab was taken at %v, want %v", open.Taken, later)
	}
	for _, i := range []int{attentionTab, mineTab, mergedTab} {
		before, after := first.Tabs[i], second.Tabs[i]
		if !slices.Equal(summary(after.Rows), summary(before.Rows)) || after.Total != before.Total || after.Problem != "" {
			t.Errorf("tab %q changed: got %q, total %d and problem %q", after.Title, summary(after.Rows), after.Total, after.Problem)
		}
		if !after.Taken.Equal(nine) {
			t.Errorf("tab %q was taken at %v, want the first load's %v", after.Title, after.Taken, nine)
		}
	}
}

func TestLoadTabOfTheListsRefreshesBothListTabsAndSearchesForNothing(t *testing.T) {
	codeSource, b := fixture()
	first := b.Load(context.Background(), Snapshot{})

	codeSource.set.Authored = codeSource.set.Authored[:1]
	later := nine.Add(time.Minute)
	b.Now = func() time.Time { return later }
	second := b.LoadTab(context.Background(), first, mineTab)

	if codeSource.listed != 2 || len(codeSource.queries) != 1 {
		t.Errorf("got %d fetches of the lists and %d searches, want 2 and the first load's 1", codeSource.listed, len(codeSource.queries))
	}
	if got, want := summary(second.Tabs[mineTab].Rows), []string{"MERGE app#1 approved | pr 1"}; !slices.Equal(got, want) {
		t.Errorf("mine: got %q, want %q", got, want)
	}
	if got := summary(second.Tabs[attentionTab].Rows); len(got) != 2 {
		t.Errorf("attention: got %q, want it without the draft too", got)
	}
	for _, i := range []int{attentionTab, mineTab} {
		if !second.Tabs[i].Taken.Equal(later) {
			t.Errorf("tab %q was taken at %v, want %v", second.Tabs[i].Title, second.Tabs[i].Taken, later)
		}
	}
	merged := second.Tabs[mergedTab]
	if !merged.Taken.Equal(nine) || merged.Total != 40 || len(merged.Rows) != 1 {
		t.Errorf("the merged tab changed: taken at %v, total %d, %d rows", merged.Taken, merged.Total, len(merged.Rows))
	}
}

func TestLoadTabThatFailsKeepsItsRowsAndLeavesTheOtherTabsAlone(t *testing.T) {
	codeSource, b := fixture()
	first := b.Load(context.Background(), Snapshot{})

	codeSource.err = errors.New("no route to host")
	b.Now = func() time.Time { return nine.Add(time.Minute) }
	second := b.LoadTab(context.Background(), first, openTab)

	const stale = "no route to host; showing the rows from 09:00"
	open := second.Tabs[openTab]
	if open.Problem != stale || len(open.Rows) != 2 || !open.Taken.Equal(nine) {
		t.Errorf("the open tab: got problem %q, %d rows, taken at %v; want %q, its 2 rows and %v", open.Problem, len(open.Rows), open.Taken, stale, nine)
	}
	if second.Tabs[mergedTab].Problem != "" || len(second.Problems) != 0 {
		t.Errorf("the failure spread: merged has %q, the connections have %v", second.Tabs[mergedTab].Problem, second.Problems)
	}

	failedLists := b.LoadTab(context.Background(), second, attentionTab)
	if len(failedLists.Problems) != 1 || len(failedLists.Tabs[attentionTab].Rows) != 3 {
		t.Fatalf("after the lists fail: got problems %v and %d rows, want one problem and the 3 rows", failedLists.Problems, len(failedLists.Tabs[attentionTab].Rows))
	}
	codeSource.err = nil
	third := b.LoadTab(context.Background(), failedLists, openTab)
	if third.Tabs[openTab].Problem != "" {
		t.Errorf("the open tab still has %q", third.Tabs[openTab].Problem)
	}
	if len(third.Problems) != 1 || third.Problems[0].Message != stale {
		t.Errorf("a search dropped the problem of the lists: got %v", third.Problems)
	}
}

func TestATicketsTabShowsTheAssignedTicketsAndRefreshesWithTheLists(t *testing.T) {
	codeSource, b := fixture()
	queued := source.Ticket{Key: "T-2", Title: "ticket 2", URL: "https://work.example.test/T-2", Status: "Todo"}
	tickets := b.Connections[1].Source.(work)
	tickets.set.Assigned = append(tickets.set.Assigned, queued)
	b.Connections[1].Source = tickets
	b.Tabs = append(b.Tabs, config.Tab{Title: "Tickets", Kind: config.TabTickets})
	const ticketsTab = 4

	first := b.Load(context.Background(), Snapshot{})

	tab := first.Tabs[ticketsTab]
	want := []string{"MERGE T-1 In Progress, approved | ticket 1", "TODO T-2 Todo | ticket 2"}
	if got := summary(tab.Rows); !slices.Equal(got, want) || tab.Total != 2 || tab.Problem != "" {
		t.Errorf("the tickets tab: got %q, total %d and problem %q; want %q", got, tab.Total, tab.Problem, want)
	}
	if got := summary(first.Tabs[attentionTab].Rows); len(got) != 3 {
		t.Errorf("attention changed: got %q, want its 3 rows without the queued ticket", got)
	}

	later := nine.Add(time.Minute)
	b.Now = func() time.Time { return later }
	second := b.LoadTab(context.Background(), first, ticketsTab)
	if codeSource.listed != 2 || len(codeSource.queries) != 1 {
		t.Errorf("got %d fetches of the lists and %d searches, want 2 and the first load's 1", codeSource.listed, len(codeSource.queries))
	}
	if !second.Tabs[ticketsTab].Taken.Equal(later) || !second.Tabs[attentionTab].Taken.Equal(later) {
		t.Errorf("taken: tickets at %v and attention at %v, want both at %v", second.Tabs[ticketsTab].Taken, second.Tabs[attentionTab].Taken, later)
	}
}

func TestASnoozedTabGetsTheAttentionRowsAndRefreshesWithTheLists(t *testing.T) {
	codeSource, b := fixture()
	b.Tabs = append(b.Tabs, config.Tab{Title: "Snoozed", Kind: config.TabSnoozed})
	const snoozedTab = 4

	first := b.Load(context.Background(), Snapshot{})

	tab := first.Tabs[snoozedTab]
	if got, want := summary(tab.Rows), summary(first.Tabs[attentionTab].Rows); !slices.Equal(got, want) || tab.Problem != "" {
		t.Errorf("the snoozed tab: got %q and problem %q, want the rows of attention %q", got, tab.Problem, want)
	}

	later := nine.Add(time.Minute)
	b.Now = func() time.Time { return later }
	second := b.LoadTab(context.Background(), first, snoozedTab)
	if codeSource.listed != 2 || len(codeSource.queries) != 1 {
		t.Errorf("got %d fetches of the lists and %d searches, want 2 and the first load's 1", codeSource.listed, len(codeSource.queries))
	}
	if !second.Tabs[snoozedTab].Taken.Equal(later) {
		t.Errorf("taken: got %v, want %v", second.Tabs[snoozedTab].Taken, later)
	}
}

func TestLoadTabWithoutASnapshotLoadsEverything(t *testing.T) {
	codeSource, b := fixture()

	snapshot := b.LoadTab(context.Background(), Snapshot{}, openTab)

	if codeSource.listed != 1 || len(codeSource.queries) != 1 || len(codeSource.queries[0]) != 2 {
		t.Errorf("got %d fetches of the lists and the searches %q, want everything once", codeSource.listed, codeSource.queries)
	}
	if len(snapshot.Tabs[attentionTab].Rows) != 3 {
		t.Errorf("attention has %d rows, want 3", len(snapshot.Tabs[attentionTab].Rows))
	}
}
