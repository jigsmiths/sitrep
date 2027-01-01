package config

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func tabTitles(tabs []Tab) []string {
	var titles []string
	for _, tab := range tabs {
		titles = append(titles, tab.Title)
	}
	return titles
}

func TestLoadReadsRefreshAndTabs(t *testing.T) {
	path := writeConfig(t, `
refresh: 45s
connections:
  - name: code
    type: github
tabs:
  - title: Attention
    type: attention
  - title: Approved
    type: reviews
    connection: code
    filters: is:open author:@me review:approved
  - title: Mine
    type: mine
  - title: Work
    type: tickets
  - title: Later
    type: snoozed
`)
	cfg, problems, err := Load(path)
	if err != nil || len(problems) != 0 {
		t.Fatalf("loading the config: %v, %v", err, problems)
	}
	if cfg.Refresh != 45*time.Second {
		t.Errorf("refresh: got %v, want 45s", cfg.Refresh)
	}
	want := []Tab{
		{Title: "Attention", Kind: TabAttention},
		{Title: "Approved", Kind: TabReviews, Connection: "code", Filters: "is:open author:@me review:approved"},
		{Title: "Mine", Kind: TabMine},
		{Title: "Work", Kind: TabTickets},
		{Title: "Later", Kind: TabSnoozed},
	}
	if !slices.Equal(cfg.Tabs, want) {
		t.Errorf("tabs: got %+v, want %+v", cfg.Tabs, want)
	}
}

func TestLoadDefaultsRefreshAndTabs(t *testing.T) {
	path := writeConfig(t, "connections:\n  - name: code\n    type: github\n")
	cfg, problems, err := Load(path)
	if err != nil || len(problems) != 0 {
		t.Fatalf("loading the config: %v, %v", err, problems)
	}
	if cfg.Refresh != 5*time.Minute {
		t.Errorf("refresh: got %v, want 5 minutes", cfg.Refresh)
	}
	if got, want := tabTitles(cfg.Tabs), []string{"Attention", "Mine", "Tickets"}; !slices.Equal(got, want) {
		t.Errorf("tabs: got %q, want %q", got, want)
	}

	byDefault := Default()
	if byDefault.Refresh != DefaultRefresh || !slices.Equal(byDefault.Tabs, cfg.Tabs) {
		t.Errorf("Default: got refresh %v and tabs %+v, want the same defaults", byDefault.Refresh, byDefault.Tabs)
	}
}

func TestLoadFallsBackOnABadRefresh(t *testing.T) {
	for _, bad := range []string{"soon", "-5s", "[1, 2]"} {
		path := writeConfig(t, "refresh: "+bad+"\nconnections:\n  - name: code\n    type: github\n")
		cfg, problems, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Refresh != DefaultRefresh {
			t.Errorf("refresh %s: got %v, want %v", bad, cfg.Refresh, DefaultRefresh)
		}
		if len(problems) != 1 || problems[0].Connection != "refresh" || !strings.Contains(problems[0].Message, "every 5m:") {
			t.Errorf("refresh %s: got problems %+v, want one that names refresh and the default", bad, problems)
		}
		if len(cfg.Connections) != 1 {
			t.Errorf("refresh %s: got %d connections, want 1", bad, len(cfg.Connections))
		}
	}
}

func TestLoadKeepsABadTabAsInvalid(t *testing.T) {
	path := writeConfig(t, `
connections:
  - name: code
    type: github
tabs:
  - title: Attention
    type: attention
  - title: Board
    type: kanban
  - title: Unfiltered
    type: reviews
    connection: code
  - title: Nowhere
    type: reviews
    filters: is:open
  - type: attention
  - mine
`)
	cfg, problems, err := Load(path)
	if err != nil || len(problems) != 0 {
		t.Fatalf("loading the config: %v, %v", err, problems)
	}
	if got, want := tabTitles(cfg.Tabs), []string{"Attention", "Board", "Unfiltered", "Nowhere", "tab 5", "tab 6"}; !slices.Equal(got, want) {
		t.Fatalf("tabs: got %q, want %q", got, want)
	}
	if cfg.Tabs[0].Kind != TabAttention || cfg.Tabs[4].Kind != TabAttention {
		t.Errorf("the attention tabs: got kinds %v and %v", cfg.Tabs[0].Kind, cfg.Tabs[4].Kind)
	}
	for i, want := range map[int]string{1: `"kanban"`, 2: "filters", 3: "connection", 5: "title"} {
		tab := cfg.Tabs[i]
		if tab.Kind != TabInvalid || !strings.Contains(tab.Problem, want) {
			t.Errorf("tab %d: got kind %v and problem %q, want it invalid with %q", i+1, tab.Kind, tab.Problem, want)
		}
	}
}
