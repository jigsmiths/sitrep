package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jigsmiths/sitrep/internal/alert"
	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/board"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/connector"
	"github.com/jigsmiths/sitrep/internal/plain"
	"github.com/jigsmiths/sitrep/internal/snooze"
	"github.com/jigsmiths/sitrep/internal/tui"
)

var version = "dev"

const usage = `sitrep lists what needs your attention across code reviews and tickets.

Usage:
  sitrep [--config PATH]           open the interactive view
  sitrep --plain [--config PATH]   fetch once, print the list and exit
  sitrep --version                 print the version

Options:
  --config PATH   read this file instead of $XDG_CONFIG_HOME/sitrep/config.yml
`

const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 2
)

type screenKind int

const (
	notATerminal screenKind = iota
	terminal
)

type app struct {
	stdout io.Writer
	stderr io.Writer
	paint  plain.Paint
	screen screenKind
	open   func([]config.Connection) ([]connector.Connection, []config.Problem)
	view   func(context.Context, tui.Model) error
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	a := app{stdout: os.Stdout, stderr: os.Stderr, paint: plain.Mono, open: connector.OpenAll, view: runView}
	if isTerminal(os.Stdout) {
		a.paint = plain.Color
		if isTerminal(os.Stdin) {
			a.screen = terminal
		}
	}
	code := a.run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func runView(ctx context.Context, model tui.Model) error {
	_, err := tea.NewProgram(model, tea.WithContext(ctx)).Run()
	if ctx.Err() != nil {
		// An interrupt from outside ends the view like q does.
		return nil
	}
	return err
}

func (a app) run(ctx context.Context, args []string) int {
	flags := flag.NewFlagSet("sitrep", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	plainList := flags.Bool("plain", false, "")
	showVersion := flags.Bool("version", false, "")
	configPath, configGiven := "", false
	flags.Func("config", "", func(path string) error {
		configPath, configGiven = path, true
		return nil
	})

	err := flags.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		write(a.stdout, usage)
		return exitOK
	case err != nil:
		write(a.stderr, "sitrep: "+err.Error()+"\n\n"+usage)
		return exitUsage
	case flags.NArg() > 0:
		write(a.stderr, "sitrep: unexpected argument "+flags.Arg(0)+"\n\n"+usage)
		return exitUsage
	case *showVersion:
		write(a.stdout, "sitrep "+version+"\n")
		return exitOK
	case !*plainList && a.screen != terminal:
		write(a.stderr, "sitrep: the interactive view needs a terminal: use --plain to print the list\n")
		return exitUsage
	}

	if !configGiven {
		configPath, err = config.DefaultPath()
		if err != nil {
			write(a.stderr, fmt.Sprintf("sitrep: cannot find the config folder: %v\n", err))
			return exitFailed
		}
	}
	cfg, problems, err := config.Load(configPath)
	switch {
	case errors.Is(err, fs.ErrNotExist) && !configGiven:
		cfg = config.Default()
	case err != nil:
		write(a.stderr, fmt.Sprintf("sitrep: %v\n", err))
		return exitFailed
	case len(cfg.Connections) == 0 && len(problems) == 0:
		write(a.stderr, fmt.Sprintf("sitrep: no connections in %s: add at least one under connections\n", configPath))
		return exitFailed
	}
	if *plainList {
		return a.plain(ctx, cfg, problems)
	}
	return a.interactive(ctx, cfg, problems)
}

func openSnoozes(now time.Time) (*snooze.Set, []config.Problem) {
	path, err := snooze.DefaultPath()
	if err != nil {
		message := fmt.Sprintf("cannot find the state folder, so a snooze ends when sitrep stops: %v", err)
		return snooze.InMemory(), []config.Problem{{Connection: "snoozes", Message: message}}
	}
	snoozes, err := snooze.Load(path, now)
	if err != nil {
		message := fmt.Sprintf("cannot read the snoozes, so no row is snoozed: %v", err)
		return snooze.Empty(path), []config.Problem{{Connection: "snoozes", Message: message}}
	}
	return snoozes, nil
}

func (a app) interactive(ctx context.Context, cfg config.Config, problems []config.Problem) int {
	connections, unopened := a.open(cfg.Connections)
	snoozes, unread := openSnoozes(time.Now())
	tabs := board.Board{Connections: connections, Tabs: cfg.Tabs, Now: time.Now}
	titles := make([]string, len(cfg.Tabs))
	for i, tab := range cfg.Tabs {
		titles[i] = tab.Title
	}
	model := tui.New(ctx, tui.Options{
		Load:    tabs.Load,
		LoadTab: tabs.LoadTab,
		Open:    tui.OpenURL,

		Threads:         tabs.Threads,
		Diff:            tabs.Diff,
		EnableAutoMerge: tabs.EnableAutoMerge,

		Keys:       cfg.Keys,
		RunCommand: tui.RunInShell,

		Snoozes: snoozes,

		Alerts:          cfg.Alerts,
		Notify:          alert.Send,
		RunAlertCommand: tui.RunAlertCommand,

		Now:      time.Now,
		Refresh:  cfg.Refresh,
		Titles:   titles,
		Problems: slices.Concat(problems, unopened, unread),
	})
	if err := a.view(ctx, model); err != nil {
		write(a.stderr, fmt.Sprintf("sitrep: the view stopped: %v\n", err))
		return exitFailed
	}
	return exitOK
}

func (a app) plain(ctx context.Context, cfg config.Config, problems []config.Problem) int {
	connections, unopened := a.open(cfg.Connections)
	result := connector.FetchAll(ctx, connections)
	now := time.Now()
	snoozes, unread := openSnoozes(now)

	for _, problem := range slices.Concat(problems, unopened, unread, result.Problems) {
		write(a.stderr, problem.String()+"\n")
	}
	awake, snoozed := snoozes.Split(attention.Rows(result.Reviews, result.Tickets), now)
	if err := plain.Write(a.stdout, awake, a.paint); err != nil {
		write(a.stderr, fmt.Sprintf("sitrep: %v\n", err))
		return exitFailed
	}
	switch len(snoozed) {
	case 0:
	case 1:
		write(a.stderr, "1 row is snoozed\n")
	default:
		write(a.stderr, fmt.Sprintf("%d rows are snoozed\n", len(snoozed)))
	}
	if result.Healthy == 0 {
		return exitFailed
	}
	return exitOK
}

// A failed write to the terminal has nowhere to be reported.
func write(w io.Writer, text string) {
	_, _ = io.WriteString(w, text)
}
