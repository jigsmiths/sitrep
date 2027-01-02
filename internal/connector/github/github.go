// Package github reads the user's open pull requests through gh, so sitrep never sees a token.
package github

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jigsmiths/sitrep/internal/config"
	"github.com/jigsmiths/sitrep/internal/source"
)

// GitHub prices a query by the rows it may return, and review threads multiply them, so only the user's own pull requests and the ones they reviewed get threads.
const (
	queryStart = `
query{
  viewer{login}
  mine: search(query:"is:open is:pr author:@me archived:false", type:ISSUE, first:30){nodes{...withThreads}}
  review: search(query:"is:open is:pr user-review-requested:@me archived:false", type:ISSUE, first:50){nodes{...pr}}`

	reviewedSearch = `
  reviewed: search(query:"is:open is:pr reviewed-by:@me -author:@me archived:false sort:updated-desc", type:ISSUE, first:20){nodes{...withOpenings}}`

	// GitHub refuses a query with a fragment that nothing uses, so this goes only with reviewedSearch.
	reviewedFragment = `
fragment withOpenings on PullRequest{
  ...pr
  reviewThreads(first:20){nodes{isResolved opening: comments(first:1){nodes{author{login}}} comments(last:1){nodes{author{login} body url}}}}
}`

	queryEnd = `
}
fragment withThreads on PullRequest{
  ...pr
  reviewThreads(first:30){nodes{isResolved comments(last:1){nodes{author{login} body url}}}}
}` + fragment
)

const fragment = `
fragment pr on PullRequest{
  url number title state updatedAt isDraft reviewDecision mergeable headRefName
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
	HeadRefName    string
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
			Opening    struct {
				Nodes []struct{ Author struct{ Login string } }
			}
			Comments struct {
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
	run          Runner
	mergeMethod  string
	skipReviewed bool
	skipMentions bool
	now          func() time.Time
}

var mergeMethods = []string{"merge", "squash", "rebase"}

func Open(c config.Connection) (*Connector, error) {
	var options struct {
		MergeMethod  string `yaml:"merge_method"`
		SkipReviewed bool   `yaml:"skip_reviewed"`
		SkipMentions bool   `yaml:"skip_mentions"`
	}
	if err := c.Decode(&options); err != nil {
		return nil, err
	}
	connector := New(runGH)
	connector.skipReviewed = options.SkipReviewed
	connector.skipMentions = options.SkipMentions
	if options.MergeMethod != "" {
		if !slices.Contains(mergeMethods, options.MergeMethod) {
			return nil, fmt.Errorf("unknown merge_method %q: use one of %s", options.MergeMethod, strings.Join(mergeMethods, ", "))
		}
		connector.mergeMethod = options.MergeMethod
	}
	return connector, nil
}

func New(run Runner) *Connector {
	return &Connector{run: run, mergeMethod: mergeMethods[0], now: time.Now}
}

const threadsQuery = `
query($o:String!,$r:String!,$n:Int!){
  viewer{login}
  repository(owner:$o,name:$r){pullRequest(number:$n){
    reviewThreads(first:100){nodes{isResolved path line comments(first:50){nodes{author{login} body url}}}}
  }}
}`

func (c *Connector) UnresolvedThreads(ctx context.Context, r source.Review) ([]source.Discussion, error) {
	owner, name, found := strings.Cut(r.Repo, "/")
	if !found {
		return nil, fmt.Errorf("repository %q has no owner: this is a bug in sitrep, please report it", r.Repo)
	}
	// -F sends the number as a number, which the query's Int needs.
	out, err := c.run(ctx, "api", "graphql", "-f", "o="+owner, "-f", "r="+name, "-F", fmt.Sprintf("n=%d", r.Number), "-f", "query="+threadsQuery)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data struct {
			Viewer     struct{ Login string }
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						Nodes []struct {
							IsResolved bool
							Path       string
							Line       json.Number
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
			}
		}
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return nil, fmt.Errorf("gh api gave an answer that cannot be read (%w): update gh and try again", err)
	}
	var discussions []source.Discussion
	for _, thread := range answer.Data.Repository.PullRequest.ReviewThreads.Nodes {
		if thread.IsResolved || len(thread.Comments.Nodes) == 0 {
			continue
		}
		discussion := source.Discussion{Location: thread.Path}
		// GitHub sends no line for a thread on code that has changed since.
		if thread.Line != "" {
			discussion.Location += ":" + thread.Line.String()
		}
		for _, comment := range thread.Comments.Nodes {
			discussion.Comments = append(discussion.Comments, source.Comment{
				Author: loginOrGhost(comment.Author.Login),
				Body:   comment.Body,
				URL:    comment.URL,
				Mine:   comment.Author.Login == answer.Data.Viewer.Login,
			})
		}
		discussions = append(discussions, discussion)
	}
	return discussions, nil
}

func (c *Connector) Diff(ctx context.Context, r source.Review) (string, error) {
	out, err := c.run(ctx, "pr", "diff", strconv.Itoa(r.Number), "--repo", r.Repo, "--color", "never")
	return string(out), refused("diff", err)
}

func (c *Connector) EnableAutoMerge(ctx context.Context, r source.Review) error {
	_, err := c.run(ctx, "pr", "merge", strconv.Itoa(r.Number), "--repo", r.Repo, "--auto", "--"+c.mergeMethod)
	return refused("merge", err)
}

func (c *Connector) Reviews(ctx context.Context) (source.ReviewSet, error) {
	query := queryStart + reviewedSearch + queryEnd + reviewedFragment
	if c.skipReviewed {
		query = queryStart + queryEnd
	}
	var mentioned []source.Review
	var mentionsErr error
	var wg sync.WaitGroup
	if !c.skipMentions {
		wg.Go(func() { mentioned, mentionsErr = c.mentioned(ctx) })
	}
	out, err := c.run(ctx, "api", "graphql", "-f", "query="+query)
	wg.Wait()
	if err := cmp.Or(err, mentionsErr); err != nil {
		return source.ReviewSet{}, err
	}
	var answer struct {
		Data struct {
			Viewer   struct{ Login string }
			Mine     struct{ Nodes []pullRequest }
			Review   struct{ Nodes []pullRequest }
			Reviewed struct{ Nodes []pullRequest }
		}
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return source.ReviewSet{}, fmt.Errorf("gh api gave an answer that cannot be read (%w): update gh and try again", err)
	}
	viewer := answer.Data.Viewer.Login
	return source.ReviewSet{
		Authored:         reviews(answer.Data.Mine.Nodes, viewer),
		Requested:        reviews(answer.Data.Review.Nodes, viewer),
		ReviewedOfOthers: reviews(answer.Data.Reviewed.Nodes, viewer),
		Mentioned:        mentioned,
	}, nil
}

const (
	mentionWindow = 14 * 24 * time.Hour
	// The most that GitHub gives in one page of notifications.
	notificationsPerPage = 50
	maxNotificationPages = 4

	mentionReason      = "mention"
	pullRequestSubject = "PullRequest"
)

type notification struct {
	Reason  string
	Subject struct {
		Title  string
		APIURL string `json:"url"`
		Type   string
	}
	Repository struct {
		FullName string `json:"full_name"`
		HTMLURL  string `json:"html_url"`
	}
}

// GitHub lists only unread notifications unless asked for all, so a mention goes once the user has opened its pull request.
func (c *Connector) mentioned(ctx context.Context) ([]source.Review, error) {
	since := c.now().Add(-mentionWindow).UTC().Format(time.RFC3339)
	var mentioned []source.Review
	for pageNumber := 1; pageNumber <= maxNotificationPages; pageNumber++ {
		out, err := c.run(ctx, "api", "notifications", "--method", "GET", "-f", "participating=true", "-f", "since="+since,
			"-f", fmt.Sprintf("per_page=%d", notificationsPerPage), "-f", fmt.Sprintf("page=%d", pageNumber))
		var failed commandFailed
		switch {
		case errors.As(err, &failed):
			return nil, fmt.Errorf("gh cannot read your notifications (%s): run gh auth refresh -s notifications, or set skip_mentions: true for this connection", failed.detail)
		case err != nil:
			return nil, err
		}
		var page []notification
		if err := json.Unmarshal(out, &page); err != nil {
			return nil, fmt.Errorf("gh api gave notifications that cannot be read (%w): update gh and try again", err)
		}
		for _, n := range page {
			number, err := strconv.Atoi(path.Base(n.Subject.APIURL))
			if n.Reason != mentionReason || n.Subject.Type != pullRequestSubject || err != nil {
				continue
			}
			mentioned = append(mentioned, source.Review{
				URL:    fmt.Sprintf("%s/pull/%d", n.Repository.HTMLURL, number),
				Key:    fmt.Sprintf("%s#%d", path.Base(n.Repository.FullName), number),
				Repo:   n.Repository.FullName,
				Number: number,
				Title:  n.Subject.Title,
			})
		}
		if len(page) < notificationsPerPage {
			break
		}
	}
	return mentioned, nil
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
			HeadBranch:  pr.HeadRefName,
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
			starter := source.StarterNotFetched
			if opening := t.Opening.Nodes; len(opening) > 0 {
				starter = source.StarterSomeoneElse
				if viewer != "" && opening[0].Author.Login == viewer {
					starter = source.StarterViewer
				}
			}
			r.Threads = append(r.Threads, source.Thread{
				Resolved: t.IsResolved,
				Starter:  starter,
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
		return nil, commandFailed{detail}
	}
}

type commandFailed struct{ detail string }

func (e commandFailed) Error() string {
	return fmt.Sprintf("gh api failed (%s): run gh auth status to check the login", e.detail)
}

// refused rewords a failed gh pr command, which is about that one pull request and not the login.
func refused(action string, err error) error {
	var failed commandFailed
	if errors.As(err, &failed) {
		return fmt.Errorf("gh pr %s failed (%s)", action, failed.detail)
	}
	return err
}
