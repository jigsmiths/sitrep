// Package alert decides which changes of the attention list get a desktop alert, and builds the alert.
package alert

import (
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/jigsmiths/sitrep/internal/attention"
	"github.com/jigsmiths/sitrep/internal/config"
)

const maxRowNoticesForARule = 3

type Alert struct {
	Row      attention.Row
	NewNeeds []attention.Need
}

type NoticeKind int

const (
	AboutOneRow NoticeKind = iota
	SummaryOfRows
)

type Notice struct {
	Kind     NoticeKind
	Title    string
	Body     string
	Rows     []attention.Row
	NewNeeds []attention.Need // of the row, for AboutOneRow
}

type NeedsByRowID map[string][]attention.Need

func Seen(rows []attention.Row) NeedsByRowID {
	seen := NeedsByRowID{}
	for _, row := range rows {
		seen[row.ID()] = row.Needs
	}
	return seen
}

func Choose(rule config.Alert, before NeedsByRowID, rows []attention.Row) []Alert {
	var alerts []Alert
	for _, row := range rows {
		var fresh []attention.Need
		for _, need := range row.Needs {
			covered := need.Connection == rule.Connection && slices.Contains(rule.States, need.State)
			if covered && !slices.Contains(before[row.ID()], need) {
				fresh = append(fresh, need)
			}
		}
		if len(fresh) > 0 {
			alerts = append(alerts, Alert{Row: row, NewNeeds: fresh})
		}
	}
	return alerts
}

func Notices(alerts []Alert) []Notice {
	if len(alerts) > maxRowNoticesForARule {
		return []Notice{summary(alerts)}
	}
	var notices []Notice
	for _, a := range alerts {
		var reasons []string
		for _, need := range a.NewNeeds {
			reasons = append(reasons, need.Reason)
		}
		notices = append(notices, Notice{
			Kind:     AboutOneRow,
			Title:    a.NewNeeds[0].State.String() + " " + a.Row.Key,
			Body:     strings.Join(reasons, ", ") + "\n" + a.Row.Title,
			Rows:     []attention.Row{a.Row},
			NewNeeds: a.NewNeeds,
		})
	}
	return notices
}

func summary(alerts []Alert) Notice {
	notice := Notice{Kind: SummaryOfRows, Title: fmt.Sprintf("%d rows need attention", len(alerts))}
	var keys []string
	for _, a := range alerts {
		keys = append(keys, a.Row.Key)
		notice.Rows = append(notice.Rows, a.Row)
	}
	notice.Body = strings.Join(keys, ", ")
	return notice
}

const lineBreakInTerminal = " · "

func TerminalSequence(notice Notice) string {
	body := strings.ReplaceAll(notice.Body, "\n", lineBreakInTerminal)
	return ansi.Notify(safeInsideASequence(notice.Title) + ": " + safeInsideASequence(body))
}

// A control character from a service could end the sequence and start another, and ";" separates its fields.
func safeInsideASequence(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		case r == ';':
			return ','
		}
		return r
	}, strings.ToValidUTF8(text, ""))
}

func Send(notice Notice) error {
	argv, err := SystemNotifierCommand(runtime.GOOS, notice)
	if err != nil {
		return err
	}
	if output, err := exec.Command(argv[0], argv[1:]...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", argv[0], err, strings.TrimSpace(string(output)))
	}
	return nil
}

// The script takes the text as arguments, so text from a service never runs as AppleScript.
const appleScript = `on run argv
display notification (item 2 of argv) with title "sitrep" subtitle (item 1 of argv)
end run`

func SystemNotifierCommand(goos string, notice Notice) ([]string, error) {
	switch goos {
	case "darwin":
		return []string{"osascript", "-e", appleScript, notice.Title, notice.Body}, nil
	case "linux":
		return []string{"notify-send", "--app-name=sitrep", "--", notice.Title, notice.Body}, nil
	}
	return nil, fmt.Errorf("sitrep has no alert for %s: give the alert a command in the config", goos)
}
