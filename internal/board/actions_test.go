package board

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

func (c *code) UnresolvedThreads(_ context.Context, r source.Review) ([]source.Discussion, error) {
	c.actions = append(c.actions, "threads "+r.Key)
	return []source.Discussion{{Location: "a.go:1"}}, c.err
}

func (c *code) Diff(_ context.Context, r source.Review) (string, error) {
	c.actions = append(c.actions, "diff "+r.Key)
	return "+new", c.err
}

func (c *code) EnableAutoMerge(_ context.Context, r source.Review) error {
	c.actions = append(c.actions, "merge "+r.Key)
	return c.err
}

func TestActionsGoToTheConnectionOfTheReview(t *testing.T) {
	codeSource, b := fixture()
	snapshot := b.Load(context.Background(), Snapshot{})
	joined, searched := snapshot.Tabs[0].Rows[0].Review, snapshot.Tabs[2].Rows[0].Review

	discussions, err := b.Threads(context.Background(), joined)
	if err != nil || len(discussions) != 1 {
		t.Errorf("threads: got %+v and error %v", discussions, err)
	}
	diff, err := b.Diff(context.Background(), searched)
	if err != nil || diff != "+new" {
		t.Errorf("diff: got %q and error %v", diff, err)
	}
	if err := b.EnableAutoMerge(context.Background(), joined); err != nil {
		t.Errorf("auto-merge: got error %v", err)
	}
	if want := []string{"threads app#1", "diff app#7", "merge app#1"}; !slices.Equal(codeSource.actions, want) {
		t.Errorf("the source was asked %q, want %q", codeSource.actions, want)
	}
}

func TestAnActionOnAReviewOfNoOpenConnection(t *testing.T) {
	codeSource, b := fixture()
	stray := source.Review{Key: "lib#1", Connection: "gitlab"}

	_, threadsErr := b.Threads(context.Background(), stray)
	_, diffErr := b.Diff(context.Background(), stray)
	mergeErr := b.EnableAutoMerge(context.Background(), stray)

	for _, err := range []error{threadsErr, diffErr, mergeErr} {
		if err == nil || !strings.Contains(err.Error(), `"gitlab"`) {
			t.Errorf("got error %v, want one that names gitlab", err)
		}
	}
	if len(codeSource.actions) != 0 {
		t.Errorf("another connection was asked: %q", codeSource.actions)
	}
}
