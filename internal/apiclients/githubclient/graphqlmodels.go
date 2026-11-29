package githubclient

import (
	"slices"
	"time"

	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
)

const (
	botTypename  = "Bot"
	userTypename = "User"
)

const (
	openPullRequestState   = "open"
	closedPullRequestState = "closed"
)

const (
	closedNodeState = "CLOSED"
	mergedNodeState = "MERGED"
)

const approvedReviewState = "APPROVED"

const changesRequestedReviewState = "CHANGES_REQUESTED"

const conflictingMergeableState = "CONFLICTING"

const pendingReviewState = "PENDING"

type authorNode struct {
	Login    string `json:"login"`
	Typename string `json:"__typename"`
	Name     string `json:"name"`
}

type labelNode struct {
	Name string `json:"name"`
}

// submittedAt is nullable. See [third-party-facts.md § `PullRequestReview.submittedAt` is a nullable `DateTime`, and a scalar adds no GraphQL cost by the formula](../../../docs/third-party-facts.md#pullrequestreviewsubmittedat-is-a-nullable-datetime-and-a-scalar-adds-no-graphql-cost-by-the-formula-2026-10-12)
type reviewNode struct {
	State       string      `json:"state"`
	SubmittedAt *time.Time  `json:"submittedAt"`
	CreatedAt   time.Time   `json:"createdAt"`
	Author      *authorNode `json:"author"`
}

func (review reviewNode) submittedOrCreatedAt() time.Time {
	if review.SubmittedAt != nil {
		return *review.SubmittedAt
	}
	return review.CreatedAt
}

// GitHub picks each user's latest review that is not COMMENTED, and returns bots' reviews too.
// See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
type latestOpinionatedReviewNode struct {
	State  string      `json:"state"`
	Author *authorNode `json:"author"`
}

type commentNode struct {
	CreatedAt time.Time   `json:"createdAt"`
	Body      string      `json:"body"`
	Author    *authorNode `json:"author"`
}

// A review thread carries no author of its own, so its last comment supplies the one that
// decides whose turn the thread is.
type reviewThreadNode struct {
	IsResolved bool                    `json:"isResolved"`
	Comments   connection[commentNode] `json:"comments"`
}

// A requestedReviewer can be null. See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
type reviewRequestNode struct {
	RequestedReviewer *authorNode `json:"requestedReviewer"`
}

type reviewDismissedEventNode struct {
	PreviousReviewState string               `json:"previousReviewState"`
	Review              *dismissedReviewNode `json:"review"`
}

type dismissedReviewNode struct {
	Author *authorNode `json:"author"`
}

type readyForReviewEventNode struct {
	CreatedAt time.Time `json:"createdAt"`
}

type connection[T any] struct {
	Nodes []T `json:"nodes"`
}

type pullRequestNode struct {
	Number    int                     `json:"number"`
	Title     string                  `json:"title"`
	URL       string                  `json:"url"`
	IsDraft   bool                    `json:"isDraft"`
	CreatedAt time.Time               `json:"createdAt"`
	UpdatedAt time.Time               `json:"updatedAt"`
	MergedAt  *time.Time              `json:"mergedAt"`
	State     string                  `json:"state"`
	Merged    bool                    `json:"merged"`
	Author    *authorNode             `json:"author"`
	Labels    connection[labelNode]   `json:"labels"`
	Reviews   connection[reviewNode]  `json:"reviews"`
	Comments  connection[commentNode] `json:"comments"`

	LatestOpinionatedReviews connection[latestOpinionatedReviewNode] `json:"latestOpinionatedReviews"`

	Mergeable      string                        `json:"mergeable"`
	IsInMergeQueue bool                          `json:"isInMergeQueue"`
	ReviewThreads  connection[reviewThreadNode]  `json:"reviewThreads"`
	ReviewRequests connection[reviewRequestNode] `json:"reviewRequests"`

	// Holds the earliest event only, read with first: 1.
	// See [third-party-facts.md § `timelineItems` filters `itemTypes` before paging and returns events oldest first, measured only](../../../docs/third-party-facts.md#timelineitems-filters-itemtypes-before-paging-and-returns-events-oldest-first-measured-only-2026-10-03)
	ReadyForReviewEvents connection[readyForReviewEventNode]  `json:"timelineItems"`
	ReviewDismissals     connection[reviewDismissedEventNode] `json:"reviewDismissals"`

	// A node is null, or one of the Assignee union's types. See [third-party-facts.md § `PullRequest.assignedActors` is a non-null `AssigneeConnection!` over `union Assignee = Bot | Mannequin | Organization | User`](../../../docs/third-party-facts.md#pullrequestassignedactors-is-a-non-null-assigneeconnection-over-union-assignee--bot--mannequin--organization--user-2026-11-28)
	AssignedActors connection[*authorNode] `json:"assignedActors"`
}

func collaboratorFromAuthorNode(author *authorNode) Collaborator {
	if author == nil {
		return Collaborator{}
	}
	switch author.Typename {
	case botTypename:
		return Collaborator{Login: author.Login + "[bot]"}
	case userTypename:
		return Collaborator{Login: author.Login, Name: author.Name}
	default:
		return Collaborator{Login: author.Login}
	}
}

func hasKnownNonBotAuthorNode(author *authorNode) bool {
	return !isUnknownAuthorNode(author) && author.Typename != botTypename
}

func isUnknownAuthorNode(author *authorNode) bool {
	return author == nil || author.Login == ""
}

func isBotAuthorNode(author *authorNode) bool {
	return !isUnknownAuthorNode(author) && author.Typename == botTypename
}

func timelineCommentFromNode(comment commentNode) TimelineComment {
	return TimelineComment{
		Body:      comment.Body,
		CreatedAt: comment.CreatedAt,
	}
}

func pullRequestFromNode(node pullRequestNode) *PullRequest {
	return &PullRequest{
		Number:    node.Number,
		Title:     node.Title,
		HTMLURL:   node.URL,
		CreatedAt: node.CreatedAt,
		UpdatedAt: node.UpdatedAt,
		State:     pullRequestStateFromNodeState(node.State),
		Merged:    node.Merged,
		Draft:     node.IsDraft,
		Labels:    utilities.Map(node.Labels.Nodes, func(label labelNode) string { return label.Name }),
		Author:    collaboratorFromAuthorNode(node.Author),
		MergedAt:  node.MergedAt,
	}
}

func pullRequestStateFromNodeState(nodeState string) string {
	if nodeState == closedNodeState || nodeState == mergedNodeState {
		return closedPullRequestState
	}
	return openPullRequestState
}

func enrichedNode(aliasNode *pullRequestWrapperNode) (pullRequestNode, bool) {
	if aliasNode == nil || aliasNode.PullRequest == nil {
		return pullRequestNode{}, false
	}
	return *aliasNode.PullRequest, true
}

func prWithReviewers(
	pullRequest *PullRequest, repository models.Repository, node pullRequestNode,
) PR {
	submittedReviews := utilities.Filter(node.Reviews.Nodes, isSubmittedUserReview)
	latestOpinionatedReviewsByOtherPeople := utilities.Filter(
		node.LatestOpinionatedReviews.Nodes, isByPersonOtherThan(pullRequest.Author),
	)
	approvingReviews := utilities.Filter(latestOpinionatedReviewsByOtherPeople, isApproval)
	dismissedApprovals := utilities.Filter(node.ReviewDismissals.Nodes, isDismissedUserApproval)
	commentsFromUsers := utilities.Filter(node.Comments.Nodes, hasValidCommentAuthor)
	timelineComments := utilities.Map(node.Comments.Nodes, timelineCommentFromNode)

	assignees := utilities.Map(assignedUsers(node), collaboratorFromAuthorNode)
	assigneesOrAuthor := assigneesOrAuthorOf(pullRequest.Author, assignees)

	approvedByUsers := utilities.Map(approvingReviews, latestOpinionatedReviewAuthor)
	staleApprovedByUsers, commentedByUsers := deriveStaleApproversAndCommenters(
		pullRequest.Author,
		assigneesOrAuthor,
		approvedByUsers,
		utilities.Map(dismissedApprovals, dismissedReviewAuthor),
		utilities.Map(submittedReviews, reviewAuthor),
		utilities.Map(commentsFromUsers, commentAuthor),
	)

	return PR{
		PullRequest:               pullRequest,
		Repository:                repository,
		ApprovedByUsers:           approvedByUsers,
		CommentedByUsers:          commentedByUsers,
		StaleApprovedByUsers:      staleApprovedByUsers,
		SnoozedUntil:              findActiveSnooze(timelineComments),
		HasThreadWaitingForAuthor: hasThreadWaitingForAssigneesOrAuthor(node.ReviewThreads.Nodes, assigneesOrAuthor),
		Conflicting:               node.Mergeable == conflictingMergeableState,
		IsInMergeQueue:            node.IsInMergeQueue,
		HasOutstandingChangesRequest: hasOutstandingChangesRequest(
			latestOpinionatedReviewsByOtherPeople, node.ReviewRequests.Nodes,
		),
		FirstReadyForReviewEventAt: firstReadyForReviewEventAt(node),
		FirstReviewAt:              firstReviewAt(submittedReviews, pullRequest.Author),
		Assignees:                  assignees,
	}
}

func assigneesOrAuthorOf(author Collaborator, assignees []Collaborator) []Collaborator {
	if len(assignees) > 0 {
		return assignees
	}
	return []Collaborator{author}
}

func assignedUsers(node pullRequestNode) []*authorNode {
	return utilities.Filter(node.AssignedActors.Nodes, func(actor *authorNode) bool {
		return actor != nil && actor.Typename == userTypename
	})
}

// The minimum, never the first node: reviews(last: 100) comes in an order GitHub doesn't document.
func firstReviewAt(submittedReviews []reviewNode, prAuthor Collaborator) *time.Time {
	reviewsByOthers := utilities.Filter(submittedReviews, func(review reviewNode) bool {
		return reviewAuthor(review).Login != prAuthor.Login
	})
	if len(reviewsByOthers) == 0 {
		return nil
	}
	earliest := slices.MinFunc(
		utilities.Map(reviewsByOthers, reviewNode.submittedOrCreatedAt), time.Time.Compare,
	)
	return &earliest
}

func firstReadyForReviewEventAt(node pullRequestNode) *time.Time {
	if len(node.ReadyForReviewEvents.Nodes) == 0 {
		return nil
	}
	return &node.ReadyForReviewEvents.Nodes[0].CreatedAt
}

func hasThreadWaitingForAssigneesOrAuthor(threads []reviewThreadNode, assigneesOrAuthor []Collaborator) bool {
	return slices.ContainsFunc(threads, func(thread reviewThreadNode) bool {
		return !thread.IsResolved && isWaitingForAssigneesOrAuthor(thread, assigneesOrAuthor)
	})
}

func isWaitingForAssigneesOrAuthor(thread reviewThreadNode, assigneesOrAuthor []Collaborator) bool {
	comments := thread.Comments.Nodes
	if len(comments) == 0 {
		return true
	}

	lastCommentAuthor := comments[len(comments)-1].Author
	if isUnknownAuthorNode(lastCommentAuthor) {
		return true
	}
	if isBotAuthorNode(lastCommentAuthor) {
		return false
	}
	// These logins came through collaboratorFromAuthorNode as well, so both sides spell the same
	// account the same way.
	return !hasLoginAmong(assigneesOrAuthor, collaboratorFromAuthorNode(lastCommentAuthor).Login)
}

// Compares logins: the selection reads a name off a review's author, not off a requested reviewer.
func hasOutstandingChangesRequest(
	latestOpinionatedReviewsByOtherPeople []latestOpinionatedReviewNode,
	reviewRequests []reviewRequestNode,
) bool {
	requestedLogins := utilities.Map(reviewRequests, requestedReviewerLogin)
	isChangesRequestFromUnrequestedReviewer := func(review latestOpinionatedReviewNode) bool {
		return review.State == changesRequestedReviewState &&
			!slices.Contains(requestedLogins, latestOpinionatedReviewAuthor(review).Login)
	}
	return slices.ContainsFunc(latestOpinionatedReviewsByOtherPeople, isChangesRequestFromUnrequestedReviewer)
}

func isSubmittedUserReview(review reviewNode) bool {
	return review.State != pendingReviewState && hasKnownNonBotAuthorNode(review.Author)
}

func isByPersonOtherThan(prAuthor Collaborator) func(review latestOpinionatedReviewNode) bool {
	return func(review latestOpinionatedReviewNode) bool {
		return hasKnownNonBotAuthorNode(review.Author) &&
			latestOpinionatedReviewAuthor(review).Login != prAuthor.Login
	}
}

func isApproval(review latestOpinionatedReviewNode) bool {
	return review.State == approvedReviewState
}

// The schema makes the review nullable, and a deleted account leaves its author null.
// See [third-party-facts.md § `ReviewDismissedEvent.review` and `dismissalMessage` are nullable, `previousReviewState` is not](../../../docs/third-party-facts.md#reviewdismissedeventreview-and-dismissalmessage-are-nullable-previousreviewstate-is-not-2026-11-01)
func isDismissedUserApproval(dismissal reviewDismissedEventNode) bool {
	return dismissal.PreviousReviewState == approvedReviewState &&
		dismissal.Review != nil &&
		hasKnownNonBotAuthorNode(dismissal.Review.Author)
}

func dismissedReviewAuthor(dismissal reviewDismissedEventNode) Collaborator {
	return collaboratorFromAuthorNode(dismissal.Review.Author)
}

func reviewAuthor(review reviewNode) Collaborator {
	return collaboratorFromAuthorNode(review.Author)
}

func latestOpinionatedReviewAuthor(review latestOpinionatedReviewNode) Collaborator {
	return collaboratorFromAuthorNode(review.Author)
}

func requestedReviewerLogin(request reviewRequestNode) string {
	return collaboratorFromAuthorNode(request.RequestedReviewer).Login
}

func hasValidCommentAuthor(comment commentNode) bool {
	return hasKnownNonBotAuthorNode(comment.Author)
}

func commentAuthor(comment commentNode) Collaborator {
	return collaboratorFromAuthorNode(comment.Author)
}
