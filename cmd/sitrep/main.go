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

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/connector"
	"github.com/jigsmiths/sitrep/internal/plain"
)

var version = "dev"

const usage = `sitrep lists what needs your attention across code reviews and tickets.

Usage:
  sitrep --plain [--config PATH]   fetch once, print the list and exit
  sitrep --version                 print the version

Options:
  --config PATH   read this file instead of $XDG_CONFIG_HOME/sitrep/config.yml

The interactive view does not exist yet, so sitrep needs --plain.
`

const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 2
)

type app struct {
	stdout io.Writer
	stderr io.Writer
	paint  plain.Paint
	open   func([]config.Connection) ([]connector.Connection, []config.Problem)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	a := app{stdout: os.Stdout, stderr: os.Stderr, paint: paintFor(os.Stdout), open: connector.OpenAll}
	code := a.run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func paintFor(out *os.File) plain.Paint {
	if info, err := out.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		return plain.Color
	}
	return plain.Mono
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
	case !*plainList:
		write(a.stderr, usage)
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
	return a.plain(ctx, cfg, problems)
}

func (a app) plain(ctx context.Context, cfg config.Config, problems []config.Problem) int {
	connections, unopened := a.open(cfg.Connections)
	result := connector.FetchAll(ctx, connections)

	for _, problem := range slices.Concat(problems, unopened, result.Problems) {
		write(a.stderr, problem.String()+"\n")
	}
	if err := plain.Write(a.stdout, attention.Rows(result.Reviews, result.Tickets), a.paint); err != nil {
		write(a.stderr, fmt.Sprintf("sitrep: %v\n", err))
		return exitFailed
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
