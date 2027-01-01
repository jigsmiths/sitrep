package connector

import (
	"context"
	"slices"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

func TestEveryTicketNamesItsConnection(t *testing.T) {
	src := tickets{set: source.TicketSet{
		Assigned: []source.Ticket{{Key: "T-1"}},
		Notified: []source.Ticket{{Key: "T-2"}},
	}}

	answers := FetchEach(context.Background(), []Connection{{Name: "work", Timeout: generous, Source: src}})

	all := slices.Concat(answers[0].Tickets.Assigned, answers[0].Tickets.Notified)
	if len(all) != 2 {
		t.Fatalf("got %d tickets, want 2", len(all))
	}
	for _, ticket := range all {
		if ticket.Connection != "work" {
			t.Errorf("ticket %s names the connection %q, want work", ticket.Key, ticket.Connection)
		}
	}
	if src.set.Assigned[0].Connection != "" {
		t.Error("the source's own tickets were changed")
	}
}
