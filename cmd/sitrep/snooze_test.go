package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/connector"
	"github.com/jigsmiths/sitrep/internal/plain"
	"github.com/jigsmiths/sitrep/internal/snooze"
	"github.com/jigsmiths/sitrep/internal/source"
)

func TestMain(m *testing.M) {
	os.Exit(runAwayFromTheRealStateFolder(m))
}

func runAwayFromTheRealStateFolder(m *testing.M) int {
	state, err := os.MkdirTemp("", "sitrep-state")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(state) }()
	if err := os.Setenv("XDG_STATE_HOME", state); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}

func plainWithOneApprovedReview(t *testing.T) (stdout, stderr string, code int) {
	t.Helper()
	var out, errs strings.Builder
	a := app{
		stdout: &out,
		stderr: &errs,
		paint:  plain.Mono,
		open: func([]config.Connection) ([]connector.Connection, []config.Problem) {
			return []connector.Connection{{Name: "code", Timeout: time.Minute, Source: approvedReview()}}, nil
		},
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	code = a.run(context.Background(), []string{"--plain"})
	return out.String(), errs.String(), code
}

func TestPlainLeavesOutSnoozedRows(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path, err := snooze.DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath: %v", err)
	}
	snoozes, err := snooze.Load(path, time.Now())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	approved := attention.Rows(approvedReview().set, source.TicketSet{})[0]
	if err := snoozes.Snooze(approved, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	stdout, stderr, code := plainWithOneApprovedReview(t)

	if stdout != "" || stderr != "1 row is snoozed\n" || code != exitOK {
		t.Errorf("got stdout %q, stderr %q and exit code %d", stdout, stderr, code)
	}
}

func TestSnoozesThatCannotBeReadAreAProblemAndHideNothing(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	if err := os.MkdirAll(filepath.Join(state, "sitrep"), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(state, "sitrep", "snoozed.json"), []byte("not json"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	stdout, stderr, code := plainWithOneApprovedReview(t)

	if stdout != "MERGE    app#1  approved  pr 1\n" || code != exitOK {
		t.Errorf("got stdout %q and exit code %d", stdout, code)
	}
	if !strings.HasPrefix(stderr, "!  snoozes: cannot read the snoozes, so no row is snoozed: ") {
		t.Errorf("stderr: got %q", stderr)
	}
}
