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
	Taken    time.Time

	lastHealthy map[string]keptAnswer // by connection name
}

type Tab struct {
	Title   string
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

// Where a connection fails, the rows of previous stay and a problem says so.
func (b Board) Load(ctx context.Context, previous Snapshot) Snapshot {
	now := b.Now()
	tabs := make([]Tab, len(b.Tabs))
	batches, unasked := b.batches(now)
	for i, problem := range unasked {
		tabs[i].Problem = problem
	}

	var answers []connector.Answer
	var wg sync.WaitGroup
	wg.Go(func() { answers = connector.FetchEach(ctx, b.Connections) })
	for _, search := range batches {
		wg.Go(func() { search.results, search.err = connector.Search(ctx, search.connection, search.queries) })
	}
	wg.Wait()

	snapshot := Snapshot{Tabs: tabs, Taken: now, lastHealthy: map[string]keptAnswer{}}
	for i, answer := range answers {
		last, kept := previous.lastHealthy[answer.Connection]
		switch {
		case answer.Healthy():
			last, kept = keptAnswer{answer: answer, at: now}, true
		case kept:
			answers[i].Reviews, answers[i].Tickets = last.answer.Reviews, last.answer.Tickets
			answers[i].Failed = withAge(answer.Failed, last.at)
		}
		if kept {
			snapshot.lastHealthy[answer.Connection] = last
		}
	}
	merged := connector.Merge(answers)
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
		tab.Title = configured.Title
		switch configured.Kind {
		case config.TabInvalid:
			tab.Problem = configured.Problem
		case config.TabAttention:
			tab.Rows = rows
		case config.TabMine:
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
func (b Board) batches(now time.Time) (batches []*batch, unasked map[int]string) {
	unasked = map[int]string{}
	for i, tab := range b.Tabs {
		if tab.Kind != config.TabReviews {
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
