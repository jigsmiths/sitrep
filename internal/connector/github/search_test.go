package github

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/source"
)

func TestReviewsAsksForThreadsOnlyOnAuthoredAndReviewedPullRequests(t *testing.T) {
	var asked string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		asked = args[len(args)-1]
		return []byte(`{"data": {"viewer": {"login": "me"}, "mine": {"nodes": []}, "review": {"nodes": []}}}`), nil
	}
	if _, err := New(withoutNotifications(run)).Reviews(context.Background()); err != nil {
		t.Fatal(err)
	}

	if got := strings.Count(asked, "reviewThreads("); got != 2 {
		t.Errorf("the query asks for review threads %d times, want twice", got)
	}
	for _, want := range []string{
		"first:30){nodes{...withThreads}}",
		"first:50){nodes{...pr}}",
		"reviewThreads(first:30)",
		"first:20){nodes{...withOpenings}}",
		"fragment withOpenings on PullRequest{",
		"reviewThreads(first:20)",
	} {
		if !strings.Contains(asked, want) {
			t.Errorf("the query lacks %q", want)
		}
	}
}

func TestSearchAsksEveryQueryInOneRequest(t *testing.T) {
	var calls [][]string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		return []byte(`{"data": {
  "q0": {"issueCount": 40, "nodes": [
    {"url": "https://github.com/acme/app/pull/1", "number": 1, "title": "pr 1", "state": "MERGED",
     "updatedAt": "2026-12-20T09:00:00Z", "repository": {"nameWithOwner": "acme/app"},
     "author": {"login": "alice", "__typename": "User"}},
    {}
  ]},
  "q1": {"issueCount": 0, "nodes": []}
}}`), nil
	}

	got, err := New(run).Search(context.Background(), []string{"is:merged author:@me", "is:open is:pr label:x sort:created-asc"})
	if err != nil {
		t.Fatal(err)
	}

	if len(calls) != 1 {
		t.Fatalf("gh ran %d times, want once", len(calls))
	}
	query := calls[0][len(calls[0])-1]
	for _, want := range []string{"query($q0:String! $q1:String! )", "q0: search(query:$q0,", "q1: search(query:$q1,"} {
		if !strings.Contains(query, want) {
			t.Errorf("the query lacks %q:\n%s", want, query)
		}
	}
	if strings.Contains(query, "label:x") || strings.Contains(query, "reviewThreads") {
		t.Errorf("the query holds the search text or asks for threads:\n%s", query)
	}
	for _, want := range []string{"q0=is:pr is:merged author:@me sort:updated-desc", "q1=is:open is:pr label:x sort:created-asc"} {
		if !slices.Contains(calls[0], want) {
			t.Errorf("arguments %q lack %q", calls[0], want)
		}
	}
	if len(got) != 2 {
		t.Fatalf("got %d results, want 2", len(got))
	}
	if got[0].Total != 40 || len(got[0].Reviews) != 1 {
		t.Fatalf("first result: got total %d and %d reviews, want 40 and 1", got[0].Total, len(got[0].Reviews))
	}
	review := got[0].Reviews[0]
	if review.Key != "app#1" || review.Status != source.StatusMerged || review.Author != "alice" {
		t.Errorf("review: got %+v, want app#1, merged, by alice", review)
	}
	if want := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC); !review.Updated.Equal(want) {
		t.Errorf("updated: got %v, want %v", review.Updated, want)
	}
	if got[1].Total != 0 || len(got[1].Reviews) != 0 {
		t.Errorf("second result: got %+v, want it empty", got[1])
	}
}

func TestSearchWithoutQueriesAsksNothing(t *testing.T) {
	run := func(context.Context, ...string) ([]byte, error) {
		t.Error("gh ran")
		return nil, nil
	}
	got, err := New(run).Search(context.Background(), nil)
	if err != nil || len(got) != 0 {
		t.Errorf("got %v and error %v, want nothing", got, err)
	}
}

func TestTranslatesThePullRequestState(t *testing.T) {
	states := map[string]source.ReviewStatus{
		"":       source.StatusOpen,
		"OPEN":   source.StatusOpen,
		"MERGED": source.StatusMerged,
		"CLOSED": source.StatusClosed,
	}
	for in, want := range states {
		if got := status(in); got != want {
			t.Errorf("status(%q): got %v, want %v", in, got, want)
		}
	}
}
