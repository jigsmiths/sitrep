package attention

import (
	"slices"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

func TestATicketsRowSharesStateAndReasonsInEveryTabWithItsAttentionRow(t *testing.T) {
	reviews := source.ReviewSet{Authored: []source.Review{review(1, approved)}}
	tickets := source.TicketSet{Assigned: []source.Ticket{ticket("T-1", linked(1))}}

	inAttention, inTickets := Rows(reviews, tickets)[0], AssignedTickets(reviews, tickets)[0]

	if slices.Equal(inAttention.Reasons, inTickets.Reasons) {
		t.Fatalf("both rows have the reasons %q, want the status added in tickets", inTickets.Reasons)
	}
	got, want := inTickets.StateAndReasonsInEveryTab(), inAttention.StateAndReasonsInEveryTab()
	if inAttention.ID() != inTickets.ID() || got != want {
		t.Errorf("got %q in tickets, want %q as in attention", got, want)
	}
}

func TestTicketsShowsEveryAssignedTicket(t *testing.T) {
	reviews := source.ReviewSet{
		Authored:  []source.Review{review(1, approved), review(2), review(3)},
		Requested: []source.Review{review(9, byAlice)},
	}
	tickets := source.TicketSet{
		Assigned: []source.Ticket{
			ticket("T-1", linked(1)),
			ticket("T-2", status("Todo", source.PhaseQueued)),
			ticket("T-3", status("QA", source.PhaseTesting)),
			ticket("T-4"),
			ticket("T-5", status("Backlog", source.PhaseQueued), comments(comment("alice"))),
			ticket("T-6", status("Todo", source.PhaseQueued), linked(2)),
			ticket("T-7", status("Backlog", source.PhaseQueued)),
		},
		Notified: []source.Ticket{ticket("T-8", comments(comment("bob")))},
	}

	rows := AssignedTickets(reviews, tickets)

	want := []string{
		"REPLY T-5: comment from alice, Backlog",
		"MERGE T-1: In Progress, approved",
		"TEST T-3: QA",
		"WAITING T-4: In Progress",
		"WAITING T-6: waiting on review, ticket in Todo",
		"TODO T-7: Backlog",
		"TODO T-2: Todo",
	}
	if got := summaries(rows); !slices.Equal(got, want) {
		t.Errorf("rows:\n got %q\nwant %q", got, want)
	}
	for _, row := range rows {
		if !row.HasTicket() {
			t.Errorf("row %s has no ticket", row.Key)
		}
	}
	reply, merge, todo := rows[0], rows[1], rows[6]
	if reply.OpenURL != "https://example.com/comment/by-alice" {
		t.Errorf("the reply row opens %q, want the comment", reply.OpenURL)
	}
	if !merge.HasReview() || merge.Review.Key != "app#1" {
		t.Errorf("the linked ticket's row: got review %q, want app#1", merge.Review.Key)
	}
	if todo.HasReview() || todo.OpenURL != "https://tickets.example.com/T-2" {
		t.Errorf("the queued ticket's row: got %+v, want a ticket row that opens the ticket", todo)
	}
}

func TestTicketsOfNoTickets(t *testing.T) {
	rows := AssignedTickets(source.ReviewSet{Authored: []source.Review{review(1)}}, source.TicketSet{})
	if len(rows) != 0 {
		t.Errorf("got %q, want no rows", summaries(rows))
	}
	if Todo.String() != "TODO" {
		t.Errorf("got %q, want TODO", Todo)
	}
}
