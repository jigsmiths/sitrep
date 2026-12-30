// Package linear reads the user's tickets and unread notifications from the Linear API.
package linear

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

const (
	endpoint    = "https://api.linear.app/graphql"
	keyVariable = "LINEAR_API_KEY"

	// A notification older than this no longer asks for a reply.
	notificationWindow = 14 * 24 * time.Hour

	startedStateType = "started"
	// Linear's GitHub integration sets this status on the attachment of a merged pull request.
	mergedAttachmentStatus = "merged"
)

var replyNotifications = []string{"issueCommentMention", "issueMention", "issueNewComment"}

const query = `
query{
  viewer{
    id
    assignedIssues(first:100, filter:{state:{type:{in:["triage","backlog","unstarted","started"]}}}){nodes{...ticket attachments(first:10){nodes{url metadata}}}}
  }
  notifications(first:50){nodes{type readAt createdAt ... on IssueNotification{issue{...ticket}}}}
}
fragment ticket on Issue{
  identifier title url state{name type}
  comments(first:10){nodes{body url createdAt user{id name} reactions{user{id}}}}
}`

type answer struct {
	Data struct {
		Viewer struct {
			ID             string
			AssignedIssues struct{ Nodes []issue }
		}
		Notifications struct{ Nodes []notification }
	}
	Errors []struct{ Message string }
}

type issue struct {
	Identifier string
	Title      string
	URL        string
	State      struct {
		Name string
		Type string
	}
	Attachments struct {
		Nodes []struct {
			URL string
			// Each integration writes its own metadata, so the status is not always text.
			Metadata struct{ Status any }
		}
	}
	Comments struct{ Nodes []comment }
}

type comment struct {
	Body      string
	URL       string
	CreatedAt time.Time
	User      *struct { // null when an integration wrote the comment
		ID   string
		Name string
	}
	Reactions []struct {
		User struct{ ID string }
	}
}

type notification struct {
	Type      string
	ReadAt    *string // null while unread
	CreatedAt time.Time
	Issue     *issue // null when the notification is about something else, such as a project
}

type Options struct {
	Key          string
	KeyFrom      string // where the user keeps the key, for error messages
	TestStatuses []string
	Endpoint     string
	Client       *http.Client
	Now          func() time.Time
}

type Connector struct {
	options Options
}

func Open(c config.Connection) (*Connector, error) {
	var file struct {
		EnvFile      string   `yaml:"env_file"`
		TestStatuses []string `yaml:"test_statuses"`
	}
	if err := c.Decode(&file); err != nil {
		return nil, err
	}
	key, from, err := readKey(file.EnvFile)
	if err != nil {
		return nil, err
	}
	return New(Options{
		Key:          key,
		KeyFrom:      from,
		TestStatuses: file.TestStatuses,
		Endpoint:     endpoint,
		Client:       http.DefaultClient,
		Now:          time.Now,
	}), nil
}

func New(options Options) *Connector {
	return &Connector{options: options}
}

func (c *Connector) Tickets(ctx context.Context) (source.TicketSet, error) {
	data, err := c.fetch(ctx)
	if err != nil {
		return source.TicketSet{}, c.withoutKey(err)
	}
	viewer := data.Data.Viewer.ID

	var set source.TicketSet
	listed := map[string]bool{}
	for _, i := range data.Data.Viewer.AssignedIssues.Nodes {
		listed[i.Identifier] = true
		set.Assigned = append(set.Assigned, c.ticket(i, viewer))
	}

	now := c.options.Now()
	for _, n := range data.Data.Notifications.Nodes {
		unread := n.ReadAt == nil
		recent := now.Sub(n.CreatedAt) <= notificationWindow
		if !unread || !recent || n.Issue == nil || !slices.Contains(replyNotifications, n.Type) {
			continue
		}
		if listed[n.Issue.Identifier] {
			continue
		}
		listed[n.Issue.Identifier] = true
		set.Notified = append(set.Notified, c.ticket(*n.Issue, viewer))
	}
	return set, nil
}

func (c *Connector) ticket(i issue, viewer string) source.Ticket {
	t := source.Ticket{
		Key:    i.Identifier,
		Title:  i.Title,
		URL:    i.URL,
		Status: i.State.Name,
		Phase:  source.PhaseQueued,
	}
	if i.State.Type == startedStateType {
		t.Phase = source.PhaseStarted
		if slices.Contains(c.options.TestStatuses, i.State.Name) {
			t.Phase = source.PhaseTesting
		}
	}
	for _, a := range i.Attachments.Nodes {
		t.Links = append(t.Links, source.Link{URL: a.URL, Merged: a.Metadata.Status == mergedAttachmentStatus})
	}

	written := slices.DeleteFunc(slices.Clone(i.Comments.Nodes), func(c comment) bool { return c.User == nil })
	slices.SortStableFunc(written, func(a, b comment) int { return a.CreatedAt.Compare(b.CreatedAt) })
	for _, w := range written {
		acknowledged := false
		for _, reaction := range w.Reactions {
			acknowledged = acknowledged || reaction.User.ID == viewer
		}
		t.Comments = append(t.Comments, source.Comment{
			Author:       w.User.Name,
			Body:         w.Body,
			URL:          w.URL,
			Mine:         w.User.ID == viewer,
			Acknowledged: acknowledged,
		})
	}
	return t
}

func (c *Connector) fetch(ctx context.Context) (answer, error) {
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		return answer{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.options.Endpoint, bytes.NewReader(body))
	if err != nil {
		return answer{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", c.options.Key)

	response, err := c.options.Client.Do(request)
	if err != nil {
		return answer{}, fmt.Errorf("cannot reach Linear (%w): check the network", err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return answer{}, fmt.Errorf("the key was rejected by Linear: check %s in %s", keyVariable, c.options.KeyFrom)
	}

	var data answer
	decodeErr := json.NewDecoder(response.Body).Decode(&data)
	switch {
	case decodeErr == nil && len(data.Errors) > 0:
		return answer{}, fmt.Errorf("the query was refused by Linear (%s): update sitrep", data.Errors[0].Message)
	case response.StatusCode != http.StatusOK:
		return answer{}, fmt.Errorf("unexpected answer from Linear (HTTP %d): try again later", response.StatusCode)
	case decodeErr != nil:
		return answer{}, fmt.Errorf("the answer from Linear cannot be read (%w): try again later", decodeErr)
	case data.Data.Viewer.ID == "":
		return answer{}, errors.New("the answer from Linear has no data: try again later")
	}
	return data, nil
}

// withoutKey guards against a server or a proxy that repeats the key in its answer.
func (c *Connector) withoutKey(err error) error {
	if c.options.Key == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), c.options.Key, "[key]"))
}

func readKey(envFile string) (key, from string, err error) {
	if envFile == "" {
		key := os.Getenv(keyVariable)
		if key == "" {
			return "", "", fmt.Errorf("%s is not set: export it, or set env_file for this connection", keyVariable)
		}
		return key, "the environment", nil
	}

	path := envFile
	if rest, inHome := strings.CutPrefix(envFile, "~/"); inHome {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", fmt.Errorf("cannot find the home folder for env_file %s (%w): write the full path", envFile, err)
		}
		path = filepath.Join(home, rest)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", "", fmt.Errorf("cannot read env_file (%w): fix the path in the config", err)
	}
	key = envValue(string(content), keyVariable)
	if key == "" {
		return "", "", fmt.Errorf("no %s in %s: add a line %s=<your key> to it", keyVariable, envFile, keyVariable)
	}
	return key, envFile, nil
}

// Lines look like KEY=value or export KEY="value". As in a shell, the last assignment wins.
func envValue(content, name string) string {
	value := ""
	for line := range strings.Lines(content) {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		if raw, assigns := strings.CutPrefix(line, name+"="); assigns {
			value = unquote(raw)
		}
	}
	return value
}

func unquote(raw string) string {
	for _, mark := range []string{`"`, `'`} {
		if inner, quoted := strings.CutPrefix(raw, mark); quoted {
			if end := strings.Index(inner, mark); end >= 0 {
				return inner[:end]
			}
		}
	}
	// An unquoted value ends at the first space, which also drops a trailing comment.
	value, _, _ := strings.Cut(raw, " ")
	return value
}
