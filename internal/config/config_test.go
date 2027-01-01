package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, yaml string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func names(connections []Connection) []string {
	var names []string
	for _, c := range connections {
		names = append(names, c.Name)
	}
	return names
}

func TestLoad(t *testing.T) {
	path := writeConfig(t, `
refresh: 30s
tabs: [all, reviews]
theme:
  accent: blue
repo_paths:
  acme/app: ~/src/app
connections:
  - name: work-github
    type: github
  - name: work-linear
    type: linear
    env_file: ~/.config/linear/env
    test_statuses: [QA, Verify]
    timeout: 3s
`)
	cfg, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Errorf("problems: got %v, want none", problems)
	}
	if len(cfg.Connections) != 2 {
		t.Fatalf("got %d connections, want 2", len(cfg.Connections))
	}

	github, linear := cfg.Connections[0], cfg.Connections[1]
	if github.Name != "work-github" || github.Type != "github" || github.Timeout != DefaultTimeout {
		t.Errorf("first connection: got %q %q %v", github.Name, github.Type, github.Timeout)
	}
	if linear.Name != "work-linear" || linear.Type != "linear" || linear.Timeout != 3*time.Second {
		t.Errorf("second connection: got %q %q %v", linear.Name, linear.Type, linear.Timeout)
	}

	var options struct {
		EnvFile      string   `yaml:"env_file"`
		TestStatuses []string `yaml:"test_statuses"`
	}
	if err := linear.Decode(&options); err != nil {
		t.Fatal(err)
	}
	if options.EnvFile != "~/.config/linear/env" || !slices.Equal(options.TestStatuses, []string{"QA", "Verify"}) {
		t.Errorf("options: got %+v", options)
	}
}

func TestLoadSkipsABadEntry(t *testing.T) {
	path := writeConfig(t, `
connections:
  - name: one
    type: github
  - type: linear
  - name: slow
    type: github
    timeout: soon
  - name: negative
    type: github
    timeout: -5s
  - name: four
    type: linear
`)
	cfg, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(cfg.Connections), []string{"one", "four"}; !slices.Equal(got, want) {
		t.Errorf("connections: got %q, want %q", got, want)
	}
	if len(problems) != 3 {
		t.Fatalf("got %d problems, want 3: %v", len(problems), problems)
	}
	if p := problems[0]; p.Connection != "connection 2" || !strings.Contains(p.Message, "name") {
		t.Errorf("problem for the entry without a name: got %+v", p)
	}
	if p := problems[1]; p.Connection != "slow" || !strings.Contains(p.Message, `"soon"`) || !strings.Contains(p.Message, "10s") {
		t.Errorf("problem for the bad timeout: got %+v", p)
	}
	if p := problems[2]; p.Connection != "negative" || !strings.Contains(p.Message, "timeout") {
		t.Errorf("problem for the negative timeout: got %+v", p)
	}
}

func TestLoadUsesTheFirstOfTwoConnectionsWithTheSameName(t *testing.T) {
	path := writeConfig(t, `
connections:
  - name: work
    type: github
  - name: work
    type: linear
  - name: other
    type: linear
`)
	cfg, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(cfg.Connections), []string{"work", "other"}; !slices.Equal(got, want) {
		t.Fatalf("connections: got %q, want %q", got, want)
	}
	if cfg.Connections[0].Type != "github" {
		t.Errorf("the connection that is used: got type %q, want github", cfg.Connections[0].Type)
	}
	if len(problems) != 1 || problems[0].Connection != "work" || !strings.Contains(problems[0].Message, "same name") {
		t.Errorf("problems: got %+v, want one about the same name", problems)
	}
}

func TestLoadReportsTheLineOfBrokenYAML(t *testing.T) {
	path := writeConfig(t, "connections:\n  - name: one\n    type: [github\n")

	_, _, err := Load(path)
	if err == nil {
		t.Fatal("got no error")
	}
	if !strings.Contains(err.Error(), "line ") || !strings.Contains(err.Error(), path) {
		t.Errorf("error: got %q, want the path and a line number", err)
	}
}

func TestLoadRejectsConnectionsThatAreNotAList(t *testing.T) {
	path := writeConfig(t, "connections: github\n")

	_, _, err := Load(path)
	if err == nil {
		t.Fatal("got no error")
	}
	if !strings.Contains(err.Error(), "line 1") {
		t.Errorf("error: got %q, want a line number", err)
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, _, err := Load(filepath.Join(t.TempDir(), "none.yml"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error: got %v, want one that is fs.ErrNotExist", err)
	}
}

func TestLoadFileWithoutConnections(t *testing.T) {
	cfg, problems, err := Load(writeConfig(t, "refresh: 30s\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Connections) != 0 || len(problems) != 0 {
		t.Errorf("got %d connections and %d problems, want none", len(cfg.Connections), len(problems))
	}
}

func TestDefault(t *testing.T) {
	cfg := Default()
	if len(cfg.Connections) != 1 {
		t.Fatalf("got %d connections, want 1", len(cfg.Connections))
	}
	c := cfg.Connections[0]
	if c.Name != "github" || c.Type != "github" || c.Timeout != DefaultTimeout {
		t.Errorf("got %q %q %v", c.Name, c.Type, c.Timeout)
	}
	var options struct {
		EnvFile string `yaml:"env_file"`
	}
	if err := c.Decode(&options); err != nil {
		t.Errorf("decoding the options of the default connection: %v", err)
	}
}

func TestDefaultPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	t.Setenv("XDG_CONFIG_HOME", "")
	got, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".config", "sitrep", "config.yml"); got != want {
		t.Errorf("without XDG_CONFIG_HOME: got %q, want %q", got, want)
	}

	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	got, err = DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(xdg, "sitrep", "config.yml"); got != want {
		t.Errorf("with XDG_CONFIG_HOME: got %q, want %q", got, want)
	}
}

func TestLoadUsesALaterEntryWhenTheFirstWithItsNameIsBad(t *testing.T) {
	path := writeConfig(t, `
connections:
  - name: work
    type: github
    timeout: soon
  - name: work
    type: linear
`)
	cfg, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(cfg.Connections), []string{"work"}; !slices.Equal(got, want) {
		t.Fatalf("connections: got %q, want %q", got, want)
	}
	if cfg.Connections[0].Type != "linear" {
		t.Errorf("the connection that is used: got type %q, want linear", cfg.Connections[0].Type)
	}
	if len(problems) != 1 || problems[0].Connection != "work" || !strings.Contains(problems[0].Message, "timeout") {
		t.Errorf("problems: got %+v, want one about the timeout of work", problems)
	}
}

func TestLoadNamesAnEntryItCannotRead(t *testing.T) {
	path := writeConfig(t, `
connections:
  - name: odd
    type: [github, linear]
  - github
  - name: fine
    type: github
`)
	cfg, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(cfg.Connections), []string{"fine"}; !slices.Equal(got, want) {
		t.Errorf("connections: got %q, want %q", got, want)
	}
	if len(problems) != 2 {
		t.Fatalf("got %d problems, want 2: %+v", len(problems), problems)
	}
	if p := problems[0]; p.Connection != "odd" || !strings.Contains(p.Message, "type") {
		t.Errorf("problem for the type that is a list: got %+v", p)
	}
	if p := problems[1]; p.Connection != "connection 2" || !strings.Contains(p.Message, "name") || strings.Contains(p.Message, "struct") {
		t.Errorf("problem for the entry that is one word: got %+v", p)
	}
}

func TestDecodeRejectsASettingTheOptionsDoNotHave(t *testing.T) {
	path := writeConfig(t, `
connections:
  - name: tickets
    type: linear
    timeout: 5s
    env_fle: ~/key
  - name: code
    type: github
    host: example.test
`)
	cfg, problems, err := Load(path)
	if err != nil || len(problems) != 0 || len(cfg.Connections) != 2 {
		t.Fatalf("loading the config: %v, %v", err, problems)
	}

	var options struct {
		EnvFile      string   `yaml:"env_file"`
		TestStatuses []string `yaml:"test_statuses"`
	}
	err = cfg.Connections[0].Decode(&options)
	if err == nil {
		t.Fatal("a misspelt setting: got no error")
	}
	for _, want := range []string{`"env_fle"`, "env_file, test_statuses"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("a misspelt setting: error %q lacks %q", err, want)
		}
	}

	err = cfg.Connections[1].Decode(&struct{}{})
	if err == nil || !strings.Contains(err.Error(), `"host"`) {
		t.Errorf("a setting on a type that has none: got error %v, want one that names host", err)
	}
}

func TestProblemString(t *testing.T) {
	p := Problem{Connection: "work", Message: "broken: fix it"}
	if got, want := p.String(), "!  work: broken: fix it"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
