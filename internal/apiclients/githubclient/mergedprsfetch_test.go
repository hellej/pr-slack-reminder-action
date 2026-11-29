package githubclient

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/retry"
	"github.com/hellej/pr-slack-reminder-action/internal/config"
	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/loghelpers"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/retryhelpers"
)

const testMergedSinceDay = "2026-08-15"

var testMergedSince = time.Date(2026, 8, 15, 9, 30, 0, 0, time.UTC)

func TestBuildMergedPRsSearchQuery(t *testing.T) {
	query := buildMergedPRsSearchQuery(testRepositories, testMergedSince)

	requiredFragments := []string{
		"query($q0:String!,$q1:String!)",
		"rateLimit { cost remaining limit }",
		"s0: search(query:$q0, type: ISSUE, first: 100){ issueCount nodes { ... on PullRequest {",
		"s1: search(query:$q1, type: ISSUE, first: 100){ issueCount nodes { ... on PullRequest {",
		"number title url createdAt mergedAt",
		"author { login __typename ... on User { name } }",
		"labels(first: 100){ nodes { name } }",
	}
	for _, fragment := range requiredFragments {
		if !strings.Contains(query.text, fragment) {
			t.Errorf("query text is missing %q, got:\n%s", fragment, query.text)
		}
	}

	forbiddenFragments := []string{
		"orderBy", "isDraft", "updatedAt", "commits", "headRefOid", "fragment ",
	}
	for _, fragment := range forbiddenFragments {
		if strings.Contains(query.text, fragment) {
			t.Errorf("query text contains %q, got:\n%s", fragment, query.text)
		}
	}

	expectedVariables := map[string]any{
		"q0": "repo:owner-one/repo-one is:pr is:merged merged:>=" + testMergedSinceDay,
		"q1": "repo:owner-two/repo-two is:pr is:merged merged:>=" + testMergedSinceDay,
	}
	if !reflect.DeepEqual(query.variables, expectedVariables) {
		t.Errorf("variables = %+v, expected %+v", query.variables, expectedVariables)
	}
	if !reflect.DeepEqual(query.aliases, []string{"s0", "s1"}) {
		t.Errorf("aliases = %v, expected [s0 s1]", query.aliases)
	}
	if !reflect.DeepEqual(query.repositoryByAlias["s1"], testRepositories[1]) {
		t.Errorf(
			"repositoryByAlias[s1] = %+v, expected %+v",
			query.repositoryByAlias["s1"], testRepositories[1],
		)
	}
}

// The cutoff qualifier is a day, so a merge time of any hour on that day names the same day.
func TestBuildMergedPRsSearchQueryCutsOffAtDayGranularity(t *testing.T) {
	query := buildMergedPRsSearchQuery(
		testRepositories[:1], time.Date(2026, 8, 15, 23, 59, 59, 0, time.UTC),
	)

	expectedQualifier := "merged:>=" + testMergedSinceDay
	if !strings.HasSuffix(query.variables["q0"].(string), expectedQualifier) {
		t.Errorf("q0 = %q, expected it to end with %q", query.variables["q0"], expectedQualifier)
	}
}

func mergedPullRequestNodeJSON(number int, title, mergedAt string) string {
	return fmt.Sprintf(
		`{"number":%d,"title":%q,"url":"https://github.com/owner-one/repo-one/pull/%d",`+
			`"createdAt":"2026-05-01T12:00:00Z","mergedAt":%q,`+
			`"author":{"login":"user1","__typename":"User","name":"User One"},`+
			`"labels":{"nodes":[{"name":"bug"}]}}`,
		number, title, number, mergedAt,
	)
}

func searchResponseJSON(issueCountByAlias map[string]int, nodesByAlias map[string][]string) string {
	aliasResults := []string{`"rateLimit":{"cost":2,"remaining":4998,"limit":5000}`}
	for _, alias := range []string{"s0", "s1"} {
		nodes, isSet := nodesByAlias[alias]
		if !isSet {
			continue
		}
		aliasResults = append(aliasResults, fmt.Sprintf(
			`%q:{"issueCount":%d,"nodes":[%s]}`,
			alias, issueCountByAlias[alias], strings.Join(nodes, ","),
		))
	}
	return `{"data":{` + strings.Join(aliasResults, ",") + `}}`
}

func TestSearchMergedPRsMapsNodesPerAlias(t *testing.T) {
	transport := &recordingTransport{
		status: 200,
		responseBody: searchResponseJSON(
			map[string]int{"s0": 1, "s1": 1},
			map[string][]string{
				"s0": {mergedPullRequestNodeJSON(1, "First", "2026-08-20T12:00:00Z")},
				"s1": {mergedPullRequestNodeJSON(2, "Second", "2026-08-21T12:00:00Z")},
			},
		),
	}
	testClient := &client{graphql: graphqlClient{transport: transport, retryPolicy: retry.DefaultPolicy()}}

	prResults, err := testClient.searchMergedPRs(
		context.Background(), testRepositories, testMergedSince,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prResults) != 2 {
		t.Fatalf("expected 2 results, got %d", len(prResults))
	}

	mergedAt := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	expected := PullRequest{
		Number:    1,
		Title:     "First",
		HTMLURL:   "https://github.com/owner-one/repo-one/pull/1",
		CreatedAt: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC),
		State:     "closed",
		Merged:    true,
		MergedAt:  &mergedAt,
		Labels:    []string{"bug"},
		Author:    Collaborator{Login: "user1", Name: "User One"},
	}
	if !reflect.DeepEqual(*prResults[0].pr, expected) {
		t.Errorf("pull request = %+v, expected %+v", *prResults[0].pr, expected)
	}
	if prResults[0].repository != testRepositories[0] {
		t.Errorf("repository = %+v, expected %+v", prResults[0].repository, testRepositories[0])
	}
	if prResults[1].repository != testRepositories[1] {
		t.Errorf("repository = %+v, expected %+v", prResults[1].repository, testRepositories[1])
	}
}

func TestSearchMergedPRsLogsTruncatedRepository(t *testing.T) {
	captured := loghelpers.CaptureLog(t)
	transport := &recordingTransport{
		status: 200,
		responseBody: searchResponseJSON(
			map[string]int{"s0": 101, "s1": 100},
			map[string][]string{
				"s0": {mergedPullRequestNodeJSON(1, "First", "2026-08-20T12:00:00Z")},
				"s1": {mergedPullRequestNodeJSON(2, "Second", "2026-08-20T12:00:00Z")},
			},
		),
	}
	testClient := &client{graphql: graphqlClient{transport: transport, retryPolicy: retry.DefaultPolicy()}}

	if _, err := testClient.searchMergedPRs(
		context.Background(), testRepositories, testMergedSince,
	); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	logged := captured.String()
	if !strings.Contains(logged, "owner-one/repo-one") || !strings.Contains(logged, "101") {
		t.Errorf("expected a truncation log line naming owner-one/repo-one and 101, got:\n%s", logged)
	}
	if strings.Contains(logged, "owner-two/repo-two") {
		t.Errorf("expected no truncation log line for the repository at the page size, got:\n%s", logged)
	}
}

func TestSearchMergedPRsFailsOnAnyError(t *testing.T) {
	retryPolicy, _ := retryhelpers.SkipAndRecordWaits()

	tests := []struct {
		name             string
		status           int
		responseBody     string
		expectedErrorMsg string
	}{
		{
			name:   "whole-query error",
			status: 200,
			responseBody: `{"data":null,"errors":[{"type":"RATE_LIMITED",` +
				`"message":"API rate limit exceeded"}]}`,
			expectedErrorMsg: "error fetching merged pull requests: " +
				"query error: RATE_LIMITED API rate limit exceeded",
		},
		{
			name:   "error scoped to one search alias",
			status: 200,
			responseBody: `{"data":null,"errors":[{"type":"EXCESSIVE_PAGINATION","path":["s0"],` +
				`"message":"Requesting 200 records exceeds the first 100 limit"}]}`,
			expectedErrorMsg: "error fetching merged pull requests: repository error on alias s0: " +
				"EXCESSIVE_PAGINATION Requesting 200 records exceeds the first 100 limit",
		},
		{
			name:   "error nested under a search alias",
			status: 200,
			responseBody: `{"data":{"s0":{"nodes":null},"s1":{"nodes":[]}},"errors":[{"type":"FORBIDDEN",` +
				`"path":["s0","nodes"],"message":"Resource not accessible by integration"}]}`,
			expectedErrorMsg: "error fetching merged pull requests: field error on [s0 nodes]: " +
				"FORBIDDEN Resource not accessible by integration",
		},
		{
			name:             "alias missing from the data",
			status:           200,
			responseBody:     searchResponseJSON(map[string]int{"s0": 0}, map[string][]string{"s0": {}}),
			expectedErrorMsg: "error fetching merged pull requests: no data returned for owner-two/repo-two",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &recordingTransport{status: tt.status, responseBody: tt.responseBody}
			testClient := &client{graphql: graphqlClient{transport: transport, retryPolicy: retryPolicy}}

			prResults, err := testClient.searchMergedPRs(
				context.Background(), testRepositories, testMergedSince,
			)

			if err == nil {
				t.Fatalf("expected error %q, got none with %d results", tt.expectedErrorMsg, len(prResults))
			}
			if err.Error() != tt.expectedErrorMsg {
				t.Errorf("error = %q, expected %q", err.Error(), tt.expectedErrorMsg)
			}
		})
	}
}

func mergedNodesSinceJSON(mergedAts ...string) []string {
	nodes := make([]string, len(mergedAts))
	for index, mergedAt := range mergedAts {
		nodes[index] = mergedPullRequestNodeJSON(index+1, fmt.Sprintf("PR %d", index+1), mergedAt)
	}
	return nodes
}

// The day-granularity qualifier returns up to one extra day of merges, so the exact cut is here.
func TestFindRecentlyMergedPRsCutsTheWindowClientSide(t *testing.T) {
	testClient, _ := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": 3},
			map[string][]string{"s0": {
				mergedPullRequestNodeJSON(1, "Merged inside the window", "2026-08-15T10:00:00Z"),
				mergedPullRequestNodeJSON(2, "Merged before the window", "2026-08-15T08:00:00Z"),
				mergedPullRequestNodeJSON(4, "Merged at the window start", "2026-08-15T09:30:00Z"),
				strings.Replace(
					mergedPullRequestNodeJSON(3, "Never merged", ""), `"mergedAt":""`, `"mergedAt":null`, 1,
				),
			}},
		),
		nil,
		retry.DefaultPolicy(),
	)

	prs, err := testClient.FindRecentlyMergedPRs(
		context.Background(), testRepositories[:1], noTestFilters, testMergedSince, nil,
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if numbers := prNumbersOf(prs); !reflect.DeepEqual(numbers, []int{1, 4}) {
		t.Errorf("PR numbers = %v, expected [1 4]", numbers)
	}
}

func TestFindRecentlyMergedPRsKeepsTheNewestUpToTheCap(t *testing.T) {
	if MaxMergedPRsToFetch != 6 {
		t.Fatalf("MaxMergedPRsToFetch = %d, expected 6", MaxMergedPRsToFetch)
	}

	mergedAts := make([]string, MaxMergedPRsToFetch+3)
	for index := range mergedAts {
		mergedAts[index] = fmt.Sprintf("2026-08-16T%02d:00:00Z", index)
	}
	testClient, enrich := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": len(mergedAts)},
			map[string][]string{"s0": mergedNodesSinceJSON(mergedAts...)},
		),
		reviewedAndCommentedFixtures(len(mergedAts), nil),
		retry.DefaultPolicy(),
	)

	prs, err := testClient.FindRecentlyMergedPRs(
		context.Background(), testRepositories[:1], noTestFilters, testMergedSince, nil,
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedNumbers := make([]int, MaxMergedPRsToFetch)
	for index := range expectedNumbers {
		expectedNumbers[index] = len(mergedAts) - index
	}
	if numbers := prNumbersOf(prs); !reflect.DeepEqual(numbers, expectedNumbers) {
		t.Errorf("PR numbers = %v, expected %v", numbers, expectedNumbers)
	}
	// The enrichment is handed the capped set, never the whole search result.
	if !reflect.DeepEqual(enrich.requestedNumbers, [][]int{expectedNumbers}) {
		t.Errorf("enriched %v, expected one request for %v", enrich.requestedNumbers, expectedNumbers)
	}
}

func prNumbersOf(prs []PR) []int {
	numbers := make([]int, len(prs))
	for index, pr := range prs {
		numbers[index] = pr.GetNumber()
	}
	return numbers
}

func noTestFilters(models.Repository) config.Filters {
	return config.Filters{}
}

func TestFindRecentlyMergedPRsAppliesFilters(t *testing.T) {
	excludedNode := fmt.Sprintf(
		`{"number":1,"title":"Bump the SDK","url":"https://github.com/owner-one/repo-one/pull/1",`+
			`"createdAt":"2026-05-01T12:00:00Z","mergedAt":"2026-08-20T12:00:00Z",`+
			`"author":{"login":"dependabot","__typename":"User","name":"Dependabot"},`+
			`"labels":{"nodes":[{"name":%q}]}}`, "dependencies",
	)
	keptNode := mergedPullRequestNodeJSON(2, "Add pagination", "2026-08-20T13:00:00Z")

	tests := []struct {
		name    string
		filters config.Filters
	}{
		{name: "ignored label", filters: config.Filters{IgnoredLabels: []string{"dependencies"}}},
		{name: "label allow list", filters: config.Filters{Labels: []string{"bug"}}},
		{name: "ignored author", filters: config.Filters{IgnoredAuthors: []string{"dependabot"}}},
		{name: "author allow list", filters: config.Filters{Authors: []string{"user1"}}},
		{name: "ignored title term", filters: config.Filters{IgnoredTerms: []string{"Bump"}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testClient, _ := mergedFetchClient(
				searchResponseJSON(
					map[string]int{"s0": 2},
					map[string][]string{"s0": {excludedNode, keptNode}},
				),
				nil,
				retry.DefaultPolicy(),
			)

			prs, err := testClient.FindRecentlyMergedPRs(
				context.Background(),
				testRepositories[:1],
				func(models.Repository) config.Filters { return tt.filters },
				testMergedSince,
				nil,
				PRFetchOptions{},
			)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if numbers := prNumbersOf(prs); !reflect.DeepEqual(numbers, []int{2}) {
				t.Errorf("PR numbers = %v, expected [2]", numbers)
			}
		})
	}
}

// The merged fetch runs a search and then an enrichment, two differently shaped requests.
type mergedFetchTransport struct {
	searchResponse string
	enrich         *fakeEnrichTransport
}

func (t *mergedFetchTransport) Post(
	ctx context.Context, body []byte,
) (int, json.RawMessage, error) {
	if strings.Contains(string(body), "type: ISSUE") {
		return 200, json.RawMessage(t.searchResponse), nil
	}
	return t.enrich.Post(ctx, body)
}

func mergedFetchClient(
	searchResponse string, fixtureByNumber map[int]enrichFixture, retryPolicy retry.Policy,
) (*client, *fakeEnrichTransport) {
	enrich := &fakeEnrichTransport{fixtureByNumber: fixtureByNumber}
	transport := &mergedFetchTransport{searchResponse: searchResponse, enrich: enrich}
	return &client{graphql: graphqlClient{transport: transport, retryPolicy: retryPolicy}}, enrich
}

// The fixture PR is snoozed as well: the merged list keeps it, since a merged row asks for nothing.
func TestFindRecentlyMergedPRsCarriesReviewersAndKeepsASnoozedPR(t *testing.T) {
	testClient, _ := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": 1},
			map[string][]string{"s0": mergedNodesSinceJSON("2026-08-20T12:00:00Z")},
		),
		map[int]enrichFixture{1: {
			reviews:                  []map[string]any{reviewNodeJSON("APPROVED", "approver-one")},
			latestOpinionatedReviews: []map[string]any{reviewNodeJSON("APPROVED", "approver-one")},
			comments: []map[string]any{
				commentNodeJSON("commenter-one", "nice", time.Now()),
				commentNodeJSON("snoozer", "/snooze for 3 days", time.Now()),
			},
		}},
		retry.DefaultPolicy(),
	)

	prs, err := testClient.FindRecentlyMergedPRs(
		context.Background(), testRepositories[:1], noTestFilters, testMergedSince, nil,
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prs) != 1 {
		t.Fatalf("expected 1 PR, got %d", len(prs))
	}
	assertLogins(t, "approvers", prs[0].ApprovedByUsers, []string{"approver-one"})
	assertLogins(t, "commenters", prs[0].CommentedByUsers, []string{"commenter-one", "snoozer"})

	expectedMergedAt := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	if mergedAt := prs[0].GetMergedAt(); mergedAt == nil || !mergedAt.Equal(expectedMergedAt) {
		t.Errorf("MergedAt = %v, expected %v: enrichment keeps the search's merge data", mergedAt, expectedMergedAt)
	}
	if prs[0].SnoozedUntil == nil {
		t.Error("SnoozedUntil = nil, expected the snooze to be parsed off the comments")
	}
}

// A reviewer query must not take down a canvas-enabled run.
func TestFindRecentlyMergedPRsDegradesWhenEnrichmentFails(t *testing.T) {
	retryPolicy, _ := retryhelpers.SkipAndRecordWaits()
	logOutput := loghelpers.CaptureLog(t)

	testClient, _ := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": 2},
			map[string][]string{"s0": mergedNodesSinceJSON(
				"2026-08-20T12:00:00Z", "2026-08-21T12:00:00Z",
			)},
		),
		map[int]enrichFixture{1: {requestStatus: 500}},
		retryPolicy,
	)

	prs, err := testClient.FindRecentlyMergedPRs(
		context.Background(), testRepositories[:1], noTestFilters, testMergedSince, nil,
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if numbers := prNumbersOf(prs); !reflect.DeepEqual(numbers, []int{2, 1}) {
		t.Fatalf("PR numbers = %v, expected [2 1]", numbers)
	}
	if prs[0].ApprovedByUsers != nil || prs[0].CommentedByUsers != nil {
		t.Errorf("expected no reviewers after a failed enrichment, got %+v", prs[0])
	}
	if prs[0].HasCompleteReviewerInfo || prs[1].HasCompleteReviewerInfo {
		t.Error("HasCompleteReviewerInfo = true, expected false after a failed enrichment")
	}
	if !strings.Contains(logOutput.String(), "status 500") {
		t.Errorf("expected the enrichment failure to be logged, got:\n%s", logOutput.String())
	}
}

func cachedMergedPR(number int, title string) PR {
	return PR{
		PullRequest:             &PullRequest{Number: number, Title: title, Merged: true},
		Repository:              testRepositories[0],
		ApprovedByUsers:         []Collaborator{{Login: "cached-approver"}},
		HasCompleteReviewerInfo: true,
	}
}

// The live check reads the log for an enrichment, so not even its log line may appear.
func TestFindRecentlyMergedPRsSendsNoEnrichmentWhenEveryResultIsCached(t *testing.T) {
	logOutput := loghelpers.CaptureLog(t)
	testClient, enrich := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": 2},
			map[string][]string{"s0": mergedNodesSinceJSON("2026-08-20T12:00:00Z", "2026-08-21T12:00:00Z")},
		),
		nil,
		retry.DefaultPolicy(),
	)

	prs, err := testClient.FindRecentlyMergedPRs(
		context.Background(), testRepositories[:1], noTestFilters, testMergedSince,
		[]PR{cachedMergedPR(1, "Cached PR 1"), cachedMergedPR(2, "Cached PR 2")},
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if numbers := prNumbersOf(prs); !reflect.DeepEqual(numbers, []int{2, 1}) {
		t.Errorf("PR numbers = %v, expected [2 1]", numbers)
	}
	if len(enrich.requestedNumbers) != 0 {
		t.Errorf("enriched %v, expected no enrichment request", enrich.requestedNumbers)
	}
	if strings.Contains(logOutput.String(), "Fetching pull request reviews and comments") {
		t.Errorf("expected no enrichment logged, got:\n%s", logOutput.String())
	}
}

func TestFindRecentlyMergedPRsMatchesTheCacheByRepositoryAndNumber(t *testing.T) {
	testClient, enrich := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": 1},
			map[string][]string{"s0": mergedNodesSinceJSON("2026-08-20T12:00:00Z")},
		),
		reviewedAndCommentedFixtures(1, nil),
		retry.DefaultPolicy(),
	)
	otherRepositoryPR := cachedMergedPR(1, "Cached PR 1 of another repository")
	otherRepositoryPR.Repository = testRepositories[1]

	prs, err := testClient.FindRecentlyMergedPRs(
		context.Background(), testRepositories[:1], noTestFilters, testMergedSince,
		[]PR{otherRepositoryPR},
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prs) != 1 || prs[0].GetTitle() != "PR 1" {
		t.Errorf("got %+v, expected the searched PR 1, enriched", prs)
	}
	if !reflect.DeepEqual(enrich.requestedNumbers, [][]int{{1}}) {
		t.Errorf("enriched %v, expected one request for [1]", enrich.requestedNumbers)
	}
}

func TestFindRecentlyMergedPRsKeepsCachedPRsWhenEnrichingTheRestFails(t *testing.T) {
	retryPolicy, _ := retryhelpers.SkipAndRecordWaits()
	testClient, _ := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": 2},
			map[string][]string{"s0": mergedNodesSinceJSON("2026-08-20T12:00:00Z", "2026-08-21T12:00:00Z")},
		),
		map[int]enrichFixture{1: {requestStatus: 500}},
		retryPolicy,
	)
	cachedPR := cachedMergedPR(2, "Cached PR 2")

	prs, err := testClient.FindRecentlyMergedPRs(
		context.Background(), testRepositories[:1], noTestFilters, testMergedSince, []PR{cachedPR},
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prs) != 2 {
		t.Fatalf("expected 2 PRs, got %d", len(prs))
	}
	if !reflect.DeepEqual(prs[0], cachedPR) {
		t.Errorf("PR 2 = %+v, expected the cached PR as saved", prs[0])
	}
	if prs[1].GetNumber() != 1 || prs[1].ApprovedByUsers != nil || prs[1].HasCompleteReviewerInfo {
		t.Errorf("PR 1 = %+v, expected it without reviewer info", prs[1])
	}
}

// 30 merges: past MaxMergedPRsToFetch, and past one enrichment batch of 25.
func TestFindPRsMergedSinceEnrichesEveryMergeInTheWindow(t *testing.T) {
	mergedAts := make([]string, 30)
	for index := range mergedAts {
		mergedAts[index] = fmt.Sprintf("2026-08-16T%02d:%02d:00Z", index/2, 30*(index%2))
	}
	mergedBeforeTheWindow := mergedPullRequestNodeJSON(31, "Merged before the window", "2026-08-15T08:00:00Z")
	testClient, enrich := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": len(mergedAts) + 1},
			map[string][]string{"s0": append(mergedNodesSinceJSON(mergedAts...), mergedBeforeTheWindow)},
		),
		reviewedAndCommentedFixtures(len(mergedAts), nil),
		retry.DefaultPolicy(),
	)

	prs, err := testClient.FindPRsMergedSince(
		context.Background(), testRepositories[:1], noTestFilters, testMergedSince,
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedNumbersNewestFirst := numbersUpTo(len(mergedAts))
	slices.Reverse(expectedNumbersNewestFirst)
	assertPRNumbers(t, prs, expectedNumbersNewestFirst)
	for _, pr := range prs {
		if !pr.HasCompleteReviewerInfo {
			t.Errorf("PR %d has no complete reviewer info, expected every PR enriched", pr.GetNumber())
		}
	}
	batchSizes := utilities.Map(enrich.requestedNumbers, func(batch []int) int { return len(batch) })
	slices.Sort(batchSizes)
	if !reflect.DeepEqual(batchSizes, []int{5, 25}) {
		t.Errorf("enrichment batch sizes = %v, expected [5 25]", batchSizes)
	}
}

func TestFindPRsMergedSinceAppliesFilters(t *testing.T) {
	testClient, _ := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": 2},
			map[string][]string{"s0": mergedNodesSinceJSON("2026-08-20T12:00:00Z", "2026-08-21T12:00:00Z")},
		),
		nil,
		retry.DefaultPolicy(),
	)

	prs, err := testClient.FindPRsMergedSince(
		context.Background(),
		testRepositories[:1],
		func(models.Repository) config.Filters { return config.Filters{IgnoredTerms: []string{"PR 2"}} },
		testMergedSince,
		PRFetchOptions{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if numbers := prNumbersOf(prs); !reflect.DeepEqual(numbers, []int{1}) {
		t.Errorf("PR numbers = %v, expected [1]", numbers)
	}
}

// Unlike FindRecentlyMergedPRs, which falls back to rows without reviewers: a median over
// unenriched PRs would be wrong.
func TestFindPRsMergedSinceFailsWhenEnrichmentFails(t *testing.T) {
	retryPolicy, _ := retryhelpers.SkipAndRecordWaits()
	testClient, _ := mergedFetchClient(
		searchResponseJSON(
			map[string]int{"s0": 2},
			map[string][]string{"s0": mergedNodesSinceJSON("2026-08-20T12:00:00Z", "2026-08-21T12:00:00Z")},
		),
		map[int]enrichFixture{1: {requestStatus: 500}},
		retryPolicy,
	)

	prs, err := testClient.FindPRsMergedSince(
		context.Background(), testRepositories[:1], noTestFilters, testMergedSince,
		PRFetchOptions{},
	)
	if err == nil || !strings.Contains(err.Error(), "status 500") {
		t.Fatalf("error = %v with %d PRs, expected the enrichment failure", err, len(prs))
	}
}

func TestFindPRsMergedSinceFailsWhenTheSearchFails(t *testing.T) {
	transport := &recordingTransport{
		status:       200,
		responseBody: `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`,
	}
	testClient := &client{graphql: graphqlClient{transport: transport, retryPolicy: retry.DefaultPolicy()}}

	_, err := testClient.FindPRsMergedSince(
		context.Background(), testRepositories, noTestFilters, testMergedSince,
		PRFetchOptions{},
	)
	if err == nil || !strings.Contains(err.Error(), "error fetching merged pull requests") {
		t.Errorf("error = %v, expected the search failure", err)
	}
}
