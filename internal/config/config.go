// Package config reads the list of connections from the user's config file.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const DefaultTimeout = 10 * time.Second

// Any other key of an entry is a setting of its type.
var commonKeys = []string{"name", "type", "timeout"}

type Config struct {
	Connections []Connection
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
	return Config{Connections: []Connection{{Name: "github", Type: "github", Timeout: DefaultTimeout}}}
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
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		return Config{}, nil, fmt.Errorf("cannot parse %s: %s", path, oneLine(err))
	}

	var cfg Config
	var problems []Problem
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
	return cfg, problems, nil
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
