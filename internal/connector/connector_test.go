package connector

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

const generous = 30 * time.Second

type reviews struct {
	set source.ReviewSet
	err error
}

func (r reviews) Reviews(context.Context) (source.ReviewSet, error) { return r.set, r.err }

type tickets struct {
	set source.TicketSet
	err error
}

func (s tickets) Tickets(context.Context) (source.TicketSet, error) { return s.set, s.err }

type both struct {
	reviews
	tickets
}

type untilCanceled struct{}

func (untilCanceled) Reviews(ctx context.Context) (source.ReviewSet, error) {
	<-ctx.Done()
	return source.ReviewSet{}, ctx.Err()
}

type deaf struct{ release chan struct{} }

func (d deaf) Tickets(context.Context) (source.TicketSet, error) {
	<-d.release
	return source.TicketSet{}, nil
}

func authored(keys ...string) source.ReviewSet {
	var set source.ReviewSet
	for _, key := range keys {
		set.Authored = append(set.Authored, source.Review{Key: key})
	}
	return set
}

func assigned(keys ...string) source.TicketSet {
	var set source.TicketSet
	for _, key := range keys {
		set.Assigned = append(set.Assigned, source.Ticket{Key: key})
	}
	return set
}

func reviewKeys(reviews []source.Review) []string {
	var keys []string
	for _, r := range reviews {
		keys = append(keys, r.Key)
	}
	return keys
}

func ticketKeys(tickets []source.Ticket) []string {
	var keys []string
	for _, t := range tickets {
		keys = append(keys, t.Key)
	}
	return keys
}

func TestFetchAllMergesInConnectionOrder(t *testing.T) {
	requested := source.ReviewSet{Requested: []source.Review{{Key: "app#9"}}}
	notified := source.TicketSet{Notified: []source.Ticket{{Key: "T-9"}}}

	result := FetchAll(context.Background(), []Connection{
		{Name: "a", Timeout: generous, Source: reviews{set: authored("app#1")}},
		{Name: "b", Timeout: generous, Source: tickets{set: assigned("T-1")}},
		{Name: "c", Timeout: generous, Source: both{reviews{set: requested}, tickets{set: notified}}},
		{Name: "d", Timeout: generous, Source: reviews{set: authored("api!7")}},
	})

	if got, want := reviewKeys(result.Reviews.Authored), []string{"app#1", "api!7"}; !slices.Equal(got, want) {
		t.Errorf("authored: got %q, want %q", got, want)
	}
	if got, want := reviewKeys(result.Reviews.Requested), []string{"app#9"}; !slices.Equal(got, want) {
		t.Errorf("requested: got %q, want %q", got, want)
	}
	if got, want := ticketKeys(result.Tickets.Assigned), []string{"T-1"}; !slices.Equal(got, want) {
		t.Errorf("assigned: got %q, want %q", got, want)
	}
	if got, want := ticketKeys(result.Tickets.Notified), []string{"T-9"}; !slices.Equal(got, want) {
		t.Errorf("notified: got %q, want %q", got, want)
	}
	if len(result.Problems) != 0 || result.Healthy != 4 {
		t.Errorf("got %d healthy and problems %v, want 4 healthy and no problems", result.Healthy, result.Problems)
	}
}

func TestFetchAllKeepsTheRestWhenOneFetchFails(t *testing.T) {
	result := FetchAll(context.Background(), []Connection{
		{Name: "broken", Timeout: generous, Source: reviews{err: errors.New("login rejected:\n  run the login command")}},
		{Name: "fine", Timeout: generous, Source: tickets{set: assigned("T-1")}},
	})

	if got, want := ticketKeys(result.Tickets.Assigned), []string{"T-1"}; !slices.Equal(got, want) {
		t.Errorf("assigned: got %q, want %q", got, want)
	}
	want := []config.Problem{{Connection: "broken", Message: "login rejected: run the login command"}}
	if !slices.Equal(result.Problems, want) {
		t.Errorf("problems: got %+v, want %+v", result.Problems, want)
	}
	if result.Healthy != 1 {
		t.Errorf("healthy: got %d, want 1", result.Healthy)
	}
}

func TestFetchAllGivesUpOnASlowConnection(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	const short = 20 * time.Millisecond

	start := time.Now()
	result := FetchAll(context.Background(), []Connection{
		{Name: "slow", Timeout: short, Source: untilCanceled{}},
		{Name: "deaf", Timeout: short, Source: deaf{release: release}},
		{Name: "fine", Timeout: generous, Source: tickets{set: assigned("T-1")}},
	})
	if elapsed := time.Since(start); elapsed > generous/2 {
		t.Errorf("took %v, want about %v", elapsed, short)
	}

	if got, want := ticketKeys(result.Tickets.Assigned), []string{"T-1"}; !slices.Equal(got, want) {
		t.Errorf("assigned: got %q, want %q", got, want)
	}
	if len(result.Problems) != 2 || result.Healthy != 1 {
		t.Fatalf("got %d healthy and problems %+v, want 1 healthy and 2 problems", result.Healthy, result.Problems)
	}
	for i, name := range []string{"slow", "deaf"} {
		p := result.Problems[i]
		if p.Connection != name || !strings.Contains(p.Message, "timed out after 20ms") || !strings.Contains(p.Message, "timeout") {
			t.Errorf("problem %d: got %+v, want %s timed out after 20ms and how to raise the timeout", i, p, name)
		}
	}
}

func TestFetchAllWhenEveryConnectionFails(t *testing.T) {
	result := FetchAll(context.Background(), []Connection{
		{Name: "one", Timeout: generous, Source: reviews{err: errors.New("no network")}},
		{Name: "two", Timeout: generous, Source: tickets{err: errors.New("key rejected")}},
	})

	if result.Healthy != 0 {
		t.Errorf("healthy: got %d, want 0", result.Healthy)
	}
	want := []config.Problem{{Connection: "one", Message: "no network"}, {Connection: "two", Message: "key rejected"}}
	if !slices.Equal(result.Problems, want) {
		t.Errorf("problems: got %+v, want %+v", result.Problems, want)
	}
}

func TestFetchAllKeepsTheWorkingHalfOfAConnection(t *testing.T) {
	result := FetchAll(context.Background(), []Connection{
		{Name: "half", Timeout: generous, Source: both{reviews{set: authored("app#1")}, tickets{err: errors.New("tickets are off")}}},
	})

	if got, want := reviewKeys(result.Reviews.Authored), []string{"app#1"}; !slices.Equal(got, want) {
		t.Errorf("authored: got %q, want %q", got, want)
	}
	want := []config.Problem{{Connection: "half", Message: "tickets are off"}}
	if !slices.Equal(result.Problems, want) || result.Healthy != 0 {
		t.Errorf("got %d healthy and problems %+v, want 0 healthy and %+v", result.Healthy, result.Problems, want)
	}
}

type meeting struct {
	arrived chan struct{}
	start   chan struct{}
}

func (m meeting) Reviews(ctx context.Context) (source.ReviewSet, error) {
	m.arrived <- struct{}{}
	select {
	case <-m.start:
		return source.ReviewSet{}, nil
	case <-ctx.Done():
		return source.ReviewSet{}, ctx.Err()
	}
}

func TestFetchAllAsksConnectionsAtTheSameTime(t *testing.T) {
	m := meeting{arrived: make(chan struct{}), start: make(chan struct{})}
	go func() {
		<-m.arrived
		<-m.arrived
		close(m.start)
	}()

	result := FetchAll(context.Background(), []Connection{
		{Name: "one", Timeout: time.Second, Source: m},
		{Name: "two", Timeout: time.Second, Source: m},
	})

	if len(result.Problems) != 0 || result.Healthy != 2 {
		t.Errorf("got %d healthy and problems %+v, want 2 healthy because both fetches run together", result.Healthy, result.Problems)
	}
}

type crashing struct{}

func (crashing) Reviews(context.Context) (source.ReviewSet, error) { panic("index out of range") }

func TestFetchAllKeepsTheRestWhenAConnectorCrashes(t *testing.T) {
	result := FetchAll(context.Background(), []Connection{
		{Name: "crashing", Timeout: generous, Source: crashing{}},
		{Name: "fine", Timeout: generous, Source: tickets{set: assigned("T-1")}},
	})

	if got, want := ticketKeys(result.Tickets.Assigned), []string{"T-1"}; !slices.Equal(got, want) {
		t.Errorf("assigned: got %q, want %q", got, want)
	}
	if len(result.Problems) != 1 || result.Healthy != 1 {
		t.Fatalf("got %d healthy and problems %+v, want 1 healthy and 1 problem", result.Healthy, result.Problems)
	}
	if p := result.Problems[0]; p.Connection != "crashing" || !strings.Contains(p.Message, "bug in sitrep") {
		t.Errorf("problem: got %+v, want crashing reported as a bug in sitrep", p)
	}
}

func TestOpenAllRejectsASettingTheTypeDoesNotHave(t *testing.T) {
	configured := loadConnections(t, `
connections:
  - name: code
    type: github
    host: example.test
`)

	connections, problems := OpenAll(configured)

	if len(connections) != 0 {
		t.Errorf("got %d connections, want none", len(connections))
	}
	if len(problems) != 1 || problems[0].Connection != "code" || !strings.Contains(problems[0].Message, `"host"`) {
		t.Errorf("problems: got %+v, want one for code that names host", problems)
	}
}

func loadConnections(t *testing.T, yaml string) []config.Connection {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, problems, err := config.Load(path)
	if err != nil || len(problems) != 0 {
		t.Fatalf("loading the config: %v, %v", err, problems)
	}
	return cfg.Connections
}

func TestOpenAllSkipsWhatItCannotOpen(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "env")
	if err := os.WriteFile(envFile, []byte("LINEAR_API_KEY=made-up-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	configured := loadConnections(t, `
connections:
  - name: code
    type: github
    timeout: 3s
  - name: lab
    type: gitlab
  - name: typeless
  - name: no-file
    type: linear
    env_file: `+filepath.Join(dir, "missing")+`
  - name: tickets
    type: linear
    env_file: `+envFile+`
`)

	connections, problems := OpenAll(configured)

	if len(connections) != 2 {
		t.Fatalf("got %d connections, want 2: %+v", len(connections), connections)
	}
	code, ticketing := connections[0], connections[1]
	if _, ok := code.Source.(source.ReviewSource); !ok || code.Name != "code" || code.Timeout != 3*time.Second {
		t.Errorf("first connection: got %+v, want a review source named code with a 3s timeout", code)
	}
	if _, ok := ticketing.Source.(source.TicketSource); !ok || ticketing.Name != "tickets" || ticketing.Timeout != config.DefaultTimeout {
		t.Errorf("second connection: got %q %v, want a ticket source named tickets", ticketing.Name, ticketing.Timeout)
	}

	if len(problems) != 3 {
		t.Fatalf("got %d problems, want 3: %+v", len(problems), problems)
	}
	if p := problems[0]; p.Connection != "lab" || !strings.Contains(p.Message, `"gitlab"`) || !strings.Contains(p.Message, "github, linear") {
		t.Errorf("problem for the unknown type: got %+v", p)
	}
	if p := problems[1]; p.Connection != "typeless" || !strings.Contains(p.Message, "type") || !strings.Contains(p.Message, "github, linear") {
		t.Errorf("problem for the missing type: got %+v", p)
	}
	if p := problems[2]; p.Connection != "no-file" || !strings.Contains(p.Message, "env_file") {
		t.Errorf("problem for the unreadable env_file: got %+v", p)
	}
}
