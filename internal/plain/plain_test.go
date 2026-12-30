package plain

import (
	"strings"
	"testing"

	"github.com/jigsmiths/sitrep/internal/attention"
)

func render(t *testing.T, rows []attention.Row, paint Paint) string {
	t.Helper()
	var out strings.Builder
	if err := Write(&out, rows, paint); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestWriteAlignsColumns(t *testing.T) {
	rows := []attention.Row{
		{State: attention.Reply, Key: "T-1", Reasons: []string{"comment from bob", "app#1 draft"}, Title: "ticket T-1"},
		{State: attention.Waiting, Key: "app#12", Reasons: []string{"waiting on review"}, Title: "pr 12"},
	}
	want := "REPLY  " + "  " + "T-1   " + "  " + "comment from bob, app#1 draft" + "  " + "ticket T-1\n" +
		"WAITING" + "  " + "app#12" + "  " + "waiting on review" + strings.Repeat(" ", 12) + "  " + "pr 12\n"

	if got := render(t, rows, Mono); got != want {
		t.Errorf("output:\n got %q\nwant %q", got, want)
	}
}

func TestWritePadsByCharacterNotByByte(t *testing.T) {
	rows := []attention.Row{
		{State: attention.Reply, Key: "T-1", Reasons: []string{"comment from Zoë"}, Title: "one"},
		{State: attention.Fix, Key: "T-2", Reasons: []string{"changes requested"}, Title: "two"},
	}
	want := "REPLY    T-1  comment from Zoë   one\n" +
		"FIX      T-2  changes requested  two\n"

	if got := render(t, rows, Mono); got != want {
		t.Errorf("output:\n got %q\nwant %q", got, want)
	}
}

func TestWriteColorsTheStateColumn(t *testing.T) {
	codes := []struct {
		state attention.State
		want  string
	}{
		{attention.Reply, "\x1b[1;31mREPLY  \x1b[0m"},
		{attention.Fix, "\x1b[33mFIX    \x1b[0m"},
		{attention.Merge, "\x1b[32mMERGE  \x1b[0m"},
		{attention.Test, "\x1b[35mTEST   \x1b[0m"},
		{attention.Review, "\x1b[36mREVIEW \x1b[0m"},
		{attention.Waiting, "\x1b[2mWAITING\x1b[0m"},
		{attention.Draft, "\x1b[2mDRAFT  \x1b[0m"},
	}
	for _, c := range codes {
		row := attention.Row{State: c.state, Key: "k", Reasons: []string{"r"}, Title: "t"}
		want := c.want + "  k  r  t\n"
		if got := render(t, []attention.Row{row}, Color); got != want {
			t.Errorf("%v:\n got %q\nwant %q", c.state, got, want)
		}
	}
}

func TestWriteKeepsEachRowOnOneLine(t *testing.T) {
	row := attention.Row{State: attention.Fix, Key: "k", Reasons: []string{"r"}, Title: "a\\b\tc\nd\re"}
	want := `FIX      k  r  a\\b\tc\nd\re` + "\n"

	if got := render(t, []attention.Row{row}, Mono); got != want {
		t.Errorf("output:\n got %q\nwant %q", got, want)
	}
}

func TestWriteNothingForNoRows(t *testing.T) {
	if got := render(t, nil, Mono); got != "" {
		t.Errorf("output: got %q, want nothing", got)
	}
}
