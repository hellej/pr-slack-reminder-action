package githubclient

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
)

func decodeAuthorNode(t *testing.T, authorJSON string) *authorNode {
	t.Helper()
	var wrapper struct {
		Author *authorNode `json:"author"`
	}
	if err := json.Unmarshal([]byte(`{"author":`+authorJSON+`}`), &wrapper); err != nil {
		t.Fatalf("unable to decode author node: %v", err)
	}
	return wrapper.Author
}

func TestCollaboratorFromAuthorNode(t *testing.T) {
	tests := []struct {
		name                 string
		authorJSON           string
		expectedCollaborator Collaborator
		expectedGitHubName   string
		expectedValid        bool
	}{
		{
			name:                 "user with a name",
			authorJSON:           `{"login":"user1","__typename":"User","name":"User One"}`,
			expectedCollaborator: Collaborator{Login: "user1", Name: "User One"},
			expectedGitHubName:   "User One",
			expectedValid:        true,
		},
		{
			name:                 "user without a name",
			authorJSON:           `{"login":"user1","__typename":"User","name":null}`,
			expectedCollaborator: Collaborator{Login: "user1"},
			expectedGitHubName:   "user1",
			expectedValid:        true,
		},
		{
			name:                 "bot",
			authorJSON:           `{"login":"dependabot","__typename":"Bot"}`,
			expectedCollaborator: Collaborator{Login: "dependabot[bot]"},
			expectedGitHubName:   "dependabot[bot]",
			expectedValid:        false,
		},
		{
			name:                 "mannequin",
			authorJSON:           `{"login":"mannequin1","__typename":"Mannequin"}`,
			expectedCollaborator: Collaborator{Login: "mannequin1"},
			expectedGitHubName:   "mannequin1",
			expectedValid:        true,
		},
		{
			name:                 "null author",
			authorJSON:           `null`,
			expectedCollaborator: Collaborator{},
			expectedGitHubName:   "",
			expectedValid:        false,
		},
		{
			name:                 "empty login",
			authorJSON:           `{"login":"","__typename":"User","name":"User One"}`,
			expectedCollaborator: Collaborator{Name: "User One"},
			expectedGitHubName:   "User One",
			expectedValid:        false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			author := decodeAuthorNode(t, tt.authorJSON)

			collaborator := collaboratorFromAuthorNode(author)
			if !reflect.DeepEqual(collaborator, tt.expectedCollaborator) {
				t.Errorf("collaboratorFromAuthorNode() = %+v, expected %+v", collaborator, tt.expectedCollaborator)
			}
			if gitHubName := collaborator.GetGitHubName(); gitHubName != tt.expectedGitHubName {
				t.Errorf("GetGitHubName() = %s, expected %s", gitHubName, tt.expectedGitHubName)
			}
			if valid := hasKnownNonBotAuthorNode(author); valid != tt.expectedValid {
				t.Errorf("hasKnownNonBotAuthorNode() = %t, expected %t", valid, tt.expectedValid)
			}
		})
	}
}

func TestPullRequestFromNodeMapsStateAndMerged(t *testing.T) {
	tests := []struct {
		name           string
		nodeState      string
		nodeMerged     bool
		expectedState  string
		expectedMerged bool
	}{
		{name: "open PR", nodeState: "OPEN", expectedState: "open"},
		{name: "closed PR without merge", nodeState: "CLOSED", expectedState: "closed"},
		{
			name: "merged PR", nodeState: "MERGED", nodeMerged: true,
			expectedState: "closed", expectedMerged: true,
		},
		{name: "missing state renders as open", expectedState: "open"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pullRequest := pullRequestFromNode(
				pullRequestNode{State: tt.nodeState, Merged: tt.nodeMerged},
			)

			if pullRequest.GetState() != tt.expectedState {
				t.Errorf("GetState() = %q, expected %q", pullRequest.GetState(), tt.expectedState)
			}
			if pullRequest.GetMerged() != tt.expectedMerged {
				t.Errorf("GetMerged() = %t, expected %t", pullRequest.GetMerged(), tt.expectedMerged)
			}
		})
	}
}

func TestTimelineCommentFromNode(t *testing.T) {
	createdAt := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name        string
		commentJSON string
		expected    TimelineComment
	}{
		{
			name:        "user comment",
			commentJSON: `{"createdAt":"2026-05-01T12:00:00Z","body":"looks good","author":{"login":"user1","__typename":"User","name":"User One"}}`,
			expected: TimelineComment{
				Body:      "looks good",
				CreatedAt: createdAt,
			},
		},
		{
			name:        "bot comment",
			commentJSON: `{"createdAt":"2026-05-01T12:00:00Z","body":"/snooze [pr-reminder] for 2 days","author":{"login":"dependabot","__typename":"Bot"}}`,
			expected: TimelineComment{
				Body:      "/snooze [pr-reminder] for 2 days",
				CreatedAt: createdAt,
			},
		},
		{
			name:        "comment without an author",
			commentJSON: `{"createdAt":"2026-05-01T12:00:00Z","body":"orphaned","author":null}`,
			expected: TimelineComment{
				Body:      "orphaned",
				CreatedAt: createdAt,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var comment commentNode
			if err := json.Unmarshal([]byte(tt.commentJSON), &comment); err != nil {
				t.Fatalf("unable to decode comment node: %v", err)
			}
			if got := timelineCommentFromNode(comment); !reflect.DeepEqual(got, tt.expected) {
				t.Errorf("timelineCommentFromNode() = %+v, expected %+v", got, tt.expected)
			}
		})
	}
}

func userAuthorNode(login string) *authorNode {
	return &authorNode{Login: login, Typename: userTypename, Name: login}
}

func botAuthorNode(login string) *authorNode {
	return &authorNode{Login: login, Typename: botTypename}
}

func threadWithLastComment(isResolved bool, lastCommentAuthor *authorNode) reviewThreadNode {
	return reviewThreadNode{
		IsResolved: isResolved,
		Comments:   connection[commentNode]{Nodes: []commentNode{{Author: lastCommentAuthor}}},
	}
}

func threadWithoutComments(isResolved bool) reviewThreadNode {
	return reviewThreadNode{IsResolved: isResolved}
}

func prWithReviewersOfNode(author *authorNode, node pullRequestNode) PR {
	node.Author = author
	return prWithReviewers(pullRequestFromNode(node), models.Repository{}, node)
}

// The last comment decides, so the same thread state flips on who wrote into it last.
func TestPRWithReviewersDerivesThreadWaitingForAuthor(t *testing.T) {
	tests := []struct {
		name     string
		author   *authorNode
		threads  []reviewThreadNode
		expected bool
	}{
		{
			name:    "no threads at all",
			author:  userAuthorNode("alice"),
			threads: nil,
		},
		{
			name:    "resolved thread with a reviewer's last comment",
			author:  userAuthorNode("alice"),
			threads: []reviewThreadNode{threadWithLastComment(true, userAuthorNode("bob"))},
		},
		{
			name:    "unresolved thread with the author's last comment",
			author:  userAuthorNode("alice"),
			threads: []reviewThreadNode{threadWithLastComment(false, userAuthorNode("alice"))},
		},
		{
			name:     "unresolved thread with a reviewer's last comment",
			author:   userAuthorNode("alice"),
			threads:  []reviewThreadNode{threadWithLastComment(false, userAuthorNode("bob"))},
			expected: true,
		},
		{
			name:     "unresolved thread without comments",
			author:   userAuthorNode("alice"),
			threads:  []reviewThreadNode{threadWithoutComments(false)},
			expected: true,
		},
		{
			name:     "unresolved thread whose last comment has no author",
			author:   userAuthorNode("alice"),
			threads:  []reviewThreadNode{threadWithLastComment(false, nil)},
			expected: true,
		},
		{
			// An authorless PR must not swallow an authorless comment as its own.
			name:     "unresolved thread without an author on either side",
			author:   nil,
			threads:  []reviewThreadNode{threadWithLastComment(false, nil)},
			expected: true,
		},
		{
			name:   "only the third thread blocks",
			author: userAuthorNode("alice"),
			threads: []reviewThreadNode{
				threadWithLastComment(true, userAuthorNode("bob")),
				threadWithLastComment(false, userAuthorNode("alice")),
				threadWithLastComment(false, userAuthorNode("carol")),
			},
			expected: true,
		},
		{
			name:     "unresolved thread whose last comment has an empty login",
			author:   userAuthorNode("alice"),
			threads:  []reviewThreadNode{threadWithLastComment(false, &authorNode{Typename: userTypename})},
			expected: true,
		},
		{
			// A review bot opens a thread on every new PR, which would hand each one back
			// to its author before a human had looked at it.
			name:    "unresolved thread a bot left on a human's PR",
			author:  userAuthorNode("alice"),
			threads: []reviewThreadNode{threadWithLastComment(false, botAuthorNode("copilot"))},
		},
		{
			name:    "unresolved thread a bot left on its own PR",
			author:  botAuthorNode("dependabot"),
			threads: []reviewThreadNode{threadWithLastComment(false, botAuthorNode("dependabot"))},
		},
		{
			// The shape a repository with a GitHub App reviewing every commit produces.
			name:   "unresolved bot threads and nothing from a person",
			author: userAuthorNode("alice"),
			threads: []reviewThreadNode{
				threadWithLastComment(false, botAuthorNode("copilot")),
				threadWithLastComment(false, botAuthorNode("copilot")),
				threadWithLastComment(false, botAuthorNode("sonarqube")),
			},
		},
		{
			name:   "one person's thread among the bot threads",
			author: userAuthorNode("alice"),
			threads: []reviewThreadNode{
				threadWithLastComment(false, botAuthorNode("copilot")),
				threadWithLastComment(false, userAuthorNode("bob")),
				threadWithLastComment(false, botAuthorNode("sonarqube")),
			},
			expected: true,
		},
		{
			name:     "unresolved thread a reviewer left on a bot's PR",
			author:   botAuthorNode("dependabot"),
			threads:  []reviewThreadNode{threadWithLastComment(false, userAuthorNode("bob"))},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := prWithReviewersOfNode(tt.author, pullRequestNode{
				ReviewThreads: connection[reviewThreadNode]{Nodes: tt.threads},
			})

			if pr.HasThreadWaitingForAuthor != tt.expected {
				t.Errorf(
					"HasThreadWaitingForAuthor = %t, expected %t",
					pr.HasThreadWaitingForAuthor, tt.expected,
				)
			}
		})
	}
}

func TestPRWithReviewersDerivesConflicting(t *testing.T) {
	tests := []struct {
		name      string
		mergeable string
		expected  bool
	}{
		{name: "conflicting", mergeable: "CONFLICTING", expected: true},
		{name: "mergeable", mergeable: "MERGEABLE"},
		{name: "mergeability still being computed", mergeable: "UNKNOWN"},
		{name: "mergeability not returned at all"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := prWithReviewersOfNode(
				userAuthorNode("alice"), pullRequestNode{Mergeable: tt.mergeable},
			)

			if pr.Conflicting != tt.expected {
				t.Errorf("Conflicting = %t, expected %t", pr.Conflicting, tt.expected)
			}
		})
	}
}

func reviewRequestsOf(requestedReviewers ...*authorNode) connection[reviewRequestNode] {
	return connection[reviewRequestNode]{
		Nodes: utilities.Map(requestedReviewers, func(reviewer *authorNode) reviewRequestNode {
			return reviewRequestNode{RequestedReviewer: reviewer}
		}),
	}
}

// The selection reads no name off a requested user, unlike off a review's author.
func requestedUserNode(login string) *authorNode {
	return &authorNode{Login: login, Typename: userTypename}
}

// The selection reads no field off a Team, so a team request decodes to a typename alone.
func teamReviewerNode() *authorNode {
	return &authorNode{Typename: "Team"}
}

func reviewSubmittedAtHour(state, login string, hour int) reviewNode {
	submittedAt := time.Date(2026, 10, 6, hour, 0, 0, 0, time.UTC)
	return reviewNode{State: state, SubmittedAt: &submittedAt, CreatedAt: submittedAt, Author: userAuthorNode(login)}
}

func dismissalOf(previousReviewState, login string) reviewDismissedEventNode {
	return reviewDismissedEventNode{
		PreviousReviewState: previousReviewState,
		Review:              &dismissedReviewNode{Author: userAuthorNode(login)},
	}
}

func latestOpinionatedReviewOf(state, login string) latestOpinionatedReviewNode {
	return latestOpinionatedReviewNode{State: state, Author: userAuthorNode(login)}
}

// Most cases leave the reviews empty or make them disagree with latestOpinionatedReviews. An
// implementation still reading the reviews for changes requests fails those cases.
func TestPRWithReviewersDerivesOutstandingChangesRequest(t *testing.T) {
	tests := []struct {
		name                     string
		author                   *authorNode
		reviews                  []reviewNode
		latestOpinionatedReviews []latestOpinionatedReviewNode
		requestedReviewers       []*authorNode
		expected                 bool
	}{
		{
			name:   "no latest opinionated reviews at all",
			author: userAuthorNode("alice"),
		},
		{
			name:                     "a reviewer requested changes",
			author:                   userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol")},
			expected:                 true,
		},
		{
			name:   "the reviewer requested changes and then commented",
			author: userAuthorNode("alice"),
			reviews: []reviewNode{
				reviewSubmittedAtHour("CHANGES_REQUESTED", "carol", 9),
				reviewSubmittedAtHour("COMMENTED", "carol", 10),
			},
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol")},
			expected:                 true,
		},
		{
			// GitHub leaves out a reviewer whose latest opinionated review was dismissed.
			name:   "the reviewer's changes request was dismissed",
			author: userAuthorNode("alice"),
			reviews: []reviewNode{
				reviewSubmittedAtHour("CHANGES_REQUESTED", "carol", 9),
				reviewSubmittedAtHour("DISMISSED", "carol", 10),
			},
		},
		{
			name:   "the reviewer requested changes and then approved",
			author: userAuthorNode("alice"),
			reviews: []reviewNode{
				reviewSubmittedAtHour("CHANGES_REQUESTED", "carol", 9),
				reviewSubmittedAtHour("APPROVED", "carol", 10),
			},
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("APPROVED", "carol")},
		},
		{
			name:   "an approval and a changes request at the same time, GitHub picking the approval",
			author: userAuthorNode("alice"),
			reviews: []reviewNode{
				reviewSubmittedAtHour("APPROVED", "carol", 10),
				reviewSubmittedAtHour("CHANGES_REQUESTED", "carol", 10),
			},
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("APPROVED", "carol")},
		},
		{
			// writersOnly leaves out a reviewer without write access.
			name:    "a changes request by a reviewer without write access",
			author:  userAuthorNode("alice"),
			reviews: []reviewNode{reviewSubmittedAtHour("CHANGES_REQUESTED", "outsider", 9)},
		},
		{
			name:   "another reviewer's later approval",
			author: userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{
				latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol"),
				latestOpinionatedReviewOf("APPROVED", "bob"),
			},
			expected: true,
		},
		{
			name:                     "the author re-requested the reviewer who requested changes",
			author:                   userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol")},
			requestedReviewers:       []*authorNode{requestedUserNode("carol")},
		},
		{
			name:                     "a different user is requested",
			author:                   userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol")},
			requestedReviewers:       []*authorNode{requestedUserNode("bob")},
			expected:                 true,
		},
		{
			name:                     "a team is requested",
			author:                   userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol")},
			requestedReviewers:       []*authorNode{teamReviewerNode()},
			expected:                 true,
		},
		{
			name:                     "a requested reviewer GitHub reports as null",
			author:                   userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol")},
			requestedReviewers:       []*authorNode{nil},
			expected:                 true,
		},
		{
			name:   "only one of two reviewers who requested changes is re-requested",
			author: userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{
				latestOpinionatedReviewOf("CHANGES_REQUESTED", "bob"),
				latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol"),
			},
			requestedReviewers: []*authorNode{requestedUserNode("bob")},
			expected:           true,
		},
		{
			name:                     "the author requested changes on their own PR",
			author:                   userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "alice")},
		},
		{
			// A review bot is not a person asking for changes.
			name:                     "a bot requested changes",
			author:                   userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{{State: "CHANGES_REQUESTED", Author: botAuthorNode("linter")}},
		},
		{
			name:                     "a changes request by a deleted account",
			author:                   userAuthorNode("alice"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{{State: "CHANGES_REQUESTED"}},
		},
		{
			name:                     "a reviewer requested changes on a bot's PR",
			author:                   botAuthorNode("dependabot"),
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol")},
			expected:                 true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := prWithReviewersOfNode(tt.author, pullRequestNode{
				Reviews:                  connection[reviewNode]{Nodes: tt.reviews},
				LatestOpinionatedReviews: connection[latestOpinionatedReviewNode]{Nodes: tt.latestOpinionatedReviews},
				ReviewRequests:           reviewRequestsOf(tt.requestedReviewers...),
			})

			if pr.HasOutstandingChangesRequest != tt.expected {
				t.Errorf(
					"HasOutstandingChangesRequest = %t, expected %t",
					pr.HasOutstandingChangesRequest, tt.expected,
				)
			}
		})
	}
}

// A PR whose enrichment failed reaches prWithReviewers with a zero node, and must not read as
// conflicting or as anyone's turn.
func TestPRWithReviewersLeavesFlagsUnsetForAnUnenrichedPR(t *testing.T) {
	pr := prWithReviewers(
		pullRequestFromNode(pullRequestNode{Author: userAuthorNode("alice")}),
		models.Repository{},
		pullRequestNode{},
	)

	if pr.HasThreadWaitingForAuthor || pr.Conflicting || pr.HasOutstandingChangesRequest {
		t.Errorf(
			"expected all three flags unset, got threads: %t, conflicting: %t, changes request: %t",
			pr.HasThreadWaitingForAuthor, pr.Conflicting, pr.HasOutstandingChangesRequest,
		)
	}
}

// The unit tests above build nodes in Go, which cannot see a JSON tag. A mistagged field
// decodes to its zero value without an error.
func TestPRWithReviewersDerivesFlagsFromDecodedJSON(t *testing.T) {
	tests := []struct {
		name                              string
		nodeJSON                          string
		expectedConflicts                 bool
		expectedUnresolved                bool
		expectedOutstandingChangesRequest bool
	}{
		{
			// Losing reviewRequests, requestedReviewer or login leaves carol unrequested, so
			// her changes request reads as outstanding.
			name: "PR whose author re-requested the reviewer who requested changes",
			nodeJSON: `{
				"author":{"login":"alice","__typename":"User","name":"Alice"},
				"latestOpinionatedReviews":{"nodes":[
					{"state":"CHANGES_REQUESTED","author":{"login":"carol","__typename":"User","name":"Carol"}}
				]},
				"reviewRequests":{"nodes":[
					{"requestedReviewer":{"__typename":"User","login":"carol"}}
				]}
			}`,
		},
		{
			// Keeps the case above from passing on reviews that never decoded.
			name: "PR with a changes request whose reviewer is not requested",
			nodeJSON: `{
				"author":{"login":"alice","__typename":"User","name":"Alice"},
				"latestOpinionatedReviews":{"nodes":[
					{"state":"CHANGES_REQUESTED","author":{"login":"carol","__typename":"User","name":"Carol"}}
				]},
				"reviewRequests":{"nodes":[
					{"requestedReviewer":{"__typename":"User","login":"bob"}}
				]}
			}`,
			expectedOutstandingChangesRequest: true,
		},
		{
			name: "conflicting PR with one resolved and one unresolved thread",
			nodeJSON: `{
				"author":{"login":"alice","__typename":"User","name":"Alice"},
				"mergeable":"CONFLICTING",
				"reviewThreads":{"nodes":[
					{"isResolved":true,"comments":{"nodes":[
						{"author":{"login":"bob","__typename":"User"}}
					]}},
					{"isResolved":false,"comments":{"nodes":[
						{"author":{"login":"carol","__typename":"User"}}
					]}}
				]}
			}`,
			expectedConflicts:  true,
			expectedUnresolved: true,
		},
		{
			// The nested comments and author: losing either reads the thread as one nobody
			// has answered, which blocks.
			name: "PR whose author answered the only unresolved thread",
			nodeJSON: `{
				"author":{"login":"alice","__typename":"User","name":"Alice"},
				"mergeable":"MERGEABLE",
				"reviewThreads":{"nodes":[
					{"isResolved":false,"comments":{"nodes":[
						{"author":{"login":"alice","__typename":"User"}}
					]}}
				]}
			}`,
		},
		{
			// A mistagged isResolved reads this thread as unresolved, so the flag flips
			// even though the blocking case above stays true.
			name: "mergeable PR whose only thread is resolved",
			nodeJSON: `{
				"author":{"login":"alice","__typename":"User","name":"Alice"},
				"mergeable":"MERGEABLE",
				"reviewThreads":{"nodes":[
					{"isResolved":true,"comments":{"nodes":[
						{"author":{"login":"bob","__typename":"User"}}
					]}}
				]}
			}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var node pullRequestNode
			if err := json.Unmarshal([]byte(tt.nodeJSON), &node); err != nil {
				t.Fatalf("unable to decode pull request node: %v", err)
			}

			pr := prWithReviewers(pullRequestFromNode(node), models.Repository{}, node)

			if pr.Conflicting != tt.expectedConflicts {
				t.Errorf("Conflicting = %t, expected %t", pr.Conflicting, tt.expectedConflicts)
			}
			if pr.HasThreadWaitingForAuthor != tt.expectedUnresolved {
				t.Errorf(
					"HasThreadWaitingForAuthor = %t, expected %t",
					pr.HasThreadWaitingForAuthor, tt.expectedUnresolved,
				)
			}
			if pr.HasOutstandingChangesRequest != tt.expectedOutstandingChangesRequest {
				t.Errorf(
					"HasOutstandingChangesRequest = %t, expected %t",
					pr.HasOutstandingChangesRequest, tt.expectedOutstandingChangesRequest,
				)
			}
		})
	}
}

// The earliest review comes last: reviews(last: 100) arrives in an order GitHub doesn't document.
func TestPRWithReviewersTakesTheEarliestHumanReviewAsTheFirstReview(t *testing.T) {
	tests := []struct {
		name        string
		reviewsJSON string
		expected    *time.Time
	}{
		{
			name: "the earliest review by someone other than the author, among bot, self and pending ones",
			reviewsJSON: `[
				{"state":"COMMENTED","submittedAt":"2026-10-07T10:00:00Z","createdAt":"2026-10-07T10:00:00Z",
					"author":{"login":"carol","__typename":"User","name":"Carol"}},
				{"state":"COMMENTED","submittedAt":"2026-10-06T08:00:00Z","createdAt":"2026-10-06T08:00:00Z",
					"author":{"login":"linter","__typename":"Bot"}},
				{"state":"COMMENTED","submittedAt":"2026-10-06T08:30:00Z","createdAt":"2026-10-06T08:30:00Z",
					"author":{"login":"alice","__typename":"User","name":"Alice"}},
				{"state":"PENDING","submittedAt":null,"createdAt":"2026-10-06T08:45:00Z",
					"author":{"login":"dave","__typename":"User","name":"Dave"}},
				{"state":"APPROVED","submittedAt":"2026-10-06T09:00:00Z","createdAt":"2026-10-06T09:00:00Z",
					"author":{"login":"bob","__typename":"User","name":"Bob"}}
			]`,
			expected: timePtr(time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)),
		},
		{
			name: "a review without a submittedAt takes its createdAt",
			reviewsJSON: `[
				{"state":"APPROVED","submittedAt":"2026-10-07T10:00:00Z","createdAt":"2026-10-07T10:00:00Z",
					"author":{"login":"carol","__typename":"User","name":"Carol"}},
				{"state":"COMMENTED","submittedAt":null,"createdAt":"2026-10-06T09:00:00Z",
					"author":{"login":"bob","__typename":"User","name":"Bob"}}
			]`,
			expected: timePtr(time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)),
		},
		{
			name: "a review's submittedAt wins over an earlier createdAt",
			reviewsJSON: `[
				{"state":"APPROVED","submittedAt":"2026-10-06T09:00:00Z","createdAt":"2026-10-06T07:00:00Z",
					"author":{"login":"bob","__typename":"User","name":"Bob"}}
			]`,
			expected: timePtr(time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)),
		},
		{
			name: "only the author's own and a bot's reviews",
			reviewsJSON: `[
				{"state":"COMMENTED","submittedAt":"2026-10-06T08:30:00Z","createdAt":"2026-10-06T08:30:00Z",
					"author":{"login":"alice","__typename":"User","name":"Alice"}},
				{"state":"COMMENTED","submittedAt":"2026-10-06T08:00:00Z","createdAt":"2026-10-06T08:00:00Z",
					"author":{"login":"linter","__typename":"Bot"}}
			]`,
		},
		{name: "no reviews", reviewsJSON: `[]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nodeJSON := `{"author":{"login":"alice","__typename":"User","name":"Alice"},` +
				`"reviews":{"nodes":` + tt.reviewsJSON + `}}`
			var node pullRequestNode
			if err := json.Unmarshal([]byte(nodeJSON), &node); err != nil {
				t.Fatalf("unable to decode pull request node: %v", err)
			}

			pr := prWithReviewers(pullRequestFromNode(node), models.Repository{}, node)

			if !reflect.DeepEqual(pr.FirstReviewAt, tt.expected) {
				t.Errorf("FirstReviewAt = %v, expected %v", pr.FirstReviewAt, tt.expected)
			}
		})
	}
}

// Decoded from JSON, so a mistagged field shows up. Each user is set up so that one wrong rule
// moves them into or out of StaleApprovedByUsers.
func TestPRWithReviewersDerivesStaleApproversFromDecodedJSON(t *testing.T) {
	nodeJSON := `{
		"author":{"login":"alice","__typename":"User","name":"Alice"},
		"reviews":{"nodes":[
			{"state":"DISMISSED","submittedAt":"2026-10-06T09:00:00Z","createdAt":"2026-10-06T09:00:00Z",
				"author":{"login":"carol","__typename":"User","name":"Carol"}},
			{"state":"DISMISSED","submittedAt":"2026-10-07T09:00:00Z","createdAt":"2026-10-07T09:00:00Z",
				"author":{"login":"dave","__typename":"User","name":"Dave"}},
			{"state":"DISMISSED","submittedAt":"2026-10-07T10:00:00Z","createdAt":"2026-10-07T10:00:00Z",
				"author":{"login":"erin","__typename":"User","name":"Erin"}},
			{"state":"DISMISSED","submittedAt":"2026-10-07T11:00:00Z","createdAt":"2026-10-07T11:00:00Z",
				"author":{"login":"gina","__typename":"User","name":"Gina"}},
			{"state":"APPROVED","submittedAt":"2026-10-08T09:00:00Z","createdAt":"2026-10-08T09:00:00Z",
				"author":{"login":"erin","__typename":"User","name":"Erin"}}
		]},
		"latestOpinionatedReviews":{"nodes":[
			{"state":"APPROVED","author":{"login":"erin","__typename":"User","name":"Erin"}}
		]},
		"reviewDismissals":{"nodes":[
			{"previousReviewState":"APPROVED",
				"review":{"author":{"login":"carol","__typename":"User","name":"Carol"}}},
			{"previousReviewState":"APPROVED",
				"review":{"author":{"login":"carol","__typename":"User","name":"Carol"}}},
			{"previousReviewState":"APPROVED","dismissalMessage":"Outdated after the rework",
				"review":{"author":{"login":"dave","__typename":"User","name":"Dave"}}},
			{"previousReviewState":"APPROVED",
				"review":{"author":{"login":"erin","__typename":"User","name":"Erin"}}},
			{"previousReviewState":"CHANGES_REQUESTED",
				"review":{"author":{"login":"frank","__typename":"User","name":"Frank"}}},
			{"previousReviewState":"APPROVED","dismissalMessage":"The base branch was changed.",
				"review":{"author":{"login":"gina","__typename":"User","name":"Gina"}}},
			{"previousReviewState":"APPROVED",
				"review":{"author":{"login":"reviewer-app","__typename":"Bot"}}},
			{"previousReviewState":"APPROVED",
				"review":{"author":{"login":"alice","__typename":"User","name":"Alice"}}},
			{"previousReviewState":"APPROVED","review":{"author":null}},
			{"previousReviewState":"APPROVED","review":null}
		]}
	}`
	var node pullRequestNode
	if err := json.Unmarshal([]byte(nodeJSON), &node); err != nil {
		t.Fatalf("unable to decode pull request node: %v", err)
	}

	pr := prWithReviewers(pullRequestFromNode(node), models.Repository{}, node)

	expectedStaleApprovedBy := []Collaborator{
		{Login: "carol", Name: "Carol"}, {Login: "dave", Name: "Dave"}, {Login: "gina", Name: "Gina"},
	}
	if !reflect.DeepEqual(pr.StaleApprovedByUsers, expectedStaleApprovedBy) {
		t.Errorf("StaleApprovedByUsers = %+v, expected %+v", pr.StaleApprovedByUsers, expectedStaleApprovedBy)
	}
	expectedApprovedBy := []Collaborator{{Login: "erin", Name: "Erin"}}
	if !reflect.DeepEqual(pr.ApprovedByUsers, expectedApprovedBy) {
		t.Errorf("ApprovedByUsers = %+v, expected %+v", pr.ApprovedByUsers, expectedApprovedBy)
	}
	if len(pr.CommentedByUsers) != 0 {
		t.Errorf("CommentedByUsers = %+v, expected none", pr.CommentedByUsers)
	}
	expectedFirstReviewAt := timePtr(time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC))
	if !reflect.DeepEqual(pr.FirstReviewAt, expectedFirstReviewAt) {
		t.Errorf("FirstReviewAt = %v, expected %v", pr.FirstReviewAt, expectedFirstReviewAt)
	}
}

// Here the reviews feed only CommentedByUsers. Most cases make them disagree with
// latestOpinionatedReviews. An implementation still reading the reviews for approvals fails
// those cases.
func TestPRWithReviewersCountsEachReviewersLatestOpinionatedReviewAsTheirApproval(t *testing.T) {
	tests := []struct {
		name                     string
		reviews                  []reviewNode
		latestOpinionatedReviews []latestOpinionatedReviewNode
		dismissals               []reviewDismissedEventNode
		expectedApprovedBy       []string
		expectedStaleApprovedBy  []string
		expectedCommentedBy      []string
	}{
		{
			name: "an approval followed by a comment",
			reviews: []reviewNode{
				reviewSubmittedAtHour("APPROVED", "carol", 9),
				reviewSubmittedAtHour("COMMENTED", "carol", 10),
			},
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("APPROVED", "carol")},
			expectedApprovedBy:       []string{"carol"},
		},
		{
			// GitHub leaves out a reviewer whose latest opinionated review was dismissed.
			name: "an approval followed by a changes request that was dismissed",
			reviews: []reviewNode{
				reviewSubmittedAtHour("APPROVED", "carol", 9),
				reviewSubmittedAtHour("DISMISSED", "carol", 10),
			},
			dismissals:          []reviewDismissedEventNode{dismissalOf("CHANGES_REQUESTED", "carol")},
			expectedCommentedBy: []string{"carol"},
		},
		{
			name:                    "a dismissed approval",
			reviews:                 []reviewNode{reviewSubmittedAtHour("DISMISSED", "carol", 9)},
			dismissals:              []reviewDismissedEventNode{dismissalOf("APPROVED", "carol")},
			expectedStaleApprovedBy: []string{"carol"},
		},
		{
			name: "a changes request followed by an approval",
			reviews: []reviewNode{
				reviewSubmittedAtHour("CHANGES_REQUESTED", "carol", 9),
				reviewSubmittedAtHour("APPROVED", "carol", 10),
			},
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("APPROVED", "carol")},
			expectedApprovedBy:       []string{"carol"},
		},
		{
			name: "an approval followed by a changes request",
			reviews: []reviewNode{
				reviewSubmittedAtHour("APPROVED", "carol", 9),
				reviewSubmittedAtHour("CHANGES_REQUESTED", "carol", 10),
			},
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol")},
			expectedCommentedBy:      []string{"carol"},
		},
		{
			name: "an approval and a changes request at the same time, GitHub picking the changes request",
			reviews: []reviewNode{
				reviewSubmittedAtHour("APPROVED", "carol", 10),
				reviewSubmittedAtHour("CHANGES_REQUESTED", "carol", 10),
			},
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol")},
			expectedCommentedBy:      []string{"carol"},
		},
		{
			// writersOnly leaves out a reviewer without write access.
			name:                "an approval by a reviewer without write access",
			reviews:             []reviewNode{reviewSubmittedAtHour("APPROVED", "outsider", 9)},
			expectedCommentedBy: []string{"outsider"},
		},
		{
			name:                     "an approval older than the newest 100 reviews",
			reviews:                  []reviewNode{reviewSubmittedAtHour("COMMENTED", "carol", 10)},
			latestOpinionatedReviews: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("APPROVED", "carol")},
			expectedApprovedBy:       []string{"carol"},
		},
		{
			name: "another reviewer's later changes request",
			latestOpinionatedReviews: []latestOpinionatedReviewNode{
				latestOpinionatedReviewOf("APPROVED", "bob"),
				latestOpinionatedReviewOf("CHANGES_REQUESTED", "carol"),
			},
			expectedApprovedBy: []string{"bob"},
		},
		{
			name: "approvals by a bot, the PR author and a deleted account",
			latestOpinionatedReviews: []latestOpinionatedReviewNode{
				{State: "APPROVED", Author: botAuthorNode("reviewer-app")},
				latestOpinionatedReviewOf("APPROVED", "alice"),
				{State: "APPROVED"},
				latestOpinionatedReviewOf("APPROVED", "carol"),
			},
			expectedApprovedBy: []string{"carol"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := prWithReviewersOfNode(userAuthorNode("alice"), pullRequestNode{
				Reviews:                  connection[reviewNode]{Nodes: tt.reviews},
				LatestOpinionatedReviews: connection[latestOpinionatedReviewNode]{Nodes: tt.latestOpinionatedReviews},
				ReviewDismissals:         connection[reviewDismissedEventNode]{Nodes: tt.dismissals},
			})

			assertLogins(t, "ApprovedByUsers", pr.ApprovedByUsers, tt.expectedApprovedBy)
			assertLogins(t, "StaleApprovedByUsers", pr.StaleApprovedByUsers, tt.expectedStaleApprovedBy)
			assertLogins(t, "CommentedByUsers", pr.CommentedByUsers, tt.expectedCommentedBy)
		})
	}
}

// acme-ai opened the PR for alice, its assignee. bob reviews. The GitHub author is a User, so
// the bot rule can't decide for acme-ai.
func assignedPRNode(node pullRequestNode) PR {
	node.AssignedActors = connection[*authorNode]{Nodes: []*authorNode{userAuthorNode("alice")}}
	return prWithReviewersOfNode(userAuthorNode("acme-ai"), node)
}

func commentByAuthor(author *authorNode) commentNode {
	return commentNode{Author: author, CreatedAt: time.Date(2026, 10, 6, 8, 0, 0, 0, time.UTC)}
}

func threadsWithLastCommentBy(login string) connection[reviewThreadNode] {
	return connection[reviewThreadNode]{
		Nodes: []reviewThreadNode{threadWithLastComment(false, userAuthorNode(login))},
	}
}

func TestPRWithReviewersReadsThreadsAndCommentersAgainstTheAssigneesOrElseTheAuthor(t *testing.T) {
	t.Run("an assignee's last comment hands the thread back to the reviewer", func(t *testing.T) {
		pr := assignedPRNode(pullRequestNode{ReviewThreads: threadsWithLastCommentBy("alice")})
		if pr.HasThreadWaitingForAuthor {
			t.Errorf("HasThreadWaitingForAuthor = true, expected false")
		}
	})
	t.Run("the GitHub author's last comment keeps the thread waiting for the assignee", func(t *testing.T) {
		pr := assignedPRNode(pullRequestNode{ReviewThreads: threadsWithLastCommentBy("acme-ai")})
		if !pr.HasThreadWaitingForAuthor {
			t.Errorf("HasThreadWaitingForAuthor = false, expected true")
		}
	})
	t.Run("a reviewer's last comment still waits for the assignee", func(t *testing.T) {
		pr := assignedPRNode(pullRequestNode{ReviewThreads: threadsWithLastCommentBy("bob")})
		if !pr.HasThreadWaitingForAuthor {
			t.Errorf("HasThreadWaitingForAuthor = false, expected true")
		}
	})
	t.Run("the GitHub author's comment makes them a commenter, the assignee's comment and comment review don't", func(t *testing.T) {
		pr := assignedPRNode(pullRequestNode{
			Reviews: connection[reviewNode]{Nodes: []reviewNode{
				reviewSubmittedAtHour("COMMENTED", "alice", 8),
				reviewSubmittedAtHour("COMMENTED", "bob", 10),
			}},
			Comments: connection[commentNode]{Nodes: []commentNode{
				commentByAuthor(userAuthorNode("alice")), commentByAuthor(userAuthorNode("acme-ai")),
			}},
		})
		expected := []Collaborator{{Login: "bob", Name: "bob"}, {Login: "acme-ai", Name: "acme-ai"}}
		if !reflect.DeepEqual(pr.CommentedByUsers, expected) {
			t.Errorf("CommentedByUsers = %+v, expected %+v", pr.CommentedByUsers, expected)
		}
	})
	t.Run("without assignees, the GitHub author's comments make no commenter", func(t *testing.T) {
		pr := prWithReviewersOfNode(userAuthorNode("acme-ai"), pullRequestNode{
			Reviews:  connection[reviewNode]{Nodes: []reviewNode{reviewSubmittedAtHour("COMMENTED", "acme-ai", 8)}},
			Comments: connection[commentNode]{Nodes: []commentNode{commentByAuthor(userAuthorNode("acme-ai"))}},
		})
		if len(pr.CommentedByUsers) != 0 {
			t.Errorf("CommentedByUsers = %+v, expected none", pr.CommentedByUsers)
		}
	})
}

// The GitHub author's review is left out: an assignee reviewing an automation's PR is a real review.
func TestPRWithReviewersCountsAnAssigneesReviewAsTheFirstReview(t *testing.T) {
	pr := assignedPRNode(pullRequestNode{Reviews: connection[reviewNode]{Nodes: []reviewNode{
		reviewSubmittedAtHour("COMMENTED", "acme-ai", 7),
		reviewSubmittedAtHour("COMMENTED", "alice", 8),
		reviewSubmittedAtHour("COMMENTED", "bob", 10),
	}}})

	expected := time.Date(2026, 10, 6, 8, 0, 0, 0, time.UTC)
	if pr.FirstReviewAt == nil || !pr.FirstReviewAt.Equal(expected) {
		t.Errorf("FirstReviewAt = %v, expected alice's review at %v", pr.FirstReviewAt, expected)
	}
}

// GitHub counts an assignee's approval and changes request like anyone's, so these follow the
// GitHub author alone.
func TestPRWithReviewersKeepsApprovalsAndChangesRequestsOnTheGitHubAuthor(t *testing.T) {
	t.Run("an assignee's approval approves", func(t *testing.T) {
		pr := assignedPRNode(pullRequestNode{
			LatestOpinionatedReviews: connection[latestOpinionatedReviewNode]{
				Nodes: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("APPROVED", "alice")},
			},
		})
		expected := []Collaborator{{Login: "alice", Name: "alice"}}
		if !reflect.DeepEqual(pr.ApprovedByUsers, expected) {
			t.Errorf("ApprovedByUsers = %+v, expected %+v", pr.ApprovedByUsers, expected)
		}
	})
	t.Run("an assignee's dismissed approval makes them a stale approver", func(t *testing.T) {
		pr := assignedPRNode(pullRequestNode{
			ReviewDismissals: connection[reviewDismissedEventNode]{
				Nodes: []reviewDismissedEventNode{dismissalOf("APPROVED", "alice")},
			},
		})
		expected := []Collaborator{{Login: "alice", Name: "alice"}}
		if !reflect.DeepEqual(pr.StaleApprovedByUsers, expected) {
			t.Errorf("StaleApprovedByUsers = %+v, expected %+v", pr.StaleApprovedByUsers, expected)
		}
	})
	t.Run("an assignee's changes request is outstanding", func(t *testing.T) {
		pr := assignedPRNode(pullRequestNode{
			LatestOpinionatedReviews: connection[latestOpinionatedReviewNode]{
				Nodes: []latestOpinionatedReviewNode{latestOpinionatedReviewOf("CHANGES_REQUESTED", "alice")},
			},
		})
		if !pr.HasOutstandingChangesRequest {
			t.Errorf("HasOutstandingChangesRequest = false, expected true")
		}
	})
}
