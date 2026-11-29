package githubclient_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-github/v78/github"
	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/githubclient"
	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/retry"
	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/loghelpers"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/mockgithubclient"
)

const assignedActorsSelection = "assignedActors(first: 10) { nodes { __typename ... on User { login name } } }"

var assigneesTestRepository = models.Repository{Owner: "o", Name: "repo"}

type queryRecordingTransport struct {
	mockgithubclient.GraphQLTransport
	mutex   sync.Mutex
	queries []string
}

func (t *queryRecordingTransport) Post(ctx context.Context, body []byte) (int, json.RawMessage, error) {
	var request struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		return 0, nil, err
	}
	t.mutex.Lock()
	t.queries = append(t.queries, request.Query)
	t.mutex.Unlock()
	return t.GraphQLTransport.Post(ctx, body)
}

func newAssigneesTestClient(
	opts mockgithubclient.MockGitHubClientOptions,
) (githubclient.Client, *queryRecordingTransport) {
	transport := &queryRecordingTransport{GraphQLTransport: mockgithubclient.NewGraphQLTransport(opts)}
	client := githubclient.NewClient(&mockHTTPClient{}, &mockActionsService{}, transport, retry.DefaultPolicy())
	return client, transport
}

func assignee(login, name, typename string) *github.User {
	return &github.User{Login: github.Ptr(login), Name: github.Ptr(name), Type: github.Ptr(typename)}
}

// zed before alice, so a sorted list fails, with a null node and one of each non-User type
// between them.
func assignedPRFixture(merged bool) *github.PullRequest {
	now := time.Now()
	pr := makePRFixture(1, false, now.Add(-time.Hour), now)
	pr.Assignees = []*github.User{
		assignee("zed", "Zed Zimmer", "User"),
		nil,
		assignee("renovate", "", "Bot"),
		assignee("acme", "", "Organization"),
		assignee("ghost", "", "Mannequin"),
		assignee("alice", "Alice Adams", "User"),
	}
	if merged {
		pr.State = github.Ptr("closed")
		pr.Merged = github.Ptr(true)
		pr.MergedAt = &github.Timestamp{Time: now.Add(-time.Minute)}
	}
	return pr
}

type assigneesFetchPath struct {
	name   string
	merged bool
	fetch  func(client githubclient.Client, fetchOptions githubclient.PRFetchOptions) ([]githubclient.PR, error)
}

var findOpenPRsFetchPath = assigneesFetchPath{
	name: "FindOpenPRs",
	fetch: func(client githubclient.Client, fetchOptions githubclient.PRFetchOptions) ([]githubclient.PR, error) {
		result, err := client.FindOpenPRs(
			context.Background(), []models.Repository{assigneesTestRepository}, noFilters, fetchOptions,
		)
		return result.PRs, err
	},
}

var assigneesFetchPaths = []assigneesFetchPath{
	findOpenPRsFetchPath,
	{
		name:   "FindRecentlyMergedPRs",
		merged: true,
		fetch: func(client githubclient.Client, fetchOptions githubclient.PRFetchOptions) ([]githubclient.PR, error) {
			return client.FindRecentlyMergedPRs(
				context.Background(), []models.Repository{assigneesTestRepository}, noFilters,
				time.Now().Add(-time.Hour), nil, fetchOptions,
			)
		},
	},
	{
		name: "GetPRs",
		fetch: func(client githubclient.Client, fetchOptions githubclient.PRFetchOptions) ([]githubclient.PR, error) {
			return client.GetPRs(
				context.Background(),
				[]models.PullRequestRef{{Repository: assigneesTestRepository, Number: 1}},
				noFilters,
				fetchOptions,
			)
		},
	},
}

func assigneesTestOptions(merged bool) mockgithubclient.MockGitHubClientOptions {
	pr := assignedPRFixture(merged)
	if merged {
		return mockgithubclient.MockGitHubClientOptions{MergedPRs: []*github.PullRequest{pr}}
	}
	return mockgithubclient.MockGitHubClientOptions{PRs: []*github.PullRequest{pr}}
}

func TestPRAssigneesAreTheAssignedUsersInGitHubOrder(t *testing.T) {
	expectedAssigneesByIsReadingAssignees := map[bool][]githubclient.Collaborator{
		true:  {{Login: "zed", Name: "Zed Zimmer"}, {Login: "alice", Name: "Alice Adams"}},
		false: nil,
	}
	for _, path := range assigneesFetchPaths {
		for _, isReadingAssignees := range []bool{true, false} {
			t.Run(path.name+", "+readingAssigneesCaseName(isReadingAssignees), func(t *testing.T) {
				client, _ := newAssigneesTestClient(assigneesTestOptions(path.merged))

				prs, err := path.fetch(client, readingAssigneesOptions(isReadingAssignees))

				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(prs) != 1 {
					t.Fatalf("got %d PRs, expected 1", len(prs))
				}
				expected := expectedAssigneesByIsReadingAssignees[isReadingAssignees]
				if !reflect.DeepEqual(prs[0].Assignees, expected) {
					t.Errorf("Assignees = %+v, expected %+v", prs[0].Assignees, expected)
				}
			})
		}
	}
}

// The open-PR listing and the merged search never select assignedActors: see
// [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
func TestOnlyPullRequestQueriesSelectAssignedActorsAndOnlyWhenReadingAssignees(t *testing.T) {
	for _, path := range assigneesFetchPaths {
		for _, isReadingAssignees := range []bool{true, false} {
			t.Run(path.name+", "+readingAssigneesCaseName(isReadingAssignees), func(t *testing.T) {
				client, transport := newAssigneesTestClient(assigneesTestOptions(path.merged))

				if _, err := path.fetch(client, readingAssigneesOptions(isReadingAssignees)); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				pullRequestQueryCount := 0
				for _, query := range transport.queries {
					isPullRequestQuery := strings.Contains(query, "pullRequest(number:")
					if isPullRequestQuery {
						pullRequestQueryCount++
					}
					expectsSelection := isPullRequestQuery && isReadingAssignees
					if strings.Contains(query, "assignedActors") != expectsSelection {
						t.Errorf("selects assignedActors: %v, expected %v, in query:\n%s",
							!expectsSelection, expectsSelection, query)
					}
					if expectsSelection && !strings.Contains(query, assignedActorsSelection) {
						t.Errorf("query is missing %q, got:\n%s", assignedActorsSelection, query)
					}
				}
				if pullRequestQueryCount == 0 {
					t.Errorf("no pull request query among %d queries", len(transport.queries))
				}
			})
		}
	}
}

// Its PRs feed the merge stats alone, which read nothing assignees change.
func TestFindPRsMergedSinceNeverSelectsAssignedActors(t *testing.T) {
	client, transport := newAssigneesTestClient(assigneesTestOptions(true))

	prs, err := client.FindPRsMergedSince(
		context.Background(), []models.Repository{assigneesTestRepository}, noFilters, time.Now().Add(-time.Hour),
	)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prs) != 1 || prs[0].Assignees != nil {
		t.Errorf("expected one PR without assignees, got %+v", prs)
	}
	for _, query := range transport.queries {
		if strings.Contains(query, "assignedActors") {
			t.Errorf("query selects assignedActors, expected not:\n%s", query)
		}
	}
	if len(transport.queries) < 2 {
		t.Errorf("expected the search and the enrichment queries, got %d queries", len(transport.queries))
	}
}

func TestEachFetchPathLogsEachPRsAssigneesWhenReadingAssignees(t *testing.T) {
	for _, path := range assigneesFetchPaths {
		for _, isReadingAssignees := range []bool{true, false} {
			t.Run(path.name+", "+readingAssigneesCaseName(isReadingAssignees), func(t *testing.T) {
				logOutput := loghelpers.CaptureLog(t)
				client, _ := newAssigneesTestClient(assigneesTestOptions(path.merged))

				if _, err := path.fetch(client, readingAssigneesOptions(isReadingAssignees)); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				const expectedLine = "Assignees of PR o/repo/1: zed, alice\n"
				if strings.Contains(logOutput.String(), expectedLine) != isReadingAssignees {
					t.Errorf("log has the line %q: %v, expected %v, got:\n%s",
						expectedLine, !isReadingAssignees, isReadingAssignees, logOutput.String())
				}
				if !isReadingAssignees && strings.Contains(logOutput.String(), "Assignees") {
					t.Errorf("log names assignees, expected not, got:\n%s", logOutput.String())
				}
			})
		}
	}
}

// A failed PR already logs its own error line, and its assignees may be unread. Its assignee
// line is skipped either way.
func TestNoFetchPathLogsAssigneesForAPRWithAFailedFetch(t *testing.T) {
	for _, path := range assigneesFetchPaths {
		t.Run(path.name+", field error under the PR", func(t *testing.T) {
			opts := assigneesTestOptions(path.merged)
			opts.IssueServiceError = errors.New("comments failed")
			assertLogsNoAssigneesLine(t, opts, path)
		})
	}
	t.Run("FindOpenPRs, null PR", func(t *testing.T) {
		opts := assigneesTestOptions(false)
		opts.ErrByPRNumber = map[int]error{1: errors.New("network timeout")}
		assertLogsNoAssigneesLine(t, opts, findOpenPRsFetchPath)
	})
}

func assertLogsNoAssigneesLine(
	t *testing.T, opts mockgithubclient.MockGitHubClientOptions, path assigneesFetchPath,
) {
	t.Helper()
	logOutput := loghelpers.CaptureLog(t)
	client, _ := newAssigneesTestClient(opts)

	if _, err := path.fetch(client, readingAssigneesOptions(true)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if strings.Contains(logOutput.String(), "Assignees of PR") {
		t.Errorf("log names assignees of a failed PR, expected not, got:\n%s", logOutput.String())
	}
}

func readingAssigneesOptions(isReadingAssignees bool) githubclient.PRFetchOptions {
	return githubclient.PRFetchOptions{IsReadingAssignees: isReadingAssignees}
}

func readingAssigneesCaseName(isReadingAssignees bool) string {
	if isReadingAssignees {
		return "reading assignees"
	}
	return "not reading assignees"
}
