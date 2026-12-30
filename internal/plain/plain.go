// Package plain prints rows as aligned text, one row per line.
package plain

import (
	"io"
	"strings"
	"unicode/utf8"

	"github.com/jigsmiths/sitrep/internal/attention"
)

type Paint int

const (
	Mono Paint = iota
	Color
)

const (
	stateWidth = 7
	gap        = "  "

	reset   = "\x1b[0m"
	boldRed = "\x1b[1;31m"
	yellow  = "\x1b[33m"
	green   = "\x1b[32m"
	magenta = "\x1b[35m"
	cyan    = "\x1b[36m"
	faint   = "\x1b[2m"
)

var colors = map[attention.State]string{
	attention.Reply:   boldRed,
	attention.Fix:     yellow,
	attention.Merge:   green,
	attention.Test:    magenta,
	attention.Review:  cyan,
	attention.Waiting: faint,
	attention.Draft:   faint,
}

// These escapes match the inbox script that sitrep replaces and keep each row on one line.
var oneLine = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)

func Write(w io.Writer, rows []attention.Row, paint Paint) error {
	keyWidth, reasonWidth := 0, 0
	reasons := make([]string, len(rows))
	for i, row := range rows {
		reasons[i] = strings.Join(row.Reasons, ", ")
		keyWidth = max(keyWidth, utf8.RuneCountInString(row.Key))
		reasonWidth = max(reasonWidth, utf8.RuneCountInString(reasons[i]))
	}

	var out strings.Builder
	for i, row := range rows {
		state := pad(row.State.String(), stateWidth)
		if paint == Color {
			state = colors[row.State] + state + reset
		}
		line := state + gap + pad(row.Key, keyWidth) + gap + pad(reasons[i], reasonWidth) + gap + row.Title
		out.WriteString(oneLine.Replace(line))
		out.WriteByte('\n')
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-utf8.RuneCountInString(s)))
}
