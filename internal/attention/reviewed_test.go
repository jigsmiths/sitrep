package attention

import (
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

func myThread(lastAuthor string) source.Thread {
	return source.Thread{Starter: source.StarterViewer, Last: comment(lastAuthor)}
}

func TestAReplyOnAReviewTheViewerReviewedNeedsAnAnswer(t *testing.T) {
	reviews := source.ReviewSet{
		ReviewedOfOthers: []source.Review{
			review(5, byAlice, threads(myThread("alice"), myThread("me"))),
			review(6, byAlice, threads(myThread("alice"), myThread("bob"), thread("bob"))),
			review(7, byAlice, threads(myThread("me"), thread("alice"), resolved(myThread("alice")))),
			review(8, byAlice, threads(myThread("alice"))),
		},
		Requested: []source.Review{review(8, byAlice)},
	}

	rows := Rows(reviews, source.TicketSet{})

	want := []string{
		"REPLY app#5: reply from alice",
		"REPLY app#6: 2 replies",
		"REPLY app#8: reply from alice, review requested by alice",
	}
	if got := summaries(rows); !slices.Equal(got, want) {
		t.Fatalf("rows:\n got %q\nwant %q", got, want)
	}
	one := rows[0]
	if one.OpenURL != "https://example.com/comment/by-alice" || !strings.Contains(one.Preview, "alice: text") {
		t.Errorf("the row opens %q with the preview %q, want the reply and its text", one.OpenURL, one.Preview)
	}
	if !one.HasReview() || one.HasTicket() || one.Review.Number != 5 {
		t.Errorf("got %+v, want a review row for app#5", one)
	}
}

func TestAReviewedReviewWithoutAReplyGetsNoRow(t *testing.T) {
	reviews := source.ReviewSet{ReviewedOfOthers: []source.Review{review(5, byAlice), review(6, byAlice, threads(myThread("me")))}}
	if rows := Rows(reviews, source.TicketSet{}); len(rows) != 0 {
		t.Errorf("got %q, want no rows", summaries(rows))
	}
}
