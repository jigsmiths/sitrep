package github

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

var review = source.Review{Repo: "acme/app", Number: 12, Key: "app#12"}

type call struct {
	args []string
}

func recorder(calls *[]call, out string, err error) Runner {
	return func(_ context.Context, args ...string) ([]byte, error) {
		*calls = append(*calls, call{args})
		return []byte(out), err
	}
}

func TestThreadsGivesTheUnresolvedDiscussions(t *testing.T) {
	var calls []call
	c := New(recorder(&calls, `{"data": {"viewer": {"login": "me"}, "repository": {"pullRequest": {"reviewThreads": {"nodes": [
  {"isResolved": false, "path": "a.go", "line": 12, "comments": {"nodes": [
    {"author": {"login": "me"}, "body": "why?", "url": "https://github.com/acme/app/pull/12#r1"},
    {"author": {"login": "alice"}, "body": "because", "url": "https://github.com/acme/app/pull/12#r2"}
  ]}},
  {"isResolved": true, "path": "done.go", "line": 1, "comments": {"nodes": [
    {"author": {"login": "alice"}, "body": "fixed", "url": "https://github.com/acme/app/pull/12#r3"}
  ]}},
  {"isResolved": false, "path": "b.go", "line": null, "comments": {"nodes": [
    {"author": null, "body": "old", "url": "https://github.com/acme/app/pull/12#r4"},
    {"author": {"login": "me"}, "body": "done", "url": "https://github.com/acme/app/pull/12#r5"}
  ]}},
  {"isResolved": false, "path": "empty.go", "line": 3, "comments": {"nodes": []}}
]}}}}}`, nil))

	got, err := c.UnresolvedThreads(context.Background(), review)
	if err != nil {
		t.Fatal(err)
	}

	if len(calls) != 1 {
		t.Fatalf("gh ran %d times, want once", len(calls))
	}
	for _, want := range []string{"o=acme", "r=app", "n=12"} {
		if !slices.Contains(calls[0].args, want) {
			t.Errorf("arguments %q lack %q", calls[0].args, want)
		}
	}
	if query := calls[0].args[len(calls[0].args)-1]; strings.Contains(query, "acme") || !strings.Contains(query, "$o:String!") {
		t.Errorf("the query holds the repository's name, or does not take it as a variable:\n%s", query)
	}

	if len(got) != 2 {
		t.Fatalf("got %d discussions, want the 2 that are unresolved and have comments: %+v", len(got), got)
	}
	first, second := got[0], got[1]
	if first.Location != "a.go:12" || len(first.Comments) != 2 {
		t.Errorf("first discussion: got %+v, want a.go:12 with 2 comments", first)
	}
	if !first.Comments[0].Mine || first.Comments[1].Mine || first.Comments[1].Author != "alice" || first.Comments[1].Body != "because" {
		t.Errorf("first discussion's comments: got %+v", first.Comments)
	}
	if first.Comments[1].URL != "https://github.com/acme/app/pull/12#r2" {
		t.Errorf("the last comment's link: got %q", first.Comments[1].URL)
	}
	if second.Location != "b.go" || second.Comments[0].Author != "ghost" || !second.Comments[1].Mine {
		t.Errorf("second discussion: got %+v, want b.go without a line, from ghost and me", second)
	}
}

func TestThreadsFailures(t *testing.T) {
	var calls []call
	if _, err := New(recorder(&calls, "", errors.New("gh api failed"))).UnresolvedThreads(context.Background(), review); err == nil {
		t.Error("a failing gh gave no error")
	}
	if _, err := New(recorder(&calls, "not json", nil)).UnresolvedThreads(context.Background(), review); err == nil {
		t.Error("an unreadable answer gave no error")
	}
	bad := source.Review{Repo: "app", Number: 12}
	if _, err := New(recorder(&calls, "{}", nil)).UnresolvedThreads(context.Background(), bad); err == nil || !strings.Contains(err.Error(), `"app"`) {
		t.Errorf("a repository without an owner: got error %v", err)
	}
}

func TestAFailureNamesTheCommandThatFailed(t *testing.T) {
	var calls []call
	_, err := New(recorder(&calls, "", commandFailed{"HTTP 502"})).UnresolvedThreads(context.Background(), review)
	if err == nil || err.Error() != "gh api failed (HTTP 502): run gh auth status to check the login" {
		t.Errorf("threads: got %v", err)
	}
	err = New(recorder(&calls, "", commandFailed{"auto-merge is not allowed"})).EnableAutoMerge(context.Background(), review)
	if err == nil || err.Error() != "gh pr merge failed (auto-merge is not allowed)" {
		t.Errorf("auto-merge: got %v", err)
	}
	_, err = New(recorder(&calls, "", commandFailed{"not found"})).Diff(context.Background(), review)
	if err == nil || err.Error() != "gh pr diff failed (not found)" {
		t.Errorf("diff: got %v", err)
	}
	notInstalled := errors.New("gh is not installed")
	if err := New(recorder(&calls, "", notInstalled)).EnableAutoMerge(context.Background(), review); !errors.Is(err, notInstalled) {
		t.Errorf("another error changed: got %v", err)
	}
}

func TestDiff(t *testing.T) {
	var calls []call
	c := New(recorder(&calls, "diff --git a/a.go b/a.go\n+new\n", nil))

	got, err := c.Diff(context.Background(), review)

	if err != nil || got != "diff --git a/a.go b/a.go\n+new\n" {
		t.Errorf("got %q and error %v", got, err)
	}
	if want := []string{"pr", "diff", "12", "--repo", "acme/app", "--color", "never"}; len(calls) != 1 || !slices.Equal(calls[0].args, want) {
		t.Errorf("gh ran with %q, want %q", calls, want)
	}
}

func TestEnableAutoMergeUsesTheMergeMethod(t *testing.T) {
	for method, flag := range map[string]string{"merge": "--merge", "squash": "--squash", "rebase": "--rebase"} {
		var calls []call
		c := New(recorder(&calls, "", nil))
		c.mergeMethod = method

		if err := c.EnableAutoMerge(context.Background(), review); err != nil {
			t.Fatal(err)
		}
		if want := []string{"pr", "merge", "12", "--repo", "acme/app", "--auto", flag}; len(calls) != 1 || !slices.Equal(calls[0].args, want) {
			t.Errorf("method %s: gh ran with %q, want %q", method, calls, want)
		}
	}

	var calls []call
	if err := New(recorder(&calls, "", nil)).EnableAutoMerge(context.Background(), review); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(calls[0].args, "--merge") {
		t.Errorf("without a setting gh ran with %q, want --merge", calls[0].args)
	}

	failing := New(recorder(&calls, "", errors.New("auto-merge is not allowed for this repository")))
	if err := failing.EnableAutoMerge(context.Background(), review); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("a refusal from gh: got error %v", err)
	}
}
