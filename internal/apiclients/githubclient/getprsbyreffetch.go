package githubclient

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
	"golang.org/x/sync/errgroup"
)

const notFoundErrorType = "NOT_FOUND"

// The referenced PRs may be closed or merged, so state and merged are selected alongside the
// scalars, author and labels the open-PR listing provides in the "post" run mode.
const fullPullRequestSelection = `  number title url isDraft createdAt updatedAt state merged mergedAt mergeable
  author { login __typename ... on User { name } }
  labels(first: 100){ nodes { name } }
  reviews(last: 100){ nodes { state submittedAt createdAt author { login __typename ... on User { name } } } }
  latestOpinionatedReviews(last: 100, writersOnly: true){ nodes { state author { login __typename ... on User { name } } } }
  comments(last: 100){ nodes { createdAt body author { login __typename ... on User { name } } } }
  reviewThreads(last: 100){ nodes { isResolved comments(last: 1){ nodes { author { login __typename } } } } }
  reviewRequests(first: 100){ nodes { requestedReviewer { __typename ... on User { login } } } }
  timelineItems(itemTypes: [READY_FOR_REVIEW_EVENT], first: 1){ nodes { ... on ReadyForReviewEvent { createdAt } } }
  reviewDismissals: timelineItems(itemTypes: [REVIEW_DISMISSED_EVENT], last: 100){ nodes { ... on ReviewDismissedEvent { previousReviewState review { author { login __typename ... on User { name } } } } } }`

func fullPullRequestFragment(isReadingAssignees bool) pullRequestFragment {
	return newPullRequestFragment("fullPr", withAssignedActorsIf(isReadingAssignees, fullPullRequestSelection))
}

// Fetches the referenced PRs with their reviews and comments, in input order. A PR that cannot
// be fetched fails the call: unlike in FindOpenPRs there are no listed scalars to fall back to.
func (c *client) getPRsByRef(
	ctx context.Context, references []models.PullRequestRef, isReadingAssignees bool,
) ([]PR, error) {
	batches := slices.Collect(slices.Chunk(references, enrichBatchSize))
	fetchedBatches := make([][]PR, len(batches))

	batchGroup, batchCtx := errgroup.WithContext(ctx)
	batchGroup.SetLimit(defaultGitHubAPIConcurrencyLimit)

	for index, batch := range batches {
		batchGroup.Go(func() error {
			prs, err := c.getPRBatchByRef(batchCtx, batch, isReadingAssignees)
			fetchedBatches[index] = prs
			return err
		})
	}
	if err := batchGroup.Wait(); err != nil {
		return nil, err
	}
	return utilities.FlatMap(fetchedBatches), nil
}

func (c *client) getPRBatchByRef(
	ctx context.Context, references []models.PullRequestRef, isReadingAssignees bool,
) ([]PR, error) {
	query := buildPullRequestsQuery(references, fullPullRequestFragment(isReadingAssignees).selection())

	var data aliasedData[pullRequestWrapperNode]
	fieldErrors, err := c.graphql.Do(ctx, query.text, query.variables, query.aliases, &data)
	if err != nil {
		return nil, getPRsError(err, query.referenceByAlias)
	}
	logRateLimit(data.RateLimit)

	prs := make([]PR, len(references))
	for index, reference := range references {
		alias := query.aliases[index]
		node, isFetched := enrichedNode(data.ByAlias[alias])
		if !isFetched {
			return nil, pullRequestFetchError(reference, errNoPullRequestReturned)
		}
		aliasError := errorsForAlias(alias, nil, fieldErrors)
		logEnrichment(reference.Repository, reference.Number, node, aliasError)
		prs[index] = prWithReviewers(pullRequestFromNode(node), reference.Repository, node)
		prs[index].HasCompleteReviewerInfo = aliasError == nil
		if isReadingAssignees {
			logAssignees(prs[index])
		}
	}
	return prs, nil
}

// Reports a missing PR separately from any other fetch failure.
func getPRsError(err error, referenceByAlias map[string]models.PullRequestRef) error {
	var prError pullRequestError
	if !errors.As(err, &prError) {
		return fmt.Errorf("error fetching pull requests: %w", err)
	}
	reference := referenceByAlias[prError.alias]
	if prError.errorType == notFoundErrorType {
		return pullRequestNotFoundError(reference)
	}
	return pullRequestFetchError(reference, err)
}

func pullRequestNotFoundError(reference models.PullRequestRef) error {
	return fmt.Errorf("PR %s not found - check the path and permissions", pullRequestPath(reference))
}

func pullRequestFetchError(reference models.PullRequestRef, err error) error {
	return fmt.Errorf("error fetching pull request %s: %w", pullRequestPath(reference), err)
}
