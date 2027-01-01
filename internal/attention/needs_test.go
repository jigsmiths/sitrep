package attention

import (
	"slices"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

func TestEachNeedNamesTheConnectionItCameFrom(t *testing.T) {
	fromCode := func(r *source.Review) { r.Connection = "code" }
	fromWork := func(t *source.Ticket) { t.Connection = "work" }
	reviews := source.ReviewSet{
		Authored:  []source.Review{review(1, changesRequested, fromCode)},
		Requested: []source.Review{review(9, byAlice, fromCode)},
	}
	tickets := source.TicketSet{Assigned: []source.Ticket{ticket("T-1", linked(1), comments(comment("alice")), fromWork)}}

	rows := Rows(reviews, tickets)

	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	joined := []Need{{Reply, "comment from alice", "work"}, {Fix, "changes requested", "code"}}
	if !slices.Equal(rows[0].Needs, joined) {
		t.Errorf("the ticket's row:\n got %+v\nwant %+v", rows[0].Needs, joined)
	}
	requested := []Need{{Review, "review requested by alice", "code"}}
	if !slices.Equal(rows[1].Needs, requested) {
		t.Errorf("the requested review's row:\n got %+v\nwant %+v", rows[1].Needs, requested)
	}
}

func TestStateNamedReadsAStateInLowerCase(t *testing.T) {
	if state, known := StateNamed("reply"); !known || state != Reply {
		t.Errorf("reply: got %v, %v", state, known)
	}
	if state, known := StateNamed("waiting"); !known || state != Waiting {
		t.Errorf("waiting: got %v, %v", state, known)
	}
	if _, known := StateNamed("urgent"); known {
		t.Error("urgent is a state")
	}
	if names := StateNames(); !slices.Contains(names, "review") || !slices.IsSorted(names) {
		t.Errorf("state names: got %v", names)
	}
}
