// Package github reads the user's open pull requests through gh, so sitrep never sees a token.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

// GitHub prices a query by the rows it may return, and review threads multiply them, so only the user's own pull requests get threads.
const query = `
query{
  viewer{login}
  mine: search(query:"is:open is:pr author:@me archived:false", type:ISSUE, first:30){nodes{...withThreads}}
  review: search(query:"is:open is:pr user-review-requested:@me archived:false", type:ISSUE, first:50){nodes{...pr}}
}
fragment withThreads on PullRequest{
  ...pr
  reviewThreads(first:30){nodes{isResolved comments(last:1){nodes{author{login} body url}}}}
}` + fragment

const fragment = `
fragment pr on PullRequest{
  url number title state updatedAt isDraft reviewDecision mergeable
  repository{nameWithOwner}
  author{login __typename}
  commits(last:1){nodes{commit{statusCheckRollup{state}}}}
}`

const searchLimit = 30

type pullRequest struct {
	URL            string
	Number         int
	Title          string
	State          string
	UpdatedAt      time.Time
	IsDraft        bool
	ReviewDecision string
	Mergeable      string
	Repository     struct{ NameWithOwner string }
	Author         struct {
		Login    string
		Typename string `json:"__typename"`
	}
	Commits struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup struct{ State string }
			}
		}
	}
	ReviewThreads struct {
		Nodes []struct {
			IsResolved bool
			Comments   struct {
				Nodes []struct {
					Author struct{ Login string }
					Body   string
					URL    string
				}
			}
		}
	}
}

type Runner func(ctx context.Context, args ...string) ([]byte, error)

type Connector struct {
	run Runner
}

func Open(c config.Connection) (*Connector, error) {
	if err := c.Decode(&struct{}{}); err != nil {
		return nil, err
	}
	return New(runGH), nil
}

func New(run Runner) *Connector {
	return &Connector{run: run}
}

func (c *Connector) Reviews(ctx context.Context) (source.ReviewSet, error) {
	out, err := c.run(ctx, "api", "graphql", "-f", "query="+query)
	if err != nil {
		return source.ReviewSet{}, err
	}
	var answer struct {
		Data struct {
			Viewer struct{ Login string }
			Mine   struct{ Nodes []pullRequest }
			Review struct{ Nodes []pullRequest }
		}
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return source.ReviewSet{}, fmt.Errorf("gh api gave an answer that cannot be read (%w): update gh and try again", err)
	}
	viewer := answer.Data.Viewer.Login
	return source.ReviewSet{
		Authored:  reviews(answer.Data.Mine.Nodes, viewer),
		Requested: reviews(answer.Data.Review.Nodes, viewer),
	}, nil
}

// The queries travel as variables, so their text cannot change the request.
func (c *Connector) Search(ctx context.Context, queries []string) ([]source.SearchResult, error) {
	if len(queries) == 0 {
		return nil, nil
	}
	var declared, searches strings.Builder
	args := []string{"api", "graphql"}
	for i, q := range queries {
		name := fmt.Sprintf("q%d", i)
		fmt.Fprintf(&declared, "$%s:String! ", name)
		fmt.Fprintf(&searches, "  %s: search(query:$%s, type:ISSUE, first:%d){issueCount nodes{...pr}}\n", name, name, searchLimit)
		args = append(args, "-f", name+"="+withDefaults(q))
	}
	args = append(args, "-f", "query=query("+declared.String()+"){\n"+searches.String()+"}"+fragment)

	out, err := c.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data map[string]struct {
			IssueCount int
			Nodes      []pullRequest
		}
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return nil, fmt.Errorf("gh api gave an answer that cannot be read (%w): update gh and try again", err)
	}
	results := make([]source.SearchResult, len(queries))
	for i := range queries {
		found := answer.Data[fmt.Sprintf("q%d", i)]
		results[i] = source.SearchResult{Reviews: reviews(found.Nodes, ""), Total: found.IssueCount}
	}
	return results, nil
}

// GitHub's search also finds issues, and gh-dash filters leave is:pr out.
// Without a sort, GitHub orders by best match, so a full tab would not hold the newest.
func withDefaults(q string) string {
	words := strings.Fields(q)
	if !slices.Contains(words, "is:pr") {
		q = "is:pr " + q
	}
	if !slices.ContainsFunc(words, func(word string) bool { return strings.HasPrefix(word, "sort:") }) {
		q += " sort:updated-desc"
	}
	return q
}

func reviews(pulls []pullRequest, viewer string) []source.Review {
	var out []source.Review
	for _, pr := range pulls {
		// A search hit can be null, which decodes to an empty pull request.
		if pr.URL == "" {
			continue
		}
		r := source.Review{
			URL:         pr.URL,
			Key:         fmt.Sprintf("%s#%d", path.Base(pr.Repository.NameWithOwner), pr.Number),
			Repo:        pr.Repository.NameWithOwner,
			Number:      pr.Number,
			Title:       pr.Title,
			Author:      loginOrGhost(pr.Author.Login),
			AuthorIsBot: pr.Author.Typename == "Bot",
			Draft:       pr.IsDraft,
			Status:      status(pr.State),
			Updated:     pr.UpdatedAt,
			Decision:    decision(pr.ReviewDecision),
			Merge:       mergeable(pr.Mergeable),
		}
		if commits := pr.Commits.Nodes; len(commits) > 0 {
			r.Checks = checks(commits[0].Commit.StatusCheckRollup.State)
		}
		for _, t := range pr.ReviewThreads.Nodes {
			comments := t.Comments.Nodes
			if len(comments) == 0 {
				continue
			}
			last := comments[len(comments)-1]
			r.Threads = append(r.Threads, source.Thread{
				Resolved: t.IsResolved,
				Last: source.Comment{
					Author: loginOrGhost(last.Author.Login),
					Body:   last.Body,
					URL:    last.URL,
					Mine:   last.Author.Login == viewer,
				},
			})
		}
		out = append(out, r)
	}
	return out
}

// GitHub sends a null author for a deleted account and shows it as ghost.
func loginOrGhost(login string) string {
	if login == "" {
		return "ghost"
	}
	return login
}

func status(state string) source.ReviewStatus {
	switch state {
	case "MERGED":
		return source.StatusMerged
	case "CLOSED":
		return source.StatusClosed
	default:
		return source.StatusOpen
	}
}

func decision(reviewDecision string) source.Decision {
	switch reviewDecision {
	case "REVIEW_REQUIRED":
		return source.DecisionRequired
	case "CHANGES_REQUESTED":
		return source.DecisionChangesRequested
	case "APPROVED":
		return source.DecisionApproved
	default:
		return source.DecisionNone
	}
}

func checks(rollupState string) source.Checks {
	switch rollupState {
	case "SUCCESS":
		return source.ChecksPassing
	case "FAILURE", "ERROR":
		return source.ChecksFailing
	case "PENDING":
		return source.ChecksRunning
	default:
		return source.ChecksNone
	}
}

func mergeable(state string) source.Merge {
	switch state {
	case "MERGEABLE":
		return source.MergeClean
	case "CONFLICTING":
		return source.MergeConflicting
	default:
		return source.MergeUnknown
	}
}

const (
	// gh exits with this code when a command needs a login that it does not have.
	authRequiredExitCode = 4
	// After the timeout kills gh, wait this long for its output pipes to close.
	pipeCloseDelay = time.Second
)

func runGH(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = pipeCloseDelay

	out, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, exec.ErrNotFound):
		return nil, errors.New("gh is not installed: install the GitHub CLI, then run gh auth login")
	case errors.As(err, &exit) && exit.ExitCode() == authRequiredExitCode:
		return nil, errors.New("gh is not logged in: run gh auth login")
	default:
		detail := strings.Join(strings.Fields(stderr.String()), " ")
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("gh api failed (%s): run gh auth status to check the login", detail)
	}
}
