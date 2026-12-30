package linear

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

const madeUpKey = "lin_api_made_up"

func fixedNow() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }

type request struct {
	method        string
	authorization string
	contentType   string
	query         string
}

func serve(t *testing.T, status int, body string) (*Connector, *request) {
	t.Helper()
	seen := &request{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.method = r.Method
		seen.authorization = r.Header.Get("Authorization")
		seen.contentType = r.Header.Get("Content-Type")
		var payload struct{ Query string }
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &payload)
		seen.query = payload.Query
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return New(Options{
		Key:          madeUpKey,
		KeyFrom:      "the made-up env file",
		TestStatuses: []string{"QA"},
		Endpoint:     server.URL,
		Client:       server.Client(),
		Now:          fixedNow,
	}), seen
}

const assignedAnswer = `{"data": {
  "viewer": {"id": "u-me", "assignedIssues": {"nodes": [
    {
      "identifier": "T-1", "title": "ticket T-1", "url": "https://linear.app/acme/issue/T-1",
      "state": {"name": "In Progress", "type": "started"},
      "attachments": {"nodes": [
        {"url": "https://github.com/acme/app/pull/1", "metadata": {"status": "merged"}},
        {"url": "https://github.com/acme/app/pull/2", "metadata": {"status": "open"}},
        {"url": "https://example.com/design", "metadata": null}
      ]},
      "comments": {"nodes": [
        {"body": "later", "url": "https://linear.app/acme/issue/T-1#c21", "createdAt": "2026-12-21T09:00:00.000Z",
         "user": {"id": "u-bob", "name": "bob"}, "reactions": [{"user": {"id": "u-zed"}}, {"user": {"id": "u-me"}}]},
        {"body": "synced", "url": "https://linear.app/acme/issue/T-1#c22", "createdAt": "2026-12-22T09:00:00.000Z",
         "user": null, "reactions": []},
        {"body": "earlier", "url": "https://linear.app/acme/issue/T-1#c20", "createdAt": "2026-12-20T09:00:00.000Z",
         "user": {"id": "u-me", "name": "me"}, "reactions": []}
      ]}
    },
    {
      "identifier": "T-2", "title": "ticket T-2", "url": "https://linear.app/acme/issue/T-2",
      "state": {"name": "QA", "type": "started"},
      "attachments": {"nodes": []}, "comments": {"nodes": []}
    },
    {
      "identifier": "T-3", "title": "ticket T-3", "url": "https://linear.app/acme/issue/T-3",
      "state": {"name": "Backlog", "type": "backlog"},
      "attachments": {"nodes": []}, "comments": {"nodes": []}
    }
  ]}},
  "notifications": {"nodes": []}
}}`

func TestTicketsTranslatesAssignedIssues(t *testing.T) {
	connector, seen := serve(t, http.StatusOK, assignedAnswer)

	got, err := connector.Tickets(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	want := source.TicketSet{Assigned: []source.Ticket{
		{
			Key: "T-1", Title: "ticket T-1", URL: "https://linear.app/acme/issue/T-1",
			Status: "In Progress", Phase: source.PhaseStarted,
			Links: []source.Link{
				{URL: "https://github.com/acme/app/pull/1", Merged: true},
				{URL: "https://github.com/acme/app/pull/2"},
				{URL: "https://example.com/design"},
			},
			Comments: []source.Comment{
				{Author: "me", Body: "earlier", URL: "https://linear.app/acme/issue/T-1#c20", Mine: true},
				{Author: "bob", Body: "later", URL: "https://linear.app/acme/issue/T-1#c21", Acknowledged: true},
			},
		},
		{
			Key: "T-2", Title: "ticket T-2", URL: "https://linear.app/acme/issue/T-2",
			Status: "QA", Phase: source.PhaseTesting,
		},
		{
			Key: "T-3", Title: "ticket T-3", URL: "https://linear.app/acme/issue/T-3",
			Status: "Backlog", Phase: source.PhaseQueued,
		},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tickets:\n got %+v\nwant %+v", got, want)
	}

	if seen.method != http.MethodPost || seen.contentType != "application/json" {
		t.Errorf("request: got %s with content type %q", seen.method, seen.contentType)
	}
	if seen.authorization != madeUpKey {
		t.Errorf("Authorization header: got %q, want the key as is", seen.authorization)
	}
	for _, want := range []string{"assignedIssues", "notifications"} {
		if !strings.Contains(seen.query, want) {
			t.Errorf("the query lacks %q", want)
		}
	}
}

func about(id string, commentJSON ...string) string {
	return `{"identifier": "` + id + `", "title": "ticket ` + id + `", "url": "https://linear.app/acme/issue/` + id + `",
		"state": {"name": "In Progress", "type": "started"}, "comments": {"nodes": [` + strings.Join(commentJSON, ",") + `]}}`
}

func commentBy(who string) string {
	return `{"body": "text", "url": "https://linear.app/acme/issue/T#c", "createdAt": "2026-12-19T09:00:00.000Z",
		"user": {"id": "u-` + who + `", "name": "` + who + `"}, "reactions": []}`
}

func notified(kind, readAt, createdAt, issueJSON string) string {
	return `{"type": "` + kind + `", "readAt": ` + readAt + `, "createdAt": "` + createdAt + `", "issue": ` + issueJSON + `}`
}

func notificationsAnswer(assignedJSON string, notifications ...string) string {
	return `{"data": {"viewer": {"id": "u-me", "assignedIssues": {"nodes": [` + assignedJSON + `]}},
		"notifications": {"nodes": [` + strings.Join(notifications, ",") + `]}}}`
}

func TestTicketsPicksTheNotificationsThatAskForAReply(t *testing.T) {
	const unread = "null"
	const recent = "2026-12-19T09:00:00.000Z"
	assigned := `{"identifier": "T-1", "title": "ticket T-1", "url": "https://linear.app/acme/issue/T-1",
		"state": {"name": "In Progress", "type": "started"}, "attachments": {"nodes": []}, "comments": {"nodes": []}}`

	cases := []struct {
		name          string
		notifications []string
		want          []string
	}{
		{
			name: "a mention, a new comment and an issue mention",
			notifications: []string{
				notified("issueCommentMention", unread, recent, about("T-7")),
				notified("issueNewComment", unread, recent, about("T-8")),
				notified("issueMention", unread, recent, about("T-9")),
			},
			want: []string{"T-7", "T-8", "T-9"},
		},
		{
			name: "the same ticket notified twice",
			notifications: []string{
				notified("issueCommentMention", unread, recent, about("T-9")),
				notified("issueNewComment", unread, recent, about("T-9")),
			},
			want: []string{"T-9"},
		},
		{
			name:          "a status change",
			notifications: []string{notified("issueStatusChanged", unread, recent, about("T-9"))},
		},
		{
			name:          "a read notification",
			notifications: []string{notified("issueNewComment", `"2026-12-21T10:00:00.000Z"`, recent, about("T-9"))},
		},
		{
			name:          "just inside the 14 days",
			notifications: []string{notified("issueNewComment", unread, "2026-12-08T12:00:00.000Z", about("T-9"))},
			want:          []string{"T-9"},
		},
		{
			name:          "just outside the 14 days",
			notifications: []string{notified("issueNewComment", unread, "2026-12-08T11:59:59.000Z", about("T-9"))},
		},
		{
			name:          "a notification that is not about a ticket",
			notifications: []string{`{"type": "projectUpdateCreated", "readAt": null, "createdAt": "` + recent + `"}`},
		},
		{
			name:          "a ticket that is already assigned to me",
			notifications: []string{notified("issueNewComment", unread, recent, about("T-1"))},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			connector, _ := serve(t, http.StatusOK, notificationsAnswer(assigned, c.notifications...))
			got, err := connector.Tickets(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var keys []string
			for _, ticket := range got.Notified {
				keys = append(keys, ticket.Key)
			}
			if !slices.Equal(keys, c.want) {
				t.Errorf("notified: got %q, want %q", keys, c.want)
			}
			if len(got.Assigned) != 1 {
				t.Errorf("assigned: got %d tickets, want 1", len(got.Assigned))
			}
		})
	}
}

func TestTicketsTranslatesANotifiedIssue(t *testing.T) {
	answer := notificationsAnswer("",
		notified("issueNewComment", "null", "2026-12-19T09:00:00.000Z", about("T-9", commentBy("carol"))))
	connector, _ := serve(t, http.StatusOK, answer)

	got, err := connector.Tickets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := source.TicketSet{Notified: []source.Ticket{{
		Key: "T-9", Title: "ticket T-9", URL: "https://linear.app/acme/issue/T-9",
		Status: "In Progress", Phase: source.PhaseStarted,
		Comments: []source.Comment{{Author: "carol", Body: "text", URL: "https://linear.app/acme/issue/T#c"}},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tickets:\n got %+v\nwant %+v", got, want)
	}
}

func TestTicketsFailures(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   []string
	}{
		{
			name:   "the key is rejected",
			status: http.StatusUnauthorized,
			body:   `{"errors": [{"message": "Authentication required, not authenticated"}]}`,
			want:   []string{"rejected", "LINEAR_API_KEY", "the made-up env file"},
		},
		{
			name:   "the server is broken",
			status: http.StatusBadGateway,
			body:   "<html>",
			want:   []string{"502"},
		},
		{
			name:   "the query is refused",
			status: http.StatusOK,
			body:   `{"data": null, "errors": [{"message": "Cannot query field \"x\""}]}`,
			want:   []string{`Cannot query field "x"`},
		},
		{
			name:   "the query is refused with an HTTP error",
			status: http.StatusBadRequest,
			body:   `{"errors": [{"message": "Cannot query field \"x\""}]}`,
			want:   []string{`Cannot query field "x"`},
		},
		{
			name:   "the server repeats the key",
			status: http.StatusOK,
			body:   `{"errors": [{"message": "no access for ` + madeUpKey + `"}]}`,
			want:   []string{"no access for"},
		},
		{
			name:   "the answer has no data",
			status: http.StatusOK,
			body:   `{"data": null}`,
			want:   []string{"no data"},
		},
		{
			name:   "the answer is not JSON",
			status: http.StatusOK,
			body:   "<html>",
			want:   []string{"Linear"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			connector, _ := serve(t, c.status, c.body)
			_, err := connector.Tickets(context.Background())
			if err == nil {
				t.Fatal("got no error")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
			if strings.Contains(err.Error(), madeUpKey) {
				t.Errorf("error %q shows the key", err)
			}
		})
	}
}

func TestTicketsStopsWhenTheTimeIsUp(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })
	connector := New(Options{Key: madeUpKey, KeyFrom: "the environment", Endpoint: server.URL, Client: server.Client(), Now: fixedNow})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := connector.Tickets(ctx)
	if err == nil {
		t.Fatal("got no error")
	}
	if strings.Contains(err.Error(), madeUpKey) {
		t.Errorf("error %q shows the key", err)
	}
}

func configured(t *testing.T, options string) config.Connection {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	yaml := "connections:\n  - name: tickets\n    type: linear\n" + options
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, problems, err := config.Load(path)
	if err != nil || len(problems) != 0 || len(cfg.Connections) != 1 {
		t.Fatalf("loading the config: %v, %v", err, problems)
	}
	return cfg.Connections[0]
}

func TestOpenReadsTheKeyFromTheEnvironment(t *testing.T) {
	t.Setenv("LINEAR_API_KEY", madeUpKey)

	connector, err := Open(configured(t, "    test_statuses: [QA, Verify]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if connector.options.Key != madeUpKey {
		t.Error("the key is not the one from the environment")
	}
	if !slices.Equal(connector.options.TestStatuses, []string{"QA", "Verify"}) {
		t.Errorf("test statuses: got %q", connector.options.TestStatuses)
	}
	if connector.options.Endpoint != "https://api.linear.app/graphql" {
		t.Errorf("endpoint: got %q", connector.options.Endpoint)
	}
}

func TestOpenReadsTheKeyFromTheEnvFile(t *testing.T) {
	files := map[string]string{
		"plain":         "LINEAR_API_KEY=" + madeUpKey + "\n",
		"exported":      "# my keys\n\nexport OTHER=1\nexport LINEAR_API_KEY=\"" + madeUpKey + "\"\n",
		"single quotes": "LINEAR_API_KEY='" + madeUpKey + "'\n",
		"with comment":  "  LINEAR_API_KEY=" + madeUpKey + " # work\n",
		"set twice":     "LINEAR_API_KEY=old\nLINEAR_API_KEY=" + madeUpKey + "\n",
	}
	for name, content := range files {
		t.Run(name, func(t *testing.T) {
			t.Setenv("LINEAR_API_KEY", "key-from-the-environment")
			envFile := filepath.Join(t.TempDir(), "env")
			if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}

			connector, err := Open(configured(t, "    env_file: "+envFile+"\n"))
			if err != nil {
				t.Fatal(err)
			}
			if connector.options.Key != madeUpKey {
				t.Error("the key is not the one from the env file")
			}
		})
	}
}

func TestOpenExpandsTheHomeFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "linear-env"), []byte("LINEAR_API_KEY="+madeUpKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	connector, err := Open(configured(t, "    env_file: ~/linear-env\n"))
	if err != nil {
		t.Fatal(err)
	}
	if connector.options.Key != madeUpKey {
		t.Error("the key is not the one from the env file")
	}
}

func TestOpenFailures(t *testing.T) {
	dir := t.TempDir()
	withoutKey := filepath.Join(dir, "env")
	if err := os.WriteFile(withoutKey, []byte("OTHER=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		options string
		want    []string
	}{
		{"no key anywhere", "", []string{"LINEAR_API_KEY", "env_file"}},
		{"the env file cannot be read", "    env_file: " + filepath.Join(dir, "missing") + "\n", []string{"env_file", "missing"}},
		{"the env file has no key", "    env_file: " + withoutKey + "\n", []string{"LINEAR_API_KEY", withoutKey}},
		{"the options have the wrong shape", "    test_statuses: QA\n", []string{"line 4"}},
		{"an option is misspelt", "    env_fle: " + withoutKey + "\n", []string{`"env_fle"`, "env_file"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("LINEAR_API_KEY", "")
			_, err := Open(configured(t, c.options))
			if err == nil {
				t.Fatal("got no error")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
		})
	}
}
