// Package attention decides what needs the user's attention, using only the neutral types of package source.
package attention

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/jigsmiths/sitrep/internal/source"
)

// The order of the constants is the order of the rows.
type State int

const (
	Reply State = iota
	Fix
	Merge
	Test
	Review
	Waiting
	Draft
	Todo
	// Only ForReview gives the states below.
	Merged
	Closed
)

func (s State) String() string {
	return [...]string{"REPLY", "FIX", "MERGE", "TEST", "REVIEW", "WAITING", "DRAFT", "TODO", "MERGED", "CLOSED"}[s]
}

func States() []State {
	var states []State
	for state := Reply; state <= Closed; state++ {
		states = append(states, state)
	}
	return states
}

func StateNames() []string {
	var names []string
	for _, state := range States() {
		names = append(names, strings.ToLower(state.String()))
	}
	slices.Sort(names)
	return names
}

func StateNamed(name string) (State, bool) {
	for _, state := range States() {
		if strings.ToLower(state.String()) == name {
			return state, true
		}
	}
	return Reply, false
}

type Need struct {
	State      State
	Reason     string
	Connection string
}

type Subject int

const (
	SubjectReview Subject = iota
	SubjectTicket
	SubjectTicketWithReview
)

type Row struct {
	State   State
	Key     string
	Title   string
	Reasons []string
	Needs   []Need
	OpenURL string // where the most urgent reason points
	Subject Subject
	Review  source.Review
	Ticket  source.Ticket
	Preview string
}

func (r Row) ID() string { return r.Ticket.URL + "\n" + r.Review.URL }

func (r Row) StateAndReasons() string { return r.State.String() + "\n" + strings.Join(r.Reasons, "\n") }

func (r Row) StateAndReasonsInEveryTab() string {
	text := r.State.String()
	for _, need := range r.Needs {
		text += "\n" + need.Reason
	}
	return text
}

func (r Row) HasReview() bool { return r.Subject != SubjectTicket }

func (r Row) HasTicket() bool { return r.Subject != SubjectReview }

type signal struct {
	state  State
	reason string
	url    string
	quote  string // the comment that waits for a reply, when there is one

	connection string
}

func from(connection string, signals []signal) []signal {
	for i := range signals {
		signals[i].connection = connection
	}
	return signals
}

const quoteLimit = 300

// Rows are most urgent first. A ticket and a review that it links to share a row.
func Rows(reviews source.ReviewSet, tickets source.TicketSet) []Row {
	var rows []Row
	hasRow := map[string]bool{}

	mentioned := map[string]bool{}
	for _, r := range reviews.Mentioned {
		mentioned[r.URL] = true
	}
	withMention := func(r source.Review, signals []signal) []signal {
		if !mentioned[r.URL] {
			return signals
		}
		return append(signals, signal{state: Reply, reason: "mentioned", url: r.URL, connection: r.Connection})
	}

	for _, t := range tickets.Assigned {
		var linked []source.Review
		for _, r := range reviews.Authored {
			if linksTo(t, r.URL) {
				linked = append(linked, r)
				hasRow[r.URL] = true
			}
		}
		started := t.Phase != source.PhaseQueued
		if !started && len(linked) == 0 {
			continue
		}
		ticketSignals := replySignals(t)

		if len(linked) == 0 {
			signals := ticketSignals
			if len(signals) == 0 {
				signals = []signal{idleSignal(t)}
			}
			rows = append(rows, newRow(t.Key, t.Title, signals, SubjectTicket, source.Review{}, t))
			continue
		}
		for _, r := range linked {
			signals := slices.Clone(ticketSignals)
			for _, s := range withMention(r, reviewSignals(r)) {
				if len(linked) > 1 {
					s.reason = r.Key + " " + s.reason
				}
				signals = append(signals, s)
			}
			row := newRow(t.Key, t.Title, signals, SubjectTicketWithReview, r, t)
			if !started {
				row.Reasons = append(row.Reasons, "ticket in "+t.Status)
			}
			rows = append(rows, row)
		}
	}

	for _, t := range tickets.Notified {
		if signals := replySignals(t); len(signals) > 0 {
			rows = append(rows, newRow(t.Key, t.Title, signals, SubjectTicket, source.Review{}, t))
		}
	}

	for _, r := range reviews.Authored {
		if !hasRow[r.URL] {
			rows = append(rows, newRow(r.Key, r.Title, withMention(r, reviewSignals(r)), SubjectReview, r, source.Ticket{}))
			hasRow[r.URL] = true
		}
	}

	for _, r := range reviews.Requested {
		if r.AuthorIsBot {
			continue
		}
		signals := []signal{{state: Review, reason: "review requested by " + r.Author, url: r.URL, connection: r.Connection}}
		if at := slices.IndexFunc(reviews.ReviewedOfOthers, func(reviewed source.Review) bool { return reviewed.URL == r.URL }); at >= 0 {
			signals = append(signals, repliesToViewer(reviews.ReviewedOfOthers[at])...)
		}
		rows = append(rows, newRow(r.Key, r.Title, withMention(r, signals), SubjectReview, r, source.Ticket{}))
		hasRow[r.URL] = true
	}

	for _, r := range reviews.ReviewedOfOthers {
		if signals := withMention(r, repliesToViewer(r)); len(signals) > 0 && !hasRow[r.URL] {
			rows = append(rows, newRow(r.Key, r.Title, signals, SubjectReview, r, source.Ticket{}))
			hasRow[r.URL] = true
		}
	}

	for _, r := range reviews.Mentioned {
		if !hasRow[r.URL] {
			rows = append(rows, newRow(r.Key, r.Title, withMention(r, nil), SubjectReview, r, source.Ticket{}))
		}
	}

	slices.SortStableFunc(rows, func(a, b Row) int {
		return cmp.Or(
			cmp.Compare(a.State, b.State),
			strings.Compare(a.Key, b.Key),
			cmp.Compare(a.Review.Number, b.Review.Number),
		)
	})
	return rows
}

func AssignedTickets(reviews source.ReviewSet, tickets source.TicketSet) []Row {
	var rows []Row
	shown := map[string]bool{}
	for _, row := range Rows(source.ReviewSet{Authored: reviews.Authored, Mentioned: reviews.Mentioned}, source.TicketSet{Assigned: tickets.Assigned}) {
		if row.HasTicket() {
			rows = append(rows, row)
			shown[row.Ticket.URL] = true
		}
	}
	for _, t := range tickets.Assigned {
		if shown[t.URL] {
			continue
		}
		signals := append(replySignals(t), signal{state: Todo, reason: t.Status, url: t.URL, connection: t.Connection})
		rows = append(rows, newRow(t.Key, t.Title, signals, SubjectTicket, source.Review{}, t))
	}

	for i, row := range rows {
		named := slices.ContainsFunc(row.Reasons, func(reason string) bool { return strings.Contains(reason, row.Ticket.Status) })
		if !named {
			rows[i].Reasons = append([]string{row.Ticket.Status}, row.Reasons...)
		}
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		return cmp.Or(
			cmp.Compare(a.State, b.State),
			strings.Compare(a.Ticket.Status, b.Ticket.Status),
			strings.Compare(a.Key, b.Key),
		)
	})
	return rows
}

func ForReview(r source.Review) Row {
	signals := reviewSignals(r)
	switch r.Status {
	case source.StatusMerged:
		signals = []signal{{state: Merged, reason: "merged", url: r.URL, connection: r.Connection}}
	case source.StatusClosed:
		signals = []signal{{state: Closed, reason: "closed", url: r.URL, connection: r.Connection}}
	}
	return newRow(r.Key, r.Title, signals, SubjectReview, r, source.Ticket{})
}

func linksTo(t source.Ticket, url string) bool {
	return slices.ContainsFunc(t.Links, func(l source.Link) bool { return l.URL == url })
}

func needsReply(c source.Comment) bool {
	return !c.Mine && !c.Acknowledged
}

func reviewSignals(r source.Review) []signal {
	var signals []signal

	var owed []source.Comment
	for _, t := range r.Threads {
		if !t.Resolved && needsReply(t.Last) {
			owed = append(owed, t.Last)
		}
	}
	if len(owed) > 0 {
		reason := fmt.Sprintf("%d threads", len(owed))
		if len(owed) == 1 {
			reason = "1 thread"
		}
		signals = append(signals, signal{state: Reply, reason: reason, url: owed[0].URL, quote: quote(owed[0])})
	}

	if r.Draft {
		signals = append(signals, signal{state: Draft, reason: "draft", url: r.URL})
	} else {
		if r.Decision == source.DecisionChangesRequested {
			signals = append(signals, signal{state: Fix, reason: "changes requested", url: r.URL})
		}
		if r.Checks == source.ChecksFailing {
			signals = append(signals, signal{state: Fix, reason: "CI failing", url: r.URL})
		}
		if r.Merge == source.MergeConflicting {
			signals = append(signals, signal{state: Fix, reason: "conflicts", url: r.URL})
		}
		if r.Decision == source.DecisionApproved {
			signals = append(signals, signal{state: Merge, reason: "approved", url: r.URL})
		}
	}

	if len(signals) == 0 {
		reason := "waiting on review"
		if r.Checks == source.ChecksRunning {
			reason = "CI running"
		}
		signals = append(signals, signal{state: Waiting, reason: reason, url: r.URL})
	}
	return from(r.Connection, signals)
}

func repliesToViewer(r source.Review) []signal {
	var owed []source.Comment
	for _, t := range r.Threads {
		if t.Starter == source.StarterViewer && !t.Resolved && needsReply(t.Last) {
			owed = append(owed, t.Last)
		}
	}
	switch len(owed) {
	case 0:
		return nil
	case 1:
		return from(r.Connection, []signal{{state: Reply, reason: "reply from " + owed[0].Author, url: owed[0].URL, quote: quote(owed[0])}})
	}
	return from(r.Connection, []signal{{state: Reply, reason: fmt.Sprintf("%d replies", len(owed)), url: owed[0].URL, quote: quote(owed[0])}})
}

func replySignals(t source.Ticket) []signal {
	if len(t.Comments) == 0 {
		return nil
	}
	last := t.Comments[len(t.Comments)-1]
	if !needsReply(last) {
		return nil
	}
	return from(t.Connection, []signal{{state: Reply, reason: "comment from " + last.Author, url: last.URL, quote: quote(last)}})
}

// idleSignal is the state of a started ticket that has no open review and no comment to answer.
func idleSignal(t source.Ticket) signal {
	merged := slices.ContainsFunc(t.Links, func(l source.Link) bool { return l.Merged })
	switch {
	case t.Phase == source.PhaseTesting:
		return signal{state: Test, reason: t.Status, url: t.URL, connection: t.Connection}
	case merged:
		return signal{state: Test, reason: t.Status + ", PR merged", url: t.URL, connection: t.Connection}
	default:
		return signal{state: Waiting, reason: t.Status, url: t.URL, connection: t.Connection}
	}
}

func newRow(key, title string, signals []signal, subject Subject, r source.Review, t source.Ticket) Row {
	signals = slices.Clone(signals)
	slices.SortStableFunc(signals, func(a, b signal) int { return cmp.Compare(a.state, b.state) })

	row := Row{
		State:   signals[0].state,
		Key:     key,
		Title:   title,
		OpenURL: signals[0].url,
		Subject: subject,
		Review:  r,
		Ticket:  t,
	}
	var preview []string
	if row.HasTicket() {
		preview = append(preview, fmt.Sprintf("%s  %s\n%s\n%s", t.Key, t.Status, t.Title, t.URL))
	}
	if row.HasReview() {
		preview = append(preview, fmt.Sprintf("%s  %s\nreview: %s  CI: %s  merge: %s\n%s",
			r.Key, r.Title, r.Decision, r.Checks, r.Merge, r.URL))
	}
	for _, s := range signals {
		row.Needs = append(row.Needs, Need{State: s.state, Reason: s.reason, Connection: s.connection})
		row.Reasons = append(row.Reasons, s.reason)
		if s.quote != "" {
			preview = append(preview, s.quote)
		}
	}
	row.Preview = strings.Join(preview, "\n\n")
	return row
}

func quote(c source.Comment) string {
	var b strings.Builder
	length, inSpace := 0, false
	for _, r := range c.Body {
		if length == quoteLimit {
			break
		}
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteRune(' ')
				length++
			}
			inSpace = true
			continue
		}
		b.WriteRune(r)
		length++
		inSpace = false
	}
	return c.Author + ": " + b.String()
}
