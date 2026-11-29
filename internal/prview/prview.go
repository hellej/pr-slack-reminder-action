// Package prview enriches raw GitHub PR data with additional metadata
// for message and canvas display. It handles Slack user ID mapping, age and
// activity calculation, sorting, and grouping by repository. It also renders
// the reviewer, activity and merged-time texts a PR row shows.
package prview

import (
	"slices"
	"time"

	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/githubclient"
	"github.com/hellej/pr-slack-reminder-action/internal/config"
	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
)

// A PR counts as recently updated until its last activity is this old. GetActivityText flips
// its wording at the same boundary.
const RecentActivityThreshold = 24 * time.Hour

type PR struct {
	*githubclient.PR
	// The assignees, or the GitHub author alone. See [prview.spec.md § Behaviour](prview.spec.md#behaviour)
	ShownAuthors   []Collaborator
	Approvers      []Collaborator
	Commenters     []Collaborator // Users who commented on the PR, neither approving it nor a stale approver
	StaleApprovers []Collaborator // Users whose approval was dismissed
	IsOldPR        bool           // Weekday age past the old-PR threshold

	isShownUnderAssignees bool
}

type Collaborator struct {
	*githubclient.Collaborator
	SlackUserID string // empty string if not available
}

func NewCollaborator(c githubclient.Collaborator, slackUserId string) Collaborator {
	return Collaborator{
		Collaborator: &c,
		SlackUserID:  slackUserId,
	}
}

// What action a PR needs next, and from whom (the values are identifiers, not headings).
type PRNextAction string

const (
	NextActionInMergeQueue     PRNextAction = "in merge queue"
	NextActionReadyToMerge     PRNextAction = "ready to merge"
	NextActionWaitingForAuthor PRNextAction = "waiting for author"
	NextActionWaitingForReview PRNextAction = "waiting for review"
)

// Returns the next action of the first check that matches, so an earlier check wins every
// overlap: one reviewer's approval beside another's outstanding changes request leaves the PR
// ready to merge. A conflict or a failing required check keeps an approved PR in
// NextActionWaitingForAuthor (vs NextActionReadyToMerge), while an unreviewed one stays in the
// review queue (neither should block review).
func (pr PR) GetNextAction() PRNextAction {
	// defensive nil check, should not happen
	if pr.PR == nil {
		return NextActionWaitingForReview
	}

	if pr.IsInMergeQueue {
		return NextActionInMergeQueue
	}
	if pr.isApproved() && !pr.HasThreadWaitingForAuthor && !pr.Conflicting && !pr.isFailingRequiredChecks() {
		return NextActionReadyToMerge
	}
	if pr.isApproved() || pr.HasOutstandingChangesRequest || pr.HasThreadWaitingForAuthor {
		return NextActionWaitingForAuthor
	}
	return NextActionWaitingForReview
}

// One thing blocking a PR's merge. The value is the text its row shows.
type MergeBlocker string

const (
	MergeBlockerFailingChecks MergeBlocker = "CI failing"
	MergeBlockerConflicts     MergeBlocker = "conflicts"
)

func (pr PR) MergeBlockers() []MergeBlocker {
	if pr.PR == nil {
		return nil
	}
	var mergeBlockers []MergeBlocker
	// An unapproved PR's check status is never fetched. See [prview.spec.md § Oddities](prview.spec.md#oddities)
	if pr.isApproved() && pr.isFailingRequiredChecks() {
		mergeBlockers = append(mergeBlockers, MergeBlockerFailingChecks)
	}
	if pr.Conflicting {
		mergeBlockers = append(mergeBlockers, MergeBlockerConflicts)
	}
	return mergeBlockers
}

// Asks stale approvers to approve again only on a PR waiting for review. See [prview.spec.md § Behaviour](prview.spec.md#behaviour)
func (pr PR) ReviewerGroupsForOpenRow() (staleApprovers, commenters []Collaborator) {
	if pr.GetNextAction() == NextActionWaitingForReview {
		return pr.StaleApprovers, pr.Commenters
	}
	return nil, slices.Concat(pr.Commenters, pr.StaleApprovers)
}

func (pr PR) isApproved() bool {
	return len(pr.Approvers) > 0
}

func (pr PR) isFailingRequiredChecks() bool {
	return pr.RequiredChecksStatus == githubclient.RequiredChecksFailing
}

func (pr PR) GetPRAgeText() string {
	return durationText(time.Since(pr.ReadyForReviewAt()))
}

func (pr PR) IsOpen() bool { return !pr.GetDraft() }

func (pr PR) IsDraft() bool { return pr.GetDraft() }

// Names the update time as last activity and unknown activity as nil.
func (pr PR) LastActivityAt() *time.Time {
	updatedAt := pr.GetUpdatedAt()
	if updatedAt.IsZero() {
		return nil
	}
	return &updatedAt
}

// True when the PR saw activity within threshold of asOf. A PR with unknown activity counts as active.
func (pr PR) IsActiveAsOf(asOf time.Time, threshold time.Duration) bool {
	updatedAt := pr.GetUpdatedAt()
	return updatedAt.IsZero() || !updatedAt.Before(asOf.Add(-threshold))
}

func (pr PR) IsRecentlyUpdated() bool {
	return pr.IsActiveAsOf(time.Now(), RecentActivityThreshold)
}

func (pr PR) IsMerged() bool {
	return pr.GetMerged()
}

func BuildPRViews(prs []githubclient.PR, config config.ContentInputs) []PR {
	return utilities.Map(prs, func(pr githubclient.PR) PR {
		return buildPRView(pr, config)
	})
}

func buildPRView(pr githubclient.PR, config config.ContentInputs) PR {
	isShownUnderAssignees := config.ShowAssigneesAsAuthors && len(pr.Assignees) > 0
	return PR{
		PR:                    &pr,
		ShownAuthors:          withSlackUserIds(shownAuthors(pr, isShownUnderAssignees), config.SlackUserIdByGitHubUsername),
		isShownUnderAssignees: isShownUnderAssignees,
		Approvers:             withSlackUserIds(pr.ApprovedByUsers, config.SlackUserIdByGitHubUsername),
		Commenters:            withSlackUserIds(pr.CommentedByUsers, config.SlackUserIdByGitHubUsername),
		StaleApprovers: withSlackUserIds(
			pr.StaleApprovedByUsers, config.SlackUserIdByGitHubUsername,
		),
		IsOldPR: isWeekdayAgeOver(pr, config.OldPRThresholdHours),
	}
}

func shownAuthors(pr githubclient.PR, isShownUnderAssignees bool) []githubclient.Collaborator {
	if isShownUnderAssignees {
		return pr.Assignees
	}
	return []githubclient.Collaborator{pr.Author}
}

func withSlackUserIds(
	collaborators []githubclient.Collaborator,
	slackUserIdByGitHubUsername map[string]string,
) []Collaborator {
	return utilities.Map(collaborators, func(c githubclient.Collaborator) Collaborator {
		return NewCollaborator(c, slackUserIdByGitHubUsername[c.Login])
	})
}

type RepositoryPRs struct {
	Repository models.Repository
	PRs        []PR
}

// Buckets PRs by repository, ordered by each repository's first PR in the given list. PRs keep
// their given order within a bucket, so an already-sorted list decides both orders.
func GroupPRsByRepositoriesInGivenOrder(prs []PR) []RepositoryPRs {
	buckets := bucketPRsByRepository(prs)
	pathsInGivenOrder := utilities.UniqueFunc(
		utilities.Map(prs, func(pr PR) string { return pr.Repository.GetPath() }),
		func(a, b string) bool { return a == b },
	)
	return buckets.groupsForPaths(pathsInGivenOrder)
}

type repositoryBuckets struct {
	repositoryByPath    map[string]models.Repository
	prsByRepositoryPath map[string][]PR
}

func bucketPRsByRepository(prs []PR) repositoryBuckets {
	buckets := repositoryBuckets{
		repositoryByPath:    make(map[string]models.Repository),
		prsByRepositoryPath: make(map[string][]PR),
	}
	for _, pr := range prs {
		path := pr.Repository.GetPath()
		buckets.repositoryByPath[path] = pr.Repository
		buckets.prsByRepositoryPath[path] = append(buckets.prsByRepositoryPath[path], pr)
	}
	return buckets
}

func (buckets repositoryBuckets) groupsForPaths(paths []string) []RepositoryPRs {
	return utilities.Map(paths, func(path string) RepositoryPRs {
		return RepositoryPRs{
			Repository: buckets.repositoryByPath[path],
			PRs:        buckets.prsByRepositoryPath[path],
		}
	})
}

// SortPRsNewestFirst returns the PRs ordered by the given timestamp, newest first. PRs whose
// timestamp is nil are unknown rather than old, so they sort last, keeping their given order
// among themselves. The given slice is left untouched.
func SortPRsNewestFirst(prs []PR, timestamp func(PR) *time.Time) []PR {
	sorted := slices.Clone(prs)
	slices.SortStableFunc(sorted, func(a, b PR) int {
		timestampA, timestampB := timestamp(a), timestamp(b)
		if timestampA == nil && timestampB == nil {
			return 0
		}
		if timestampA == nil {
			return 1
		}
		if timestampB == nil {
			return -1
		}
		return timestampB.Compare(*timestampA)
	})
	return sorted
}

func SortPRsWithStaleApproversFirst(prs []PR) []PR {
	return slices.Concat(
		utilities.Filter(prs, PR.hasStaleApprovers),
		utilities.Filter(prs, func(pr PR) bool { return !pr.hasStaleApprovers() }),
	)
}

func (pr PR) hasStaleApprovers() bool {
	return len(pr.StaleApprovers) > 0
}

func SortPRsOldestToNewest(prs []PR) []PR {
	slices.SortStableFunc(prs, func(a, b PR) int {
		if !a.ReadyForReviewAt().Equal(b.ReadyForReviewAt()) {
			return a.ReadyForReviewAt().Compare(b.ReadyForReviewAt())
		}
		return a.GetUpdatedAt().Compare(b.GetUpdatedAt())
	})
	return prs
}

func isWeekdayAgeOver(pr githubclient.PR, thresholdHours int) bool {
	if thresholdHours == 0 {
		return false
	}
	if !pr.HasReadyForReviewTime() {
		return true
	}
	return WeekdayTimeBetween(pr.ReadyForReviewAt(), time.Now()) > time.Duration(thresholdHours)*time.Hour
}

// WeekdayTimeBetween returns the part of from..to falling on Monday to Friday, UTC. It walks one
// day at a time, so a zero from would walk from year 1 and overflow: callers guard it.
func WeekdayTimeBetween(from, to time.Time) time.Duration {
	if !from.Before(to) {
		return 0
	}
	var weekdayTime time.Duration
	for dayStart := from.UTC().Truncate(24 * time.Hour); dayStart.Before(to); dayStart = dayStart.AddDate(0, 0, 1) {
		if isWeekend(dayStart) {
			continue
		}
		spanStartInDay := dayStart
		if from.After(dayStart) {
			spanStartInDay = from
		}
		spanEndInDay := dayStart.AddDate(0, 0, 1)
		if to.Before(spanEndInDay) {
			spanEndInDay = to
		}
		weekdayTime += spanEndInDay.Sub(spanStartInDay)
	}
	return weekdayTime
}

func isWeekend(day time.Time) bool {
	return day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
}
