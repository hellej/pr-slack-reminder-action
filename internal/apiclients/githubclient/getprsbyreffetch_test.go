package githubclient

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/retry"
	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/retryhelpers"
)

const testFullFragmentName = "fullPr"

func TestBuildGetPRsQuery(t *testing.T) {
	references := []models.PullRequestRef{
		{Repository: testRepositories[0], Number: 111},
		{Repository: testRepositories[1], Number: 222},
	}

	query := buildPullRequestsQuery(references, fullPullRequestFragment(false).selection())

	requiredFragments := []string{
		"query($owner0:String!,$name0:String!,$num0:Int!,$owner1:String!,$name1:String!,$num1:Int!)",
		"rateLimit { cost remaining limit }",
		"p0: repository(owner:$owner0,name:$name0){ pullRequest(number:$num0){ ..." +
			testFullFragmentName + " } }",
		"p1: repository(owner:$owner1,name:$name1){ pullRequest(number:$num1){ ..." +
			testFullFragmentName + " } }",
		"fragment " + testFullFragmentName + " on PullRequest {",
		"number title url isDraft createdAt updatedAt state merged mergedAt mergeable",
		"author { login __typename ... on User { name } }",
		"labels(first: 100){ nodes { name } }",
		testReviewsSelection,
		"comments(last: 100){ nodes { createdAt body author { login __typename ... on User { name } } } }",
		"reviewThreads(last: 100){ nodes { isResolved comments(last: 1){ nodes { author { login __typename } } } } }",
		"reviewRequests(first: 100){ nodes { requestedReviewer { __typename ... on User { login } } } }",
		testReadyForReviewEventSelection,
		testReviewDismissalsSelection,
		testLatestOpinionatedReviewsSelection,
	}
	for _, fragment := range requiredFragments {
		if !strings.Contains(query.text, fragment) {
			t.Errorf("query text is missing %q, got:\n%s", fragment, query.text)
		}
	}

	forbiddenFragments := []string{
		"pullRequests(", "Team", "commits", "headRefOid",
		"owner-one", "owner-two", "repo-one", "repo-two", "111", "222",
	}
	for _, fragment := range forbiddenFragments {
		if strings.Contains(query.text, fragment) {
			t.Errorf("query text contains %q, got:\n%s", fragment, query.text)
		}
	}

	if aliasCount := strings.Count(query.text, ": repository(owner:"); aliasCount != len(references) {
		t.Errorf("query text has %d aliased repositories, expected %d", aliasCount, len(references))
	}
	spreadCount := strings.Count(query.text, "..."+testFullFragmentName+" }")
	if spreadCount != len(references) {
		t.Errorf("query text spreads the fragment %d times, expected %d", spreadCount, len(references))
	}

	expectedVariables := map[string]any{
		"owner0": "owner-one", "name0": "repo-one", "num0": 111,
		"owner1": "owner-two", "name1": "repo-two", "num1": 222,
	}
	if !reflect.DeepEqual(query.variables, expectedVariables) {
		t.Errorf("variables = %+v, expected %+v", query.variables, expectedVariables)
	}
	if !reflect.DeepEqual(query.aliases, []string{"p0", "p1"}) {
		t.Errorf("aliases = %v, expected [p0 p1]", query.aliases)
	}
	if !reflect.DeepEqual(query.referenceByAlias["p1"], references[1]) {
		t.Errorf("referenceByAlias[p1] = %+v, expected %+v", query.referenceByAlias["p1"], references[1])
	}
}

// Unlike phase 2 under FindOpenPRs, an alias that carries no PR has nothing to fall back to.
func TestGetPRsByRefFailsOnAnUnfetchedPullRequest(t *testing.T) {
	retryPolicy, _ := retryhelpers.SkipAndRecordWaits()

	tests := []struct {
		name            string
		fixture         enrichFixture
		expectedMessage string
	}{
		{
			name:            "null pull request without an error",
			fixture:         enrichFixture{nullPullRequest: true},
			expectedMessage: "error fetching pull request owner-one/repo-one/2: no pull request returned",
		},
		{
			name: "error scoped to the repository",
			fixture: enrichFixture{
				errorType:    "NOT_FOUND",
				errorMessage: "Could not resolve to a Repository",
			},
			expectedMessage: "error fetching pull requests: repository error on alias p1: " +
				"NOT_FOUND Could not resolve to a Repository",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeEnrichTransport{fixtureByNumber: map[int]enrichFixture{2: tt.fixture}}
			testClient := &client{graphql: graphqlClient{transport: transport, retryPolicy: retryPolicy}}

			references := []models.PullRequestRef{
				{Repository: testRepositories[0], Number: 1},
				{Repository: testRepositories[0], Number: 2},
			}
			prs, err := testClient.getPRsByRef(context.Background(), references, false)

			if err == nil {
				t.Fatalf("expected error %q, got %d PRs", tt.expectedMessage, len(prs))
			}
			if !strings.Contains(err.Error(), tt.expectedMessage) {
				t.Errorf("error = %q, expected it to contain %q", err.Error(), tt.expectedMessage)
			}
		})
	}
}

// See [githubclient.spec.md § Oddities](githubclient.spec.md#oddities).
func TestGetPRsFetchesOnlyTheFirstMaxPRsToFetchRefs(t *testing.T) {
	transport := &fakeEnrichTransport{}
	testClient := &client{graphql: graphqlClient{transport: transport, retryPolicy: retry.DefaultPolicy()}}

	references := make([]models.PullRequestRef, MaxPRsToFetch+1)
	for index := range references {
		references[index] = models.PullRequestRef{Repository: testRepositories[0], Number: index + 1}
	}
	if _, err := testClient.GetPRs(context.Background(), references, noTestFilters, PRFetchOptions{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	requestedNumbers := slices.Sorted(slices.Values(slices.Concat(transport.requestedNumbers...)))
	if !reflect.DeepEqual(requestedNumbers, numbersUpTo(MaxPRsToFetch)) {
		t.Errorf("requested PR numbers = %v, expected 1 to %d", requestedNumbers, MaxPRsToFetch)
	}
}

// A snooze suppresses a request for attention, and the merged row this path serves asks for
// nothing, so the same PR cannot show or hide depending on which fetch resolved it.
func TestGetPRsKeepsASnoozedPR(t *testing.T) {
	transport := &fakeEnrichTransport{fixtureByNumber: map[int]enrichFixture{
		1: {comments: []map[string]any{
			commentNodeJSON("snoozer", "/snooze for 3 days", time.Now()),
		}},
	}}
	testClient := &client{graphql: graphqlClient{transport: transport, retryPolicy: retry.DefaultPolicy()}}

	prs, err := testClient.GetPRs(
		context.Background(),
		[]models.PullRequestRef{{Repository: testRepositories[0], Number: 1}},
		noTestFilters,
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prs) != 1 {
		t.Fatalf("got %d PRs, expected the snoozed one to be kept", len(prs))
	}
	if prs[0].SnoozedUntil == nil {
		t.Error("SnoozedUntil = nil, expected the snooze to be parsed off the comments")
	}
}
