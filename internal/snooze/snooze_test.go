package snooze

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/source"
)

var now = time.Date(2026, 3, 10, 14, 0, 0, 0, time.UTC)

func row(key string, reasons ...string) attention.Row {
	needs := make([]attention.Need, len(reasons))
	for i, reason := range reasons {
		needs[i] = attention.Need{State: attention.Reply, Reason: reason}
	}
	return attention.Row{
		State:   attention.Reply,
		Key:     key,
		Reasons: reasons,
		Needs:   needs,
		Subject: attention.SubjectReview,
		Review:  source.Review{Key: key, URL: "https://code.example/acme/" + key},
	}
}

func open(t *testing.T, path string, at time.Time) *Set {
	t.Helper()
	set, err := Load(path, at)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return set
}

func TestASnoozedRowStaysSnoozedUntilItsTime(t *testing.T) {
	set := InMemory()
	until := now.Add(time.Hour)
	if err := set.Snooze(row("app#1", "comment from alice"), until); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	if got, snoozed := set.Until(row("app#1", "comment from alice"), now); !snoozed || !got.Equal(until) {
		t.Errorf("before the time: got %v, %v", got, snoozed)
	}
	if _, snoozed := set.Until(row("app#1", "comment from alice"), until); snoozed {
		t.Error("the row is still snoozed at its time")
	}
	if _, snoozed := set.Until(row("app#2", "comment from alice"), now); snoozed {
		t.Error("another row is snoozed")
	}
}

func TestASnoozedRowStaysSnoozedInATabThatShowsMoreReasons(t *testing.T) {
	set := InMemory()
	if err := set.Snooze(row("app#1", "comment from alice"), now.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	withStatus := row("app#1", "comment from alice")
	withStatus.Reasons = []string{"In Progress", "comment from alice"}

	if _, snoozed := set.Until(withStatus, now); !snoozed {
		t.Error("the row with its status among the reasons is awake")
	}
}

func TestASnoozedRowWakesWhenItChanges(t *testing.T) {
	set := InMemory()
	if err := set.Snooze(row("app#1", "comment from alice"), now.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	if _, snoozed := set.Until(row("app#1", "comment from bob"), now); snoozed {
		t.Error("the row is still snoozed after its reasons changed")
	}
}

func TestWakeEndsASnooze(t *testing.T) {
	set := InMemory()
	if err := set.Snooze(row("app#1"), now.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	if err := set.Wake(row("app#1")); err != nil {
		t.Fatalf("Wake: %v", err)
	}

	if _, snoozed := set.Until(row("app#1"), now); snoozed {
		t.Error("the row is still snoozed")
	}
}

func TestSplitSeparatesSnoozedRows(t *testing.T) {
	set := InMemory()
	if err := set.Snooze(row("app#2"), now.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	awake, snoozed := set.Split([]attention.Row{row("app#1"), row("app#2"), row("app#3")}, now)

	if len(awake) != 2 || awake[0].Key != "app#1" || awake[1].Key != "app#3" {
		t.Errorf("awake: got %v", awake)
	}
	if len(snoozed) != 1 || snoozed[0].Key != "app#2" {
		t.Errorf("snoozed: got %v", snoozed)
	}
}

func TestSnoozesLastThroughARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "sitrep", "snoozed.json")
	first := open(t, path, now)
	if err := first.Snooze(row("app#1"), now.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	if err := first.Snooze(row("app#2"), now.Add(2*time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	if err := first.Wake(row("app#2")); err != nil {
		t.Fatalf("Wake: %v", err)
	}

	second := open(t, path, now)

	if _, snoozed := second.Until(row("app#1"), now); !snoozed {
		t.Error("app#1 is not snoozed after a restart")
	}
	if _, snoozed := second.Until(row("app#2"), now); snoozed {
		t.Error("app#2 is snoozed after a restart, but it was woken")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("file mode: got %o, want 600", mode)
	}
}

func TestOpenDropsSnoozesWhoseTimeHasPassed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snoozed.json")
	first := open(t, path, now)
	if err := first.Snooze(row("app#1"), now.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	if err := first.Snooze(row("app#2"), now.Add(3*time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	later := open(t, path, now.Add(2*time.Hour))
	if err := later.Snooze(row("app#3"), now.Add(3*time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(data), "app#1") || !strings.Contains(string(data), "app#2") || !strings.Contains(string(data), "app#3") {
		t.Errorf("the file should hold app#2 and app#3 only:\n%s", data)
	}
}

func TestTheFileDoesNotHoldTheReasons(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snoozed.json")
	set := open(t, path, now)
	if err := set.Snooze(row("app#1", "comment from alice"), now.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(data), "alice") {
		t.Errorf("the file holds a reason:\n%s", data)
	}
}

func TestAFileThatIsNotReadableGivesAnErrorAndAnEmptySetReplacesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snoozed.json")
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if _, err := Load(path, now); err == nil {
		t.Fatal("Load gave no error")
	}
	if err := Empty(path).Snooze(row("app#1"), now.Add(time.Hour)); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	if _, snoozed := open(t, path, now).Until(row("app#1"), now); !snoozed {
		t.Error("the snooze of the empty set is not in the file")
	}
}

func TestAChangeThatCannotBeSavedHoldsInThisRun(t *testing.T) {
	notAFolder := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notAFolder, nil, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	set := Empty(filepath.Join(notAFolder, "snoozed.json"))

	err := set.Snooze(row("app#1"), now.Add(time.Hour))

	if !errors.Is(err, ErrNotSaved) {
		t.Errorf("Snooze: got %v, want ErrNotSaved", err)
	}
	if _, snoozed := set.Until(row("app#1"), now); !snoozed {
		t.Error("the row is not snoozed in this run")
	}
}

func TestDefaultPathFollowsTheStateFolder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/somewhere/state")
	if got, err := DefaultPath(); err != nil || got != "/somewhere/state/sitrep/snoozed.json" {
		t.Errorf("with XDG_STATE_HOME: got %q, %v", got, err)
	}

	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "/home/alice")
	if got, err := DefaultPath(); err != nil || got != "/home/alice/.local/state/sitrep/snoozed.json" {
		t.Errorf("without XDG_STATE_HOME: got %q, %v", got, err)
	}
}
