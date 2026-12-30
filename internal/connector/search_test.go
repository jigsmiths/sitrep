package connector

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/source"
)

type searcher struct {
	reviews
	answer func(ctx context.Context, queries []string) ([]source.SearchResult, error)
}

func (s searcher) Search(ctx context.Context, queries []string) ([]source.SearchResult, error) {
	return s.answer(ctx, queries)
}

func TestFetchEachAnswersInConnectionOrder(t *testing.T) {
	connections := []Connection{
		{Name: "code", Timeout: generous, Source: reviews{set: authored("app#1")}},
		{Name: "broken", Timeout: generous, Source: reviews{err: errors.New("no route")}},
		{Name: "work", Timeout: generous, Source: tickets{set: assigned("T-1")}},
	}

	answers := FetchEach(context.Background(), connections)

	if len(answers) != 3 {
		t.Fatalf("got %d answers, want 3", len(answers))
	}
	if got := reviewKeys(answers[0].Reviews.Authored); !slices.Equal(got, []string{"app#1"}) || !answers[0].Healthy() {
		t.Errorf("first answer: got %+v, want app#1 and no failure", answers[0])
	}
	if answers[1].Healthy() || answers[1].Connection != "broken" || !slices.Equal(answers[1].Failed, []string{"no route"}) {
		t.Errorf("second answer: got %+v, want no route from broken", answers[1])
	}
	if got := ticketKeys(answers[2].Tickets.Assigned); !slices.Equal(got, []string{"T-1"}) {
		t.Errorf("third answer: got tickets %q, want T-1", got)
	}

	result := Merge(answers)
	if result.Healthy != 2 || len(result.Problems) != 1 || result.Problems[0].Connection != "broken" {
		t.Errorf("merged: got %d healthy and problems %v, want 2 and one for broken", result.Healthy, result.Problems)
	}
	if len(result.Reviews.Authored) != 1 || len(result.Tickets.Assigned) != 1 {
		t.Errorf("merged: got %+v, want one review and one ticket", result)
	}
}

func TestSearchPassesTheQueriesOn(t *testing.T) {
	var asked []string
	c := Connection{Name: "code", Timeout: generous, Source: searcher{
		answer: func(_ context.Context, queries []string) ([]source.SearchResult, error) {
			asked = queries
			return []source.SearchResult{{Total: 3}, {Total: 0}}, nil
		},
	}}

	results, err := Search(context.Background(), c, []string{"is:open", "is:merged"})

	if err != nil || len(results) != 2 || results[0].Total != 3 {
		t.Errorf("got %+v and error %v, want two results", results, err)
	}
	if !slices.Equal(asked, []string{"is:open", "is:merged"}) {
		t.Errorf("the source was asked %q", asked)
	}
}

func TestSearchFailures(t *testing.T) {
	cases := []struct {
		name    string
		source  any
		timeout time.Duration
		want    string
	}{
		{"a source that cannot search", tickets{}, generous, "cannot search"},
		{"a failing search", searcher{answer: func(context.Context, []string) ([]source.SearchResult, error) {
			return nil, errors.New("bad\nquery")
		}}, generous, "bad query"},
		{"a slow search", searcher{answer: func(ctx context.Context, _ []string) ([]source.SearchResult, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}, 20 * time.Millisecond, "timed out after 20ms"},
		{"a crashing search", searcher{answer: func(context.Context, []string) ([]source.SearchResult, error) {
			panic("nil map")
		}}, generous, "crashed"},
		{"an answer of the wrong length", searcher{answer: func(context.Context, []string) ([]source.SearchResult, error) {
			return []source.SearchResult{{}}, nil
		}}, generous, "1 results for 2 searches"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			connection := Connection{Name: "code", Timeout: c.timeout, Source: c.source}
			results, err := Search(context.Background(), connection, []string{"a", "b"})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got error %v, want one with %q", err, c.want)
			}
			if results != nil {
				t.Errorf("got results %+v with the error", results)
			}
		})
	}
}
