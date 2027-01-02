package attention

import (
	"slices"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

func TestAMentionOnAReviewWithoutARowGetsARow(t *testing.T) {
	reviews := source.ReviewSet{Mentioned: []source.Review{review(5, byAlice)}}

	rows := Rows(reviews, source.TicketSet{})

	if got, want := summaries(rows), []string{"REPLY app#5: mentioned"}; !slices.Equal(got, want) {
		t.Fatalf("rows:\n got %q\nwant %q", got, want)
	}
	if row := rows[0]; row.OpenURL != reviewURL(5) || !row.HasReview() || row.HasTicket() {
		t.Errorf("got %+v, want a review row that opens app#5", row)
	}
}

func TestAMentionAddsAReasonToTheRowOfItsReview(t *testing.T) {
	reviews := source.ReviewSet{
		Authored:         []source.Review{review(1), review(4)},
		Requested:        []source.Review{review(2, byAlice)},
		ReviewedOfOthers: []source.Review{review(3, byAlice)},
		Mentioned:        []source.Review{review(1), review(2, byAlice), review(3, byAlice), review(4)},
	}
	tickets := source.TicketSet{Assigned: []source.Ticket{ticket("T-1", linked(4))}}

	want := []string{
		"REPLY T-1: mentioned, waiting on review",
		"REPLY app#1: mentioned, waiting on review",
		"REPLY app#2: mentioned, review requested by alice",
		"REPLY app#3: mentioned",
	}
	if got := summaries(Rows(reviews, tickets)); !slices.Equal(got, want) {
		t.Errorf("rows:\n got %q\nwant %q", got, want)
	}
}

func TestATicketsRowWithAMentionSharesStateAndReasonsInEveryTabWithItsAttentionRow(t *testing.T) {
	reviews := source.ReviewSet{Authored: []source.Review{review(1)}, Mentioned: []source.Review{review(1), review(5, byAlice)}}
	tickets := source.TicketSet{Assigned: []source.Ticket{ticket("T-1", linked(1))}}

	inAttention, inTickets := Rows(reviews, tickets), AssignedTickets(reviews, tickets)

	if len(inTickets) != 1 {
		t.Fatalf("tickets: got %q, want only T-1", summaries(inTickets))
	}
	if got, want := inTickets[0].StateAndReasonsInEveryTab(), inAttention[0].StateAndReasonsInEveryTab(); got != want {
		t.Errorf("got %q in tickets, want %q as in attention", got, want)
	}
}
