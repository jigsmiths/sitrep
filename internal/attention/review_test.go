package attention

import (
	"slices"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

func TestForReview(t *testing.T) {
	cases := []struct {
		name    string
		review  source.Review
		state   State
		reasons []string
	}{
		{"an open review", source.Review{Key: "app#1", Decision: source.DecisionApproved}, Merge, []string{"approved"}},
		{"a merged review", source.Review{Key: "app#1", Status: source.StatusMerged, Decision: source.DecisionApproved}, Merged, []string{"merged"}},
		{"a closed review", source.Review{Key: "app#1", Status: source.StatusClosed, Checks: source.ChecksFailing}, Closed, []string{"closed"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.review.URL = "https://reviews.example.test/app/1"
			row := ForReview(c.review)
			if row.State != c.state || !slices.Equal(row.Reasons, c.reasons) {
				t.Errorf("got %v %q, want %v %q", row.State, row.Reasons, c.state, c.reasons)
			}
			if row.Key != "app#1" || !row.HasReview() || row.HasTicket() || row.OpenURL != c.review.URL {
				t.Errorf("got row %+v, want a review row that opens the review", row)
			}
		})
	}
}

func TestStateNames(t *testing.T) {
	if Merged.String() != "MERGED" || Closed.String() != "CLOSED" {
		t.Errorf("got %q and %q, want MERGED and CLOSED", Merged, Closed)
	}
}
