package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jigsmiths/sitrep/internal/source"
)

func twoDiscussions() []source.Discussion {
	return []source.Discussion{
		{Location: "b.go", Comments: []source.Comment{
			{Author: "alice", Body: "rename this"},
			{Author: "me", Body: "done", Mine: true, URL: "https://code.example.test/acme/app/1#r5"},
		}},
		{Location: "a.go:12", Comments: []source.Comment{
			{Author: "me", Body: "why?", Mine: true},
			{Author: "alice", Body: "because\nof the\tparser", URL: "https://code.example.test/acme/app/1#r2"},
		}},
	}
}

func TestShowsTheThreadsOfARow(t *testing.T) {
	h := start(t, 100, 30, twoTabs())
	h.discussions = twoDiscussions()

	h.press("t")

	if !slices.Equal(h.asked, []string{"threads app#1"}) {
		t.Fatalf("asked %q, want the threads of app#1", h.asked)
	}
	screen := h.screen()
	for _, want := range []string{
		"app#1 · 2 unresolved threads, 1 needs your reply",
		"NEEDS YOUR REPLY  a.go:12",
		"https://code.example.test/acme/app/1#r2",
		"alice: because of the parser",
		"you spoke last  b.go",
		"esc back",
	} {
		if !strings.Contains(screen, want) {
			t.Errorf("the reader lacks %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "fix the login page") {
		t.Errorf("the table shows behind the reader:\n%s", screen)
	}
	if strings.Index(screen, "a.go:12") > strings.Index(screen, "b.go") {
		t.Errorf("the thread that needs a reply is not first:\n%s", screen)
	}

	h.press("esc")
	if screen := h.screen(); !strings.Contains(screen, "fix the login page") || strings.Contains(screen, "NEEDS YOUR REPLY") {
		t.Errorf("esc did not go back to the table:\n%s", screen)
	}
	if h.quit {
		t.Error("esc in the reader quit the view")
	}
}

func TestThreadsThatCannotShow(t *testing.T) {
	h := start(t, 100, 30, twoTabs())

	h.press("t")
	if screen := h.screen(); !strings.Contains(screen, "app#1 has no unresolved threads") || !strings.Contains(screen, "fix the login page") {
		t.Errorf("a review without threads does not say so on the table:\n%s", screen)
	}

	h.actionErr = errors.New("this connection cannot show review threads")
	h.press("t")
	if screen := h.screen(); !strings.Contains(screen, "Cannot show the threads of app#1: this connection cannot show review threads") {
		t.Errorf("a failure does not show:\n%s", screen)
	}

	h.asked = nil
	h.press("j", "t", "d", "M")
	if len(h.asked) != 0 {
		t.Errorf("a row without a review asked %q", h.asked)
	}
	if screen := h.screen(); !strings.Contains(screen, "This row has no review") {
		t.Errorf("a row without a review does not say so:\n%s", screen)
	}
}

func TestShowsTheDiffOfARowAndScrolls(t *testing.T) {
	h := start(t, 100, 12, twoTabs())
	var diff strings.Builder
	diff.WriteString("diff --git a/a.go b/a.go\n@@ -1,3 +1,3 @@\n-old\x1b[2J line\n+new\tline\n")
	for i := range 40 {
		fmt.Fprintf(&diff, " context %02d\n", i)
	}
	h.diff = diff.String()

	h.press("d")

	if !slices.Equal(h.asked, []string{"diff app#1"}) {
		t.Fatalf("asked %q, want the diff of app#1", h.asked)
	}
	raw := h.model.View().Content
	if strings.Contains(raw, "\x1b[2J") {
		t.Error("an escape sequence from the diff reached the terminal")
	}
	screen := h.screen()
	for _, want := range []string{"app#1 · diff", "diff --git a/a.go b/a.go", "-old", "+new    line", "context 03", "1-9 of 44"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the reader lacks %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "context 20") {
		t.Errorf("the reader shows more than fits:\n%s", screen)
	}
	if lines := strings.Split(screen, "\n"); len(lines) != 12 {
		t.Errorf("the reader has %d lines, want the terminal's 12", len(lines))
	}

	h.press("j", "j")
	if screen := h.screen(); strings.Contains(screen, "diff --git") || !strings.Contains(screen, "3-11 of 44") {
		t.Errorf("j did not scroll by a line:\n%s", screen)
	}
	h.press("G")
	if screen := h.screen(); !strings.Contains(screen, "context 39") || !strings.Contains(screen, "36-44 of 44") {
		t.Errorf("G did not go to the end:\n%s", screen)
	}
	h.press("j", "space")
	if screen := h.screen(); !strings.Contains(screen, "36-44 of 44") {
		t.Errorf("the reader scrolled past the end:\n%s", screen)
	}
	h.press("g", "k")
	if screen := h.screen(); !strings.Contains(screen, "1-9 of 44") {
		t.Errorf("g and k did not stop at the start:\n%s", screen)
	}
	h.press("space")
	if screen := h.screen(); !strings.Contains(screen, "10-18 of 44") {
		t.Errorf("space did not scroll by a page:\n%s", screen)
	}

	h.press("q")
	if h.quit || !strings.Contains(h.screen(), "fix the login page") {
		t.Errorf("q in the reader did not go back to the table:\n%s", h.screen())
	}
}

func TestADiffThatCannotShow(t *testing.T) {
	h := start(t, 100, 30, twoTabs())

	h.press("d")
	if screen := h.screen(); !strings.Contains(screen, "app#1 has an empty diff") {
		t.Errorf("an empty diff does not say so:\n%s", screen)
	}

	h.actionErr = errors.New("gh pr diff failed (not found)")
	h.press("d")
	if screen := h.screen(); !strings.Contains(screen, "Cannot show the diff of app#1: gh pr diff failed (not found)") {
		t.Errorf("a failure does not show:\n%s", screen)
	}
}

func TestTheReaderWrapsLongLinesAndFollowsTheWidth(t *testing.T) {
	h := start(t, 40, 20, twoTabs())
	h.discussions = []source.Discussion{{Location: "a.go:1", Comments: []source.Comment{
		{Author: "alice", Body: strings.Repeat("word ", 30)},
	}}}

	h.press("t")

	for line := range strings.SplitSeq(h.screen(), "\n") {
		if len([]rune(line)) > 40 {
			t.Errorf("a line is wider than the terminal: %q", line)
		}
	}
	if got := strings.Count(h.screen(), "word"); got != 30 {
		t.Errorf("the wrapped comment shows %d of its 30 words:\n%s", got, h.screen())
	}
}

func TestAutoMergeNeedsAYes(t *testing.T) {
	h := start(t, 120, 30, twoTabs())

	h.press("M")
	if screen := h.screen(); !strings.Contains(screen, "Enable auto-merge for app#1? y enables it, any other key cancels") {
		t.Errorf("M does not ask:\n%s", screen)
	}
	if len(h.asked) != 0 {
		t.Fatalf("M alone asked %q", h.asked)
	}

	h.press("j")
	if len(h.asked) != 0 || h.selectedKey() != "app#1" {
		t.Errorf("another key did not just cancel: asked %q, cursor on %s", h.asked, h.selectedKey())
	}
	if screen := h.screen(); !strings.Contains(screen, "Auto-merge is not enabled for app#1") || strings.Contains(screen, "y enables it") {
		t.Errorf("the cancel does not show:\n%s", screen)
	}
	h.press("y")
	if len(h.asked) != 0 {
		t.Errorf("y without a question asked %q", h.asked)
	}

	loads := len(h.loads)
	h.press("M", "y")
	if !slices.Equal(h.asked, []string{"merge app#1"}) {
		t.Errorf("asked %q, want the auto-merge of app#1", h.asked)
	}
	if screen := h.screen(); !strings.Contains(screen, "Auto-merge is enabled for app#1") {
		t.Errorf("the result does not show:\n%s", screen)
	}
	if len(h.loads) != loads+1 {
		t.Errorf("the view refreshed %d times after the merge, want once", len(h.loads)-loads)
	}
}

func TestAutoMergeThatCannotStart(t *testing.T) {
	h := start(t, 120, 30, twoTabs())
	h.actionErr = errors.New("gh pr merge failed (auto-merge is not allowed)")

	loads := len(h.loads)
	h.press("M", "y")
	if screen := h.screen(); !strings.Contains(screen, "Cannot enable auto-merge for app#1: gh pr merge failed (auto-merge is not allowed)") {
		t.Errorf("a failure does not show:\n%s", screen)
	}
	if len(h.loads) != loads {
		t.Error("the view refreshed after a failed auto-merge")
	}

	h.actionErr = nil
	h.asked = nil
	h.press("tab", "M")
	if screen := h.screen(); !strings.Contains(screen, "app#9 is merged") || len(h.asked) != 0 {
		t.Errorf("M on a merged review: asked %q, screen:\n%s", h.asked, screen)
	}

	h.press("shift+tab", "M", "ctrl+c")
	if !h.quit {
		t.Error("ctrl+c did not quit while the question was open")
	}
}
