package github

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/source"
)

const answer = `{"data": {
  "viewer": {"login": "me"},
  "mine": {"nodes": [
    {
      "url": "https://github.com/acme/app/pull/1", "number": 1, "title": "pr 1", "headRefName": "fix/login",
      "isDraft": false, "reviewDecision": "CHANGES_REQUESTED", "mergeable": "CONFLICTING",
      "repository": {"nameWithOwner": "acme/app"},
      "author": {"login": "me", "__typename": "User"},
      "commits": {"nodes": [{"commit": {"statusCheckRollup": {"state": "FAILURE"}}}]},
      "reviewThreads": {"nodes": [
        {"isResolved": false, "comments": {"nodes": [
          {"author": {"login": "alice"}, "body": "rename this", "url": "https://github.com/acme/app/pull/1#r1"}]}},
        {"isResolved": true, "comments": {"nodes": [
          {"author": {"login": "me"}, "body": "done", "url": "https://github.com/acme/app/pull/1#r2"}]}},
        {"isResolved": false, "comments": {"nodes": []}}
      ]}
    },
    {
      "url": "https://github.com/acme/tools/pull/20", "number": 20, "title": "pr 20",
      "isDraft": true, "reviewDecision": null, "mergeable": "UNKNOWN",
      "repository": {"nameWithOwner": "acme/tools"},
      "author": {"login": "me", "__typename": "User"},
      "commits": {"nodes": [{"commit": {"statusCheckRollup": null}}]},
      "reviewThreads": {"nodes": []}
    }
  ]},
  "review": {"nodes": [
    {
      "url": "https://github.com/acme/app/pull/3", "number": 3, "title": "pr 3",
      "isDraft": false, "reviewDecision": "REVIEW_REQUIRED", "mergeable": "MERGEABLE",
      "repository": {"nameWithOwner": "acme/app"},
      "author": {"login": "dependabot", "__typename": "Bot"},
      "commits": {"nodes": [{"commit": {"statusCheckRollup": {"state": "PENDING"}}}]},
      "reviewThreads": {"nodes": []}
    },
    null
  ]}
}}`

func answering(stdout string) Runner {
	return withoutNotifications(func(context.Context, ...string) ([]byte, error) { return []byte(stdout), nil })
}

func TestReviewsTranslatesPullRequests(t *testing.T) {
	got, err := New(answering(answer)).Reviews(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	want := source.ReviewSet{
		Authored: []source.Review{
			{
				URL: "https://github.com/acme/app/pull/1", Key: "app#1", Repo: "acme/app", Number: 1, Title: "pr 1",
				HeadBranch: "fix/login",
				Author:     "me",
				Decision:   source.DecisionChangesRequested,
				Checks:     source.ChecksFailing,
				Merge:      source.MergeConflicting,
				Threads: []source.Thread{
					{Last: source.Comment{Author: "alice", Body: "rename this", URL: "https://github.com/acme/app/pull/1#r1"}},
					{Resolved: true, Last: source.Comment{Author: "me", Body: "done", URL: "https://github.com/acme/app/pull/1#r2", Mine: true}},
				},
			},
			{
				URL: "https://github.com/acme/tools/pull/20", Key: "tools#20", Repo: "acme/tools", Number: 20, Title: "pr 20",
				Author: "me",
				Draft:  true,
			},
		},
		Requested: []source.Review{
			{
				URL: "https://github.com/acme/app/pull/3", Key: "app#3", Repo: "acme/app", Number: 3, Title: "pr 3",
				Author: "dependabot", AuthorIsBot: true,
				Decision: source.DecisionRequired,
				Checks:   source.ChecksRunning,
				Merge:    source.MergeClean,
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reviews:\n got %+v\nwant %+v", got, want)
	}
}

func TestTranslatesEveryStateGitHubCanSend(t *testing.T) {
	decisions := map[string]source.Decision{
		"":                  source.DecisionNone,
		"REVIEW_REQUIRED":   source.DecisionRequired,
		"CHANGES_REQUESTED": source.DecisionChangesRequested,
		"APPROVED":          source.DecisionApproved,
	}
	for in, want := range decisions {
		if got := decision(in); got != want {
			t.Errorf("decision(%q): got %v, want %v", in, got, want)
		}
	}
	rollups := map[string]source.Checks{
		"":         source.ChecksNone,
		"EXPECTED": source.ChecksNone,
		"SUCCESS":  source.ChecksPassing,
		"FAILURE":  source.ChecksFailing,
		"ERROR":    source.ChecksFailing,
		"PENDING":  source.ChecksRunning,
	}
	for in, want := range rollups {
		if got := checks(in); got != want {
			t.Errorf("checks(%q): got %v, want %v", in, got, want)
		}
	}
	mergeables := map[string]source.Merge{
		"UNKNOWN":     source.MergeUnknown,
		"MERGEABLE":   source.MergeClean,
		"CONFLICTING": source.MergeConflicting,
	}
	for in, want := range mergeables {
		if got := mergeable(in); got != want {
			t.Errorf("mergeable(%q): got %v, want %v", in, got, want)
		}
	}
}

func TestReviewsNamesADeletedAccount(t *testing.T) {
	const deleted = `{"data": {
  "viewer": {"login": "me"},
  "mine": {"nodes": [{
    "url": "https://github.com/acme/app/pull/1", "number": 1, "repository": {"nameWithOwner": "acme/app"},
    "author": {"login": "me", "__typename": "User"},
    "reviewThreads": {"nodes": [{"isResolved": false, "comments": {"nodes": [{"author": null, "body": "text", "url": "https://github.com/acme/app/pull/1#r1"}]}}]}
  }]},
  "review": {"nodes": [{
    "url": "https://github.com/acme/app/pull/2", "number": 2, "repository": {"nameWithOwner": "acme/app"},
    "author": null
  }]}
}}`
	got, err := New(answering(deleted)).Reviews(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if author := got.Requested[0].Author; author != "ghost" {
		t.Errorf("author of the review: got %q, want ghost", author)
	}
	if author := got.Authored[0].Threads[0].Last.Author; author != "ghost" {
		t.Errorf("author of the comment: got %q, want ghost", author)
	}
}

func TestReviewsAsksGHForBothSearches(t *testing.T) {
	var args []string
	run := func(_ context.Context, a ...string) ([]byte, error) {
		args = a
		return []byte(`{"data": {"viewer": {"login": "me"}, "mine": {"nodes": []}, "review": {"nodes": []}}}`), nil
	}
	if _, err := New(withoutNotifications(run)).Reviews(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(args) != 4 || args[0] != "api" || args[1] != "graphql" || args[2] != "-f" {
		t.Fatalf("arguments: got %q, want api graphql -f query=...", args)
	}
	for _, want := range []string{"query=", "author:@me", "user-review-requested:@me"} {
		if !strings.Contains(args[3], want) {
			t.Errorf("the query lacks %q", want)
		}
	}
}

func TestReviewsFailures(t *testing.T) {
	failing := func(context.Context, ...string) ([]byte, error) { return nil, errors.New("gh is not logged in") }
	if _, err := New(failing).Reviews(context.Background()); err == nil || err.Error() != "gh is not logged in" {
		t.Errorf("a failing gh: got error %v, want the error of the runner", err)
	}

	_, err := New(answering("<html>")).Reviews(context.Background())
	if err == nil || !strings.Contains(err.Error(), "gh") {
		t.Errorf("an answer that is not JSON: got error %v, want one that names gh", err)
	}
}

func fakeGH(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestRunGH(t *testing.T) {
	t.Run("returns what gh prints", func(t *testing.T) {
		fakeGH(t, `echo "$1 $2"`)
		out, err := runGH(context.Background(), "api", "graphql")
		if err != nil {
			t.Fatal(err)
		}
		if got := string(out); got != "api graphql\n" {
			t.Errorf("output: got %q", got)
		}
	})

	t.Run("gh is not logged in", func(t *testing.T) {
		fakeGH(t, `echo "To get started with GitHub CLI, please run:  gh auth login" >&2; exit 4`)
		_, err := runGH(context.Background(), "api", "graphql")
		if err == nil || !strings.Contains(err.Error(), "run gh auth login") {
			t.Errorf("error: got %v, want the advice to run gh auth login", err)
		}
	})

	t.Run("gh fails for another reason", func(t *testing.T) {
		fakeGH(t, `echo "error connecting to api.github.com" >&2; echo "check your internet connection" >&2; exit 1`)
		_, err := runGH(context.Background(), "api", "graphql")
		if err == nil {
			t.Fatal("got no error")
		}
		for _, want := range []string{"error connecting to api.github.com", "check your internet connection", "gh auth status"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q lacks %q", err, want)
			}
		}
	})

	t.Run("gh is not installed", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		_, err := runGH(context.Background(), "api", "graphql")
		if err == nil || !strings.Contains(err.Error(), "not installed") {
			t.Errorf("error: got %v, want one that says gh is not installed", err)
		}
	})

	t.Run("gh is stopped when the time is up", func(t *testing.T) {
		fakeGH(t, `exec /bin/sleep 30`)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()

		start := time.Now()
		_, err := runGH(ctx, "api", "graphql")
		if err == nil {
			t.Error("got no error")
		}
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Errorf("took %v, want about 50ms", elapsed)
		}
	})
}
