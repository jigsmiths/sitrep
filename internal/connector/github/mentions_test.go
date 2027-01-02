package github

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/source"
)

const noPullRequests = `{"data": {"viewer": {"login": "me"}, "mine": {"nodes": []}, "review": {"nodes": []}}}`

func notified(reason, kind, repo string, number int) string {
	return fmt.Sprintf(`{"reason": %q, "subject": {"title": "pr %d", "url": "https://api.github.com/repos/%s/%s/%d", "type": %q},
		"repository": {"full_name": %q, "html_url": "https://github.com/%s"}}`,
		reason, number, repo, map[string]string{"PullRequest": "pulls", "Issue": "issues"}[kind], number, kind, repo, repo)
}

func page(notifications ...string) []byte {
	return []byte("[" + strings.Join(notifications, ",") + "]")
}

func fullPage(first ...string) []byte {
	notifications := slices.Clone(first)
	for n := len(first); n < notificationsPerPage; n++ {
		notifications = append(notifications, notified("author", "PullRequest", "acme/app", 100+n))
	}
	return page(notifications...)
}

func asksForNotifications(args []string) bool {
	return len(args) > 1 && args[1] == "notifications"
}

func withoutNotifications(run Runner) Runner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		if asksForNotifications(args) {
			return page(), nil
		}
		return run(ctx, args...)
	}
}

func TestReviewsGivesThePullRequestsThatMentionTheViewer(t *testing.T) {
	var asked [][]string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		switch {
		case !asksForNotifications(args):
			return []byte(noPullRequests), nil
		case slices.Contains(args, "page=1"):
			asked = append(asked, args)
			return fullPage(
				notified("mention", "PullRequest", "acme/app", 7),
				notified("author", "PullRequest", "acme/app", 8),
				notified("mention", "Issue", "acme/app", 9),
			), nil
		default:
			asked = append(asked, args)
			return page(notified("mention", "PullRequest", "acme/api", 2)), nil
		}
	}
	c := New(run)
	c.now = func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }

	got, err := c.Reviews(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	want := []source.Review{
		{URL: "https://github.com/acme/app/pull/7", Key: "app#7", Repo: "acme/app", Number: 7, Title: "pr 7"},
		{URL: "https://github.com/acme/api/pull/2", Key: "api#2", Repo: "acme/api", Number: 2, Title: "pr 2"},
	}
	if !reflect.DeepEqual(got.Mentioned, want) {
		t.Errorf("mentioned:\n got %+v\nwant %+v", got.Mentioned, want)
	}
	if len(asked) != 2 {
		t.Fatalf("gh was asked for %d pages, want 2: %q", len(asked), asked)
	}
	for _, want := range []string{"participating=true", "since=2026-03-01T12:00:00Z", "per_page=50", "page=2"} {
		if !slices.Contains(asked[1], want) {
			t.Errorf("the arguments %q lack %q", asked[1], want)
		}
	}
}

func TestReviewsStopsAfterAFewPagesOfNotifications(t *testing.T) {
	pages := 0
	run := func(_ context.Context, args ...string) ([]byte, error) {
		if asksForNotifications(args) {
			pages++
			return fullPage(), nil
		}
		return []byte(noPullRequests), nil
	}

	if _, err := New(run).Reviews(context.Background()); err != nil {
		t.Fatal(err)
	}

	if pages != maxNotificationPages {
		t.Errorf("gh was asked for %d pages, want %d", pages, maxNotificationPages)
	}
}

func TestSkipMentionsLeavesTheNotificationsOut(t *testing.T) {
	run := func(_ context.Context, args ...string) ([]byte, error) {
		if asksForNotifications(args) {
			t.Errorf("gh was asked for the notifications: %q", args)
		}
		return []byte(noPullRequests), nil
	}
	c := New(run)
	c.skipMentions = true

	if got, err := c.Reviews(context.Background()); err != nil || len(got.Mentioned) != 0 {
		t.Errorf("got %+v and error %v, want no mentioned reviews", got.Mentioned, err)
	}
}

func TestReviewsSaysHowToFixNotificationsThatGHCannotRead(t *testing.T) {
	run := func(_ context.Context, args ...string) ([]byte, error) {
		if asksForNotifications(args) {
			return nil, commandFailed{"HTTP 403"}
		}
		return []byte(noPullRequests), nil
	}

	_, err := New(run).Reviews(context.Background())

	if err == nil {
		t.Fatal("got no error, want one for the notifications")
	}
	for _, want := range []string{"HTTP 403", "gh auth refresh -s notifications", "skip_mentions: true"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error %q lacks %q", err, want)
		}
	}
}
