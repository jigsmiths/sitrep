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
	"strings"
	"time"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

const query = `
query{
  viewer{login}
  mine: search(query:"is:open is:pr author:@me archived:false", type:ISSUE, first:50){nodes{...pr}}
  review: search(query:"is:open is:pr user-review-requested:@me archived:false", type:ISSUE, first:50){nodes{...pr}}
}
fragment pr on PullRequest{
  url number title isDraft reviewDecision mergeable
  repository{nameWithOwner}
  author{login __typename}
  commits(last:1){nodes{commit{statusCheckRollup{state}}}}
  reviewThreads(first:50){nodes{isResolved comments(last:1){nodes{author{login} body url}}}}
}`

type pullRequest struct {
	URL            string
	Number         int
	Title          string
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
