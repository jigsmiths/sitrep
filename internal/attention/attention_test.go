package attention

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

func reviewURL(n int) string {
	return fmt.Sprintf("https://code.example.com/acme/app/pull/%d", n)
}

func review(n int, changes ...func(*source.Review)) source.Review {
	r := source.Review{
		URL:      reviewURL(n),
		Key:      fmt.Sprintf("app#%d", n),
		Repo:     "acme/app",
		Number:   n,
		Title:    fmt.Sprintf("pr %d", n),
		Author:   "me",
		Decision: source.DecisionRequired,
		Checks:   source.ChecksPassing,
		Merge:    source.MergeClean,
	}
	for _, change := range changes {
		change(&r)
	}
	return r
}

func draft(r *source.Review)            { r.Draft = true }
func approved(r *source.Review)         { r.Decision = source.DecisionApproved }
func changesRequested(r *source.Review) { r.Decision = source.DecisionChangesRequested }
func conflicting(r *source.Review)      { r.Merge = source.MergeConflicting }
func byAlice(r *source.Review)          { r.Author = "alice" }

func checks(c source.Checks) func(*source.Review) {
	return func(r *source.Review) { r.Checks = c }
}

func threads(threads ...source.Thread) func(*source.Review) {
	return func(r *source.Review) { r.Threads = threads }
}

func comment(author string) source.Comment {
	return source.Comment{
		Author: author,
		Body:   "text",
		URL:    "https://example.com/comment/by-" + author,
		Mine:   author == "me",
	}
}

func thread(author string) source.Thread {
	return source.Thread{Last: comment(author)}
}

func resolved(t source.Thread) source.Thread {
	t.Resolved = true
	return t
}

func ticket(key string, changes ...func(*source.Ticket)) source.Ticket {
	t := source.Ticket{
		Key:    key,
		Title:  "ticket " + key,
		URL:    "https://tickets.example.com/" + key,
		Status: "In Progress",
		Phase:  source.PhaseStarted,
	}
	for _, change := range changes {
		change(&t)
	}
	return t
}

func status(name string, phase source.Phase) func(*source.Ticket) {
	return func(t *source.Ticket) { t.Status, t.Phase = name, phase }
}

func linked(numbers ...int) func(*source.Ticket) {
	return func(t *source.Ticket) {
		for _, n := range numbers {
			t.Links = append(t.Links, source.Link{URL: reviewURL(n)})
		}
	}
}

func linkedMerged(n int) func(*source.Ticket) {
	return func(t *source.Ticket) {
		t.Links = append(t.Links, source.Link{URL: reviewURL(n), Merged: true})
	}
}

func comments(comments ...source.Comment) func(*source.Ticket) {
	return func(t *source.Ticket) { t.Comments = comments }
}

func summaries(rows []Row) []string {
	lines := []string{}
	for _, r := range rows {
		lines = append(lines, fmt.Sprintf("%s %s: %s", r.State, r.Key, strings.Join(r.Reasons, ", ")))
	}
	return lines
}

func TestRows(t *testing.T) {
	acknowledged := comment("bob")
	acknowledged.Acknowledged = true
	inTest := status("QA", source.PhaseTesting)

	cases := []struct {
		name      string
		authored  []source.Review
		requested []source.Review
		assigned  []source.Ticket
		notified  []source.Ticket
		want      []string
	}{
		{
			name: "a reviewer spoke last on an open thread",
			authored: []source.Review{
				review(1, threads(thread("alice"), resolved(thread("alice"))), checks(source.ChecksFailing)),
			},
			want: []string{"REPLY app#1: 1 thread, CI failing"},
		},
		{
			name:     "I spoke last on an open thread",
			authored: []source.Review{review(1, threads(thread("me")))},
			want:     []string{"WAITING app#1: waiting on review"},
		},
		{
			name:     "changes requested",
			authored: []source.Review{review(1, changesRequested)},
			want:     []string{"FIX app#1: changes requested"},
		},
		{
			name:     "approved",
			authored: []source.Review{review(1, approved)},
			want:     []string{"MERGE app#1: approved"},
		},
		{
			name:     "approved with conflicts",
			authored: []source.Review{review(1, approved, conflicting)},
			want:     []string{"FIX app#1: conflicts, approved"},
		},
		{
			name:     "CI still running",
			authored: []source.Review{review(1, checks(source.ChecksRunning))},
			want:     []string{"WAITING app#1: CI running"},
		},
		{
			name:     "no checks at all",
			authored: []source.Review{review(1, checks(source.ChecksNone))},
			want:     []string{"WAITING app#1: waiting on review"},
		},
		{
			name:     "a draft ignores red CI and conflicts",
			authored: []source.Review{review(1, draft, conflicting, checks(source.ChecksFailing))},
			want:     []string{"DRAFT app#1: draft"},
		},
		{
			name:     "a draft with unanswered bot threads",
			authored: []source.Review{review(1, draft, threads(thread("review-bot"), thread("review-bot")))},
			want:     []string{"REPLY app#1: 2 threads, draft"},
		},
		{
			name: "review requested, but not by a bot",
			requested: []source.Review{
				review(1, byAlice),
				review(2, func(r *source.Review) { r.Author, r.AuthorIsBot = "dependabot", true }),
			},
			want: []string{"REVIEW app#1: review requested by alice"},
		},
		{
			name: "rows sort by state",
			authored: []source.Review{
				review(1), review(2, draft), review(3, approved), review(4, changesRequested),
				review(5, threads(thread("alice"))),
			},
			requested: []source.Review{review(6, byAlice)},
			want: []string{
				"REPLY app#5: 1 thread", "FIX app#4: changes requested", "MERGE app#3: approved",
				"REVIEW app#6: review requested by alice", "WAITING app#1: waiting on review", "DRAFT app#2: draft",
			},
		},
		{
			name:     "a ticket and its review share a row",
			authored: []source.Review{review(1, conflicting)},
			assigned: []source.Ticket{ticket("T-1", linked(1), comments(comment("bob"), comment("me")))},
			want:     []string{"FIX T-1: conflicts"},
		},
		{
			name:     "a ticket with two reviews gets a row for each",
			authored: []source.Review{review(1, draft), review(2, approved)},
			assigned: []source.Ticket{ticket("T-1", linked(1, 2))},
			want:     []string{"MERGE T-1: app#2 approved", "DRAFT T-1: app#1 draft"},
		},
		{
			name:     "a ticket comment shows on each of its review rows",
			authored: []source.Review{review(2), review(1, draft)},
			assigned: []source.Ticket{ticket("T-1", linked(1, 2), comments(comment("bob")))},
			want: []string{
				"REPLY T-1: comment from bob, app#1 draft",
				"REPLY T-1: comment from bob, app#2 waiting on review",
			},
		},
		{
			name:     "a comment that I acknowledged",
			assigned: []source.Ticket{ticket("T-1", comments(acknowledged))},
			want:     []string{"WAITING T-1: In Progress"},
		},
		{
			name:     "a ticket in a test status without comments or a review",
			assigned: []source.Ticket{ticket("T-1", inTest)},
			want:     []string{"TEST T-1: QA"},
		},
		{
			name:      "rows sort a ticket in test between approved and review requested",
			authored:  []source.Review{review(1, approved)},
			requested: []source.Review{review(2, byAlice)},
			assigned:  []source.Ticket{ticket("T-1", inTest)},
			want:      []string{"MERGE app#1: approved", "TEST T-1: QA", "REVIEW app#2: review requested by alice"},
		},
		{
			name:     "an in-progress ticket whose only review is merged",
			assigned: []source.Ticket{ticket("T-1", linkedMerged(1))},
			want:     []string{"TEST T-1: In Progress, PR merged"},
		},
		{
			name:     "a ticket in a test status whose review is merged",
			assigned: []source.Ticket{ticket("T-1", inTest, linkedMerged(1))},
			want:     []string{"TEST T-1: QA"},
		},
		{
			name:     "an in-progress ticket with a merged review and an open review",
			authored: []source.Review{review(2)},
			assigned: []source.Ticket{ticket("T-1", linkedMerged(1), linked(2))},
			want:     []string{"WAITING T-1: waiting on review"},
		},
		{
			name:     "a backlog ticket with an open review",
			authored: []source.Review{review(1)},
			assigned: []source.Ticket{ticket("T-1", linked(1), status("Backlog", source.PhaseQueued))},
			want:     []string{"WAITING T-1: waiting on review, ticket in Backlog"},
		},
		{
			name:     "a todo ticket without a review",
			assigned: []source.Ticket{ticket("T-1", status("Todo", source.PhaseQueued))},
			want:     []string{},
		},
		{
			name:     "a comment on a ticket that is not mine",
			notified: []source.Ticket{ticket("T-9", comments(comment("carol")))},
			want:     []string{"REPLY T-9: comment from carol"},
		},
		{
			name:     "a notified ticket that I already answered",
			notified: []source.Ticket{ticket("T-9", comments(comment("carol"), comment("me")))},
			want:     []string{},
		},
		{
			name:     "a notified ticket without comments",
			notified: []source.Ticket{ticket("T-9")},
			want:     []string{},
		},
		{
			name:     "no ticket source",
			authored: []source.Review{review(1, approved)},
			want:     []string{"MERGE app#1: approved"},
		},
		{
			name:     "no review source",
			assigned: []source.Ticket{ticket("T-1", linked(1), comments(comment("bob")))},
			want:     []string{"REPLY T-1: comment from bob"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows := Rows(
				source.ReviewSet{Authored: c.authored, Requested: c.requested},
				source.TicketSet{Assigned: c.assigned, Notified: c.notified},
			)
			if got := summaries(rows); !slices.Equal(got, c.want) {
				t.Errorf("rows:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestRowsJoinTicketsToReviewsOnAnyHost(t *testing.T) {
	onOtherHost := source.Review{
		URL:      "https://other.example.org/acme/api/-/merge_requests/7",
		Key:      "api!7",
		Repo:     "acme/api",
		Number:   7,
		Title:    "mr 7",
		Decision: source.DecisionApproved,
		Checks:   source.ChecksPassing,
		Merge:    source.MergeClean,
	}
	withLink := func(t *source.Ticket) { t.Links = []source.Link{{URL: onOtherHost.URL}} }

	rows := Rows(
		source.ReviewSet{Authored: []source.Review{review(1, changesRequested), onOtherHost}},
		source.TicketSet{Assigned: []source.Ticket{ticket("T-1", withLink)}},
	)

	want := []string{"FIX app#1: changes requested", "MERGE T-1: approved"}
	if got := summaries(rows); !slices.Equal(got, want) {
		t.Fatalf("rows:\n got %q\nwant %q", got, want)
	}
	if got := rows[1].Review.URL; got != onOtherHost.URL {
		t.Errorf("review URL of the ticket row: got %q, want %q", got, onOtherHost.URL)
	}
}

func TestRowCarriesWhatTheInteractiveViewNeeds(t *testing.T) {
	reply := thread("alice")
	reply.Last.Body = "please\n\n  rename this"
	rows := Rows(
		source.ReviewSet{Authored: []source.Review{review(1, threads(reply))}},
		source.TicketSet{Assigned: []source.Ticket{ticket("T-1", linked(1))}},
	)
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	row := rows[0]

	if row.Subject != SubjectTicketWithReview || !row.HasReview() || !row.HasTicket() {
		t.Errorf("subject: got %v", row.Subject)
	}
	if row.OpenURL != reply.Last.URL {
		t.Errorf("open URL: got %q, want the URL of the thread %q", row.OpenURL, reply.Last.URL)
	}
	if row.Review.URL != reviewURL(1) || row.Review.Repo != "acme/app" || row.Review.Number != 1 {
		t.Errorf("review: got %+v", row.Review)
	}
	if want := "https://tickets.example.com/T-1"; row.Ticket.URL != want {
		t.Errorf("ticket URL: got %q, want %q", row.Ticket.URL, want)
	}
	if row.Title != "ticket T-1" {
		t.Errorf("title: got %q", row.Title)
	}
	wantPreview := strings.Join([]string{
		"T-1  In Progress",
		"ticket T-1",
		"https://tickets.example.com/T-1",
		"",
		"app#1  pr 1",
		"review: required  CI: passing  merge: clean",
		"https://code.example.com/acme/app/pull/1",
		"",
		"alice: please rename this",
	}, "\n")
	if row.Preview != wantPreview {
		t.Errorf("preview:\n got %q\nwant %q", row.Preview, wantPreview)
	}
}

func TestRowSubjects(t *testing.T) {
	rows := Rows(
		source.ReviewSet{Authored: []source.Review{review(1)}},
		source.TicketSet{Assigned: []source.Ticket{ticket("T-1")}},
	)
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	ticketRow, reviewRow := rows[0], rows[1]

	if ticketRow.Subject != SubjectTicket || ticketRow.HasReview() || !ticketRow.HasTicket() {
		t.Errorf("ticket row subject: got %v", ticketRow.Subject)
	}
	if ticketRow.OpenURL != "https://tickets.example.com/T-1" {
		t.Errorf("ticket row open URL: got %q", ticketRow.OpenURL)
	}
	if reviewRow.Subject != SubjectReview || !reviewRow.HasReview() || reviewRow.HasTicket() {
		t.Errorf("review row subject: got %v", reviewRow.Subject)
	}
	if reviewRow.OpenURL != reviewURL(1) {
		t.Errorf("review row open URL: got %q", reviewRow.OpenURL)
	}
}

func TestPreviewQuoteIsCut(t *testing.T) {
	long := thread("alice")
	long.Last.Body = strings.Repeat("é", 400)
	rows := Rows(source.ReviewSet{Authored: []source.Review{review(1, threads(long))}}, source.TicketSet{})
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	want := "alice: " + strings.Repeat("é", 300)
	if !strings.HasSuffix(rows[0].Preview, "\n\n"+want) {
		t.Errorf("preview does not end with a quote of 300 characters: %q", rows[0].Preview)
	}
}
