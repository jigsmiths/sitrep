// Package board fetches everything the interactive view shows and sorts it into the configured tabs.
package board

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/connector"
	"github.com/jigsmiths/sitrep/internal/source"
)

type Board struct {
	Connections []connector.Connection
	Tabs        []config.Tab
	Now         func() time.Time
}

type Snapshot struct {
	Tabs     []Tab
	Problems []config.Problem // the connections that failed in this refresh

	listsTaken  time.Time
	listAnswers []connector.Answer
	lastHealthy map[string]keptAnswer // by connection name
}

type Tab struct {
	Title   string
	Kind    config.TabKind
	Taken   time.Time
	Rows    []attention.Row
	Total   int    // a reviews tab counts every match in the service, which can be more than the rows
	Problem string // why this refresh could not fill the tab, even when rows of an earlier refresh remain

	search keptSearch
}

type keptAnswer struct {
	answer connector.Answer
	at     time.Time
}

type keptSearch struct {
	fetched bool
	result  source.SearchResult
	at      time.Time
}

type batch struct {
	connection connector.Connection
	tabs       []int
	queries    []string
	results    []source.SearchResult
	err        error
}

type fetchScope struct {
	connectionLists bool
	searchTabs      []int
}

// Where a connection fails, the rows of previous stay and a problem says so.
func (b Board) Load(ctx context.Context, previous Snapshot) Snapshot {
	everything := fetchScope{connectionLists: true}
	for i := range b.Tabs {
		everything.searchTabs = append(everything.searchTabs, i)
	}
	return b.load(ctx, previous, everything)
}

func (b Board) LoadTab(ctx context.Context, previous Snapshot, tab int) Snapshot {
	if len(previous.Tabs) != len(b.Tabs) || tab < 0 || tab >= len(b.Tabs) {
		return b.Load(ctx, previous)
	}
	switch kind := b.Tabs[tab].Kind; {
	case kind == config.TabReviews:
		return b.load(ctx, previous, fetchScope{searchTabs: []int{tab}})
	case showsConnectionLists(kind):
		return b.load(ctx, previous, fetchScope{connectionLists: true})
	}
	return previous
}

func showsConnectionLists(kind config.TabKind) bool {
	return kind == config.TabAttention || kind == config.TabMine || kind == config.TabTickets || kind == config.TabSnoozed
}

func (b Board) load(ctx context.Context, previous Snapshot, scope fetchScope) Snapshot {
	now := b.Now()
	tabs := make([]Tab, len(b.Tabs))
	for i := range tabs {
		switch {
		case slices.Contains(scope.searchTabs, i):
			tabs[i].Taken = now
		case len(previous.Tabs) == len(tabs):
			tabs[i].search, tabs[i].Problem, tabs[i].Taken = previous.Tabs[i].search, previous.Tabs[i].Problem, previous.Tabs[i].Taken
		}
	}
	batches, unasked := b.batches(now, scope.searchTabs)
	for i, problem := range unasked {
		tabs[i].Problem = problem
	}

	var fetched []connector.Answer
	var wg sync.WaitGroup
	if scope.connectionLists {
		wg.Go(func() { fetched = connector.FetchEach(ctx, b.Connections) })
	}
	for _, search := range batches {
		wg.Go(func() { search.results, search.err = connector.Search(ctx, search.connection, search.queries) })
	}
	wg.Wait()

	snapshot := Snapshot{Tabs: tabs, listsTaken: previous.listsTaken, listAnswers: previous.listAnswers, lastHealthy: previous.lastHealthy}
	if scope.connectionLists {
		snapshot.listsTaken, snapshot.listAnswers, snapshot.lastHealthy = now, fetched, map[string]keptAnswer{}
		for i, answer := range fetched {
			last, kept := previous.lastHealthy[answer.Connection]
			switch {
			case answer.Healthy():
				last, kept = keptAnswer{answer: answer, at: now}, true
			case kept:
				fetched[i].Reviews, fetched[i].Tickets = last.answer.Reviews, last.answer.Tickets
				fetched[i].Failed = withAge(answer.Failed, last.at)
			}
			if kept {
				snapshot.lastHealthy[answer.Connection] = last
			}
		}
	}
	merged := connector.Merge(snapshot.listAnswers)
	snapshot.Problems = merged.Problems

	for _, search := range batches {
		for n, i := range search.tabs {
			if search.err == nil {
				tabs[i].search = keptSearch{fetched: true, result: search.results[n], at: now}
				continue
			}
			tabs[i].Problem = search.err.Error()
			if len(previous.Tabs) == len(tabs) && previous.Tabs[i].search.fetched {
				tabs[i].search = previous.Tabs[i].search
				tabs[i].Problem = withAge([]string{tabs[i].Problem}, tabs[i].search.at)[0]
				tabs[i].Taken = tabs[i].search.at
			}
		}
	}

	rows := attention.Rows(merged.Reviews, merged.Tickets)
	byReview := map[string]attention.Row{}
	for _, row := range rows {
		if row.HasReview() {
			byReview[row.Review.URL] = asReview(row)
		}
	}
	for i, configured := range b.Tabs {
		tab := &tabs[i]
		tab.Title, tab.Kind = configured.Title, configured.Kind
		switch configured.Kind {
		case config.TabInvalid:
			tab.Problem = configured.Problem
		case config.TabAttention, config.TabSnoozed:
			tab.Rows, tab.Taken = rows, snapshot.listsTaken
		case config.TabTickets:
			tab.Rows, tab.Taken = attention.AssignedTickets(merged.Reviews, merged.Tickets), snapshot.listsTaken
		case config.TabMine:
			tab.Taken = snapshot.listsTaken
			for _, review := range merged.Reviews.Authored {
				if row, known := byReview[review.URL]; known {
					tab.Rows = append(tab.Rows, row)
				}
			}
			slices.SortStableFunc(tab.Rows, func(a, b attention.Row) int {
				return cmp.Or(cmp.Compare(a.State, b.State), cmp.Compare(a.Key, b.Key))
			})
		case config.TabReviews:
			for _, review := range tab.search.result.Reviews {
				row, known := byReview[review.URL]
				if !known {
					row = attention.ForReview(review)
				}
				tab.Rows = append(tab.Rows, row)
			}
			slices.SortStableFunc(tab.Rows, func(a, b attention.Row) int { return cmp.Compare(a.State, b.State) })
		}
		tab.Total = max(len(tab.Rows), tab.search.result.Total)
	}
	return snapshot
}

// Each connection gets one request for all its tabs. unasked is by tab index.
func (b Board) batches(now time.Time, searches []int) (batches []*batch, unasked map[int]string) {
	unasked = map[int]string{}
	for i, tab := range b.Tabs {
		if tab.Kind != config.TabReviews || !slices.Contains(searches, i) {
			continue
		}
		at := slices.IndexFunc(b.Connections, func(c connector.Connection) bool { return c.Name == tab.Connection })
		if at < 0 {
			unasked[i] = fmt.Sprintf("connection %q is not open: check the name, and the problems of the connections", tab.Connection)
			continue
		}
		query, err := expand(tab.Filters, now)
		if err != nil {
			unasked[i] = err.Error()
			continue
		}
		into := slices.IndexFunc(batches, func(s *batch) bool { return s.connection.Name == tab.Connection })
		if into < 0 {
			batches = append(batches, &batch{connection: b.Connections[at]})
			into = len(batches) - 1
		}
		batches[into].tabs = append(batches[into].tabs, i)
		batches[into].queries = append(batches[into].queries, query)
	}
	return batches, unasked
}

// In a tab of reviews, a row that Rows joined to a ticket shows as its review.
func asReview(row attention.Row) attention.Row {
	row.Key, row.Title = row.Review.Key, row.Review.Title
	return row
}

func withAge(messages []string, at time.Time) []string {
	aged := make([]string, len(messages))
	for i, message := range messages {
		aged[i] = message + "; showing the rows from " + at.Format("15:04")
	}
	return aged
}
