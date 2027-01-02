// Package connector opens the configured connections and fetches from all of them at once.
package connector

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/connector/github"
	"github.com/jigsmiths/sitrep/internal/connector/linear"
	"github.com/jigsmiths/sitrep/internal/source"
)

type Connection struct {
	Name    string
	Timeout time.Duration
	Source  any // implements source.ReviewSource, source.TicketSource or both
}

type Result struct {
	Reviews  source.ReviewSet
	Tickets  source.TicketSet
	Problems []config.Problem
	Healthy  int // connections that answered without a problem
}

var (
	_ source.ReviewSource   = (*github.Connector)(nil)
	_ source.ReviewSearcher = (*github.Connector)(nil)
	_ source.TicketSource   = (*linear.Connector)(nil)
)

var openers = map[string]func(config.Connection) (any, error){
	"github": func(c config.Connection) (any, error) { return github.Open(c) },
	"linear": func(c config.Connection) (any, error) { return linear.Open(c) },
}

func OpenAll(configured []config.Connection) ([]Connection, []config.Problem) {
	var connections []Connection
	var problems []config.Problem
	for _, c := range configured {
		open, known := openers[c.Type]
		if !known {
			what := fmt.Sprintf("unknown type %q", c.Type)
			if c.Type == "" {
				what = "the entry has no type"
			}
			types := strings.Join(slices.Sorted(maps.Keys(openers)), ", ")
			problems = append(problems, config.Problem{Connection: c.Name, Message: what + ": use one of " + types})
			continue
		}
		src, err := open(c)
		if err != nil {
			problems = append(problems, config.Problem{Connection: c.Name, Message: oneLine(err)})
			continue
		}
		connections = append(connections, Connection{Name: c.Name, Timeout: c.Timeout, Source: src})
	}
	return connections, problems
}

type Answer struct {
	Connection string
	Reviews    source.ReviewSet
	Tickets    source.TicketSet
	Failed     []string
}

func (a Answer) Healthy() bool { return len(a.Failed) == 0 }

func FetchAll(ctx context.Context, connections []Connection) Result {
	return Merge(FetchEach(ctx, connections))
}

// A slow or broken connection costs only its own data.
func FetchEach(ctx context.Context, connections []Connection) []Answer {
	answers := make([]Answer, len(connections))
	var wg sync.WaitGroup
	for i, c := range connections {
		wg.Go(func() { answers[i] = fetch(ctx, c) })
	}
	wg.Wait()
	return answers
}

func Merge(answers []Answer) Result {
	var result Result
	for _, a := range answers {
		result.Reviews.Authored = append(result.Reviews.Authored, a.Reviews.Authored...)
		result.Reviews.Requested = append(result.Reviews.Requested, a.Reviews.Requested...)
		result.Reviews.ReviewedOfOthers = append(result.Reviews.ReviewedOfOthers, a.Reviews.ReviewedOfOthers...)
		result.Reviews.Mentioned = append(result.Reviews.Mentioned, a.Reviews.Mentioned...)
		result.Tickets.Assigned = append(result.Tickets.Assigned, a.Tickets.Assigned...)
		result.Tickets.Notified = append(result.Tickets.Notified, a.Tickets.Notified...)
		for _, message := range a.Failed {
			result.Problems = append(result.Problems, config.Problem{Connection: a.Connection, Message: message})
		}
		if a.Healthy() {
			result.Healthy++
		}
	}
	return result
}

func fetch(ctx context.Context, c Connection) Answer {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	a := Answer{Connection: c.Name}
	reviewSource, hasReviews := c.Source.(source.ReviewSource)
	ticketSource, hasTickets := c.Source.(source.TicketSource)
	if !hasReviews && !hasTickets {
		a.Failed = []string{"this connection provides neither reviews nor tickets"}
		return a
	}

	var reviewsErr, ticketsErr error
	var wg sync.WaitGroup
	if hasReviews {
		wg.Go(func() { a.Reviews, reviewsErr = ask(ctx, reviewSource.Reviews) })
	}
	if hasTickets {
		wg.Go(func() { a.Tickets, ticketsErr = ask(ctx, ticketSource.Tickets) })
	}
	wg.Wait()
	a.Reviews.Authored, a.Reviews.Requested = withConnection(c, a.Reviews.Authored), withConnection(c, a.Reviews.Requested)
	a.Reviews.ReviewedOfOthers, a.Reviews.Mentioned = withConnection(c, a.Reviews.ReviewedOfOthers), withConnection(c, a.Reviews.Mentioned)
	a.Tickets.Assigned, a.Tickets.Notified = ticketsWithConnection(c, a.Tickets.Assigned), ticketsWithConnection(c, a.Tickets.Notified)

	switch {
	case reviewsErr == nil && ticketsErr == nil:
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		a.Failed = []string{timedOut(c)}
	default:
		for _, err := range []error{reviewsErr, ticketsErr} {
			if err != nil {
				a.Failed = append(a.Failed, oneLine(err))
			}
		}
	}
	return a
}

func Search(ctx context.Context, c Connection, queries []string) ([]source.SearchResult, error) {
	searcher, canSearch := c.Source.(source.ReviewSearcher)
	if !canSearch {
		return nil, errors.New("this connection cannot search reviews: use a connection of a code review service")
	}
	results, err := within(ctx, c, func(ctx context.Context) ([]source.SearchResult, error) {
		return searcher.Search(ctx, queries)
	})
	switch {
	case err != nil:
		return nil, err
	case len(results) != len(queries):
		return nil, fmt.Errorf("the connector gave %d results for %d searches: this is a bug in sitrep, please report it",
			len(results), len(queries))
	}
	for i := range results {
		results[i].Reviews = withConnection(c, results[i].Reviews)
	}
	return results, nil
}

func Threads(ctx context.Context, c Connection, r source.Review) ([]source.Discussion, error) {
	reader, able := c.Source.(source.ThreadReader)
	if !able {
		return nil, errors.New("this connection cannot show review threads")
	}
	return within(ctx, c, func(ctx context.Context) ([]source.Discussion, error) { return reader.UnresolvedThreads(ctx, r) })
}

func Diff(ctx context.Context, c Connection, r source.Review) (string, error) {
	differ, able := c.Source.(source.Differ)
	if !able {
		return "", errors.New("this connection cannot show a diff")
	}
	return within(ctx, c, func(ctx context.Context) (string, error) { return differ.Diff(ctx, r) })
}

func EnableAutoMerge(ctx context.Context, c Connection, r source.Review) error {
	merger, able := c.Source.(source.AutoMerger)
	if !able {
		return errors.New("this connection cannot enable auto-merge")
	}
	_, err := within(ctx, c, func(ctx context.Context) (struct{}, error) { return struct{}{}, merger.EnableAutoMerge(ctx, r) })
	return err
}

func within[T any](ctx context.Context, c Connection, call func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	value, err := ask(ctx, call)
	var none T
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return none, errors.New(timedOut(c))
	case err != nil:
		return none, errors.New(oneLine(err))
	}
	return value, nil
}

func withConnection(c Connection, reviews []source.Review) []source.Review {
	named := slices.Clone(reviews)
	for i := range named {
		named[i].Connection = c.Name
	}
	return named
}

func ticketsWithConnection(c Connection, tickets []source.Ticket) []source.Ticket {
	named := slices.Clone(tickets)
	for i := range named {
		named[i].Connection = c.Name
	}
	return named
}

func timedOut(c Connection) string {
	return fmt.Sprintf("timed out after %s: check the network, or raise timeout for this connection in the config", c.Timeout)
}

// A source that ignores its context or panics must not hold up the others.
func ask[T any](ctx context.Context, call func(context.Context) (T, error)) (T, error) {
	type outcome struct {
		value T
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() {
			if crash := recover(); crash != nil {
				done <- outcome{err: fmt.Errorf("the connector crashed (%v): this is a bug in sitrep, please report it", crash)}
			}
		}()
		value, err := call(ctx)
		done <- outcome{value, err}
	}()
	select {
	case o := <-done:
		return o.value, o.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

func oneLine(err error) string {
	return strings.Join(strings.Fields(err.Error()), " ")
}
