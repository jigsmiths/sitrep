package github

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

const reviewedAnswer = `{"data": {"viewer": {"login": "me"}, "mine": {"nodes": []}, "review": {"nodes": []}, "reviewed": {"nodes": [
  {"url": "https://github.com/acme/app/pull/5", "number": 5, "title": "pr 5", "state": "OPEN",
   "repository": {"nameWithOwner": "acme/app"}, "author": {"login": "alice", "__typename": "User"},
   "reviewThreads": {"nodes": [
     {"isResolved": false, "opening": {"nodes": [{"author": {"login": "me"}}]},
      "comments": {"nodes": [{"author": {"login": "alice"}, "body": "it must stay", "url": "https://github.com/acme/app/pull/5#r2"}]}},
     {"isResolved": false, "opening": {"nodes": [{"author": {"login": "bob"}}]},
      "comments": {"nodes": [{"author": {"login": "me"}, "body": "agreed", "url": "https://github.com/acme/app/pull/5#r4"}]}},
     {"isResolved": true, "opening": {"nodes": [{"author": null}]},
      "comments": {"nodes": [{"author": {"login": "alice"}, "body": "done", "url": "https://github.com/acme/app/pull/5#r6"}]}}
   ]}}
]}}}`

func TestReviewsGivesTheReviewsTheViewerReviewed(t *testing.T) {
	var asked string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		asked = args[len(args)-1]
		return []byte(reviewedAnswer), nil
	}

	got, err := New(withoutNotifications(run)).Reviews(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"reviewed-by:@me", "-author:@me", "opening: comments(first:1)"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the query lacks %q:\n%s", want, asked)
		}
	}
	want := []source.Review{{
		URL: "https://github.com/acme/app/pull/5", Key: "app#5", Repo: "acme/app", Number: 5, Title: "pr 5",
		Author: "alice",
		Threads: []source.Thread{
			{Starter: source.StarterViewer, Last: source.Comment{Author: "alice", Body: "it must stay", URL: "https://github.com/acme/app/pull/5#r2"}},
			{Starter: source.StarterSomeoneElse, Last: source.Comment{Author: "me", Body: "agreed", URL: "https://github.com/acme/app/pull/5#r4", Mine: true}},
			{Starter: source.StarterSomeoneElse, Resolved: true, Last: source.Comment{Author: "alice", Body: "done", URL: "https://github.com/acme/app/pull/5#r6"}},
		},
	}}
	if !reflect.DeepEqual(got.ReviewedOfOthers, want) {
		t.Errorf("reviewed:\n got %+v\nwant %+v", got.ReviewedOfOthers, want)
	}
}

func TestSkipReviewedLeavesTheSearchOut(t *testing.T) {
	var asked string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		asked = args[len(args)-1]
		return []byte(`{"data": {"viewer": {"login": "me"}, "mine": {"nodes": []}, "review": {"nodes": []}}}`), nil
	}
	c := New(withoutNotifications(run))
	c.skipReviewed = true

	got, err := c.Reviews(context.Background())

	if err != nil || len(got.ReviewedOfOthers) != 0 {
		t.Errorf("got %+v and error %v, want no reviewed reviews", got.ReviewedOfOthers, err)
	}
	if strings.Contains(asked, "reviewed-by") || strings.Contains(asked, "...withOpenings") {
		t.Errorf("the query still asks for the reviewed reviews:\n%s", asked)
	}
	if !strings.Contains(asked, "author:@me") || !strings.Contains(asked, "user-review-requested:@me") {
		t.Errorf("the query lost its other searches:\n%s", asked)
	}
}
