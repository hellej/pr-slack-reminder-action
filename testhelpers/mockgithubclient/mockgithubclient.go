package mockgithubclient

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v78/github"
	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/githubclient"
	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/retry"
	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/state"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
)

type MockGitHubClientOptions struct {
	PRsByNumber                          map[int]*github.PullRequest
	ErrByPRNumber                        map[int]error
	PRs                                  []*github.PullRequest
	PRsByRepo                            map[string][]*github.PullRequest
	MergedPRs                            []*github.PullRequest
	MergedPRsByRepo                      map[string][]*github.PullRequest
	MergedPRsSearchError                 error // fails the merged PR search only
	ListPRsResponseStatus                int
	ReviewsByPRNumber                    map[int][]*github.PullRequestReview
	TimelineCommentsByPRNumber           map[int][]*github.IssueComment
	RequestedReviewerLoginsByPRNumber    map[int][]string
	FirstReadyForReviewEventAtByPRNumber map[int]time.Time
	ReviewDismissalsByPRNumber           map[int][]ReviewDismissal
	// Each answers its PRs' check status with one required check run that failed, passed or is
	// in progress. Any other PR gets a null rollup: unknown
	FailingRequiredCheckPRNumbers []int
	PassingRequiredCheckPRNumbers []int
	PendingRequiredCheckPRNumbers []int
	CheckStatusError              error // fails the check status request only
	// Each answers a FORBIDDEN field error on its PR's statusCheckRollup, as a token lacking
	// checks: read gets in a private repository
	CheckStatusForbiddenPRNumbers []int
	// Each answers its PR's mergeable as CONFLICTING. Any other PR's node leaves mergeable out,
	// which githubclient reads as not conflicting
	ConflictingPRNumbers []int
	// A PR in this list answers isInMergeQueue true, any other PR false, once the query selects
	// the field
	InMergeQueuePRNumbers []int
	PRServiceError        error
	IssueServiceError     error
	MockPreviousState     *state.State
	ListArtifactsError    error
	DownloadArtifactError error
	Recording             *FetchRecording
}

// Counts the open and merged PR fetches a run made, so a test can pin that each one goes out
// once whatever the run renders from it. GetPRsRequests, EnrichmentRequests and
// CheckStatusRequests get one entry per request, so a skipped call shows up as no entry at all.
// Each fetches in batches of 25 refs over its own goroutines, so every write takes the lock.
type FetchRecording struct {
	mutex               sync.Mutex
	OpenPRFetches       int
	MergedPRFetches     int
	GetPRsRequests      [][]models.PullRequestRef
	EnrichmentRequests  [][]models.PullRequestRef
	CheckStatusRequests [][]models.PullRequestRef
	// One entry per merged search request: its qN search query strings, in alias order
	MergedPRSearchQueries  [][]string
	StateArtifactDownloads int
}

func (r *FetchRecording) recordGetPRsRequest(references []models.PullRequestRef) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.GetPRsRequests = append(r.GetPRsRequests, references)
}

func (r *FetchRecording) recordEnrichmentRequest(references []models.PullRequestRef) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.EnrichmentRequests = append(r.EnrichmentRequests, references)
}

func (r *FetchRecording) recordCheckStatusRequest(references []models.PullRequestRef) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.CheckStatusRequests = append(r.CheckStatusRequests, references)
}

func (r *FetchRecording) recordOpenPRFetch() {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.OpenPRFetches++
}

func (r *FetchRecording) recordMergedPRFetch(searchQueries []string) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.MergedPRFetches++
	r.MergedPRSearchQueries = append(r.MergedPRSearchQueries, searchQueries)
}

func (r *FetchRecording) recordStateArtifactDownload() {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.StateArtifactDownloads++
}

func MakeMockGitHubClientGetter(
	opts MockGitHubClientOptions,
) func(token, tokenForState string, isReadingAssignees bool) githubclient.Client {
	return func(token, tokenForState string, isReadingAssignees bool) githubclient.Client {
		mockHTTPClient := &mockHTTPClient{
			response: &http.Response{
				StatusCode: 200,
			},
			mockPreviousState: opts.MockPreviousState,
		}
		mockActionsService := &mockActionsService{
			response: &github.Response{
				Response: &http.Response{
					StatusCode: 200,
				},
			},
			listErr:           opts.ListArtifactsError,
			downloadErr:       opts.DownloadArtifactError,
			mockPreviousState: opts.MockPreviousState,
			recording:         opts.Recording,
		}
		return githubclient.NewClient(
			mockHTTPClient,
			mockActionsService,
			NewGraphQLTransport(opts),
			retry.DefaultPolicy(),
			isReadingAssignees,
		)
	}
}

func NewReview(login, name, state string, userType ...string) *github.PullRequestReview {
	return &github.PullRequestReview{
		User:        newUser(login, name, userType...),
		State:       github.Ptr(state),
		SubmittedAt: &github.Timestamp{Time: time.Now().Add(-time.Hour)},
	}
}

func NewTimelineComment(login, name, body string, createdAt time.Time, userType ...string) *github.IssueComment {
	return &github.IssueComment{
		User:      newUser(login, name, userType...),
		Body:      github.Ptr(body),
		CreatedAt: &github.Timestamp{Time: createdAt},
	}
}

// A ReviewDismissedEvent: go-github has no type for the GraphQL timeline node.
type ReviewDismissal struct {
	PreviousReviewState string
	Reviewer            *github.User
}

func NewDismissedApproval(login, name string, userType ...string) ReviewDismissal {
	return ReviewDismissal{PreviousReviewState: "APPROVED", Reviewer: newUser(login, name, userType...)}
}

func newUser(login, name string, userType ...string) *github.User {
	var t *string
	if len(userType) > 0 && userType[0] != "" {
		t = github.Ptr(userType[0])
	}
	return &github.User{
		Login: github.Ptr(login),
		Name:  github.Ptr(name),
		Type:  t,
	}
}

// Renders the fixture options into GraphQL responses. The phase is read off the query text, and
// each alias is bound from the request variables: rN to ownerN/nameN, pN to ownerN/nameN/numN,
// sN to the repository named in the qN search query string.
type GraphQLTransport struct {
	opts MockGitHubClientOptions
}

func NewGraphQLTransport(opts MockGitHubClientOptions) GraphQLTransport {
	return GraphQLTransport{opts: opts}
}

func (t GraphQLTransport) Post(ctx context.Context, body []byte) (int, json.RawMessage, error) {
	var request struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		return 0, nil, err
	}
	if strings.Contains(request.Query, "pullRequests(") {
		return t.openPRsResponse(request.Variables)
	}
	// The check status query selects a PR by number too, so it is told apart first.
	if strings.Contains(request.Query, "statusCheckRollup") {
		return t.checkStatusResponse(request.Variables)
	}
	if strings.Contains(request.Query, "pullRequest(number:") {
		t.recordPullRequestsRequest(request.Query, request.Variables)
		return t.enrichedPRsResponse(request.Variables, optionalFieldsSelectedBy(request.Query))
	}
	if strings.Contains(request.Query, "search(") {
		return t.mergedPRsResponse(request.Variables)
	}
	return 0, nil, errors.New("unrecognized GraphQL query: " + request.Query)
}

func (t GraphQLTransport) recordPullRequestsRequest(query string, variables map[string]any) {
	if t.opts.Recording == nil {
		return
	}
	references := pullRequestReferences(variables)
	if isGetPRsQuery(query) {
		t.opts.Recording.recordGetPRsRequest(references)
		return
	}
	t.opts.Recording.recordEnrichmentRequest(references)
}

type renderedResponse struct {
	Data   map[string]any  `json:"data"`
	Errors []renderedError `json:"errors,omitempty"`
}

type renderedError struct {
	Type    string `json:"type,omitempty"`
	Path    []any  `json:"path"`
	Message string `json:"message"`
}

const notFoundStatus = 404

// A 404 renders NOT_FOUND on the aliases of the repositories that have no PRs fixture; any other
// non-200 status fails the whole request at the transport level.
func (t GraphQLTransport) openPRsResponse(variables map[string]any) (int, json.RawMessage, error) {
	if t.opts.Recording != nil {
		t.opts.Recording.recordOpenPRFetch()
	}
	status := cmp.Or(t.opts.ListPRsResponseStatus, http.StatusOK)
	if status != http.StatusOK && status != notFoundStatus {
		body, err := json.Marshal(map[string]string{"message": errorMessage(t.opts.PRServiceError)})
		return status, body, err
	}

	response := renderedResponse{Data: map[string]any{"rateLimit": rateLimitJSON()}}
	for index, repoName := range postedRepositoryNames(variables) {
		alias := fmt.Sprintf("r%d", index)
		if status == notFoundStatus && !t.hasOpenPRsFixture(repoName) {
			response.Data[alias] = nil
			response.Errors = append(response.Errors, renderedError{
				Type:    "NOT_FOUND",
				Path:    []any{alias},
				Message: errorMessage(t.opts.PRServiceError),
			})
			continue
		}
		response.Data[alias] = map[string]any{
			"pullRequests": connectionJSON(utilities.Map(t.openPRs(repoName), openPullRequestNodeJSON)),
		}
	}
	return marshalResponse(response)
}

// An ErrByPRNumber entry renders as a PR-level error, a reference with no PR fixture as a
// PR-level NOT_FOUND, and an IssueServiceError as a field error on every PR's comments connection.
func (t GraphQLTransport) enrichedPRsResponse(
	variables map[string]any, selected optionalFields,
) (int, json.RawMessage, error) {
	response := renderedResponse{Data: map[string]any{"rateLimit": rateLimitJSON()}}
	for index, ref := range postedPullRequestRefs(variables) {
		alias := fmt.Sprintf("p%d", index)
		if err, hasError := t.opts.ErrByPRNumber[ref.number]; hasError {
			response.Data[alias] = map[string]any{"pullRequest": nil}
			response.Errors = append(response.Errors, renderedError{
				Path: []any{alias, "pullRequest"}, Message: err.Error(),
			})
			continue
		}
		pr := t.findPullRequest(ref)
		if pr == nil {
			response.Data[alias] = map[string]any{"pullRequest": nil}
			response.Errors = append(response.Errors, renderedError{
				Type: "NOT_FOUND",
				Path: []any{alias, "pullRequest"},
				Message: fmt.Sprintf(
					"Could not resolve to a PullRequest with the number of %d.", ref.number,
				),
			})
			continue
		}
		response.Data[alias] = map[string]any{"pullRequest": t.enrichedPullRequestNodeJSON(
			pr, ref.number, selected,
		)}
		if t.opts.IssueServiceError != nil {
			response.Errors = append(response.Errors, renderedError{
				Type:    "RESOURCE_LIMITS_EXCEEDED",
				Path:    []any{alias, "pullRequest", "comments"},
				Message: t.opts.IssueServiceError.Error(),
			})
		}
	}
	return marshalResponse(response)
}

// The merged PR search has its own failure knob: a canvas refresh fetches merged PRs and open
// PRs separately, and only one of the two failing is the interesting case. It fails with a 403,
// since githubclient waits seconds before retrying a 5xx.
func (t GraphQLTransport) mergedPRsResponse(variables map[string]any) (int, json.RawMessage, error) {
	if t.opts.Recording != nil {
		t.opts.Recording.recordMergedPRFetch(searchQueries(variables))
	}
	if t.opts.MergedPRsSearchError != nil {
		body, err := json.Marshal(
			map[string]string{"message": t.opts.MergedPRsSearchError.Error()},
		)
		return http.StatusForbidden, body, err
	}

	response := renderedResponse{Data: map[string]any{"rateLimit": rateLimitJSON()}}
	for index, repoName := range searchedRepositoryNames(variables) {
		mergedPRs := t.mergedPRs(repoName)
		response.Data[fmt.Sprintf("s%d", index)] = map[string]any{
			"issueCount": len(mergedPRs),
			"nodes":      utilities.Map(mergedPRs, mergedPullRequestNodeJSON),
		}
	}
	return marshalResponse(response)
}

// Fails with a 403, as the merged search does, since githubclient waits seconds before retrying a
// 5xx.
func (t GraphQLTransport) checkStatusResponse(variables map[string]any) (int, json.RawMessage, error) {
	if t.opts.Recording != nil {
		t.opts.Recording.recordCheckStatusRequest(pullRequestReferences(variables))
	}
	if t.opts.CheckStatusError != nil {
		body, err := json.Marshal(map[string]string{"message": t.opts.CheckStatusError.Error()})
		return http.StatusForbidden, body, err
	}

	response := renderedResponse{Data: map[string]any{"rateLimit": rateLimitJSON()}}
	for index, ref := range postedPullRequestRefs(variables) {
		alias := fmt.Sprintf("p%d", index)
		if slices.Contains(t.opts.CheckStatusForbiddenPRNumbers, ref.number) {
			response.Data[alias] = map[string]any{"pullRequest": map[string]any{
				"number": ref.number, "statusCheckRollup": nil,
			}}
			response.Errors = append(response.Errors, renderedError{
				Type:    "FORBIDDEN",
				Path:    []any{alias, "pullRequest", "statusCheckRollup"},
				Message: "Resource not accessible by integration",
			})
			continue
		}
		response.Data[alias] = map[string]any{"pullRequest": map[string]any{
			"number":            ref.number,
			"statusCheckRollup": t.statusCheckRollupJSON(ref.number),
		}}
	}
	return marshalResponse(response)
}

func (t GraphQLTransport) statusCheckRollupJSON(number int) any {
	switch {
	case slices.Contains(t.opts.FailingRequiredCheckPRNumbers, number):
		return requiredCheckRunRollupJSON("COMPLETED", "FAILURE")
	case slices.Contains(t.opts.PassingRequiredCheckPRNumbers, number):
		return requiredCheckRunRollupJSON("COMPLETED", "SUCCESS")
	case slices.Contains(t.opts.PendingRequiredCheckPRNumbers, number):
		return requiredCheckRunRollupJSON("IN_PROGRESS", nil)
	}
	return nil
}

func requiredCheckRunRollupJSON(status string, conclusion any) map[string]any {
	return map[string]any{"contexts": map[string]any{
		"pageInfo": map[string]any{"hasNextPage": false},
		"nodes": []map[string]any{{
			"__typename": "CheckRun", "status": status, "conclusion": conclusion, "isRequired": true,
		}},
	}}
}

func (t GraphQLTransport) mergedPRs(repoName string) []*github.PullRequest {
	if t.opts.MergedPRsByRepo != nil {
		return t.opts.MergedPRsByRepo[repoName]
	}
	return t.opts.MergedPRs
}

func (t GraphQLTransport) openPRs(repoName string) []*github.PullRequest {
	if t.opts.PRsByRepo != nil {
		return t.opts.PRsByRepo[repoName]
	}
	return t.opts.PRs
}

func (t GraphQLTransport) hasOpenPRsFixture(repoName string) bool {
	if t.opts.PRsByRepo != nil {
		_, isConfigured := t.opts.PRsByRepo[repoName]
		return isConfigured
	}
	return len(t.opts.PRs) > 0
}

// PR scalars come from PRsByNumber when it is set, and from the listing fixtures otherwise. The
// merged fixtures are searched too, since the merged fetch enriches what its search returned.
func (t GraphQLTransport) findPullRequest(ref pullRequestRef) *github.PullRequest {
	if pr, isSet := t.opts.PRsByNumber[ref.number]; isSet {
		return pr
	}
	hasNumber := func(pr *github.PullRequest) bool { return pr.GetNumber() == ref.number }
	if pr, isFound := utilities.Find(t.openPRs(ref.repoName), hasNumber); isFound {
		return pr
	}
	pr, _ := utilities.Find(t.mergedPRs(ref.repoName), hasNumber)
	return pr
}

// GetPRs selects state, merged and labels alongside the scalars both phases share.
func (t GraphQLTransport) enrichedPullRequestNodeJSON(
	pr *github.PullRequest, number int, selected optionalFields,
) map[string]any {
	node := pullRequestScalarsJSON(pr)
	node["number"] = number
	node["state"] = pullRequestNodeState(pr)
	node["merged"] = pr.GetMerged()
	node["mergedAt"] = mergedAtJSON(pr)
	node["labels"] = labelsJSON(pr)
	node["reviews"] = connectionJSON(utilities.Map(t.opts.ReviewsByPRNumber[number], reviewNodeJSON))
	node["comments"] = t.commentsJSON(number)
	node["reviewRequests"] = connectionJSON(
		utilities.Map(t.opts.RequestedReviewerLoginsByPRNumber[number], reviewRequestNodeJSON),
	)
	node["timelineItems"] = t.readyForReviewEventsJSON(number)
	node["reviewDismissals"] = connectionJSON(
		utilities.Map(t.opts.ReviewDismissalsByPRNumber[number], reviewDismissedEventNodeJSON),
	)
	if slices.Contains(t.opts.ConflictingPRNumbers, number) {
		node["mergeable"] = "CONFLICTING"
	}
	if selected.isInMergeQueue {
		node["isInMergeQueue"] = slices.Contains(t.opts.InMergeQueuePRNumbers, number)
	}
	if selected.latestOpinionatedReviews {
		node["latestOpinionatedReviews"] = connectionJSON(utilities.Map(
			latestOpinionatedReviews(t.opts.ReviewsByPRNumber[number]), latestOpinionatedReviewNodeJSON,
		))
	}
	if selected.assignedActors {
		node["assignedActors"] = connectionJSON(utilities.Map(pr.Assignees, assignedActorNodeJSON))
	}
	return node
}

// Emulates GitHub: each user's latest review that is neither COMMENTED nor PENDING, leaving out a
// user whose latest such review is DISMISSED. Bots are kept. Of two such reviews at the same time,
// the later one in the fixture list wins.
func latestOpinionatedReviews(reviews []*github.PullRequestReview) []*github.PullRequestReview {
	opinionatedReviews := utilities.Filter(reviews, isOpinionatedReview)
	latestReviews := []*github.PullRequestReview{}
	for index, review := range opinionatedReviews {
		if !isSupersededBySameUser(opinionatedReviews, index) {
			latestReviews = append(latestReviews, review)
		}
	}
	return utilities.Filter(latestReviews, func(review *github.PullRequestReview) bool {
		return review.GetState() != "DISMISSED"
	})
}

func isOpinionatedReview(review *github.PullRequestReview) bool {
	return review.GetState() != "COMMENTED" && review.GetState() != "PENDING"
}

func isSupersededBySameUser(reviews []*github.PullRequestReview, index int) bool {
	review := reviews[index]
	for otherIndex, other := range reviews {
		if otherIndex == index || other.GetUser().GetLogin() != review.GetUser().GetLogin() {
			continue
		}
		submittedAt, otherSubmittedAt := review.GetSubmittedAt().Time, other.GetSubmittedAt().Time
		isSameTimeButLaterInFixtureList := otherSubmittedAt.Equal(submittedAt) && otherIndex > index
		if otherSubmittedAt.After(submittedAt) || isSameTimeButLaterInFixtureList {
			return true
		}
	}
	return false
}

// A PR with no entry was never marked ready for review, which GitHub reports as no nodes.
func (t GraphQLTransport) readyForReviewEventsJSON(number int) map[string]any {
	readyAt, isMarkedReady := t.opts.FirstReadyForReviewEventAtByPRNumber[number]
	if !isMarkedReady {
		return connectionJSON([]map[string]any{})
	}
	return connectionJSON([]map[string]any{{"createdAt": readyAt}})
}

func pullRequestNodeState(pr *github.PullRequest) string {
	if pr.GetMerged() {
		return "MERGED"
	}
	if pr.GetState() == "closed" {
		return "CLOSED"
	}
	return "OPEN"
}

// The failed connection comes back null.
func (t GraphQLTransport) commentsJSON(number int) any {
	if t.opts.IssueServiceError != nil {
		return nil
	}
	return connectionJSON(utilities.Map(t.opts.TimelineCommentsByPRNumber[number], commentNodeJSON))
}

func openPullRequestNodeJSON(pr *github.PullRequest) map[string]any {
	node := pullRequestScalarsJSON(pr)
	node["labels"] = labelsJSON(pr)
	return node
}

// The search selects neither isDraft nor updatedAt.
func mergedPullRequestNodeJSON(pr *github.PullRequest) map[string]any {
	return map[string]any{
		"number":    pr.GetNumber(),
		"title":     pr.GetTitle(),
		"url":       pr.GetHTMLURL(),
		"createdAt": pr.GetCreatedAt().Time,
		"mergedAt":  mergedAtJSON(pr),
		"author":    authorNodeJSON(pr.GetUser()),
		"labels":    labelsJSON(pr),
	}
}

// A PR fixture with no merge timestamp renders the null GitHub returns for an unmerged PR.
func mergedAtJSON(pr *github.PullRequest) any {
	if pr.MergedAt == nil {
		return nil
	}
	return pr.MergedAt.Time
}

func labelsJSON(pr *github.PullRequest) map[string]any {
	return connectionJSON(utilities.Map(pr.Labels, labelNodeJSON))
}

func pullRequestScalarsJSON(pr *github.PullRequest) map[string]any {
	return map[string]any{
		"number":    pr.GetNumber(),
		"title":     pr.GetTitle(),
		"url":       pr.GetHTMLURL(),
		"isDraft":   pr.GetDraft(),
		"createdAt": pr.GetCreatedAt().Time,
		"updatedAt": pr.GetUpdatedAt().Time,
		"author":    authorNodeJSON(pr.GetUser()),
	}
}

func labelNodeJSON(label *github.Label) map[string]any {
	return map[string]any{"name": label.GetName()}
}

// go-github's review has no CreatedAt, so SubmittedAt stands in for both times.
func reviewNodeJSON(review *github.PullRequestReview) map[string]any {
	return map[string]any{
		"state":       review.GetState(),
		"submittedAt": review.GetSubmittedAt().Time,
		"createdAt":   review.GetSubmittedAt().Time,
		"author":      authorNodeJSON(review.GetUser()),
	}
}

func latestOpinionatedReviewNodeJSON(review *github.PullRequestReview) map[string]any {
	return map[string]any{"state": review.GetState(), "author": authorNodeJSON(review.GetUser())}
}

func reviewDismissedEventNodeJSON(dismissal ReviewDismissal) map[string]any {
	return map[string]any{
		"previousReviewState": dismissal.PreviousReviewState,
		"review":              map[string]any{"author": authorNodeJSON(dismissal.Reviewer)},
	}
}

func reviewRequestNodeJSON(requestedUserLogin string) map[string]any {
	return map[string]any{
		"requestedReviewer": map[string]any{"__typename": "User", "login": requestedUserLogin},
	}
}

func commentNodeJSON(comment *github.IssueComment) map[string]any {
	return map[string]any{
		"createdAt": comment.GetCreatedAt().Time,
		"body":      comment.GetBody(),
		"author":    authorNodeJSON(comment.GetUser()),
	}
}

// An unset user type renders as "User" - anything else drops the name in the collaborator mapper.
func authorNodeJSON(user *github.User) map[string]any {
	if user == nil {
		return nil
	}
	return map[string]any{
		"login":      user.GetLogin(),
		"__typename": cmp.Or(user.GetType(), "User"),
		"name":       user.GetName(),
	}
}

// A nil assignee renders a null node. A node of a type other than "User" renders `__typename`
// alone, as GitHub does when the `... on User { login name }` fragment doesn't match.
func assignedActorNodeJSON(user *github.User) map[string]any {
	if user == nil {
		return nil
	}
	typename := cmp.Or(user.GetType(), "User")
	if typename != "User" {
		return map[string]any{"__typename": typename}
	}
	return map[string]any{"__typename": typename, "login": user.GetLogin(), "name": user.GetName()}
}

func connectionJSON[T any](nodes []T) map[string]any {
	return map[string]any{"nodes": nodes}
}

func rateLimitJSON() map[string]any {
	return map[string]any{"cost": 1, "remaining": 4999, "limit": 5000}
}

func marshalResponse(response renderedResponse) (int, json.RawMessage, error) {
	body, err := json.Marshal(response)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, body, nil
}

func errorMessage(err error) string {
	if err == nil {
		return "GraphQL request failed"
	}
	return err.Error()
}

type pullRequestRef struct {
	repoOwner string
	repoName  string
	number    int
}

// Unlike the other fields, isInMergeQueue, latestOpinionatedReviews and assignedActors are
// answered only when the query selects them. A query that forgets isInMergeQueue reads false. One
// that forgets latestOpinionatedReviews or its writersOnly argument reads no approvals. One that
// forgets assignedActors, or any part of its selection, reads no assignees.
type optionalFields struct {
	isInMergeQueue           bool
	latestOpinionatedReviews bool
	assignedActors           bool
}

func optionalFieldsSelectedBy(query string) optionalFields {
	return optionalFields{
		isInMergeQueue:           strings.Contains(query, "isInMergeQueue"),
		latestOpinionatedReviews: strings.Contains(query, "latestOpinionatedReviews(last: 100, writersOnly: true)"),
		assignedActors: strings.Contains(
			query, "assignedActors(first: 10) { nodes { __typename ... on User { login name } } }",
		),
	}
}

// Both GetPRs and the enrichment phase select a PR by number; only GetPRs spreads the fullPr
// fragment the githubclient names.
func isGetPRsQuery(query string) bool {
	return strings.Contains(query, "fullPr")
}

func pullRequestReferences(variables map[string]any) []models.PullRequestRef {
	return utilities.Map(postedPullRequestRefs(variables), func(ref pullRequestRef) models.PullRequestRef {
		return models.PullRequestRef{
			Repository: models.Repository{Owner: ref.repoOwner, Name: ref.repoName},
			Number:     ref.number,
		}
	})
}

func postedRepositoryNames(variables map[string]any) []string {
	names := []string{}
	for index := 0; ; index++ {
		name, isSet := variables[fmt.Sprintf("name%d", index)].(string)
		if !isSet {
			return names
		}
		names = append(names, name)
	}
}

// The search query declares no name variable, since GraphQL rejects an operation declaring a
// variable it never uses. The repository comes out of the qN query string's repo: qualifier.
func searchedRepositoryNames(variables map[string]any) []string {
	return utilities.Map(searchQueries(variables), repositoryNameOfSearchQuery)
}

func searchQueries(variables map[string]any) []string {
	queries := []string{}
	for index := 0; ; index++ {
		searchQuery, isSet := variables[fmt.Sprintf("q%d", index)].(string)
		if !isSet {
			return queries
		}
		queries = append(queries, searchQuery)
	}
}

func repositoryNameOfSearchQuery(searchQuery string) string {
	for _, qualifier := range strings.Fields(searchQuery) {
		path, isRepositoryQualifier := strings.CutPrefix(qualifier, "repo:")
		if !isRepositoryQualifier {
			continue
		}
		_, name, _ := strings.Cut(path, "/")
		return name
	}
	return ""
}

func postedPullRequestRefs(variables map[string]any) []pullRequestRef {
	refs := []pullRequestRef{}
	for index, repoName := range postedRepositoryNames(variables) {
		number, isSet := variables[fmt.Sprintf("num%d", index)].(float64)
		if !isSet {
			return refs
		}
		owner, _ := variables[fmt.Sprintf("owner%d", index)].(string)
		refs = append(refs, pullRequestRef{repoOwner: owner, repoName: repoName, number: int(number)})
	}
	return refs
}

type mockActionsService struct {
	response          *github.Response
	listErr           error
	downloadErr       error
	mockPreviousState *state.State
	recording         *FetchRecording
}

func (m *mockActionsService) ListArtifacts(
	ctx context.Context, owner string, repo string, opts *github.ListArtifactsOptions,
) (*github.ArtifactList, *github.Response, error) {
	// A 403, not a 5xx or a 2xx: githubclient waits seconds before retrying either.
	if m.listErr != nil {
		return nil, &github.Response{Response: &http.Response{StatusCode: http.StatusForbidden}}, m.listErr
	}

	artifacts := []*github.Artifact{}
	if m.mockPreviousState != nil {
		artifacts = append(artifacts, &github.Artifact{
			ID:        github.Ptr(int64(123)),
			Name:      github.Ptr("pr-slack-reminder-state"),
			CreatedAt: &github.Timestamp{Time: time.Now().Add(-1 * time.Hour)},
		})
	}

	return &github.ArtifactList{
		TotalCount: github.Ptr(int64(len(artifacts))),
		Artifacts:  artifacts,
	}, m.response, nil
}

func (m *mockActionsService) DownloadArtifact(
	ctx context.Context, owner, repo string, artifactID int64, maxRedirects int,
) (*url.URL, *github.Response, error) {
	if m.recording != nil {
		m.recording.recordStateArtifactDownload()
	}
	// A 404, not a 5xx or a 2xx: githubclient waits seconds before retrying either.
	if m.downloadErr != nil {
		return nil, &github.Response{Response: &http.Response{StatusCode: http.StatusNotFound}}, m.downloadErr
	}
	u, _ := url.Parse("https://example.com/mock-download-url")
	return u, m.response, nil
}

type mockHTTPClient struct {
	response          *http.Response
	mockPreviousState *state.State
}

func (m *mockHTTPClient) Do(request *http.Request) (*http.Response, error) {
	if request.URL.String() == "https://example.com/mock-download-url" && m.mockPreviousState != nil {
		zipData, err := createMockArtifactZip(m.mockPreviousState)
		if err != nil {
			return nil, err
		}

		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(bytes.NewReader(zipData)),
		}, nil
	}

	return m.response, nil
}

func createMockArtifactZip(mockState *state.State) ([]byte, error) {
	var buf bytes.Buffer
	zipWriter := zip.NewWriter(&buf)

	file, err := zipWriter.Create("pr-slack-reminder-state.json")
	if err != nil {
		return nil, err
	}

	// Indented the way state.Save writes the artifact
	stateJSON, err := json.MarshalIndent(mockState, "", "  ")
	if err != nil {
		return nil, err
	}

	if _, err := file.Write(stateJSON); err != nil {
		return nil, err
	}

	if err := zipWriter.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}
