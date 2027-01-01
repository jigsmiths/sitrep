// Package config reads the user's config file.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	DefaultTimeout = 10 * time.Second
	DefaultRefresh = 5 * time.Minute
	// A shorter refresh can use up a service's hourly request limit.
	MinRefresh = 10 * time.Second
)

// Any other key of an entry is a setting of its type.
var commonKeys = []string{"name", "type", "timeout"}

type Config struct {
	Connections []Connection
	Refresh     time.Duration
	Tabs        []Tab
	Keys        Keys
	Alerts      []Alert
}

type TabKind int

const (
	TabInvalid TabKind = iota // Problem says why
	TabAttention
	TabMine    // the user's own open reviews, from every connection
	TabReviews // one connection's answer to Filters
	TabTickets
	TabSnoozed
)

var tabKinds = map[string]TabKind{
	"attention": TabAttention, "mine": TabMine, "reviews": TabReviews, "tickets": TabTickets, "snoozed": TabSnoozed,
}

type Tab struct {
	Title      string
	Kind       TabKind
	Connection string
	Filters    string // in the connection's own search syntax
	Problem    string
}

func defaultTabs() []Tab {
	return []Tab{{Title: "Attention", Kind: TabAttention}, {Title: "Mine", Kind: TabMine}, {Title: "Tickets", Kind: TabTickets}}
}

type Connection struct {
	Name    string
	Type    string
	Timeout time.Duration

	entry    yaml.Node
	settings []string
}

type Problem struct {
	Connection string
	Message    string
}

func (p Problem) String() string {
	return "!  " + p.Connection + ": " + p.Message
}

func Default() Config {
	return Config{
		Connections: []Connection{{Name: "github", Type: "github", Timeout: DefaultTimeout}},
		Refresh:     DefaultRefresh,
		Tabs:        defaultTabs(),
	}
}

func DefaultPath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "sitrep", "config.yml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "sitrep", "config.yml"), nil
}

// Load fails only when the file is missing or is not YAML. A wrong entry becomes a Problem.
func Load(path string) (Config, []Problem, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, nil, fmt.Errorf("cannot read the config file: %w", err)
	}
	// Keys that this struct does not name are ignored, so a config written for a later version still loads.
	var file struct {
		Connections []yaml.Node `yaml:"connections"`
		Refresh     yaml.Node   `yaml:"refresh"`
		Tabs        []yaml.Node `yaml:"tabs"`
		Keys        yaml.Node   `yaml:"keys"`
		Alerts      yaml.Node   `yaml:"alerts"`
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		return Config{}, nil, fmt.Errorf("cannot parse %s: %s", path, oneLine(err))
	}

	cfg := Config{Refresh: DefaultRefresh, Tabs: defaultTabs()}
	var problems []Problem
	if !file.Refresh.IsZero() {
		refresh, err := time.ParseDuration(file.Refresh.Value)
		if err != nil || refresh < MinRefresh {
			// A whole minute prints as 5m0s.
			usual := strings.TrimSuffix(DefaultRefresh.String(), "0s")
			message := fmt.Sprintf("%q is not a duration of %s or more, so sitrep refreshes every %s: write it like 2m",
				file.Refresh.Value, MinRefresh, usual)
			problems = append(problems, Problem{"refresh", message})
		} else {
			cfg.Refresh = refresh
		}
	}
	if len(file.Tabs) > 0 {
		cfg.Tabs = nil
	}
	for i, node := range file.Tabs {
		cfg.Tabs = append(cfg.Tabs, readTab(node, fmt.Sprintf("tab %d", i+1)))
	}
	keys, wrongKeys := readKeys(file.Keys)
	cfg.Keys = keys
	problems = append(problems, wrongKeys...)

	used := map[string]bool{}
	for i, node := range file.Connections {
		position := fmt.Sprintf("connection %d", i+1)
		var keys map[string]yaml.Node
		if err := node.Decode(&keys); err != nil {
			problems = append(problems, Problem{position, "the entry is not a connection: give it a name and a type"})
			continue
		}
		var name string
		if value, given := keys["name"]; given {
			// A name that is not text counts as no name.
			_ = value.Decode(&name)
		}
		if name == "" {
			problems = append(problems, Problem{position, "the entry has no name: add name: to it"})
			continue
		}

		connection, err := readConnection(name, keys, node)
		switch {
		case err != nil:
			problems = append(problems, Problem{name, err.Error()})
		case used[name]:
			message := position + " has the same name as an earlier connection, so it is skipped: give it its own name"
			problems = append(problems, Problem{name, message})
		default:
			used[name] = true
			cfg.Connections = append(cfg.Connections, connection)
		}
	}

	var connectionNames []string
	for _, connection := range cfg.Connections {
		connectionNames = append(connectionNames, connection.Name)
	}
	alerts, wrongAlerts := readAlerts(file.Alerts, connectionNames)
	cfg.Alerts = alerts
	problems = append(problems, wrongAlerts...)
	return cfg, problems, nil
}

// A wrong tab stays in its place with a Problem, so the other tabs keep their order.
func readTab(node yaml.Node, position string) Tab {
	var entry struct {
		Title      string `yaml:"title"`
		Type       string `yaml:"type"`
		Connection string `yaml:"connection"`
		Filters    string `yaml:"filters"`
	}
	if err := node.Decode(&entry); err != nil {
		return Tab{Title: position, Problem: "the entry is not a tab: give it a title and a type"}
	}
	tab := Tab{
		Title:      cmp.Or(entry.Title, position),
		Kind:       tabKinds[entry.Type],
		Connection: entry.Connection,
		Filters:    strings.TrimSpace(entry.Filters),
	}
	switch {
	case tab.Kind == TabInvalid:
		types := strings.Join(slices.Sorted(maps.Keys(tabKinds)), ", ")
		tab.Problem = fmt.Sprintf("unknown type %q: use one of %s", entry.Type, types)
	case tab.Kind != TabReviews:
	case tab.Connection == "":
		tab.Problem = "a reviews tab needs a connection: add connection: with the name of one"
	case tab.Filters == "":
		tab.Problem = "a reviews tab needs filters: add filters: with a search such as is:open author:@me"
	}
	if tab.Problem != "" {
		tab.Kind = TabInvalid
	}
	return tab
}

func readConnection(name string, keys map[string]yaml.Node, entry yaml.Node) (Connection, error) {
	connection := Connection{Name: name, Timeout: DefaultTimeout, entry: entry}
	if value, given := keys["type"]; given {
		if err := value.Decode(&connection.Type); err != nil {
			return Connection{}, errors.New("the type cannot be read: write one word, such as type: github")
		}
	}
	if value, given := keys["timeout"]; given {
		timeout, err := time.ParseDuration(value.Value)
		if err != nil || timeout <= 0 {
			return Connection{}, fmt.Errorf("timeout %q is not a duration above zero: write it like 10s", value.Value)
		}
		connection.Timeout = timeout
	}
	for key := range keys {
		if !slices.Contains(commonKeys, key) {
			connection.settings = append(connection.settings, key)
		}
	}
	slices.Sort(connection.settings)
	return connection, nil
}

// options is a pointer to a struct with yaml tags. A setting that it lacks is an error.
func (c Connection) Decode(options any) error {
	known := settingNames(options)
	for _, setting := range c.settings {
		if slices.Contains(known, setting) {
			continue
		}
		takes := "takes no settings of its own"
		if len(known) > 0 {
			takes = "takes " + strings.Join(known, ", ")
		}
		return fmt.Errorf("unknown setting %q: a %s connection %s", setting, c.Type, takes)
	}
	if c.entry.IsZero() {
		return nil
	}
	if err := c.entry.Decode(options); err != nil {
		return fmt.Errorf("the options cannot be read: %s", oneLine(err))
	}
	return nil
}

func settingNames(options any) []string {
	fields := reflect.TypeOf(options).Elem()
	var names []string
	for i := range fields.NumField() {
		name, _, _ := strings.Cut(fields.Field(i).Tag.Get("yaml"), ",")
		names = append(names, name)
	}
	return names
}

// The YAML library spreads some errors over several lines, and a problem report is one line.
func oneLine(err error) string {
	return strings.Join(strings.Fields(strings.TrimPrefix(err.Error(), "yaml: ")), " ")
}
