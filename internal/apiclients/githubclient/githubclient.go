// Package githubclient provides GitHub API integration for reading PR data.
// It lists open PRs, fetches PRs by reference, and searches merged ones, enriching
// them with reviews and comments in concurrent batches. It applies
// repository-specific and global filters, detects snooze comments, and fetches the
// prior run's state from a GitHub Actions artifact.
package githubclient

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"slices"

	"time"

	"github.com/google/go-github/v78/github"
	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/retry"
	"github.com/hellej/pr-slack-reminder-action/internal/config"
	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
)

type Client interface {
	FindOpenPRs(
		ctx context.Context,
		repositories []models.Repository,
		getFiltersForRepository func(repo models.Repository) config.Filters,
		fetchOptions PRFetchOptions,
	) (OpenPRsResult, error)
	FindRecentlyMergedPRs(
		ctx context.Context,
		repositories []models.Repository,
		getFiltersForRepository func(repo models.Repository) config.Filters,
		mergedSince time.Time,
		mergedPRCache []PR,
		fetchOptions PRFetchOptions,
	) ([]PR, error)
	FindPRsMergedSince(
		ctx context.Context,
		repositories []models.Repository,
		getFiltersForRepository func(repo models.Repository) config.Filters,
		mergedSince time.Time,
		fetchOptions PRFetchOptions,
	) ([]PR, error)
	GetPRs(
		ctx context.Context,
		references []models.PullRequestRef,
		getFiltersForRepository func(repo models.Repository) config.Filters,
		fetchOptions PRFetchOptions,
	) ([]PR, error)
	FetchLatestArtifactByName(
		ctx context.Context,
		owner, repo, artifactName, jsonFilePath string,
		target any,
	) error
}

type GithubActionsService interface {
	ListArtifacts(
		context.Context, string, string, *github.ListArtifactsOptions,
	) (
		*github.ArtifactList, *github.Response, error,
	)
	DownloadArtifact(
		ctx context.Context, owner, repo string, artifactID int64, maxRedirects int,
	) (
		*url.URL, *github.Response, error,
	)
}

type HTTPClient interface {
	Do(request *http.Request) (*http.Response, error)
}

func NewClient(
	httpClient HTTPClient,
	actionsService GithubActionsService,
	transport graphqlTransport,
	retryPolicy retry.Policy,
) Client {
	return &client{
		http:           httpClient,
		actionsService: actionsService,
		graphql:        graphqlClient{transport: transport, retryPolicy: retryPolicy},
	}
}

// if the optional tokenForState arg is provided, that will be used for ListArtifacts & DownloadArtifact
// (the main token may not have "actions: read" permission to the current repository, while that is
// necessary for the "update" run-mode where the action first needs to fetch the "state" of the previous
// run)
func GetAuthenticatedClient(token, tokenForState string) Client {
	ghClient := github.NewClient(nil).WithAuthToken(token)

	ghClientForState := ghClient
	if tokenForState != "" {
		ghClientForState = github.NewClient(nil).WithAuthToken(tokenForState)
	}

	return NewClient(
		http.DefaultClient,
		ghClientForState.Actions,
		newHTTPGraphQLTransport(token),
		retry.DefaultPolicy(),
	)
}

type client struct {
	http           HTTPClient
	actionsService GithubActionsService
	graphql        graphqlClient
}

// defaultGitHubAPIConcurrencyLimit caps how many PR batches run at a time,
// to avoid creating excessive simultaneous GitHub API calls.
const defaultGitHubAPIConcurrencyLimit = 3

const MaxPRsToFetch = 50

// Drafts are capped lower than open PRs: only the most recently updated ones are worth showing.
const MaxDraftPRsToFetch = 10

// The canvas lists the newest merges of the past week, and no more than this many of them.
const MaxMergedPRsToFetch = 6

const RecentlyMergedWindow = 7 * 24 * time.Hour

type PRFetchOptions struct {
	IncludeDrafts bool // read by FindOpenPRs alone
	// Set by show-assignees-as-authors. See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
	IsReadingAssignees bool
}

type OpenPRsResult struct {
	PRs []PR
	// Each flag reports that its own bucket was trimmed to its cap. No downstream PR count can
	// tell, since snooze exclusion and content-level pruning shrink the lists further.
	OpenPRsCapped  bool
	DraftPRsCapped bool
	// Set when the required check status fetch failed in whole or in part. The PRs it failed for
	// are RequiredChecksUnknown
	CheckStatusErr error
}

// Returns an error if listing the PRs of any repository fails. A failed required check status
// fetch never fails it: see OpenPRsResult.CheckStatusErr.
func (c *client) FindOpenPRs(
	ctx context.Context,
	repositories []models.Repository,
	getFiltersForRepository func(repo models.Repository) config.Filters,
	fetchOptions PRFetchOptions,
) (OpenPRsResult, error) {
	log.Printf("Fetching open pull requests for repositories: %v", repositories)

	listedPRs, err := c.listOpenPRs(ctx, repositories)
	if err != nil {
		return OpenPRsResult{}, err
	}

	prResults := utilities.Filter(
		listedPRs,
		getPRFilterFunc[PRResult](getFiltersForRepository, fetchOptions.IncludeDrafts),
	)
	prResults, openPRsCapped, draftPRsCapped := capOpenPRResultsToLimit(
		prResults, fetchOptions.IncludeDrafts,
	)
	logFoundOpenPRs(prResults, fetchOptions.IncludeDrafts)

	prs, err := c.enrichPRsWithReviewInfo(ctx, prResults, fetchOptions.IsReadingAssignees)
	if err != nil {
		return OpenPRsResult{}, err
	}
	prs, checkStatusErr := c.fetchRequiredCheckStatus(ctx, excludeSnoozedPRs(prs))
	return OpenPRsResult{
		PRs:            prs,
		OpenPRsCapped:  openPRsCapped,
		DraftPRsCapped: draftPRsCapped,
		CheckStatusErr: checkStatusErr,
	}, nil
}

// Returns the PRs merged since the given moment, newest merge first. The window is a parameter
// rather than a clock read, so the canvas footer and the merged list share one "now". A capped PR
// found in mergedPRCache is returned as cached. The rest are enriched with their reviewers; a
// failed enrichment is logged and leaves them without.
func (c *client) FindRecentlyMergedPRs(
	ctx context.Context,
	repositories []models.Repository,
	getFiltersForRepository func(repo models.Repository) config.Filters,
	mergedSince time.Time,
	mergedPRCache []PR,
	fetchOptions PRFetchOptions,
) ([]PR, error) {
	log.Printf("Fetching recently merged pull requests for repositories: %v", repositories)

	mergedPRs, err := c.findMergedPRResultsSince(ctx, repositories, getFiltersForRepository, mergedSince)
	if err != nil {
		return nil, err
	}
	mergedPRs = capMergedPRResultsToLimit(mergedPRs)
	logFoundMergedPRs(mergedPRs)

	uncachedPRs := utilities.Filter(mergedPRs, func(result PRResult) bool {
		_, isCached := findPROfResult(mergedPRCache, result)
		return !isCached
	})
	log.Printf(
		"Taking %d of the recently merged pull requests from the cache",
		len(mergedPRs)-len(uncachedPRs),
	)
	enrichedPRs := c.enrichMergedPRs(ctx, uncachedPRs, fetchOptions.IsReadingAssignees)

	return utilities.Map(mergedPRs, func(result PRResult) PR {
		if cachedPR, isCached := findPROfResult(mergedPRCache, result); isCached {
			return cachedPR
		}
		enrichedPR, _ := findPROfResult(enrichedPRs, result)
		return enrichedPR
	}), nil
}

// Returns every PR merged since the given moment, newest merge first, enriched with its
// reviewers. Unlike FindRecentlyMergedPRs it has no cap and no cache. A query- or
// repository-scoped enrichment failure fails the call, a PR-scoped one only clears that PR's
// HasCompleteReviewerInfo. See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
func (c *client) FindPRsMergedSince(
	ctx context.Context,
	repositories []models.Repository,
	getFiltersForRepository func(repo models.Repository) config.Filters,
	mergedSince time.Time,
	fetchOptions PRFetchOptions,
) ([]PR, error) {
	log.Printf("Fetching every pull request merged since %s", mergedSince.Format(time.RFC3339))

	mergedPRs, err := c.findMergedPRResultsSince(ctx, repositories, getFiltersForRepository, mergedSince)
	if err != nil {
		return nil, err
	}
	log.Printf("Found %d pull requests merged since %s", len(mergedPRs), mergedSince.Format(time.RFC3339))
	if len(mergedPRs) == 0 {
		return []PR{}, nil
	}
	return c.enrichPRsWithReviewInfo(ctx, mergedPRs, fetchOptions.IsReadingAssignees)
}

// The search cutoff is a day, so the exact window cut happens here. Search cannot order by merge
// time either.
func (c *client) findMergedPRResultsSince(
	ctx context.Context,
	repositories []models.Repository,
	getFiltersForRepository func(repo models.Repository) config.Filters,
	mergedSince time.Time,
) ([]PRResult, error) {
	foundPRs, err := c.searchMergedPRs(ctx, repositories, mergedSince)
	if err != nil {
		return nil, err
	}
	inWindowPRs := utilities.Filter(foundPRs, isMergedSince(mergedSince))
	mergedPRs := utilities.Filter(
		inWindowPRs, getPRFilterFunc[PRResult](getFiltersForRepository, false),
	)
	return sortByMergeTimeNewestFirst(mergedPRs), nil
}

// An empty slice makes enrichPRsWithReviewInfo log a fetch it never sends, so that case skips it.
func (c *client) enrichMergedPRs(
	ctx context.Context, prResults []PRResult, isReadingAssignees bool,
) []PR {
	if len(prResults) == 0 {
		return nil
	}
	enrichedPRs, err := c.enrichPRsWithReviewInfo(ctx, prResults, isReadingAssignees)
	if err != nil {
		log.Printf("Unable to fetch reviewers for the merged pull requests: %v", err)
		return utilities.Map(prResults, prWithoutReviewers)
	}
	return enrichedPRs
}

func findPROfResult(prs []PR, result PRResult) (PR, bool) {
	resultRef := result.getPullRequestRef()
	return utilities.Find(prs, func(pr PR) bool { return pr.GetPullRequestRef() == resultRef })
}

func isMergedSince(mergedSince time.Time) func(result PRResult) bool {
	return func(result PRResult) bool {
		mergedAt := result.getPullRequest().GetMergedAt()
		return mergedAt != nil && !mergedAt.Before(mergedSince)
	}
}

func sortByMergeTimeNewestFirst(mergedPRs []PRResult) []PRResult {
	sorted := slices.Clone(mergedPRs)
	slices.SortStableFunc(sorted, func(a, b PRResult) int {
		return b.getPullRequest().GetMergedAt().Compare(*a.getPullRequest().GetMergedAt())
	})
	return sorted
}

func capMergedPRResultsToLimit(mergedPRs []PRResult) []PRResult {
	if len(mergedPRs) <= MaxMergedPRsToFetch {
		return mergedPRs
	}
	log.Printf(
		"More than %d recently merged pull requests found (%d), including only the %d newest",
		MaxMergedPRsToFetch, len(mergedPRs), MaxMergedPRsToFetch,
	)
	return mergedPRs[:MaxMergedPRsToFetch]
}

func logFoundMergedPRs(mergedPRs []PRResult) {
	log.Printf("Found %d recently merged pull requests:", len(mergedPRs))
	for _, result := range mergedPRs {
		log.Printf("%s/%v", result.getRepository().GetPath(), result.getPullRequest().GetNumber())
	}
}

func prWithoutReviewers(result PRResult) PR {
	return PR{PullRequest: result.pr, Repository: result.repository}
}

func (c *client) GetPRs(
	ctx context.Context,
	references []models.PullRequestRef,
	getFiltersForRepository func(repo models.Repository) config.Filters,
	fetchOptions PRFetchOptions,
) ([]PR, error) {
	if len(references) > MaxPRsToFetch {
		log.Printf(
			"More than %d PRs requested (%d), fetching only the first %d",
			MaxPRsToFetch, len(references), MaxPRsToFetch,
		)
		references = references[:MaxPRsToFetch]
	} else {
		log.Printf("Fetching %d pull requests", len(references))
	}

	fetchedPRs, err := c.getPRsByRef(ctx, references, fetchOptions.IsReadingAssignees)
	if err != nil {
		return nil, err
	}

	prs := utilities.Filter(fetchedPRs, getPRFilterFunc[PR](getFiltersForRepository, false))
	prs = capPRsToLimit(prs)
	log.Printf("Found %d pull requests:", len(prs))
	logPRPaths(prs)

	return prs, nil
}

func getPRFilterFunc[T repositoryPullRequest](
	getFiltersForRepository func(repo models.Repository) config.Filters,
	includeDrafts bool,
) func(item T) bool {
	return func(item T) bool {
		pullRequest := item.getPullRequest()
		return (includeDrafts || !pullRequest.GetDraft()) &&
			includePR(pullRequest, getFiltersForRepository(item.getRepository()))
	}
}

func logFoundOpenPRs(prs []PRResult, includeDrafts bool) {
	if includeDrafts {
		drafts := utilities.Filter(prs, isDraftPR)
		log.Printf("Found %d open pull requests, %d of them drafts:", len(prs), len(drafts))
	} else {
		log.Printf("Found %d open pull requests:", len(prs))
	}
	logPRPaths(prs)
}

func logPRPaths[T repositoryPullRequest](prs []T) {
	for _, item := range prs {
		log.Printf("%s/%v", item.getRepository().GetPath(), item.getPullRequest().GetNumber())
	}
}

func isDraftPR[T repositoryPullRequest](item T) bool {
	return item.getPullRequest().GetDraft()
}

// Caps drafts and non-drafts separately, so an over-cap draft fetch can never displace open PRs
// the reminder message would otherwise show.
func capOpenPRResultsToLimit(
	prResults []PRResult, includeDrafts bool,
) (capped []PRResult, openPRsCapped, draftPRsCapped bool) {
	if !includeDrafts {
		capped = capPRsToLimit(prResults)
		return capped, len(capped) < len(prResults), false
	}

	openPRs := utilities.Filter(prResults, func(item PRResult) bool { return !isDraftPR(item) })
	drafts := utilities.Filter(prResults, isDraftPR)

	cappedOpenPRs := capPRsToLimit(openPRs)
	cappedDrafts := capDraftPRResultsToLimit(drafts)

	return slices.Concat(cappedOpenPRs, cappedDrafts),
		len(cappedOpenPRs) < len(openPRs),
		len(cappedDrafts) < len(drafts)
}

// Keeps the most recently updated drafts: the canvas orders and prunes its WIP list by activity,
// and update time is the closest proxy available before enrichment.
func capDraftPRResultsToLimit(drafts []PRResult) []PRResult {
	if len(drafts) <= MaxDraftPRsToFetch {
		return drafts
	}
	log.Printf(
		"More than %d draft pull requests found (%d), including only the %d most recently updated",
		MaxDraftPRsToFetch, len(drafts), MaxDraftPRsToFetch,
	)
	slices.SortStableFunc(drafts, func(a, b PRResult) int {
		return b.getPullRequest().GetUpdatedAt().Compare(a.getPullRequest().GetUpdatedAt())
	})
	return drafts[:MaxDraftPRsToFetch]
}

func capPRsToLimit[T repositoryPullRequest](prs []T) []T {
	if len(prs) <= MaxPRsToFetch {
		return prs
	}
	log.Printf(
		"More than %d pull requests found (%d), including only the latest %d",
		MaxPRsToFetch, len(prs), MaxPRsToFetch,
	)
	slices.SortStableFunc(prs, func(a, b T) int {
		createdA, createdB := a.getPullRequest().GetCreatedAt(), b.getPullRequest().GetCreatedAt()
		if !createdA.Equal(createdB) {
			return createdB.Compare(createdA)
		}
		return b.getPullRequest().GetUpdatedAt().Compare(a.getPullRequest().GetUpdatedAt())
	})
	return prs[:MaxPRsToFetch]
}
