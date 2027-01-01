package board

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/connector"
	"github.com/jigsmiths/sitrep/internal/source"
)

const (
	generous  = 30 * time.Second
	openQuery = "is:open author:@me"
)

var nine = time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)

type code struct {
	set     source.ReviewSet
	err     error
	byQuery map[string]source.SearchResult
	queries [][]string
	listed  int
	actions []string
}

func (c *code) Reviews(context.Context) (source.ReviewSet, error) {
	c.listed++
	if c.err != nil {
		return source.ReviewSet{}, c.err
	}
	return c.set, nil
}

func (c *code) Search(_ context.Context, queries []string) ([]source.SearchResult, error) {
	c.queries = append(c.queries, queries)
	if c.err != nil {
		return nil, c.err
	}
	var results []source.SearchResult
	for _, query := range queries {
		results = append(results, c.byQuery[query])
	}
	return results, nil
}

type work struct{ set source.TicketSet }

func (w work) Tickets(context.Context) (source.TicketSet, error) { return w.set, nil }

func pull(number int, title string) source.Review {
	return source.Review{
		URL:    "https://code.example.test/acme/app/pull/" + string(rune('0'+number)),
		Key:    "app#" + string(rune('0'+number)),
		Number: number,
		Title:  title,
	}
}

func fixture() (*code, Board) {
	approved, draft, asked, merged := pull(1, "pr 1"), pull(2, "pr 2"), pull(9, "pr 9"), pull(7, "pr 7")
	approved.Decision = source.DecisionApproved
	draft.Draft = true
	asked.Author = "alice"
	merged.Status = source.StatusMerged

	codeSource := &code{
		set: source.ReviewSet{Authored: []source.Review{approved, draft}, Requested: []source.Review{asked}},
		byQuery: map[string]source.SearchResult{
			"is:merged merged:>=2026-02-24": {Reviews: []source.Review{merged}, Total: 40},
			openQuery:                       {Reviews: []source.Review{draft, approved}, Total: 2},
		},
	}
	ticket := source.Ticket{
		Key: "T-1", Title: "ticket 1", URL: "https://work.example.test/T-1", Status: "In Progress",
		Phase: source.PhaseStarted, Links: []source.Link{{URL: approved.URL}},
	}
	return codeSource, Board{
		Connections: []connector.Connection{
			{Name: "code", Timeout: generous, Source: codeSource},
			{Name: "work", Timeout: generous, Source: work{set: source.TicketSet{Assigned: []source.Ticket{ticket}}}},
		},
		Tabs: []config.Tab{
			{Title: "Attention", Kind: config.TabAttention},
			{Title: "Mine", Kind: config.TabMine},
			{Title: "Merged", Kind: config.TabReviews, Connection: "code", Filters: `is:merged merged:>={{ nowModify "-2w" }}`},
			{Title: "Open", Kind: config.TabReviews, Connection: "code", Filters: "is:open author:@me"},
		},
		Now: func() time.Time { return nine },
	}
}

func summary(rows []attention.Row) []string {
	var lines []string
	for _, row := range rows {
		lines = append(lines, row.State.String()+" "+row.Key+" "+strings.Join(row.Reasons, ", ")+" | "+row.Title)
	}
	return lines
}

func TestLoadBuildsEveryTab(t *testing.T) {
	codeSource, b := fixture()

	snapshot := b.Load(context.Background(), Snapshot{})

	if len(snapshot.Problems) != 0 {
		t.Errorf("problems: got %v, want none", snapshot.Problems)
	}
	if taken := snapshot.Tabs[0].Taken; !taken.Equal(nine) {
		t.Errorf("taken: got %v, want %v", taken, nine)
	}
	want := []struct {
		title string
		total int
		rows  []string
	}{
		{"Attention", 3, []string{"MERGE T-1 approved | ticket 1", "REVIEW app#9 review requested by alice | pr 9", "DRAFT app#2 draft | pr 2"}},
		{"Mine", 2, []string{"MERGE app#1 approved | pr 1", "DRAFT app#2 draft | pr 2"}},
		{"Merged", 40, []string{"MERGED app#7 merged | pr 7"}},
		{"Open", 2, []string{"MERGE app#1 approved | pr 1", "DRAFT app#2 draft | pr 2"}},
	}
	if len(snapshot.Tabs) != len(want) {
		t.Fatalf("got %d tabs, want %d", len(snapshot.Tabs), len(want))
	}
	for i, w := range want {
		tab := snapshot.Tabs[i]
		if tab.Title != w.title || tab.Total != w.total || tab.Problem != "" {
			t.Errorf("tab %d: got %q with total %d and problem %q, want %q with total %d", i, tab.Title, tab.Total, tab.Problem, w.title, w.total)
		}
		if got := summary(tab.Rows); !slices.Equal(got, w.rows) {
			t.Errorf("tab %q rows:\n got %q\nwant %q", w.title, got, w.rows)
		}
		if tab.Kind != b.Tabs[i].Kind {
			t.Errorf("tab %q kind: got %v, want %v", w.title, tab.Kind, b.Tabs[i].Kind)
		}
	}
	if joined := snapshot.Tabs[3].Rows[0]; !joined.HasTicket() || joined.Ticket.Key != "T-1" {
		t.Errorf("the open tab's approved row: got %+v, want it joined to ticket T-1", joined)
	}

	wantQueries := [][]string{{"is:merged merged:>=2026-02-24", "is:open author:@me"}}
	if !slices.EqualFunc(codeSource.queries, wantQueries, slices.Equal[[]string]) {
		t.Errorf("searches: got %q, want %q", codeSource.queries, wantQueries)
	}
}

func TestLoadKeepsTheLastGoodRowsOfAFailingConnection(t *testing.T) {
	codeSource, b := fixture()
	first := b.Load(context.Background(), Snapshot{})

	codeSource.err = errors.New("no route to host")
	b.Now = func() time.Time { return nine.Add(time.Minute) }
	second := b.Load(context.Background(), first)

	for i := range first.Tabs {
		if got, want := summary(second.Tabs[i].Rows), summary(first.Tabs[i].Rows); !slices.Equal(got, want) {
			t.Errorf("tab %q rows:\n got %q\nwant %q", first.Tabs[i].Title, got, want)
		}
	}
	const stale = "no route to host; showing the rows from 09:00"
	if len(second.Problems) != 1 || second.Problems[0].Connection != "code" || second.Problems[0].Message != stale {
		t.Errorf("problems: got %v, want one for code with %q", second.Problems, stale)
	}
	for _, i := range []int{2, 3} {
		if second.Tabs[i].Problem != stale || second.Tabs[i].Total != first.Tabs[i].Total {
			t.Errorf("tab %q: got problem %q and total %d, want %q and total %d",
				second.Tabs[i].Title, second.Tabs[i].Problem, second.Tabs[i].Total, stale, first.Tabs[i].Total)
		}
	}

	b.Now = func() time.Time { return nine.Add(2 * time.Minute) }
	third := b.Load(context.Background(), second)
	if third.Problems[0].Message != stale || third.Tabs[2].Problem != stale {
		t.Errorf("the third load: got %q and %q, want the time of the last good load in both", third.Problems[0].Message, third.Tabs[2].Problem)
	}

	codeSource.err = nil
	fourth := b.Load(context.Background(), third)
	if len(fourth.Problems) != 0 || fourth.Tabs[2].Problem != "" {
		t.Errorf("after the connection works again: got problems %v and %q, want none", fourth.Problems, fourth.Tabs[2].Problem)
	}
}

func TestLoadWithNothingToFallBackOn(t *testing.T) {
	codeSource, b := fixture()
	codeSource.err = errors.New("no route to host")

	snapshot := b.Load(context.Background(), Snapshot{})

	if got, want := summary(snapshot.Tabs[0].Rows), []string{"WAITING T-1 In Progress | ticket 1"}; !slices.Equal(got, want) {
		t.Errorf("attention rows: got %q, want %q", got, want)
	}
	if len(snapshot.Problems) != 1 || snapshot.Problems[0].Message != "no route to host" {
		t.Errorf("problems: got %v, want the plain error once", snapshot.Problems)
	}
	if tab := snapshot.Tabs[2]; len(tab.Rows) != 0 || tab.Problem != "no route to host" {
		t.Errorf("merged tab: got %d rows and problem %q, want no rows and the plain error", len(tab.Rows), tab.Problem)
	}
}

func TestLoadReportsATabItCannotFill(t *testing.T) {
	codeSource, b := fixture()
	b.Tabs = []config.Tab{
		{Title: "Board", Problem: `unknown type "kanban"`},
		{Title: "Elsewhere", Kind: config.TabReviews, Connection: "gitlab", Filters: "is:open"},
		{Title: "Tickets", Kind: config.TabReviews, Connection: "work", Filters: "is:open"},
		{Title: "Old", Kind: config.TabReviews, Connection: "code", Filters: `updated:<{{ nowModify "soon" }}`},
		{Title: "Open", Kind: config.TabReviews, Connection: "code", Filters: "is:open"},
	}
	codeSource.byQuery["is:open"] = codeSource.byQuery["is:merged merged:>=2026-02-24"]

	snapshot := b.Load(context.Background(), Snapshot{})

	for i, want := range []string{`unknown type "kanban"`, `"gitlab"`, "cannot search", `nowModify "soon"`, ""} {
		tab := snapshot.Tabs[i]
		if (want == "") != (tab.Problem == "") || !strings.Contains(tab.Problem, want) {
			t.Errorf("tab %q: got problem %q, want one with %q", tab.Title, tab.Problem, want)
		}
	}
	if got := summary(snapshot.Tabs[4].Rows); !slices.Equal(got, []string{"MERGED app#7 merged | pr 7"}) {
		t.Errorf("the working tab: got rows %q", got)
	}
	if want := [][]string{{"is:open"}}; !slices.EqualFunc(codeSource.queries, want, slices.Equal[[]string]) {
		t.Errorf("searches: got %q, want %q", codeSource.queries, want)
	}
}

func TestExpand(t *testing.T) {
	cases := []struct{ filters, want string }{
		{"is:open author:@me", "is:open author:@me"},
		{`merged:>={{ nowModify "-2w" }}`, "merged:>=2026-02-24"},
		{`updated:>={{nowModify "-3d"}} created:<{{ nowModify "-1y" }}`, "updated:>=2026-03-07 created:<2025-03-10"},
		{`updated:>={{ nowModify "-1mo" }}`, "updated:>=2026-02-08"},
		{`updated:>={{ nowModify "-1w2d" }}`, "updated:>=2026-03-01"},
		{`updated:>={{ nowModify "-10h" }}`, "updated:>=2026-03-09"},
		{`updated:>={{ nowModify "-1.5w" }}`, "updated:>=2026-02-27"},
		{`due:<{{ nowModify "1D" }}`, "due:<2026-03-11"},
	}
	for _, c := range cases {
		got, err := expand(c.filters, nine)
		if err != nil || got != c.want {
			t.Errorf("expand(%q): got %q and error %v, want %q", c.filters, got, err, c.want)
		}
	}

	for _, bad := range []string{`{{ nowModify "soon" }}`, `{{ nowModify "" }}`, `{{ nowModify "2w3" }}`, `{{ now }}`, `{{ nowModify -2w }}`} {
		if got, err := expand(bad, nine); err == nil {
			t.Errorf("expand(%q): got %q, want an error", bad, got)
		}
	}
}
