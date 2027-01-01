package config

import (
	"maps"
	"strings"
	"testing"
)

func TestLoadReadsKeys(t *testing.T) {
	path := writeConfig(t, `
keys:
  - key: o
    action: open_review
  - key: w
    name: worktree
    command: wt switch "$SITREP_BRANCH"
  - key: ctrl+e
    command: echo hello
`)
	cfg, problems, err := Load(path)
	if err != nil || len(problems) != 0 {
		t.Fatalf("loading the config: %v, %v", err, problems)
	}
	if want := map[string]Action{"o": ActionOpenReview}; !maps.Equal(cfg.Keys.Actions, want) {
		t.Errorf("actions: got %+v, want %+v", cfg.Keys.Actions, want)
	}
	want := map[string]Command{
		"w":      {Name: "worktree", Text: `wt switch "$SITREP_BRANCH"`},
		"ctrl+e": {Name: "echo hello", Text: "echo hello"},
	}
	if !maps.Equal(cfg.Keys.Commands, want) {
		t.Errorf("commands:\n got %+v\nwant %+v", cfg.Keys.Commands, want)
	}
}

func TestLoadSkipsAWrongKeyAndKeepsTheOthers(t *testing.T) {
	path := writeConfig(t, `
keys:
  - key: o
    action: open_review
  - key: x
    action: explode
  - key: b
    action: diff
    command: echo both
  - key: n
  - action: diff
  - key: o
    action: threads
  - key: q
    command: echo quit
  - key: esc
    action: diff
  - just text
  - key: o
    command: echo taken
  - key: z
    action: diff
  - key: "?"
    action: diff
`)
	cfg, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	if want := map[string]Action{"o": ActionOpenReview, "z": ActionDiff}; !maps.Equal(cfg.Keys.Actions, want) {
		t.Errorf("actions: got %+v, want %+v", cfg.Keys.Actions, want)
	}
	if len(cfg.Keys.Commands) != 0 {
		t.Errorf("commands: got %+v, want none", cfg.Keys.Commands)
	}
	wantProblems := []string{
		`!  key 2: unknown action "explode": use one of `,
		"!  key 3: the entry has both an action and a command: keep one of them",
		"!  key 4: the entry has no action and no command: add one of them",
		"!  key 5: the entry has no key: add key: to it",
		`!  key 6: the key "o" is already taken by key 1, so this entry is skipped: give it its own key`,
		`!  key 7: the key "q" cannot change: use another key`,
		`!  key 8: the key "esc" cannot change: use another key`,
		"!  key 9: the entry is not a key: give it a key and an action or a command",
		`!  key 10: the key "o" is already taken by key 1, so this entry is skipped: give it its own key`,
		`!  key 12: the key "?" cannot change: use another key`,
	}
	if len(problems) != len(wantProblems) {
		t.Fatalf("got %d problems, want %d: %v", len(problems), len(wantProblems), problems)
	}
	for i, want := range wantProblems {
		if got := problems[i].String(); !strings.HasPrefix(got, want) {
			t.Errorf("problem %d:\n got %s\nwant %s", i+1, got, want)
		}
	}
	if got := problems[0].String(); !strings.Contains(got, "auto_merge, bottom, diff") {
		t.Errorf("the unknown action problem does not list the actions: %s", got)
	}
}

func TestLoadSaysWhenKeysIsNotAList(t *testing.T) {
	path := writeConfig(t, "keys:\n  open: enter\ntabs:\n  - title: Mine\n    type: mine\n")

	cfg, problems, err := Load(path)

	if err != nil || len(cfg.Keys.Actions) != 0 || len(cfg.Keys.Commands) != 0 || len(cfg.Tabs) != 1 {
		t.Fatalf("got the keys %+v, the tabs %+v and the error %v, want no keys, one tab and no error", cfg.Keys, cfg.Tabs, err)
	}
	want := "!  keys: the section is not a list, so no key changes: start each entry with - key:"
	if len(problems) != 1 || problems[0].String() != want {
		t.Errorf("problems: got %v, want %s", problems, want)
	}
}

func TestDefaultHasNoKeys(t *testing.T) {
	if keys := Default().Keys; len(keys.Actions) != 0 || len(keys.Commands) != 0 {
		t.Errorf("got %+v, want no keys", keys)
	}
}
