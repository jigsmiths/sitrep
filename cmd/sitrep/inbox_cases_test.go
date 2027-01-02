package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/connector"
	"github.com/jigsmiths/sitrep/internal/connector/github"
	"github.com/jigsmiths/sitrep/internal/connector/linear"
)

// Ported from the old inbox test script. Each case feeds a connector the JSON that its service would send.

type obj = map[string]any

// merge works like the * operator of jq: objects merge key by key, anything else is replaced.
func merge(base obj, overrides ...obj) obj {
	out := maps.Clone(base)
	for _, override := range overrides {
		for key, value := range override {
			left, leftIsObject := out[key].(obj)
			right, rightIsObject := value.(obj)
			if leftIsObject && rightIsObject {
				out[key] = merge(left, right)
			} else {
				out[key] = value
			}
		}
	}
	return out
}

func list(items ...obj) []any {
	out := []any{}
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

func prURL(n int) string { return fmt.Sprintf("https://github.com/acme/app/pull/%d", n) }

func ci(state string) obj {
	return obj{"commits": obj{"nodes": list(obj{"commit": obj{"statusCheckRollup": obj{"state": state}}})}}
}

func pr(n int, overrides ...obj) obj {
	base := obj{
		"url": prURL(n), "number": n, "title": fmt.Sprintf("pr %d", n),
		"isDraft": false, "reviewDecision": "REVIEW_REQUIRED", "mergeable": "MERGEABLE",
		"repository":    obj{"nameWithOwner": "acme/app"},
		"author":        obj{"login": "me", "__typename": "User"},
		"reviewThreads": obj{"nodes": list()},
	}
	return merge(merge(base, ci("SUCCESS")), overrides...)
}

func thread(login string) obj {
	return obj{"isResolved": false, "comments": obj{"nodes": list(
		obj{"author": obj{"login": login}, "body": "text", "url": "https://github.com/acme/app/pull/1#r1"},
	)}}
}

func threads(threads ...obj) obj { return obj{"reviewThreads": obj{"nodes": list(threads...)}} }

func ticket(id string, overrides ...obj) obj {
	base := obj{
		"identifier": id, "title": "ticket " + id, "url": "https://linear.app/acme/issue/" + id,
		"state":       obj{"name": "In Progress", "type": "started"},
		"attachments": obj{"nodes": list()},
		"comments":    obj{"nodes": list()},
	}
	return merge(base, overrides...)
}

func attachments(items ...obj) obj { return obj{"attachments": obj{"nodes": list(items...)}} }

func unmerged(n int) obj { return obj{"url": prURL(n)} }

func merged(n int) obj { return obj{"url": prURL(n), "metadata": obj{"status": "merged"}} }

func comment(who, day string) obj {
	return obj{
		"body": "text", "url": "https://linear.app/acme/issue/T#c" + day,
		"createdAt": "2026-12-" + day + "T09:00:00.000Z",
		"user":      obj{"id": "u-" + who, "name": who}, "reactions": list(),
	}
}

func botComment(day string) obj {
	c := comment("bot", day)
	c["user"] = nil
	return c
}

func comments(comments ...obj) obj { return obj{"comments": obj{"nodes": list(comments...)}} }

func notification(kind, day string, issue obj) obj {
	return obj{"type": kind, "readAt": nil, "createdAt": "2026-12-" + day + "T09:00:00.000Z", "issue": issue}
}

type inboxCase struct {
	name          string
	mine          []obj
	review        []obj
	assigned      []obj
	notifications []obj
	githubDown    bool
	linearDown    bool
	want          []string
}

func inboxCases() []inboxCase {
	alice := obj{"author": obj{"login": "alice"}}
	draft := obj{"isDraft": true}
	approved := obj{"reviewDecision": "APPROVED"}
	changesRequested := obj{"reviewDecision": "CHANGES_REQUESTED"}
	conflicting := obj{"mergeable": "CONFLICTING"}
	qa := obj{"state": obj{"name": "QA"}}
	fromCarol := ticket("T-9", comments(comment("carol", "19")))
	fromBob := ticket("T-1", comments(comment("bob", "20")))
	reacted := merge(comment("bob", "20"), obj{"reactions": list(obj{"user": obj{"id": "u-zed"}}, obj{"user": obj{"id": "u-me"}})})

	return []inboxCase{
		{
			name: "a reviewer spoke last on an open thread",
			mine: []obj{pr(1, threads(thread("alice"), merge(thread("alice"), obj{"isResolved": true})), ci("FAILURE"))},
			want: []string{"REPLY app#1: 1 thread, CI failing"},
		},
		{
			name: "I spoke last on an open thread",
			mine: []obj{pr(1, threads(thread("me")))},
			want: []string{"WAITING app#1: waiting on review"},
		},
		{
			name: "changes requested",
			mine: []obj{pr(1, changesRequested)},
			want: []string{"FIX app#1: changes requested"},
		},
		{
			name: "approved",
			mine: []obj{pr(1, approved)},
			want: []string{"MERGE app#1: approved"},
		},
		{
			name: "approved with conflicts",
			mine: []obj{pr(1, approved, conflicting)},
			want: []string{"FIX app#1: conflicts, approved"},
		},
		{
			name: "CI still running",
			mine: []obj{pr(1, ci("PENDING"))},
			want: []string{"WAITING app#1: CI running"},
		},
		{
			name: "a draft ignores red CI and conflicts",
			mine: []obj{pr(1, draft, conflicting, ci("FAILURE"))},
			want: []string{"DRAFT app#1: draft"},
		},
		{
			name: "a draft with unanswered bot threads",
			mine: []obj{pr(1, draft, threads(thread("review-bot"), thread("review-bot")))},
			want: []string{"REPLY app#1: 2 threads, draft"},
		},
		{
			name:   "review requested, but not by a bot",
			review: []obj{pr(1, alice), pr(2, obj{"author": obj{"login": "dependabot", "__typename": "Bot"}})},
			want:   []string{"REVIEW app#1: review requested by alice"},
		},
		{
			name:   "rows sort by state",
			mine:   []obj{pr(1), pr(2, draft), pr(3, approved), pr(4, changesRequested), pr(5, threads(thread("alice")))},
			review: []obj{pr(6, alice)},
			want: []string{
				"REPLY app#5: 1 thread", "FIX app#4: changes requested", "MERGE app#3: approved",
				"REVIEW app#6: review requested by alice", "WAITING app#1: waiting on review", "DRAFT app#2: draft",
			},
		},
		{
			name:     "a ticket and its PR share a row",
			mine:     []obj{pr(1, conflicting)},
			assigned: []obj{ticket("T-1", attachments(unmerged(1)), comments(comment("bob", "20"), comment("me", "21")))},
			want:     []string{"FIX T-1: conflicts"},
		},
		{
			name:     "a ticket with two PRs gets a row for each",
			mine:     []obj{pr(1, draft), pr(2, approved)},
			assigned: []obj{ticket("T-1", attachments(unmerged(1), unmerged(2)))},
			want:     []string{"MERGE T-1: app#2 approved", "DRAFT T-1: app#1 draft"},
		},
		{
			name:     "a ticket comment shows on each of its PR rows",
			mine:     []obj{pr(2), pr(1, draft)},
			assigned: []obj{ticket("T-1", attachments(unmerged(1), unmerged(2)), comments(comment("bob", "20")))},
			want: []string{
				"REPLY T-1: comment from bob, app#1 draft",
				"REPLY T-1: comment from bob, app#2 waiting on review",
			},
		},
		{
			name:     "a bot comment after a human comment",
			assigned: []obj{ticket("T-1", comments(comment("bob", "20"), botComment("21")))},
			want:     []string{"REPLY T-1: comment from bob"},
		},
		{
			name:     "my reaction on the last comment",
			assigned: []obj{ticket("T-1", comments(reacted))},
			want:     []string{"WAITING T-1: In Progress"},
		},
		{
			name:     "a QA ticket without comments or a PR",
			assigned: []obj{ticket("T-1", qa)},
			want:     []string{"TEST T-1: QA"},
		},
		{
			name:     "rows sort a QA ticket between approved and review requested",
			mine:     []obj{pr(1, approved)},
			review:   []obj{pr(2, alice)},
			assigned: []obj{ticket("T-1", qa)},
			want:     []string{"MERGE app#1: approved", "TEST T-1: QA", "REVIEW app#2: review requested by alice"},
		},
		{
			name:     "an in-progress ticket whose only PR is merged",
			assigned: []obj{ticket("T-1", attachments(merged(1)))},
			want:     []string{"TEST T-1: In Progress, PR merged"},
		},
		{
			name:     "a QA ticket whose PR is merged",
			assigned: []obj{ticket("T-1", qa, attachments(merged(1)))},
			want:     []string{"TEST T-1: QA"},
		},
		{
			name:     "an in-progress ticket with a merged PR and an open PR",
			mine:     []obj{pr(2)},
			assigned: []obj{ticket("T-1", attachments(merged(1), unmerged(2)))},
			want:     []string{"WAITING T-1: waiting on review"},
		},
		{
			name:     "a backlog ticket with an open PR",
			mine:     []obj{pr(1)},
			assigned: []obj{ticket("T-1", attachments(unmerged(1)), obj{"state": obj{"name": "Backlog", "type": "backlog"}})},
			want:     []string{"WAITING T-1: waiting on review, ticket in Backlog"},
		},
		{
			name:     "a todo ticket without a PR",
			assigned: []obj{ticket("T-1", obj{"state": obj{"name": "Todo", "type": "unstarted"}})},
			want:     []string{},
		},
		{
			name: "a mention on a ticket that is not mine, notified twice",
			notifications: []obj{
				notification("issueCommentMention", "19", fromCarol),
				notification("issueNewComment", "19", fromCarol),
			},
			want: []string{"REPLY T-9: comment from carol"},
		},
		{
			name: "a reply notification that I already answered",
			notifications: []obj{
				notification("issueNewComment", "20", ticket("T-9", comments(comment("carol", "20"), comment("me", "21")))),
			},
			want: []string{},
		},
		{
			name: "status changes, old and read notifications",
			notifications: []obj{
				notification("issueStatusChanged", "21", fromCarol),
				notification("issueNewComment", "01", fromCarol),
				merge(notification("issueNewComment", "21", fromCarol), obj{"readAt": "2026-12-21T10:00:00.000Z"}),
				{"type": "projectUpdateCreated", "readAt": nil, "createdAt": "2026-12-21T09:00:00.000Z"},
			},
			want: []string{},
		},
		{
			name:          "a notification on a ticket that is already listed",
			assigned:      []obj{fromBob},
			notifications: []obj{notification("issueNewComment", "20", fromBob)},
			want:          []string{"REPLY T-1: comment from bob"},
		},
		{
			name:       "Linear is unavailable",
			mine:       []obj{pr(1, approved)},
			linearDown: true,
			want:       []string{"MERGE app#1: approved"},
		},
		{
			name:       "GitHub is unavailable",
			assigned:   []obj{ticket("T-1", attachments(unmerged(1)), comments(comment("bob", "20")))},
			githubDown: true,
			want:       []string{"REPLY T-1: comment from bob"},
		},
	}
}

func githubAnswering(t *testing.T, mine, review []obj) *github.Connector {
	t.Helper()
	answer, err := json.Marshal(obj{"data": obj{
		"viewer": obj{"login": "me"},
		"mine":   obj{"nodes": list(mine...)},
		"review": obj{"nodes": list(review...)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return github.New(func(_ context.Context, args ...string) ([]byte, error) {
		if slices.Contains(args, "notifications") {
			return []byte("[]"), nil
		}
		return answer, nil
	})
}

func githubDown() *github.Connector {
	return github.New(func(context.Context, ...string) ([]byte, error) {
		return nil, errors.New("gh is not logged in: run gh auth login")
	})
}

func linearServing(t *testing.T, handler http.HandlerFunc) *linear.Connector {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return linear.New(linear.Options{
		Key:          "lin_api_made_up",
		KeyFrom:      "the environment",
		TestStatuses: []string{"QA"},
		Endpoint:     server.URL,
		Client:       server.Client(),
		Now:          func() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) },
	})
}

func linearAnswering(t *testing.T, assigned, notifications []obj) *linear.Connector {
	t.Helper()
	answer, err := json.Marshal(obj{"data": obj{
		"viewer":        obj{"id": "u-me", "assignedIssues": obj{"nodes": list(assigned...)}},
		"notifications": obj{"nodes": list(notifications...)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return linearServing(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(answer) })
}

func linearDown(t *testing.T) *linear.Connector {
	t.Helper()
	return linearServing(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
}

func TestInboxCases(t *testing.T) {
	for _, c := range inboxCases() {
		t.Run(c.name, func(t *testing.T) {
			githubConnector := githubAnswering(t, c.mine, c.review)
			if c.githubDown {
				githubConnector = githubDown()
			}
			linearConnector := linearAnswering(t, c.assigned, c.notifications)
			if c.linearDown {
				linearConnector = linearDown(t)
			}

			result := connector.FetchAll(context.Background(), []connector.Connection{
				{Name: "github", Timeout: time.Minute, Source: githubConnector},
				{Name: "linear", Timeout: time.Minute, Source: linearConnector},
			})

			got := []string{}
			for _, row := range attention.Rows(result.Reviews, result.Tickets) {
				got = append(got, fmt.Sprintf("%s %s: %s", row.State, row.Key, strings.Join(row.Reasons, ", ")))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("rows:\n got %q\nwant %q", got, c.want)
			}

			var failed []string
			for _, problem := range result.Problems {
				failed = append(failed, problem.Connection)
			}
			var wantFailed []string
			if c.githubDown {
				wantFailed = append(wantFailed, "github")
			}
			if c.linearDown {
				wantFailed = append(wantFailed, "linear")
			}
			if !slices.Equal(failed, wantFailed) {
				t.Errorf("connections with a problem: got %q, want %q", failed, wantFailed)
			}
		})
	}
}
