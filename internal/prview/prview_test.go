package prview_test

import (
	"slices"
	"testing"
	"time"

	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/githubclient"
	"github.com/hellej/pr-slack-reminder-action/internal/config"
	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/prview"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
)

func testPR(number int, createdAt, updatedAt time.Time) githubclient.PR {
	return githubclient.PR{
		PullRequest: &githubclient.PullRequest{
			Number:    number,
			CreatedAt: createdAt,
			UpdatedAt: updatedAt,
			Author:    githubclient.Collaborator{Login: "author"},
		},
	}
}

func testPRView(number int, createdAt, updatedAt time.Time) prview.PR {
	return prview.PR{
		PR: &githubclient.PR{
			PullRequest: &githubclient.PullRequest{
				Number:    number,
				CreatedAt: createdAt,
				UpdatedAt: updatedAt,
				Author:    githubclient.Collaborator{Login: "author"},
			},
		},
	}
}

func TestBuildPRViewsReturnsGivenOrder(t *testing.T) {
	now := time.Now()
	pr1 := testPR(1, now.Add(-30*time.Hour), now.Add(-30*time.Hour))
	pr3 := testPR(2, now.Add(-1*time.Hour), now.Add(-1*time.Hour))
	pr2 := testPR(3, now.Add(-40*time.Hour), now.Add(-40*time.Hour))

	prViews := prview.BuildPRViews([]githubclient.PR{pr1, pr3, pr2}, config.ContentInputs{})

	want := []int{1, 2, 3}
	got := utilities.Map(prViews, func(pr prview.PR) int { return pr.GetNumber() })

	if !slices.Equal(got, want) {
		t.Errorf("expected PR views to be in order %v, got %v", want, got)
	}
}

func TestBuildPRViewsAttachesSlackUserIDsToStaleApprovers(t *testing.T) {
	pr := testPR(1, time.Now(), time.Now())
	pr.StaleApprovedByUsers = []githubclient.Collaborator{{Login: "mapped"}, {Login: "unmapped"}}

	prViews := prview.BuildPRViews([]githubclient.PR{pr}, config.ContentInputs{
		SlackUserIdByGitHubUsername: map[string]string{"mapped": "U2234567890"},
	})

	slackUserIDs := utilities.Map(prViews[0].StaleApprovers, func(c prview.Collaborator) string {
		return c.SlackUserID
	})
	if expected := []string{"U2234567890", ""}; !slices.Equal(slackUserIDs, expected) {
		t.Errorf("stale approvers' Slack user IDs = %q, expected %q", slackUserIDs, expected)
	}
}

func TestBuildPRViewsIsOldPRFlagSetCorrectly(t *testing.T) {
	now := time.Now()
	pr1 := testPR(1, now.Add(-1*time.Hour), now.Add(-1*time.Hour))
	pr3 := testPR(2, now.Add(-30*time.Hour), now.Add(-30*time.Hour))
	pr2 := testPR(3, now.Add(-90*time.Hour), now.Add(-90*time.Hour))
	prWithUnknownCreationTime := testPR(4, time.Time{}, now.Add(-1*time.Hour))
	prWithUnknownCreationTimeMarkedReadyRecently := testPR(5, time.Time{}, now.Add(-1*time.Hour))
	prWithUnknownCreationTimeMarkedReadyRecently.FirstReadyForReviewEventAt = timePointer(now.Add(-1 * time.Hour))

	prViews := prview.BuildPRViews(
		[]githubclient.PR{
			pr1, pr3, pr2, prWithUnknownCreationTime, prWithUnknownCreationTimeMarkedReadyRecently,
		},
		config.ContentInputs{OldPRThresholdHours: 35},
	)

	isOld := func(pr prview.PR) bool {
		return pr.IsOldPR
	}

	want := []bool{false, false, true, true, false}
	got := utilities.Map(prViews, isOld)

	if !slices.Equal(got, want) {
		t.Errorf("expected PR views to have IsOldPR flags %v, got %v", want, got)
	}

}

// Any 7 calendar days hold exactly 48 weekend hours, so a PR 7 days old has 120 weekday hours.
func TestBuildPRViewsCountsOnlyWeekdayTimeTowardsTheOldPRThreshold(t *testing.T) {
	sevenDaysAgo := time.Now().Add(-7 * 24 * time.Hour)
	tests := []struct {
		name                string
		oldPRThresholdHours int
		expected            bool
	}{
		{name: "threshold under 120 weekday hours", oldPRThresholdHours: 119, expected: true},
		{name: "threshold over 120 weekday hours", oldPRThresholdHours: 144, expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prViews := prview.BuildPRViews(
				[]githubclient.PR{testPR(1, sevenDaysAgo, time.Time{})},
				config.ContentInputs{OldPRThresholdHours: tt.oldPRThresholdHours},
			)

			if prViews[0].IsOldPR != tt.expected {
				t.Errorf("expected IsOldPR %v, got %v", tt.expected, prViews[0].IsOldPR)
			}
		})
	}
}

func TestSortPRsOldestToNewest(t *testing.T) {
	now := time.Now()
	oldest := testPRView(1, now.Add(-48*time.Hour), now.Add(-48*time.Hour))
	middle := testPRView(2, now.Add(-24*time.Hour), now.Add(-24*time.Hour))
	newest := testPRView(3, now.Add(-1*time.Hour), now.Add(-1*time.Hour))

	result := prview.SortPRsOldestToNewest([]prview.PR{newest, oldest, middle})

	want := []int{1, 2, 3}
	for i, number := range want {
		if result[i].GetNumber() != number {
			t.Errorf("expected PR at position %d to be #%d, got #%d", i, number, result[i].GetNumber())
		}
	}
}

// Creation order runs opposite to update order, so a tie-break on creation time fails.
func TestSortPRsOldestToNewestBreaksReadyForReviewTiesByUpdatedAt(t *testing.T) {
	now := time.Now()
	sameReadyForReviewAt := now.Add(-24 * time.Hour)
	updatedLater := testPRView(1, now.Add(-48*time.Hour), now.Add(-1*time.Hour))
	updatedLater.FirstReadyForReviewEventAt = &sameReadyForReviewAt
	updatedEarlier := testPRView(2, now.Add(-30*time.Hour), now.Add(-2*time.Hour))
	updatedEarlier.FirstReadyForReviewEventAt = &sameReadyForReviewAt

	result := prview.SortPRsOldestToNewest(
		[]prview.PR{updatedLater, updatedEarlier},
	)

	if result[0].GetNumber() != 2 || result[1].GetNumber() != 1 {
		t.Errorf(
			"expected PR #2 (updated earlier) before PR #1 (updated later), got order [#%d, #%d]",
			result[0].GetNumber(), result[1].GetNumber(),
		)
	}
}

func testPRInRepository(number int, repository models.Repository) prview.PR {
	pr := testPR(number, time.Time{}, time.Time{})
	pr.Repository = repository
	return prview.PR{PR: &pr}
}

func TestGroupPRsByRepositoriesInGivenOrder(t *testing.T) {
	repoA := models.Repository{Owner: "org", Name: "alpha"}
	repoB := models.Repository{Owner: "org", Name: "beta"}
	repoC := models.Repository{Owner: "another-org", Name: "gamma"}
	repoD := models.Repository{Owner: "another-org", Name: "alpha"}

	tests := []struct {
		name                string
		prs                 []prview.PR
		expectedRepos       []models.Repository
		expectedPRNumbersBy map[string][]int
	}{
		{
			name:                "no PRs",
			prs:                 []prview.PR{},
			expectedRepos:       []models.Repository{},
			expectedPRNumbersBy: map[string][]int{},
		},
		{
			name: "single repository keeps every PR in one group",
			prs: []prview.PR{
				testPRInRepository(1, repoA),
				testPRInRepository(2, repoA),
			},
			expectedRepos:       []models.Repository{repoA},
			expectedPRNumbersBy: map[string][]int{"org/alpha": {1, 2}},
		},
		{
			// Alphabetical order would be another-org/gamma, org/alpha, org/beta, so this case
			// fails against alphabetical bucket ordering.
			name: "multiple repositories are ordered by their first PR in the given list",
			prs: []prview.PR{
				testPRInRepository(4, repoB),
				testPRInRepository(2, repoC),
				testPRInRepository(3, repoA),
				testPRInRepository(1, repoB),
			},
			expectedRepos: []models.Repository{repoB, repoC, repoA},
			expectedPRNumbersBy: map[string][]int{
				// Not ascending by number, so an ascending within-bucket sort fails here; the
				// single-repository case catches a descending one.
				"org/beta":          {4, 1},
				"another-org/gamma": {2},
				"org/alpha":         {3},
			},
		},
		{
			// repoD shares its Name with repoA but not its Owner, so grouping by GetPath()
			// alone tells them apart; grouping by Name would merge them into one bucket.
			name: "same repository name under different owners stays in separate groups",
			prs: []prview.PR{
				testPRInRepository(1, repoA),
				testPRInRepository(2, repoD),
			},
			expectedRepos: []models.Repository{repoA, repoD},
			expectedPRNumbersBy: map[string][]int{
				"org/alpha":         {1},
				"another-org/alpha": {2},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			groups := prview.GroupPRsByRepositoriesInGivenOrder(tt.prs)

			if len(groups) != len(tt.expectedRepos) {
				t.Fatalf("expected %d groups, got %d", len(tt.expectedRepos), len(groups))
			}
			for i, expectedRepo := range tt.expectedRepos {
				if groups[i].Repository != expectedRepo {
					t.Errorf("expected group %d to be %v, got %v", i, expectedRepo, groups[i].Repository)
				}
				expectedNumbers := tt.expectedPRNumbersBy[expectedRepo.GetPath()]
				numbers := utilities.Map(groups[i].PRs, func(pr prview.PR) int { return pr.GetNumber() })
				if !slices.Equal(numbers, expectedNumbers) {
					t.Errorf(
						"expected PR numbers %v for %s, got %v",
						expectedNumbers, expectedRepo.GetPath(), numbers,
					)
				}
			}
		})
	}
}

func testCollaborator(name string) prview.Collaborator {
	return prview.Collaborator{Collaborator: &githubclient.Collaborator{Login: name, Name: name}}
}

func TestGetReviewersTextSegments(t *testing.T) {
	alice := testCollaborator("Alice")
	bob := testCollaborator("Bob")
	carol := testCollaborator("Carol")

	dana := testCollaborator("Dana")

	tests := []struct {
		name           string
		approvers      []prview.Collaborator
		staleApprovers []prview.Collaborator
		commenters     []prview.Collaborator
		mergeBlockers  []prview.MergeBlocker
		expected       []string
	}{
		{
			name:     "no reviewers",
			expected: nil,
		},
		{
			name:      "approvers only",
			approvers: []prview.Collaborator{alice, bob},
			expected:  []string{" (✅ ", "Alice", ", ", "Bob", ")"},
		},
		{
			name:       "commenters only",
			commenters: []prview.Collaborator{carol},
			expected:   []string{" (💬 ", "Carol", ")"},
		},
		{
			name:       "approvers and commenters",
			approvers:  []prview.Collaborator{alice},
			commenters: []prview.Collaborator{bob, carol},
			expected:   []string{" (✅ ", "Alice", " / 💬 ", "Bob", ", ", "Carol", ")"},
		},
		{
			name:          "approvers, commenters and a merge blocker",
			approvers:     []prview.Collaborator{alice},
			commenters:    []prview.Collaborator{bob},
			mergeBlockers: []prview.MergeBlocker{prview.MergeBlockerFailingChecks},
			expected:      []string{" (✅ ", "Alice", " / 💬 ", "Bob", " / CI failing", ")"},
		},
		{
			name:      "approvers and two merge blockers",
			approvers: []prview.Collaborator{alice, bob},
			// A second blocker, which only plan 020 adds, shows the join.
			mergeBlockers: []prview.MergeBlocker{prview.MergeBlockerFailingChecks, prview.MergeBlocker("conflicts")},
			expected:      []string{" (✅ ", "Alice", ", ", "Bob", " / CI failing, conflicts", ")"},
		},
		{
			name:           "stale approvers only",
			staleApprovers: []prview.Collaborator{alice, bob},
			expected:       []string{" (🔁 ", "Alice", ", ", "Bob", ")"},
		},
		{
			name:           "every group and a merge blocker, in order",
			approvers:      []prview.Collaborator{dana},
			staleApprovers: []prview.Collaborator{carol},
			commenters:     []prview.Collaborator{alice, bob},
			mergeBlockers:  []prview.MergeBlocker{prview.MergeBlockerConflicts},
			expected: []string{
				" (✅ ", "Dana", " / 🔁 ", "Carol", " / 💬 ", "Alice", ", ", "Bob", " / conflicts", ")",
			},
		},
		{
			name:           "stale approvers and commenters",
			staleApprovers: []prview.Collaborator{carol},
			commenters:     []prview.Collaborator{alice},
			expected:       []string{" (🔁 ", "Carol", " / 💬 ", "Alice", ")"},
		},
		{
			name:           "approvers and stale approvers",
			approvers:      []prview.Collaborator{alice},
			staleApprovers: []prview.Collaborator{bob},
			expected:       []string{" (✅ ", "Alice", " / 🔁 ", "Bob", ")"},
		},
		{
			name:          "no reviewers, a merge blocker",
			mergeBlockers: []prview.MergeBlocker{prview.MergeBlockerFailingChecks},
			expected:      []string{" (CI failing)"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			segments := prview.GetReviewersTextSegments(
				tt.approvers, tt.staleApprovers, tt.commenters, tt.mergeBlockers,
			)
			if !slices.Equal(segments, tt.expected) {
				t.Errorf("expected segments %q, got %q", tt.expected, segments)
			}
		})
	}
}

func TestGetPRAgeDisplayText(t *testing.T) {
	// 7 calendar days always hold 48 weekend hours, so the text tells calendar time from weekday time.
	sevenDays := 7 * 24 * time.Hour
	tests := []struct {
		name     string
		age      time.Duration
		isOldPR  bool
		expected string
	}{
		{name: "PR under the old-PR threshold", age: sevenDays, isOldPR: false, expected: "7 days ago"},
		{name: "PR past the old-PR threshold", age: sevenDays, isOldPR: true, expected: "7 days old"},
		{name: "PR ready for review under a minute ago", age: 59 * time.Second, expected: "just now"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := testPR(1, time.Now().Add(-tt.age), time.Time{})
			prView := prview.PR{PR: &pr, IsOldPR: tt.isOldPR}

			if prView.GetPRAgeDisplayText() != tt.expected {
				t.Errorf("expected '%s', got '%s'", tt.expected, prView.GetPRAgeDisplayText())
			}
		})
	}
}

func testPRWithUpdatedAt(number int, updatedAt time.Time) prview.PR {
	pr := testPR(number, time.Time{}, updatedAt)
	return prview.PR{PR: &pr}
}

func timePointer(t time.Time) *time.Time {
	return &t
}

func TestGetActivityText(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name      string
		updatedAt time.Time
		expected  string
	}{
		{name: "unknown activity", updatedAt: time.Time{}, expected: ""},
		{name: "under a minute ago", updatedAt: now.Add(-59 * time.Second), expected: "updated just now"},
		{name: "a minute ago", updatedAt: now.Add(-time.Minute), expected: "updated 1 minute ago"},
		{
			name:      "minutes ago",
			updatedAt: now.Add(-30 * time.Minute),
			expected:  "updated 30 minutes ago",
		},
		{
			name:      "hours ago",
			updatedAt: now.Add(-5 * time.Hour),
			expected:  "updated 5 hours ago",
		},
		{
			name:      "just under the day cutover",
			updatedAt: now.Add(-23*time.Hour - 30*time.Minute),
			expected:  "updated 24 hours ago",
		},
		{
			name:      "one hour under the day cutover",
			updatedAt: now.Add(-23 * time.Hour),
			expected:  "updated 23 hours ago",
		},
		{
			name:      "exactly at the day cutover",
			updatedAt: now.Add(-24 * time.Hour),
			expected:  "idle 1 day",
		},
		{
			name:      "just past the day cutover",
			updatedAt: now.Add(-24*time.Hour - 30*time.Minute),
			expected:  "idle 1 day",
		},
		{
			name:      "idle for days",
			updatedAt: now.Add(-72 * time.Hour),
			expected:  "idle 3 days",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := testPRWithUpdatedAt(1, tt.updatedAt)
			if got := pr.GetActivityText(); got != tt.expected {
				t.Errorf("expected '%s', got '%s'", tt.expected, got)
			}
		})
	}
}

func testMergedPRWithNumber(number int, mergedAt *time.Time) prview.PR {
	pr := testPR(number, time.Time{}, time.Time{})
	pr.MergedAt = mergedAt
	return prview.PR{PR: &pr}
}

func TestGetMergedText(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name     string
		mergedAt *time.Time
		expected string
	}{
		{name: "never merged", mergedAt: nil, expected: ""},
		{name: "under a minute ago", mergedAt: timePointer(now.Add(-59 * time.Second)), expected: "merged just now"},
		{
			name:     "minutes ago",
			mergedAt: timePointer(now.Add(-30 * time.Minute)),
			expected: "merged 30 minutes ago",
		},
		{
			name:     "hours ago",
			mergedAt: timePointer(now.Add(-2 * time.Hour)),
			expected: "merged 2 hours ago",
		},
		{
			name:     "days ago",
			mergedAt: timePointer(now.Add(-72 * time.Hour)),
			expected: "merged 3 days ago",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := testMergedPRWithNumber(1, tt.mergedAt).GetMergedText(); got != tt.expected {
				t.Errorf("expected '%s', got '%s'", tt.expected, got)
			}
		})
	}
}

func TestIsActiveAsOf(t *testing.T) {
	asOf := time.Now()
	tests := []struct {
		name      string
		updatedAt time.Time
		expected  bool
	}{
		{name: "unknown activity is active", updatedAt: time.Time{}, expected: true},
		{
			name:      "just under the threshold",
			updatedAt: asOf.Add(-23 * time.Hour),
			expected:  true,
		},
		{
			name:      "exactly at the threshold",
			updatedAt: asOf.Add(-24 * time.Hour),
			expected:  true,
		},
		{
			name:      "past the threshold",
			updatedAt: asOf.Add(-25 * time.Hour),
			expected:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := testPRWithUpdatedAt(1, tt.updatedAt)
			if got := pr.IsActiveAsOf(asOf, prview.RecentActivityThreshold); got != tt.expected {
				t.Errorf("expected %t, got %t", tt.expected, got)
			}
		})
	}
}

func TestIsRecentlyUpdated(t *testing.T) {
	tests := []struct {
		name      string
		updatedAt time.Time
		expected  bool
	}{
		{name: "recent activity", updatedAt: time.Now().Add(-23 * time.Hour), expected: true},
		{name: "stale activity", updatedAt: time.Now().Add(-25 * time.Hour), expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := testPRWithUpdatedAt(1, tt.updatedAt)
			if got := pr.IsRecentlyUpdated(); got != tt.expected {
				t.Errorf("expected %t, got %t", tt.expected, got)
			}
		})
	}
}

func TestIsOpen(t *testing.T) {
	tests := []struct {
		name     string
		draft    bool
		expected bool
	}{
		{name: "not a draft is open", draft: false, expected: true},
		{name: "draft is not open", draft: true, expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := testDraftPR(tt.draft)
			if got := pr.IsOpen(); got != tt.expected {
				t.Errorf("expected %t, got %t", tt.expected, got)
			}
		})
	}
}

func TestIsDraft(t *testing.T) {
	tests := []struct {
		name     string
		draft    bool
		expected bool
	}{
		{name: "not a draft", draft: false, expected: false},
		{name: "draft", draft: true, expected: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := testDraftPR(tt.draft)
			if got := pr.IsDraft(); got != tt.expected {
				t.Errorf("expected %t, got %t", tt.expected, got)
			}
		})
	}
}

func testDraftPR(draft bool) prview.PR {
	pr := testPR(1, time.Time{}, time.Time{})
	pr.Draft = draft
	return prview.PR{PR: &pr}
}

func TestLastActivityAt(t *testing.T) {
	updatedAt := time.Now().Add(-3 * time.Hour)

	t.Run("known activity is returned as a pointer to it", func(t *testing.T) {
		pr := testPRWithUpdatedAt(1, updatedAt)
		got := pr.LastActivityAt()
		if got == nil || !got.Equal(updatedAt) {
			t.Errorf("expected %v, got %v", updatedAt, got)
		}
	})

	t.Run("unknown activity is nil, not the zero time", func(t *testing.T) {
		pr := testPRWithUpdatedAt(1, time.Time{})
		if got := pr.LastActivityAt(); got != nil {
			t.Errorf("expected nil, got %v", got)
		}
	})
}

func TestSortPRsNewestFirst(t *testing.T) {
	now := time.Now()
	unknownMerge := testMergedPRWithNumber(1, nil)
	oldestMerge := testMergedPRWithNumber(2, timePointer(now.Add(-72*time.Hour)))
	newestMerge := testMergedPRWithNumber(3, timePointer(now.Add(-1*time.Hour)))
	alsoUnknownMerge := testMergedPRWithNumber(4, nil)
	middleMerge := testMergedPRWithNumber(5, timePointer(now.Add(-24*time.Hour)))

	given := []prview.PR{unknownMerge, oldestMerge, newestMerge, alsoUnknownMerge, middleMerge}

	sorted := prview.SortPRsNewestFirst(given, func(pr prview.PR) *time.Time {
		return pr.MergedAt
	})

	want := []int{3, 5, 2, 1, 4}
	for i, number := range want {
		if sorted[i].GetNumber() != number {
			t.Errorf("expected PR at position %d to be #%d, got #%d", i, number, sorted[i].GetNumber())
		}
	}

	givenNumbers := utilities.Map(given, func(pr prview.PR) int { return pr.GetNumber() })
	if !slices.Equal(givenNumbers, []int{1, 2, 3, 4, 5}) {
		t.Errorf("expected the given slice to keep its order, got %v", givenNumbers)
	}
}

func testPRViewWithStaleApprovers(number int, staleApproverLogins ...string) prview.PR {
	pr := testPRView(number, time.Time{}, time.Time{})
	pr.StaleApprovers = utilities.Map(staleApproverLogins, func(login string) prview.Collaborator {
		return prview.NewCollaborator(githubclient.Collaborator{Login: login}, "")
	})
	return pr
}

// The wanted orders are neither ascending nor descending by PR number, so a sort by number fails these.
func TestSortPRsWithStaleApproversFirst(t *testing.T) {
	testCases := []struct {
		name  string
		given []prview.PR
		want  []int
	}{
		{
			name: "stale approved PRs move ahead, each part in its given order",
			given: []prview.PR{
				testPRViewWithStaleApprovers(4),
				testPRViewWithStaleApprovers(2, "frank"),
				testPRViewWithStaleApprovers(9),
				testPRViewWithStaleApprovers(7, "grace", "heidi"),
			},
			want: []int{2, 7, 4, 9},
		},
		{
			name: "none with stale approvers keeps the given order",
			given: []prview.PR{
				testPRViewWithStaleApprovers(3),
				testPRViewWithStaleApprovers(1),
				testPRViewWithStaleApprovers(2),
			},
			want: []int{3, 1, 2},
		},
		{
			name: "all with stale approvers keeps the given order",
			given: []prview.PR{
				testPRViewWithStaleApprovers(3, "frank"),
				testPRViewWithStaleApprovers(1, "grace"),
				testPRViewWithStaleApprovers(2, "heidi"),
			},
			want: []int{3, 1, 2},
		},
		{
			name:  "empty",
			given: nil,
			want:  nil,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := utilities.Map(prview.SortPRsWithStaleApproversFirst(tc.given), prview.PR.GetNumber)
			if !slices.Equal(got, tc.want) {
				t.Errorf("expected %v, got %v", tc.want, got)
			}
		})
	}
}

func TestSortPRsWithStaleApproversFirstLeavesTheGivenSliceUntouched(t *testing.T) {
	given := []prview.PR{testPRViewWithStaleApprovers(1), testPRViewWithStaleApprovers(2, "frank")}

	prview.SortPRsWithStaleApproversFirst(given)

	if givenNumbers := utilities.Map(given, prview.PR.GetNumber); !slices.Equal(givenNumbers, []int{1, 2}) {
		t.Errorf("expected the given slice to keep its order, got %v", givenNumbers)
	}
}

func nextActionPR(approverLogins []string, prFlags githubclient.PR) prview.PR {
	prFlags.PullRequest = &githubclient.PullRequest{
		Author: githubclient.Collaborator{Login: "author"},
	}
	return prview.PR{
		PR: &prFlags,
		Approvers: utilities.Map(approverLogins, func(login string) prview.Collaborator {
			return prview.NewCollaborator(githubclient.Collaborator{Login: login}, "")
		}),
	}
}

func collaboratorNames(collaborators []prview.Collaborator) []string {
	return utilities.Map(collaborators, prview.Collaborator.GetGitHubName)
}

func TestReviewerGroupsForOpenRow(t *testing.T) {
	commenter := testCollaborator("Zoe")
	staleApprover := testCollaborator("Adam")

	tests := []struct {
		name                   string
		approverLogins         []string
		prFlags                githubclient.PR
		expectedStaleApprovers []prview.Collaborator
		expectedCommenters     []prview.Collaborator
	}{
		{
			name:                   "waiting for review keeps the stale approvers in their own group",
			expectedStaleApprovers: []prview.Collaborator{staleApprover},
			expectedCommenters:     []prview.Collaborator{commenter},
		},
		{
			name:               "waiting for author lists the stale approvers after the commenters",
			prFlags:            githubclient.PR{HasThreadWaitingForAuthor: true},
			expectedCommenters: []prview.Collaborator{commenter, staleApprover},
		},
		{
			name:               "ready to merge lists the stale approvers after the commenters",
			approverLogins:     []string{"bob"},
			expectedCommenters: []prview.Collaborator{commenter, staleApprover},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := nextActionPR(tt.approverLogins, tt.prFlags)
			pr.StaleApprovers = []prview.Collaborator{staleApprover}
			pr.Commenters = []prview.Collaborator{commenter}

			staleApprovers, commenters := pr.ReviewerGroupsForOpenRow()

			if !slices.Equal(staleApprovers, tt.expectedStaleApprovers) {
				t.Errorf(
					"stale approvers = %v, expected %v",
					collaboratorNames(staleApprovers), collaboratorNames(tt.expectedStaleApprovers),
				)
			}
			if !slices.Equal(commenters, tt.expectedCommenters) {
				t.Errorf(
					"commenters = %v, expected %v",
					collaboratorNames(commenters), collaboratorNames(tt.expectedCommenters),
				)
			}
		})
	}
}

// The checks are ordered, so each case that an earlier check claims has to stay claimed: a
// changes-requested-then-approved PR is ready to merge, and a conflict only ever demotes.
func TestGetNextAction(t *testing.T) {
	tests := []struct {
		name           string
		approverLogins []string
		prFlags        githubclient.PR
		expected       prview.PRNextAction
	}{
		{
			name:           "approved with nothing outstanding",
			approverLogins: []string{"bob"},
			expected:       prview.NextActionReadyToMerge,
		},
		{
			name:           "approved, and the author has not answered a thread",
			approverLogins: []string{"bob"},
			prFlags:        githubclient.PR{HasThreadWaitingForAuthor: true},
			expected:       prview.NextActionWaitingForAuthor,
		},
		{
			// A conflict cannot be merged, so it demotes an approved PR to its author.
			name:           "approved but conflicting",
			approverLogins: []string{"carol"},
			prFlags:        githubclient.PR{Conflicting: true},
			expected:       prview.NextActionWaitingForAuthor,
		},
		{
			name:           "approved twice but conflicting",
			approverLogins: []string{"bob", "carol"},
			prFlags:        githubclient.PR{Conflicting: true},
			expected:       prview.NextActionWaitingForAuthor,
		},
		{
			name:     "a reviewer requested changes",
			prFlags:  githubclient.PR{HasOutstandingChangesRequest: true},
			expected: prview.NextActionWaitingForAuthor,
		},
		{
			name:     "an unanswered thread without any review",
			prFlags:  githubclient.PR{HasThreadWaitingForAuthor: true},
			expected: prview.NextActionWaitingForAuthor,
		},
		{
			name:     "nobody has looked at it yet",
			expected: prview.NextActionWaitingForReview,
		},
		{
			// An unreviewed conflict stays in the review queue: reviewing around a rebase is
			// not wasted work.
			name:     "conflicting and nothing else",
			prFlags:  githubclient.PR{Conflicting: true},
			expected: prview.NextActionWaitingForReview,
		},
		{
			name:           "approved by one reviewer while another has an outstanding changes request",
			approverLogins: []string{"dave"},
			prFlags:        githubclient.PR{HasOutstandingChangesRequest: true},
			expected:       prview.NextActionReadyToMerge,
		},
		{
			// A failing required check cannot be merged either, so it demotes like a conflict.
			name:           "approved but failing a required check",
			approverLogins: []string{"bob"},
			prFlags:        githubclient.PR{RequiredChecksStatus: githubclient.RequiredChecksFailing},
			expected:       prview.NextActionWaitingForAuthor,
		},
		{
			name:           "approved with every required check passing",
			approverLogins: []string{"bob"},
			prFlags:        githubclient.PR{RequiredChecksStatus: githubclient.RequiredChecksPassing},
			expected:       prview.NextActionReadyToMerge,
		},
		{
			name:     "failing a required check and nothing else",
			prFlags:  githubclient.PR{RequiredChecksStatus: githubclient.RequiredChecksFailing},
			expected: prview.NextActionWaitingForReview,
		},
		{
			name:           "approved, changes requested, and a thread left unanswered",
			approverLogins: []string{"erin", "bob"},
			prFlags: githubclient.PR{
				HasOutstandingChangesRequest: true, HasThreadWaitingForAuthor: true,
			},
			expected: prview.NextActionWaitingForAuthor,
		},
		{
			name:           "queued with nothing outstanding",
			approverLogins: []string{"bob"},
			prFlags:        githubclient.PR{IsInMergeQueue: true},
			expected:       prview.NextActionInMergeQueue,
		},
		{
			name:           "queued but conflicting",
			approverLogins: []string{"bob"},
			prFlags:        githubclient.PR{IsInMergeQueue: true, Conflicting: true},
			expected:       prview.NextActionInMergeQueue,
		},
		{
			name:           "queued but failing a required check",
			approverLogins: []string{"bob"},
			prFlags: githubclient.PR{
				IsInMergeQueue: true, RequiredChecksStatus: githubclient.RequiredChecksFailing,
			},
			expected: prview.NextActionInMergeQueue,
		},
		{
			name:           "queued with a thread waiting for the author",
			approverLogins: []string{"bob"},
			prFlags:        githubclient.PR{IsInMergeQueue: true, HasThreadWaitingForAuthor: true},
			expected:       prview.NextActionInMergeQueue,
		},
		{
			// A repository whose rules let a PR merge without an approval can queue it unreviewed.
			name:     "queued without an approval",
			prFlags:  githubclient.PR{IsInMergeQueue: true},
			expected: prview.NextActionInMergeQueue,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if nextAction := nextActionPR(tt.approverLogins, tt.prFlags).GetNextAction(); nextAction != tt.expected {
				t.Errorf("GetNextAction() = %q, expected %q", nextAction, tt.expected)
			}
		})
	}
}

// A PR without its fetched half carries no signal at all. It keeps its place in the review
// queue rather than panicking a canvas render or claiming a merge nobody approved.
func TestGetNextActionOfPRWithoutFetchedData(t *testing.T) {
	if nextAction := (prview.PR{}).GetNextAction(); nextAction != prview.NextActionWaitingForReview {
		t.Errorf("GetNextAction() = %q, expected %q", nextAction, prview.NextActionWaitingForReview)
	}
}

// The snapshots reach approved, failing and conflicting, and a conflict on its own. These also pin
// that CI failing needs an approval, and that a waiting thread never drops it.
func TestMergeBlockers(t *testing.T) {
	failing := githubclient.RequiredChecksFailing
	tests := []struct {
		name           string
		approverLogins []string
		prFlags        githubclient.PR
		expected       []prview.MergeBlocker
	}{
		{
			// A failing status on an unapproved PR can only be one the state remembers.
			name:     "unapproved with a remembered failing status",
			prFlags:  githubclient.PR{RequiredChecksStatus: failing},
			expected: nil,
		},
		{
			name:     "unapproved, conflicting and with a remembered failing status",
			prFlags:  githubclient.PR{RequiredChecksStatus: failing, Conflicting: true},
			expected: []prview.MergeBlocker{prview.MergeBlockerConflicts},
		},
		{
			name:           "approved, failing and a thread waiting for the author",
			approverLogins: []string{"bob"},
			prFlags:        githubclient.PR{RequiredChecksStatus: failing, HasThreadWaitingForAuthor: true},
			expected:       []prview.MergeBlocker{prview.MergeBlockerFailingChecks},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nextActionPR(tt.approverLogins, tt.prFlags).MergeBlockers(); !slices.Equal(got, tt.expected) {
				t.Errorf("MergeBlockers() = %q, expected %q", got, tt.expected)
			}
		})
	}
}

func TestMergeBlockersOfPRWithoutFetchedData(t *testing.T) {
	if blockers := (prview.PR{}).MergeBlockers(); blockers != nil {
		t.Errorf("MergeBlockers() = %q, expected nil", blockers)
	}
}

func TestBuildPRViewsShowsTheAssigneesAsAuthorsOnlyWithTheInputOn(t *testing.T) {
	slackUserIdByGitHubUsername := map[string]string{"acme-ai": "U0000000001", "zed": "U0000000002"}
	// zed before alice, so a sorted list fails.
	assignees := []githubclient.Collaborator{{Login: "zed", Name: "Zed Zimmer"}, {Login: "alice", Name: "Alice Adams"}}

	tests := []struct {
		name                   string
		assignees              []githubclient.Collaborator
		showAssigneesAsAuthors bool
		expected               []string
	}{
		{
			name: "input on, with assignees", assignees: assignees, showAssigneesAsAuthors: true,
			expected: []string{"zed U0000000002", "alice "},
		},
		{
			name: "input on, without assignees", assignees: nil, showAssigneesAsAuthors: true,
			expected: []string{"acme-ai U0000000001"},
		},
		{
			name: "input off, with assignees from a cache saved while it was on", assignees: assignees,
			showAssigneesAsAuthors: false,
			expected:               []string{"acme-ai U0000000001"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pr := testPR(1, time.Now(), time.Now())
			pr.Author = githubclient.Collaborator{Login: "acme-ai"}
			pr.Assignees = tt.assignees

			prViews := prview.BuildPRViews([]githubclient.PR{pr}, config.ContentInputs{
				SlackUserIdByGitHubUsername: slackUserIdByGitHubUsername,
				ShowAssigneesAsAuthors:      tt.showAssigneesAsAuthors,
			})

			shownAuthors := utilities.Map(prViews[0].ShownAuthors, func(c prview.Collaborator) string {
				return c.Login + " " + c.SlackUserID
			})
			if !slices.Equal(shownAuthors, tt.expected) {
				t.Errorf("ShownAuthors = %q, expected %q", shownAuthors, tt.expected)
			}
		})
	}
}
