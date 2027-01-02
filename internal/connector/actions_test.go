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

type actor struct {
	searcher
	threads func(context.Context, source.Review) ([]source.Discussion, error)
	diff    func(context.Context, source.Review) (string, error)
	merge   func(context.Context, source.Review) error
}

func (a actor) UnresolvedThreads(ctx context.Context, r source.Review) ([]source.Discussion, error) {
	return a.threads(ctx, r)
}
func (a actor) Diff(ctx context.Context, r source.Review) (string, error) { return a.diff(ctx, r) }
func (a actor) EnableAutoMerge(ctx context.Context, r source.Review) error {
	return a.merge(ctx, r)
}

func TestEveryReviewNamesItsConnection(t *testing.T) {
	src := searcher{
		reviews: reviews{set: source.ReviewSet{
			Authored:  []source.Review{{Key: "app#1"}},
			Requested: []source.Review{{Key: "app#2"}},
		}},
		answer: func(context.Context, []string) ([]source.SearchResult, error) {
			return []source.SearchResult{{Reviews: []source.Review{{Key: "app#3"}, {Key: "app#4"}}}}, nil
		},
	}
	c := Connection{Name: "code", Timeout: generous, Source: src}

	answers := FetchEach(context.Background(), []Connection{c})
	found, err := Search(context.Background(), c, []string{"is:open"})
	if err != nil {
		t.Fatal(err)
	}

	all := slices.Concat(answers[0].Reviews.Authored, answers[0].Reviews.Requested, found[0].Reviews)
	if len(all) != 4 {
		t.Fatalf("got %d reviews, want 4", len(all))
	}
	for _, review := range all {
		if review.Connection != "code" {
			t.Errorf("review %s names the connection %q, want code", review.Key, review.Connection)
		}
	}
	if src.set.Authored[0].Connection != "" {
		t.Error("the source's own reviews were changed")
	}
}

func TestReviewedReviewsTravelWithTheOthers(t *testing.T) {
	one := Connection{Name: "one", Timeout: generous, Source: reviews{set: source.ReviewSet{ReviewedOfOthers: []source.Review{{Key: "app#5"}}}}}
	two := Connection{Name: "two", Timeout: generous, Source: reviews{set: source.ReviewSet{ReviewedOfOthers: []source.Review{{Key: "lib#6"}}}}}

	result := FetchAll(context.Background(), []Connection{one, two})

	got := result.Reviews.ReviewedOfOthers
	if len(got) != 2 || got[0].Key != "app#5" || got[0].Connection != "one" || got[1].Key != "lib#6" || got[1].Connection != "two" {
		t.Errorf("reviewed: got %+v, want app#5 from one and lib#6 from two", got)
	}
}

func TestMentionedReviewsTravelWithTheOthers(t *testing.T) {
	one := Connection{Name: "one", Timeout: generous, Source: reviews{set: source.ReviewSet{Mentioned: []source.Review{{Key: "app#5"}}}}}
	two := Connection{Name: "two", Timeout: generous, Source: reviews{set: source.ReviewSet{Mentioned: []source.Review{{Key: "lib#6"}}}}}

	result := FetchAll(context.Background(), []Connection{one, two})

	got := result.Reviews.Mentioned
	if len(got) != 2 || got[0].Key != "app#5" || got[0].Connection != "one" || got[1].Key != "lib#6" || got[1].Connection != "two" {
		t.Errorf("mentioned: got %+v, want app#5 from one and lib#6 from two", got)
	}
}

func TestOpenAllTakesSkipMentions(t *testing.T) {
	configured := loadConnections(t, `
connections:
  - name: code
    type: github
    skip_mentions: true
`)

	connections, problems := OpenAll(configured)

	if len(connections) != 1 || len(problems) != 0 {
		t.Errorf("got %d connections and the problems %+v, want the connection and no problem", len(connections), problems)
	}
}

func TestOpenAllTakesSkipReviewed(t *testing.T) {
	configured := loadConnections(t, `
connections:
  - name: code
    type: github
    skip_reviewed: true
`)

	connections, problems := OpenAll(configured)

	if len(connections) != 1 || len(problems) != 0 {
		t.Errorf("got %d connections and the problems %+v, want the connection and no problem", len(connections), problems)
	}
}

func TestOpenAllChecksTheMergeMethod(t *testing.T) {
	configured := loadConnections(t, `
connections:
  - name: squashing
    type: github
    merge_method: squash
  - name: wrong
    type: github
    merge_method: fast-forward
`)

	connections, problems := OpenAll(configured)

	if len(connections) != 1 || connections[0].Name != "squashing" {
		t.Errorf("got the connections %+v, want squashing alone", connections)
	}
	if len(problems) != 1 || problems[0].Connection != "wrong" {
		t.Fatalf("problems: got %+v, want one for wrong", problems)
	}
	for _, want := range []string{`"fast-forward"`, "merge, squash, rebase"} {
		if !strings.Contains(problems[0].Message, want) {
			t.Errorf("the problem %q lacks %s", problems[0].Message, want)
		}
	}
}

func TestActionsReachTheSource(t *testing.T) {
	review := source.Review{Key: "app#1"}
	var asked []string
	c := Connection{Name: "code", Timeout: generous, Source: actor{
		threads: func(_ context.Context, r source.Review) ([]source.Discussion, error) {
			asked = append(asked, "threads "+r.Key)
			return []source.Discussion{{Location: "a.go:1"}}, nil
		},
		diff: func(_ context.Context, r source.Review) (string, error) {
			asked = append(asked, "diff "+r.Key)
			return "+new", nil
		},
		merge: func(_ context.Context, r source.Review) error {
			asked = append(asked, "merge "+r.Key)
			return nil
		},
	}}

	discussions, err := Threads(context.Background(), c, review)
	if err != nil || len(discussions) != 1 || discussions[0].Location != "a.go:1" {
		t.Errorf("threads: got %+v and error %v", discussions, err)
	}
	diff, err := Diff(context.Background(), c, review)
	if err != nil || diff != "+new" {
		t.Errorf("diff: got %q and error %v", diff, err)
	}
	if err := EnableAutoMerge(context.Background(), c, review); err != nil {
		t.Errorf("auto-merge: got error %v", err)
	}
	if want := []string{"threads app#1", "diff app#1", "merge app#1"}; !slices.Equal(asked, want) {
		t.Errorf("the source was asked %q, want %q", asked, want)
	}
}

func TestActionFailures(t *testing.T) {
	review := source.Review{Key: "app#1"}
	slow := actor{merge: func(ctx context.Context, _ source.Review) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	failing := actor{
		diff:    func(context.Context, source.Review) (string, error) { return "", errors.New("not\nfound") },
		threads: func(context.Context, source.Review) ([]source.Discussion, error) { panic("nil map") },
	}
	cases := []struct {
		name string
		run  func() error
		want string
	}{
		{"threads from a ticket source", func() error {
			_, err := Threads(context.Background(), Connection{Timeout: generous, Source: tickets{}}, review)
			return err
		}, "cannot show review threads"},
		{"a diff from a ticket source", func() error {
			_, err := Diff(context.Background(), Connection{Timeout: generous, Source: tickets{}}, review)
			return err
		}, "cannot show a diff"},
		{"auto-merge on a ticket source", func() error {
			return EnableAutoMerge(context.Background(), Connection{Timeout: generous, Source: tickets{}}, review)
		}, "cannot enable auto-merge"},
		{"a failing diff", func() error {
			_, err := Diff(context.Background(), Connection{Timeout: generous, Source: failing}, review)
			return err
		}, "not found"},
		{"crashing threads", func() error {
			_, err := Threads(context.Background(), Connection{Timeout: generous, Source: failing}, review)
			return err
		}, "crashed"},
		{"a slow auto-merge", func() error {
			return EnableAutoMerge(context.Background(), Connection{Timeout: 20 * time.Millisecond, Source: slow}, review)
		}, "timed out after 20ms"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.run(); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got error %v, want one with %q", err, c.want)
			}
		})
	}
}
