package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/connector"
	"github.com/jigsmiths/sitrep/internal/source"
	"github.com/jigsmiths/sitrep/internal/tui"
)

type diffingReviews struct{ fakeReviews }

func (diffingReviews) Diff(_ context.Context, r source.Review) (string, error) {
	return "+a new line in " + r.Key + "\n", nil
}

func TestTheViewAsksARowsConnectionForItsDiff(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	got := run(t, map[string]any{"github": diffingReviews{approvedReview()}})

	if drawn := screen(t, got.model, 'd'); !strings.Contains(drawn, "app#1 · diff") || !strings.Contains(drawn, "+a new line in app#1") {
		t.Errorf("d does not show the diff from the connection:\n%s", drawn)
	}
	if drawn := screen(t, got.model, 't'); !strings.Contains(drawn, "Cannot show the threads of app#1: this connection cannot show review threads") {
		t.Errorf("t on a connection without threads does not say so:\n%s", drawn)
	}
}

func screen(t *testing.T, model tui.Model, keys ...rune) string {
	t.Helper()
	var current tea.Model = model
	current, _ = current.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	var settle func(cmd tea.Cmd)
	settle = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			// Only the first command of Init loads, and the timer among the others would block for a refresh.
			settle(msg[0])
		default:
			var next tea.Cmd
			current, next = current.Update(msg)
			settle(next)
		}
	}
	settle(model.Init())
	for _, key := range keys {
		var next tea.Cmd
		current, next = current.Update(tea.KeyPressMsg(tea.Key{Code: key, Text: string(key)}))
		settle(next)
	}
	return ansi.Strip(current.View().Content)
}

func TestWithoutPlainTheViewStarts(t *testing.T) {
	path := writeConfig(t, `
refresh: 45s
connections:
  - name: code
    type: github
  - name: gone
    type: github
tabs:
  - title: Needs me
    type: attention
  - title: Board
    type: kanban
`)

	got := run(t, map[string]any{"code": approvedReview()}, "--config", path)

	if got.code != exitOK || got.stdout != "" || got.stderr != "" {
		t.Fatalf("got exit code %d, stdout %q and stderr %q, want a quiet start", got.code, got.stdout, got.stderr)
	}
	if !got.viewStarted {
		t.Fatal("the view did not start")
	}
	drawn := screen(t, got.model)
	for _, want := range []string{"Needs me 1", "Board 0 !", "MERGE", "app#1", "pr 1", "!  gone: cannot open"} {
		if !strings.Contains(drawn, want) {
			t.Errorf("the screen lacks %q:\n%s", want, drawn)
		}
	}
}

func TestTheViewStartsWithoutAConfigFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	got := run(t, map[string]any{"github": approvedReview()})

	if got.code != exitOK || !got.viewStarted {
		t.Fatalf("got exit code %d and stderr %q, want the view", got.code, got.stderr)
	}
	if drawn := screen(t, got.model); !strings.Contains(drawn, "Attention 1") || !strings.Contains(drawn, "Mine 1") {
		t.Errorf("the screen lacks the default tabs:\n%s", drawn)
	}
}

func TestTheViewNeedsATerminal(t *testing.T) {
	var stdout, stderr strings.Builder
	a := app{
		stdout: &stdout,
		stderr: &stderr,
		screen: notATerminal,
		open: func([]config.Connection) ([]connector.Connection, []config.Problem) {
			t.Error("connections opened")
			return nil, nil
		},
		view: func(context.Context, tui.Model) error {
			t.Error("the view started")
			return nil
		},
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	code := a.run(context.Background(), nil)

	if code != exitUsage || stdout.String() != "" || !strings.Contains(stderr.String(), "--plain") {
		t.Errorf("got exit code %d, stdout %q and stderr %q, want %d and a pointer to --plain", code, stdout.String(), stderr.String(), exitUsage)
	}
}

func TestAViewThatFails(t *testing.T) {
	var stdout, stderr strings.Builder
	a := app{
		stdout: &stdout,
		stderr: &stderr,
		screen: terminal,
		open: func([]config.Connection) ([]connector.Connection, []config.Problem) {
			return []connector.Connection{{Name: "code", Timeout: time.Minute, Source: approvedReview()}}, nil
		},
		view: func(context.Context, tui.Model) error { return errors.New("no tty") },
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	code := a.run(context.Background(), nil)

	if code != exitFailed || !strings.Contains(stderr.String(), "no tty") {
		t.Errorf("got exit code %d and stderr %q, want %d and the error", code, stderr.String(), exitFailed)
	}
}
