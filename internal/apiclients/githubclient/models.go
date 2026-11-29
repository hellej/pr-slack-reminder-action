package githubclient

import (
	"cmp"
	"slices"
	"time"

	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
)

type PullRequest struct {
	Number    int
	Title     string
	HTMLURL   string
	CreatedAt time.Time
	UpdatedAt time.Time
	State     string
	Merged    bool
	Draft     bool
	Labels    []string
	Author    Collaborator
	// Nil for a PR that was never merged.
	MergedAt *time.Time
}

func (p *PullRequest) GetNumber() int {
	if p == nil {
		return 0
	}
	return p.Number
}

func (p *PullRequest) GetTitle() string {
	if p == nil {
		return ""
	}
	return p.Title
}

func (p *PullRequest) GetHTMLURL() string {
	if p == nil {
		return ""
	}
	return p.HTMLURL
}

func (p *PullRequest) GetCreatedAt() time.Time {
	if p == nil {
		return time.Time{}
	}
	return p.CreatedAt
}

func (p *PullRequest) GetMergedAt() *time.Time {
	if p == nil {
		return nil
	}
	return p.MergedAt
}

func (p *PullRequest) GetUpdatedAt() time.Time {
	if p == nil {
		return time.Time{}
	}
	return p.UpdatedAt
}

func (p *PullRequest) GetState() string {
	if p == nil {
		return ""
	}
	return p.State
}

func (p *PullRequest) GetMerged() bool {
	if p == nil {
		return false
	}
	return p.Merged
}

func (p *PullRequest) GetDraft() bool {
	if p == nil {
		return false
	}
	return p.Draft
}

type PR struct {
	*PullRequest
	Repository       models.Repository
	ApprovedByUsers  []Collaborator
	CommentedByUsers []Collaborator // reviewers who commented the PR, neither approving it nor a stale approver
	// Users whose approval was dismissed. See [githubclient.spec.md § Oddities](githubclient.spec.md#oddities)
	StaleApprovedByUsers []Collaborator `json:",omitempty"`
	// Empty unless the fetch had PRFetchOptions.IsReadingAssignees on. See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
	Assignees    []Collaborator `json:",omitempty"`
	SnoozedUntil *time.Time
	// An unresolved review thread whose last comment came from someone other than the assignees
	// (the GitHub author when there are none) or a bot. A thread with no comments, or one whose
	// last commenter GitHub no longer reports, counts too.
	HasThreadWaitingForAuthor    bool
	Conflicting                  bool // cannot be merged as it stands
	HasOutstandingChangesRequest bool
	// False for PRs from GetPRs. See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
	IsInMergeQueue bool `json:",omitempty"`
	// Nil without a draft-to-ready switch. See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
	FirstReadyForReviewEventAt *time.Time
	// Nil without a submitted review by a person other than the GitHub author. See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
	FirstReviewAt *time.Time
	// False after a failed enrichment. See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
	HasCompleteReviewerInfo bool
	// Never saved in a merged PR cache. See [githubclient.spec.md § Oddities](githubclient.spec.md#oddities)
	RequiredChecksStatus RequiredChecksStatus `json:",omitempty"`
}

func (p PR) GetPullRequestRef() models.PullRequestRef {
	return models.PullRequestRef{Repository: p.Repository, Number: p.GetNumber()}
}

func (p PR) ReadyForReviewAt() time.Time {
	if p.FirstReadyForReviewEventAt != nil {
		return *p.FirstReadyForReviewEventAt
	}
	return p.GetCreatedAt()
}

func (p PR) HasReadyForReviewTime() bool {
	return !p.ReadyForReviewAt().IsZero()
}

type PRResult struct {
	pr         *PullRequest
	repository models.Repository
}

// Filtering, capping and logging run over listed PRs in "post" run mode and over fetched ones in
// "update" run mode.
type repositoryPullRequest interface {
	getPullRequest() *PullRequest
	getRepository() models.Repository
}

func (r PRResult) getPullRequest() *PullRequest { return r.pr }

func (r PRResult) getRepository() models.Repository { return r.repository }

func (r PRResult) getPullRequestRef() models.PullRequestRef {
	return models.PullRequestRef{Repository: r.repository, Number: r.pr.GetNumber()}
}

func (p PR) getPullRequest() *PullRequest { return p.PullRequest }

func (p PR) getRepository() models.Repository { return p.Repository }

type Collaborator struct {
	Login string // GitHub username
	Name  string // GitHub name if available
}

type TimelineComment struct {
	Body      string
	CreatedAt time.Time
}

// Returns the GitHub name if available, otherwise login.
func (c Collaborator) GetGitHubName() string {
	return cmp.Or(c.Name, c.Login)
}

// GitHub counts an assignee's approval, so stale approvers leave out the GitHub author alone.
// Commenters leave out the assignees, else the GitHub author. See [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
func deriveStaleApproversAndCommenters(
	author Collaborator,
	assigneesOrAuthor, approvedBy, dismissedApprovers, reviewAuthors, timelineCommenters []Collaborator,
) (staleApprovedBy, commentedBy []Collaborator) {
	staleApprovedBy = utilities.Filter(
		utilities.UniqueFunc(dismissedApprovers, isUniqueCollaborator),
		isNotAmong(slices.Concat([]Collaborator{author}, approvedBy)),
	)

	allCommenters := slices.Concat(reviewAuthors, timelineCommenters)
	commentedBy = utilities.Filter(
		utilities.UniqueFunc(allCommenters, isUniqueCollaborator),
		isNotAmong(slices.Concat(assigneesOrAuthor, approvedBy, staleApprovedBy)),
	)
	return staleApprovedBy, commentedBy
}

func isUniqueCollaborator(a, b Collaborator) bool {
	return a.Login == b.Login
}

func isNotAmong(collaborators []Collaborator) func(c Collaborator) bool {
	return func(c Collaborator) bool { return !hasLoginAmong(collaborators, c.Login) }
}

func hasLoginAmong(collaborators []Collaborator, login string) bool {
	return slices.ContainsFunc(collaborators, func(c Collaborator) bool { return c.Login == login })
}
