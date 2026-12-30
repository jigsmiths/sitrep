package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/connector"
	"github.com/jigsmiths/sitrep/internal/plain"
	"github.com/jigsmiths/sitrep/internal/source"
	"github.com/jigsmiths/sitrep/internal/tui"
)

type fakeReviews struct {
	set source.ReviewSet
	err error
}

func (f fakeReviews) Reviews(context.Context) (source.ReviewSet, error) { return f.set, f.err }

type fakeTickets struct {
	set source.TicketSet
	err error
}

func (f fakeTickets) Tickets(context.Context) (source.TicketSet, error) { return f.set, f.err }

func approvedReview() fakeReviews {
	return fakeReviews{set: source.ReviewSet{Authored: []source.Review{{
		URL: "https://code.example.com/acme/app/pull/1", Key: "app#1", Repo: "acme/app", Number: 1, Title: "pr 1",
		Decision: source.DecisionApproved, Checks: source.ChecksPassing, Merge: source.MergeClean,
	}}}}
}

type outcome struct {
	stdout      string
	stderr      string
	code        int
	configured  []config.Connection
	viewStarted bool
	model       tui.Model
}

// run starts the app with a fake that opens the given sources by connection name.
func run(t *testing.T, sources map[string]any, args ...string) outcome {
	t.Helper()
	var out outcome
	var stdout, stderr strings.Builder
	a := app{
		stdout: &stdout,
		stderr: &stderr,
		paint:  plain.Mono,
		screen: terminal,
		view: func(_ context.Context, model tui.Model) error {
			out.viewStarted, out.model = true, model
			return nil
		},
		open: func(configured []config.Connection) ([]connector.Connection, []config.Problem) {
			out.configured = configured
			var connections []connector.Connection
			var problems []config.Problem
			for _, c := range configured {
				if src, ok := sources[c.Name]; ok {
					connections = append(connections, connector.Connection{Name: c.Name, Timeout: c.Timeout, Source: src})
				} else {
					problems = append(problems, config.Problem{Connection: c.Name, Message: "cannot open"})
				}
			}
			return connections, problems
		},
	}
	out.code = a.run(context.Background(), args)
	out.stdout, out.stderr = stdout.String(), stderr.String()
	return out
}

func writeConfig(t *testing.T, yaml string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func connectionNames(connections []config.Connection) []string {
	var names []string
	for _, c := range connections {
		names = append(names, c.Name)
	}
	return names
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{"--nope"}, {"--plain", "extra"}, {"extra"}} {
		got := run(t, nil, args...)
		if got.code != exitUsage {
			t.Errorf("sitrep %q: exit code %d, want %d", args, got.code, exitUsage)
		}
		if !strings.Contains(got.stderr, "Usage:") || !strings.Contains(got.stderr, "--plain") || got.stdout != "" {
			t.Errorf("sitrep %q: want the usage on stderr only, got stdout %q and stderr %q", args, got.stdout, got.stderr)
		}
		if got.configured != nil {
			t.Errorf("sitrep %q opened connections", args)
		}
	}
}

func TestHelp(t *testing.T) {
	got := run(t, nil, "--help")
	if got.code != exitOK || !strings.Contains(got.stdout, "Usage:") || got.stderr != "" {
		t.Errorf("got exit code %d, stdout %q and stderr %q, want the usage on stdout", got.code, got.stdout, got.stderr)
	}
}

func TestVersion(t *testing.T) {
	got := run(t, nil, "--version")
	if got.code != exitOK || got.stdout != "sitrep dev\n" || got.stderr != "" {
		t.Errorf("got exit code %d, stdout %q and stderr %q", got.code, got.stdout, got.stderr)
	}
}

func TestPlainWithBrokenYAML(t *testing.T) {
	path := writeConfig(t, "connections:\n  - name: one\n    type: [github\n")

	got := run(t, map[string]any{"one": approvedReview()}, "--plain", "--config", path)

	if got.code != exitFailed || got.stdout != "" {
		t.Errorf("got exit code %d and stdout %q, want %d and nothing", got.code, got.stdout, exitFailed)
	}
	if !strings.Contains(got.stderr, "line ") || !strings.Contains(got.stderr, path) || strings.Count(got.stderr, "\n") != 1 {
		t.Errorf("stderr: got %q, want one line with the path and the line number", got.stderr)
	}
}

func TestPlainWithAConfigFlagThatNamesNoFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none.yml")

	got := run(t, map[string]any{"github": approvedReview()}, "--plain", "--config", path)

	if got.code != exitFailed || got.stdout != "" || !strings.Contains(got.stderr, path) {
		t.Errorf("got exit code %d, stdout %q and stderr %q", got.code, got.stdout, got.stderr)
	}
}

func TestPlainWithoutAConfigFileUsesGitHub(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	got := run(t, map[string]any{"github": approvedReview()}, "--plain")

	if got.code != exitOK || got.stderr != "" {
		t.Errorf("got exit code %d and stderr %q", got.code, got.stderr)
	}
	if len(got.configured) != 1 {
		t.Fatalf("got %d connections, want 1", len(got.configured))
	}
	if c := got.configured[0]; c.Name != "github" || c.Type != "github" || c.Timeout != 10*time.Second {
		t.Errorf("connection: got %q %q %v", c.Name, c.Type, c.Timeout)
	}
	if want := "MERGE    app#1  approved  pr 1\n"; got.stdout != want {
		t.Errorf("stdout: got %q, want %q", got.stdout, want)
	}
}

func TestPlainFindsTheConfigFile(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if err := os.MkdirAll(filepath.Join(xdg, "sitrep"), 0o700); err != nil {
		t.Fatal(err)
	}
	inXDG := "connections:\n  - name: from-xdg\n    type: github\n"
	if err := os.WriteFile(filepath.Join(xdg, "sitrep", "config.yml"), []byte(inXDG), 0o600); err != nil {
		t.Fatal(err)
	}
	sources := map[string]any{"from-xdg": approvedReview(), "from-flag": approvedReview()}

	got := run(t, sources, "--plain")
	if names := connectionNames(got.configured); !slices.Equal(names, []string{"from-xdg"}) {
		t.Errorf("without --config: got connections %q, want from-xdg", names)
	}

	flagged := writeConfig(t, "connections:\n  - name: from-flag\n    type: github\n")
	got = run(t, sources, "--plain", "--config", flagged)
	if names := connectionNames(got.configured); !slices.Equal(names, []string{"from-flag"}) {
		t.Errorf("with --config: got connections %q, want from-flag", names)
	}
}

const twoConnections = `
connections:
  - name: code
    type: github
  - name: tickets
    type: linear
`

func TestPlainShowsWhatWorksWhenOneConnectionFails(t *testing.T) {
	sources := map[string]any{
		"code":    approvedReview(),
		"tickets": fakeTickets{err: errors.New("the key was rejected: check LINEAR_API_KEY")},
	}

	got := run(t, sources, "--plain", "--config", writeConfig(t, twoConnections))

	if got.code != exitOK {
		t.Errorf("exit code: got %d, want %d because one connection works", got.code, exitOK)
	}
	if want := "MERGE    app#1  approved  pr 1\n"; got.stdout != want {
		t.Errorf("stdout: got %q, want %q", got.stdout, want)
	}
	if want := "!  tickets: the key was rejected: check LINEAR_API_KEY\n"; got.stderr != want {
		t.Errorf("stderr: got %q, want %q", got.stderr, want)
	}
}

func TestPlainFailsWhenEveryConnectionFails(t *testing.T) {
	sources := map[string]any{
		"code":    fakeReviews{err: errors.New("gh is not logged in: run gh auth login")},
		"tickets": fakeTickets{err: errors.New("the key was rejected: check LINEAR_API_KEY")},
	}

	got := run(t, sources, "--plain", "--config", writeConfig(t, twoConnections))

	if got.code != exitFailed || got.stdout != "" {
		t.Errorf("got exit code %d and stdout %q, want %d and nothing", got.code, got.stdout, exitFailed)
	}
	want := "!  code: gh is not logged in: run gh auth login\n" +
		"!  tickets: the key was rejected: check LINEAR_API_KEY\n"
	if got.stderr != want {
		t.Errorf("stderr: got %q, want %q", got.stderr, want)
	}
}

func TestPlainReportsEveryKindOfProblem(t *testing.T) {
	path := writeConfig(t, `
connections:
  - name: code
    type: github
  - name: code
    type: linear
  - type: github
  - name: unopenable
    type: github
  - name: tickets
    type: linear
`)
	sources := map[string]any{"code": approvedReview(), "tickets": fakeTickets{err: errors.New("no network")}}

	got := run(t, sources, "--plain", "--config", path)

	if got.code != exitOK {
		t.Errorf("exit code: got %d, want %d", got.code, exitOK)
	}
	if want := "MERGE    app#1  approved  pr 1\n"; got.stdout != want {
		t.Errorf("stdout: got %q, want %q", got.stdout, want)
	}
	lines := strings.Split(strings.TrimSuffix(got.stderr, "\n"), "\n")
	prefixes := []string{"!  code: ", "!  connection 3: ", "!  unopenable: cannot open", "!  tickets: no network"}
	if len(lines) != len(prefixes) {
		t.Fatalf("stderr: got %q, want %d lines", got.stderr, len(prefixes))
	}
	for i, prefix := range prefixes {
		if !strings.HasPrefix(lines[i], prefix) {
			t.Errorf("stderr line %d: got %q, want it to start with %q", i+1, lines[i], prefix)
		}
	}
}

func TestPlainFailsWithoutConnections(t *testing.T) {
	path := writeConfig(t, "refresh: 30s\n")

	got := run(t, nil, "--plain", "--config", path)

	if got.code != exitFailed || got.stdout != "" || !strings.Contains(got.stderr, "no connections") || !strings.Contains(got.stderr, path) {
		t.Errorf("got exit code %d, stdout %q and stderr %q", got.code, got.stdout, got.stderr)
	}
}

func TestPlainJoinsGitHubAMadeUpGitLabAndLinear(t *testing.T) {
	const mergeRequest = "https://gitlab.example.com/acme/api/-/merge_requests/7"
	gitlab := fakeReviews{set: source.ReviewSet{
		Authored: []source.Review{{
			URL: mergeRequest, Key: "api!7", Repo: "acme/api", Number: 7, Title: "mr 7", Author: "me",
			Decision: source.DecisionChangesRequested, Checks: source.ChecksPassing, Merge: source.MergeClean,
		}},
		Requested: []source.Review{{
			URL: "https://gitlab.example.com/acme/api/-/merge_requests/8", Key: "api!8", Repo: "acme/api", Number: 8,
			Title: "mr 8", Author: "alice",
			Decision: source.DecisionRequired, Checks: source.ChecksPassing, Merge: source.MergeClean,
		}},
	}}
	sources := map[string]any{
		"work-github": githubAnswering(t, []obj{pr(1, obj{"reviewDecision": "APPROVED"})}, nil),
		"work-gitlab": gitlab,
		"work-linear": linearAnswering(t, []obj{
			ticket("T-1", attachments(obj{"url": mergeRequest})),
			ticket("T-2", obj{"state": obj{"name": "QA"}}),
		}, nil),
	}
	path := writeConfig(t, `
connections:
  - name: work-github
    type: github
  - name: work-gitlab
    type: gitlab
  - name: work-linear
    type: linear
`)

	got := run(t, sources, "--plain", "--config", path)

	const columns = "%-7s  %-5s  %-25s  %s\n"
	want := fmt.Sprintf(columns, "FIX", "T-1", "changes requested", "ticket T-1") +
		fmt.Sprintf(columns, "MERGE", "app#1", "approved", "pr 1") +
		fmt.Sprintf(columns, "TEST", "T-2", "QA", "ticket T-2") +
		fmt.Sprintf(columns, "REVIEW", "api!8", "review requested by alice", "mr 8")
	if got.stdout != want {
		t.Errorf("stdout:\n got %q\nwant %q", got.stdout, want)
	}
	if got.code != exitOK || got.stderr != "" {
		t.Errorf("got exit code %d and stderr %q", got.code, got.stderr)
	}
}

func TestPlainColorsWhenAsked(t *testing.T) {
	var stdout, stderr strings.Builder
	a := app{
		stdout: &stdout,
		stderr: &stderr,
		paint:  plain.Color,
		open: func([]config.Connection) ([]connector.Connection, []config.Problem) {
			return []connector.Connection{{Name: "code", Timeout: time.Minute, Source: approvedReview()}}, nil
		},
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	if code := a.run(context.Background(), []string{"--plain"}); code != exitOK {
		t.Errorf("exit code: got %d", code)
	}
	if want := "\x1b[32mMERGE  \x1b[0m  app#1  approved  pr 1\n"; stdout.String() != want {
		t.Errorf("stdout: got %q, want %q", stdout.String(), want)
	}
}
