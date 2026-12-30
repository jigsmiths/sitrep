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
	_ source.ReviewSource = (*github.Connector)(nil)
	_ source.TicketSource = (*linear.Connector)(nil)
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

type answer struct {
	reviews source.ReviewSet
	tickets source.TicketSet
	failed  []string
}

// A slow or broken connection costs only its own data.
func FetchAll(ctx context.Context, connections []Connection) Result {
	answers := make([]answer, len(connections))
	var wg sync.WaitGroup
	for i, c := range connections {
		wg.Go(func() { answers[i] = fetch(ctx, c) })
	}
	wg.Wait()

	var result Result
	for i, a := range answers {
		result.Reviews.Authored = append(result.Reviews.Authored, a.reviews.Authored...)
		result.Reviews.Requested = append(result.Reviews.Requested, a.reviews.Requested...)
		result.Tickets.Assigned = append(result.Tickets.Assigned, a.tickets.Assigned...)
		result.Tickets.Notified = append(result.Tickets.Notified, a.tickets.Notified...)
		for _, message := range a.failed {
			result.Problems = append(result.Problems, config.Problem{Connection: connections[i].Name, Message: message})
		}
		if len(a.failed) == 0 {
			result.Healthy++
		}
	}
	return result
}

func fetch(ctx context.Context, c Connection) answer {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	reviewSource, hasReviews := c.Source.(source.ReviewSource)
	ticketSource, hasTickets := c.Source.(source.TicketSource)
	if !hasReviews && !hasTickets {
		return answer{failed: []string{"this connection provides neither reviews nor tickets"}}
	}

	var a answer
	var reviewsErr, ticketsErr error
	var wg sync.WaitGroup
	if hasReviews {
		wg.Go(func() { a.reviews, reviewsErr = ask(ctx, reviewSource.Reviews) })
	}
	if hasTickets {
		wg.Go(func() { a.tickets, ticketsErr = ask(ctx, ticketSource.Tickets) })
	}
	wg.Wait()

	switch {
	case reviewsErr == nil && ticketsErr == nil:
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		a.failed = []string{fmt.Sprintf(
			"timed out after %s: check the network, or raise timeout for this connection in the config", c.Timeout)}
	default:
		for _, err := range []error{reviewsErr, ticketsErr} {
			if err != nil {
				a.failed = append(a.failed, oneLine(err))
			}
		}
	}
	return a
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
