// Package source holds the neutral types that every connector translates its service's data into.
package source

import (
	"context"
	"time"
)

type ReviewSource interface {
	Reviews(ctx context.Context) (ReviewSet, error)
}

// Each query is in the service's own search syntax. The results are in the order of the queries.
type ReviewSearcher interface {
	Search(ctx context.Context, queries []string) ([]SearchResult, error)
}

type ThreadReader interface {
	UnresolvedThreads(ctx context.Context, r Review) ([]Discussion, error)
}

type Differ interface {
	Diff(ctx context.Context, r Review) (string, error)
}

type AutoMerger interface {
	EnableAutoMerge(ctx context.Context, r Review) error
}

type Discussion struct {
	Location string
	Comments []Comment // oldest first
}

type SearchResult struct {
	Reviews []Review // without Threads
	Total   int      // matches in the service, which can be more than the reviews returned
}

type TicketSource interface {
	Tickets(ctx context.Context) (TicketSet, error)
}

// "The viewer" is the account that the connection is logged in as.
type ReviewSet struct {
	Authored         []Review // open reviews that the viewer wrote
	Requested        []Review // open reviews that wait for the viewer's review
	ReviewedOfOthers []Review
	Mentioned        []Review // reviews with an unread mention of the viewer, with only the fields that name them
}

type TicketSet struct {
	Assigned []Ticket // open tickets assigned to the viewer
	Notified []Ticket // other tickets where the service says someone wrote to the viewer
}

type Review struct {
	Connection  string // filled in by package connector, so an action can go back to it
	URL         string
	Key         string // short name in the service's own style, such as "app#12"
	Repo        string // full path on the host, such as "acme/app"
	Number      int
	HeadBranch  string
	Title       string
	Author      string
	AuthorIsBot bool
	Draft       bool
	Status      ReviewStatus
	Updated     time.Time
	Decision    Decision
	Checks      Checks
	Merge       Merge
	Threads     []Thread
}

type ReviewStatus int

const (
	StatusOpen ReviewStatus = iota
	StatusMerged
	StatusClosed
)

type Thread struct {
	Resolved bool
	Starter  Starter
	Last     Comment
}

type Starter int

const (
	StarterNotFetched Starter = iota
	StarterViewer
	StarterSomeoneElse
)

type Comment struct {
	Author       string
	Body         string
	URL          string
	Mine         bool // the viewer wrote it
	Acknowledged bool // the viewer marked it as seen, for example with a reaction
}

type Decision int

const (
	DecisionNone Decision = iota
	DecisionRequired
	DecisionChangesRequested
	DecisionApproved
)

func (d Decision) String() string {
	switch d {
	case DecisionRequired:
		return "required"
	case DecisionChangesRequested:
		return "changes requested"
	case DecisionApproved:
		return "approved"
	default:
		return "none"
	}
}

type Checks int

const (
	ChecksNone Checks = iota
	ChecksPassing
	ChecksFailing
	ChecksRunning
)

func (c Checks) String() string {
	switch c {
	case ChecksPassing:
		return "passing"
	case ChecksFailing:
		return "failing"
	case ChecksRunning:
		return "running"
	default:
		return "none"
	}
}

type Merge int

const (
	MergeUnknown Merge = iota
	MergeClean
	MergeConflicting
)

func (m Merge) String() string {
	switch m {
	case MergeClean:
		return "clean"
	case MergeConflicting:
		return "conflicts"
	default:
		return "unknown"
	}
}

type Ticket struct {
	Connection string

	Key      string
	Title    string
	URL      string
	Status   string // the status name as the service shows it
	Phase    Phase
	Links    []Link
	Comments []Comment // by people only, oldest first
}

type Phase int

const (
	PhaseQueued Phase = iota // nobody works on it yet
	PhaseStarted
	PhaseTesting // in progress, in a status that the user's config names as a test status
)

// A Link joins its ticket to the Review that has the same URL.
type Link struct {
	URL    string
	Merged bool // the ticket service knows that the linked review was merged
}
