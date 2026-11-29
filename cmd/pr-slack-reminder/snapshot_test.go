package main_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/google/go-github/v78/github"
	main "github.com/hellej/pr-slack-reminder-action/cmd/pr-slack-reminder"
	"github.com/hellej/pr-slack-reminder-action/internal/config"
	"github.com/hellej/pr-slack-reminder-action/internal/mergestats"
	"github.com/hellej/pr-slack-reminder-action/internal/state"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
	"github.com/hellej/pr-slack-reminder-action/testhelpers"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/mockgithubclient"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/mockslackclient"
)

var updateSnapshots = flag.Bool(
	"update-snapshots", false, "record the sent Slack blocks as snapshot files instead of comparing against them",
)

const snapshotDirectory = "testdata/snapshots"

const stateFileName = "pr-slack-reminder-state.json"

var nonAlphanumericRuns = regexp.MustCompile(`[^a-zA-Z0-9]+`)

var updateTimeFooterTimestamp = regexp.MustCompile(`!date\^\d+\^\{time\}\|\d{2}:\d{2} UTC`)

var stalenessWarningTimestamp = regexp.MustCompile(`!date\^\d+\^\{date_pretty\} at \{time\}\|[A-Z][a-z]{2} \d{1,2} \d{2}:\d{2} UTC`)

// Run stamps the update-time footer, and the staleness warning after it, with the real clock,
// so a snapshot recorded a second ago would never match again. The rest of the message survives
// a moving clock: the fixture ages come off this package's own `now`.
func withFixedMessageTimestamps(blocks []byte) []byte {
	blocks = updateTimeFooterTimestamp.ReplaceAll(blocks, []byte(`!date^0^{time}|00:00 UTC`))
	return stalenessWarningTimestamp.ReplaceAll(blocks, []byte(`!date^0^{date_pretty} at {time}|Jan 1 00:00 UTC`))
}

// The capitalised keys are the merged PR cache's, whose fixture times come off the real clock.
var stateTimestampField = regexp.MustCompile(
	`"(messagePostedAt|generatedAt|CreatedAt|UpdatedAt|MergedAt|SnoozedUntil|FirstReadyForReviewEventAt|FirstReviewAt|computedAt|mergedSince)": "[^"]*"`,
)

var neverSetTimeJSON = []byte(`"0001-01-01T00:00:00Z"`)

func withFixedStateTimestamps(stateJSON []byte) []byte {
	return stateTimestampField.ReplaceAllFunc(stateJSON, func(field []byte) []byte {
		if bytes.HasSuffix(field, neverSetTimeJSON) {
			return field
		}
		fieldName := stateTimestampField.FindSubmatch(field)[1]
		return []byte(`"` + string(fieldName) + `": "1970-01-01T00:00:00Z"`)
	})
}

func getSnapshotFilePath(t *testing.T, extension string) string {
	t.Helper()
	return filepath.Join(snapshotDirectory, nonAlphanumericRuns.ReplaceAllString(t.Name(), "-")+extension)
}

// Points the run at temporary output files and returns the sent Slack blocks file path.
func getFilePathOverrides(t *testing.T) (map[string]any, string) {
	t.Helper()
	tempDir := t.TempDir()
	sentSlackBlocksFilePath := filepath.Join(tempDir, "sent-slack-blocks.json")
	return map[string]any{
		config.EnvSentSlackBlocksFilePath: sentSlackBlocksFilePath,
		config.EnvStateFilePath:           filepath.Join(tempDir, stateFileName),
	}, sentSlackBlocksFilePath
}

func assertSentBlocksMatchSnapshot(t *testing.T, sentSlackBlocksFilePath string) {
	t.Helper()
	sentBlocks, err := os.ReadFile(sentSlackBlocksFilePath)
	if err != nil {
		t.Fatalf("Failed to read sent Slack blocks from %s: %v", sentSlackBlocksFilePath, err)
	}
	assertBlocksMatchSnapshot(t, sentBlocks)
}

func assertBlocksMatchSnapshot(t *testing.T, sentBlocks []byte) {
	t.Helper()
	assertMatchesSnapshot(t, withFixedMessageTimestamps(sentBlocks), getSnapshotFilePath(t, ".json"))
}

// The saved state is read by the next run, possibly under a newer action version, so its exact
// JSON is a contract.
func assertSavedStateMatchesSnapshot(t *testing.T, stateFilePath string) {
	t.Helper()
	savedState, err := os.ReadFile(stateFilePath)
	if err != nil {
		t.Fatalf("Failed to read the saved state from %s: %v", stateFilePath, err)
	}
	normalisedState := withFixedStateTimestamps(withFixedMessageTimestamps(savedState))
	assertMatchesSnapshot(t, normalisedState, getSnapshotFilePath(t, ".state.json"))
}

// Run stamps the canvas footer with the real clock.
func assertCanvasMatchesSnapshot(t *testing.T, mockSlackAPI *mockslackclient.MockSlackAPI) {
	t.Helper()
	if !mockSlackAPI.ReplacedCanvas.Called {
		t.Fatalf("Expected the canvas written")
	}
	markdown := canvasFooterLine.ReplaceAllString(mockSlackAPI.ReplacedCanvas.Markdown, "_Updated 1970-01-01 00:00 UTC_")
	assertMatchesSnapshot(t, []byte(markdown), getSnapshotFilePath(t, ".canvas.md"))
}

func assertMatchesSnapshot(t *testing.T, actual []byte, snapshotFilePath string) {
	t.Helper()
	if *updateSnapshots {
		if err := os.MkdirAll(snapshotDirectory, 0755); err != nil {
			t.Fatalf("Failed to create %s: %v", snapshotDirectory, err)
		}
		if err := os.WriteFile(snapshotFilePath, actual, 0644); err != nil {
			t.Fatalf("Failed to write snapshot %s: %v", snapshotFilePath, err)
		}
		return
	}

	snapshot, err := os.ReadFile(snapshotFilePath)
	if os.IsNotExist(err) {
		t.Fatalf("Snapshot %s does not exist, run make update-test-snapshots to record it", snapshotFilePath)
	}
	if err != nil {
		t.Fatalf("Failed to read snapshot %s: %v", snapshotFilePath, err)
	}
	if !bytes.Equal(snapshot, actual) {
		t.Errorf(
			"Output does not match snapshot %s.\nSnapshot:\n%s\n\nActual:\n%s",
			snapshotFilePath, snapshot, actual,
		)
	}
}

type snapshotScenario struct {
	name                               string
	configOverrides                    map[string]any
	prs                                []*github.PullRequest
	prsByRepo                          map[string][]*github.PullRequest
	mergedPRs                          []*github.PullRequest
	mergedPRsByRepo                    map[string][]*github.PullRequest
	reviewsByPRNumber                  map[int][]*github.PullRequestReview
	timelineCommentsByPRNumber         map[int][]*github.IssueComment
	reviewDismissalsByPRNumber         map[int][]mockgithubclient.ReviewDismissal
	prNumbersWithFailingRequiredChecks []int
	conflictingPRNumbers               []int
	inMergeQueuePRNumbers              []int

	firstReadyForReviewEventAtByPRNumber map[int]time.Time
	isMergeStatsDay                      bool
	// Most scenarios leave the canvas off, as most users do.
	writesCanvas        bool
	previousPostStateAt func(runStart time.Time) state.State
}

func (scenario snapshotScenario) previousPostState(runStart time.Time) *state.State {
	if scenario.previousPostStateAt == nil {
		return nil
	}
	previousPostState := scenario.previousPostStateAt(runStart)
	return &previousPostState
}

// Every span is a whole number of weeks, or a review before the PR turned ready, so the weekday
// time is the same whatever day the test runs: 5 weekdays a week.
type mergeStatsPROptions struct {
	number                int
	title                 string
	authorLogin           string
	authorType            string // "Bot" for a GitHub App; left unset, the author is a "User"
	weeksReadyBeforeMerge int
	mergedHoursAgo        int
}

func mergeStatsPR(options mergeStatsPROptions) *github.PullRequest {
	mergedAt := now.Add(-time.Duration(options.mergedHoursAgo) * time.Hour)
	pr := getTestPR(GetTestPROptions{
		Number: options.number, Title: options.title,
		AuthorLogin: options.authorLogin, AuthorType: options.authorType,
		HTMLURL: fmt.Sprintf("https://github.com/test-org/test-repo/pull/%d", options.number),
		State:   "closed", Merged: true, MergedHoursAgo: float32(options.mergedHoursAgo),
	})
	pr.MergedAt = &github.Timestamp{Time: mergedAt}
	pr.CreatedAt = &github.Timestamp{
		Time: mergedAt.Add(-time.Duration(options.weeksReadyBeforeMerge) * 7 * 24 * time.Hour),
	}
	return pr
}

// #104 merged 30 hours ago, before the window, so 3 PRs count. To merge: 10, 5 and 5 weekdays.
func previousMergeStatsADayAgoScenario() snapshotScenario {
	scenario := mergeStatsDayScenario(
		"merge stats on every post, previous stats a day ago",
		map[string]any{config.InputShowMergeStatsInMessage: true},
	)
	scenario.isMergeStatsDay = false
	scenario.previousPostStateAt = func(runStart time.Time) state.State {
		previousPostState := getTestState(GetTestStateOptions{})
		previousPostState.RecentMergeStats = state.RecentMergeStats{{
			MergedCount: 3,
			MergedSince: runStart.Add(-8 * 24 * time.Hour),
			ComputedAt:  runStart.Add(-24 * time.Hour),
		}}
		return previousPostState
	}
	return scenario
}

func reviewSubmittedAt(review *github.PullRequestReview, submittedAt time.Time) *github.PullRequestReview {
	review.SubmittedAt = &github.Timestamp{Time: submittedAt}
	return review
}

// Four merges, the newest three shown. To first review: 5 weekdays (#101) and 0 for a review
// before the PR turned ready (#102), a median of 2.5 days. #103 has no review, #104 only its
// author's and a bot's. To merge: 10, 5, 5 and 15 weekdays, a median of 7.5 days.
func mergeStatsDayScenario(name string, configOverrides map[string]any) snapshotScenario {
	mergedPRs := []*github.PullRequest{
		mergeStatsPR(mergeStatsPROptions{
			number: 101, title: "Add live tide and surf report widget", authorLogin: "nani",
			weeksReadyBeforeMerge: 2, mergedHoursAgo: 2,
		}),
		mergeStatsPR(mergeStatsPROptions{
			number: 102, title: "Fix the hula schedule time zones", authorLogin: "lilo",
			weeksReadyBeforeMerge: 1, mergedHoursAgo: 5,
		}),
		mergeStatsPR(mergeStatsPROptions{
			number: 103, title: "Bump the surf API client", authorLogin: "dependabot", authorType: "Bot",
			weeksReadyBeforeMerge: 1, mergedHoursAgo: 8,
		}),
		mergeStatsPR(mergeStatsPROptions{
			number: 104, title: "Retire the old luau booking form", authorLogin: "jumba",
			weeksReadyBeforeMerge: 3, mergedHoursAgo: 30,
		}),
	}
	return snapshotScenario{
		name:            name,
		configOverrides: configOverrides,
		isMergeStatsDay: true,
		prs: []*github.PullRequest{
			getTestPR(GetTestPROptions{
				Number: 105, Title: "Fix coach video calls drop on cellular handoff", AuthorLogin: "lilo",
				AuthorName: "Lilo", HTMLURL: "https://github.com/test-org/test-repo/pull/105",
				AgeHours: 6,
			}),
		},
		mergedPRs: mergedPRs,
		reviewsByPRNumber: map[int][]*github.PullRequestReview{
			101: {reviewSubmittedAt(
				mockgithubclient.NewReview("jumba", "Jumba", "APPROVED"),
				mergedPRs[0].GetCreatedAt().Add(7*24*time.Hour),
			)},
			102: {reviewSubmittedAt(
				mockgithubclient.NewReview("nani", "Nani", "COMMENTED"),
				mergedPRs[1].GetCreatedAt().Add(-time.Hour),
			)},
			104: {
				reviewSubmittedAt(mockgithubclient.NewReview("jumba", "Jumba", "COMMENTED"), mergedPRs[3].GetCreatedAt().Add(time.Hour)),
				reviewSubmittedAt(mockgithubclient.NewReview("linter", "", "COMMENTED", "Bot"), mergedPRs[3].GetCreatedAt().Add(time.Hour)),
			},
		},
	}
}

// Against mergeStatsDayScenario's medians of 2.5 days to first review and 7.5 to merge: +20 %
// and -10 %.
func mergeStatsDayWithAWeekBeforeScenario() snapshotScenario {
	scenario := mergeStatsDayScenario("merge stats day with a week before", nil)
	scenario.previousPostStateAt = func(runStart time.Time) state.State {
		weekBeforeComputedAt := runStart.Add(-7 * 24 * time.Hour)
		previousPostState := getTestState(GetTestStateOptions{})
		previousPostState.RecentMergeStats = state.RecentMergeStats{{
			MergedCount:             6,
			MedianTimeToFirstReview: github.Ptr(50 * time.Hour),
			MedianTimeToMerge:       github.Ptr(200 * time.Hour),
			MergedSince:             weekBeforeComputedAt.Add(-7 * 24 * time.Hour),
			ComputedAt:              weekBeforeComputedAt,
		}}
		return previousPostState
	}
	return scenario
}

// Dependabot and Renovate PRs over two repositories, collapsing or not by section and group:
//   - waiting for review, oldest first: a Renovate PR leads the Dependabot ones, though
//     collapse-prs-from-authors lists Dependabot first, and the Dependabot numbers run out of order
//   - Dependabot has 1 PR in app and 2 in infra there, so only infra collapses when grouped
//   - ready to merge holds 1 Dependabot PR, which keeps its full row
//   - merged holds 2 Dependabot PRs in app, merged newest first as #98, #97
func collapsePRsFromAuthorsScenario(name string, groupByRepository bool) snapshotScenario {
	bot := func(number int, login, repository string, options GetTestPROptions) *github.PullRequest {
		options.Number = number
		options.Title = fmt.Sprintf("Bump dependency %d", number)
		options.AuthorLogin = login
		options.AuthorType = "Bot"
		options.HTMLURL = fmt.Sprintf("https://github.com/test-org/%s/pull/%d", repository, number)
		return getTestPR(options)
	}
	return snapshotScenario{
		name: name,
		configOverrides: map[string]any{
			config.InputGithubRepositories:     "test-org/app; test-org/infra",
			config.InputGroupByRepository:      groupByRepository,
			config.InputCollapsePRsFromAuthors: "dependabot[bot]; renovate[bot]",
		},
		prsByRepo: map[string][]*github.PullRequest{
			"app": {
				bot(88, "renovate", "app", GetTestPROptions{AgeHours: 100}),
				bot(103, "dependabot", "app", GetTestPROptions{AgeHours: 90}),
				getTestPR(GetTestPROptions{
					Number: 12, Title: "Fix login redirect", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/app/pull/12",
					AgeHours: 72,
				}),
				bot(90, "renovate", "app", GetTestPROptions{AgeHours: 40}),
				bot(55, "dependabot", "app", GetTestPROptions{AgeHours: 50}),
				getTestPR(GetTestPROptions{
					Number: 14, Title: "Cache the session lookups", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/app/pull/14",
					AgeHours: 20,
				}),
			},
			"infra": {
				bot(7, "dependabot", "infra", GetTestPROptions{AgeHours: 60}),
				bot(6, "dependabot", "infra", GetTestPROptions{AgeHours: 30}),
			},
		},
		mergedPRsByRepo: map[string][]*github.PullRequest{
			"app": {
				bot(97, "dependabot", "app", GetTestPROptions{
					AgeHours: 30, State: "closed", Merged: true, MergedHoursAgo: 3,
				}),
				bot(98, "dependabot", "app", GetTestPROptions{
					AgeHours: 30, State: "closed", Merged: true, MergedHoursAgo: 1,
				}),
			},
			"infra": {
				getTestPR(GetTestPROptions{
					Number: 20, Title: "Add canvas footer", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/infra/pull/20",
					AgeHours: 30, State: "closed", Merged: true, MergedHoursAgo: 2,
				}),
			},
		},
		reviewsByPRNumber: map[int][]*github.PullRequestReview{
			55: {mockgithubclient.NewReview("bob", "Bob Brown", "APPROVED")},
			14: {mockgithubclient.NewReview("alice", "Alice Anderson", "APPROVED")},
		},
	}
}

func assigned(pr *github.PullRequest, assignees ...*github.User) *github.PullRequest {
	pr.Assignees = assignees
	return pr
}

func assigneeUser(login, name string) *github.User {
	return &github.User{Login: github.Ptr(login), Name: github.Ptr(name)}
}

// acme-ai opens PRs for alice (mapped) and bob (unmapped). #12 lists bob first, so an
// implementation sorting the assignees fails. Of Dependabot's 3 PRs, #72 and #73 collapse and
// #69, assigned to alice, keeps its own row. Alice approved her own merged #11. On #12, acme-ai's
// comment makes it a commenter, and alice's makes her none.
func assigneesShownAsAuthorsScenario() snapshotScenario {
	alice, bob := assigneeUser("alice", "Alice Adams"), assigneeUser("bob", "Bob Brown")
	byAcmeAI := func(number int, title string, options GetTestPROptions) *github.PullRequest {
		options.Number = number
		options.Title = title
		options.AuthorLogin = "acme-ai"
		options.AuthorName = "Acme AI"
		options.HTMLURL = fmt.Sprintf("https://github.com/test-org/test-repo/pull/%d", number)
		return getTestPR(options)
	}
	dependabot := func(number int, title string, ageHours float32) *github.PullRequest {
		return getTestPR(GetTestPROptions{
			Number: number, Title: title, AuthorLogin: "dependabot", AuthorType: "Bot", AgeHours: ageHours,
			HTMLURL: fmt.Sprintf("https://github.com/test-org/test-repo/pull/%d", number),
		})
	}
	return snapshotScenario{
		name:         "assignees shown as authors",
		writesCanvas: true,
		configOverrides: map[string]any{
			config.InputShowAssigneesAsAuthors:      true,
			config.InputCollapsePRsFromAuthors:      "dependabot[bot]",
			config.InputSlackUserIdByGitHubUsername: map[string]string{"alice": "U2234567890"},
		},
		prs: []*github.PullRequest{
			assigned(byAcmeAI(12, "Add retries to the fetch", GetTestPROptions{AgeHours: 3}), bob, alice),
			byAcmeAI(13, "Log the retry attempts", GetTestPROptions{AgeHours: 5}),
			assigned(byAcmeAI(14, "Draft the retry backoff", GetTestPROptions{
				AgeHours: 20, Draft: github.Ptr(true), UpdatedDaysAgo: 0.25,
			}), bob),
			assigned(dependabot(69, "Bump eslint from 8.40.0 to 10.15.0", 48), alice),
			dependabot(72, "Bump vite from 5.0.0 to 5.1.0", 50),
			dependabot(73, "Bump vitest from 1.0.0 to 1.1.0", 50),
		},
		mergedPRs: []*github.PullRequest{
			assigned(byAcmeAI(11, "Retry the canvas write", GetTestPROptions{
				AgeHours: 30, State: "closed", Merged: true, MergedHoursAgo: 2,
			}), alice),
		},
		reviewsByPRNumber: map[int][]*github.PullRequestReview{
			12: {mockgithubclient.NewReview("carol", "Carol Clark", "APPROVED")},
			11: {mockgithubclient.NewReview("alice", "Alice Adams", "APPROVED")},
		},
		timelineCommentsByPRNumber: map[int][]*github.IssueComment{
			12: {
				mockgithubclient.NewTimelineComment("acme-ai", "Acme AI", "Retries added.", now.Add(-2*time.Hour)),
				mockgithubclient.NewTimelineComment("alice", "Alice Adams", "Thanks, looks right.", now.Add(-time.Hour)),
			},
		},
	}
}

func withCanvas(scenario snapshotScenario) snapshotScenario {
	scenario.writesCanvas = true
	return scenario
}

func snapshotScenarios() []snapshotScenario {
	return []snapshotScenario{
		collapsePRsFromAuthorsScenario("collapse PRs from authors", false),
		assigneesShownAsAuthorsScenario(),
		withCanvas(collapsePRsFromAuthorsScenario("collapse PRs from authors grouped by repository", true)),
		{
			name:         "grouped by repository over two repositories",
			writesCanvas: true,
			configOverrides: map[string]any{
				config.InputGithubRepositories: "test-org/repo-one; test-org/repo-two",
				config.InputGroupByRepository:  true,
			},
			prsByRepo: map[string][]*github.PullRequest{
				"repo-one": {
					getTestPR(GetTestPROptions{
						Number:      11,
						Title:       "Add pagination to the PR listing",
						HTMLURL:     "https://github.com/test-org/repo-one/pull/11",
						AuthorLogin: "alice",
						AuthorName:  "Alice Anderson",
						Labels:      []string{"feature"},
						AgeHours:    2,
					}),
				},
				"repo-two": {
					getTestPR(GetTestPROptions{
						Number:      21,
						Title:       "Fix the flaky reminder test",
						HTMLURL:     "https://github.com/test-org/repo-two/pull/21",
						AuthorLogin: "bob",
						AuthorName:  "Bob Brown",
						Labels:      []string{"fix"},
						AgeHours:    5,
					}),
					getTestPR(GetTestPROptions{
						Number:      22,
						Title:       "Bump the Slack SDK",
						HTMLURL:     "https://github.com/test-org/repo-two/pull/22",
						AuthorLogin: "carol",
						AuthorName:  "Carol Clark",
						Labels:      []string{"chore"},
						AgeHours:    8,
					}),
				},
			},
		},
		{
			name: "approver and commenter on one PR, commenter only on another",
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number:      31,
					Title:       "Refactor the review fetching",
					HTMLURL:     "https://github.com/test-org/test-repo/pull/31",
					AuthorLogin: "alice",
					AuthorName:  "Alice Anderson",
					Labels:      []string{"refactor"},
					AgeHours:    4,
				}),
				getTestPR(GetTestPROptions{
					Number:      32,
					Title:       "PR whose only reviewer input is a timeline comment",
					HTMLURL:     "https://github.com/test-org/test-repo/pull/32",
					AuthorLogin: "bob",
					AuthorName:  "Bob Brown",
					Labels:      []string{"fix"},
					AgeHours:    6,
				}),
			},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				31: {
					mockgithubclient.NewReview("dana", "Dana Davis", "APPROVED"),
					mockgithubclient.NewReview("erin", "Erin Evans", "COMMENTED"),
				},
			},
			timelineCommentsByPRNumber: map[int][]*github.IssueComment{
				32: {
					mockgithubclient.NewTimelineComment("frank", "Frank Foster", "Could you split this into two commits?", now.Add(-1*time.Hour)),
				},
			},
		},
		{
			name: "PR past the old PR threshold",
			configOverrides: map[string]any{
				config.InputOldPRThresholdHours: 12,
			},
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number:      41,
					Title:       "Recent PR below the threshold",
					HTMLURL:     "https://github.com/test-org/test-repo/pull/41",
					AuthorLogin: "alice",
					AuthorName:  "Alice Anderson",
					Labels:      []string{"feature"},
					AgeHours:    3,
				}),
				getTestPR(GetTestPROptions{
					Number:      42,
					Title:       "Old PR past the threshold",
					HTMLURL:     "https://github.com/test-org/test-repo/pull/42",
					AuthorLogin: "bob",
					AuthorName:  "Bob Brown",
					Labels:      []string{"fix"},
					AgeHours:    72,
				}),
			},
		},
		{
			// Counting from creation would flag PR 61 old and list it first.
			name: "PR marked ready for review long after it was created",
			configOverrides: map[string]any{
				config.InputOldPRThresholdHours: 12,
			},
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number:      61,
					Title:       "Long-lived draft marked ready for review recently",
					HTMLURL:     "https://github.com/test-org/test-repo/pull/61",
					AuthorLogin: "alice",
					AuthorName:  "Alice Anderson",
					Labels:      []string{"feature"},
					AgeHours:    72,
				}),
				getTestPR(GetTestPROptions{
					Number:      62,
					Title:       "PR opened for review, never a draft",
					HTMLURL:     "https://github.com/test-org/test-repo/pull/62",
					AuthorLogin: "bob",
					AuthorName:  "Bob Brown",
					Labels:      []string{"fix"},
					// Reads "2 days", and holds at least 22 weekday hours whatever the weekday.
					AgeHours: 70,
				}),
			},
			firstReadyForReviewEventAtByPRNumber: map[int]time.Time{61: now.Add(-3 * time.Hour)},
		},
		{
			name: "author mapped to a Slack user",
			configOverrides: map[string]any{
				config.InputSlackUserIdByGitHubUsername: map[string]string{"alice": "U2234567890"},
			},
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number:      51,
					Title:       "PR by a mapped author",
					HTMLURL:     "https://github.com/test-org/test-repo/pull/51",
					AuthorLogin: "alice",
					AuthorName:  "Alice Anderson",
					Labels:      []string{"feature"},
					AgeHours:    6,
				}),
				getTestPR(GetTestPROptions{
					Number:      52,
					Title:       "PR by an unmapped author",
					HTMLURL:     "https://github.com/test-org/test-repo/pull/52",
					AuthorLogin: "bob",
					AuthorName:  "Bob Brown",
					Labels:      []string{"fix"},
					AgeHours:    9,
				}),
			},
		},
		{
			name:         "every section under load",
			writesCanvas: true,
			configOverrides: map[string]any{
				config.InputOldPRThresholdHours: 48,
			},
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 71, Title: "Approved and ready to go", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/71",
					AgeHours: 2,
				}),
				getTestPR(GetTestPROptions{
					Number: 72, Title: "Approved by two reviewers", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/72",
					AgeHours: 9,
				}),
				getTestPR(GetTestPROptions{
					Number: 73, Title: "Changes were requested here", AuthorLogin: "carol",
					AuthorName: "Carol Clark", HTMLURL: "https://github.com/test-org/test-repo/pull/73",
					AgeHours: 30,
				}),
				getTestPR(GetTestPROptions{
					Number: 74, Title: "Commented on, still waiting for review", AuthorLogin: "dana",
					AuthorName: "Dana Davis", HTMLURL: "https://github.com/test-org/test-repo/pull/74",
					AgeHours: 5,
				}),
				getTestPR(GetTestPROptions{
					Number: 75, Title: "Nobody has looked at this yet", AuthorLogin: "erin",
					AuthorName: "Erin Evans", HTMLURL: "https://github.com/test-org/test-repo/pull/75",
					AgeHours: 1,
				}),
				getTestPR(GetTestPROptions{
					Number: 76, Title: "Sitting here since last week", AuthorLogin: "frank",
					AuthorName: "Frank Foster", HTMLURL: "https://github.com/test-org/test-repo/pull/76",
					AgeHours: 170,
				}),
				getTestPR(GetTestPROptions{
					Number: 77, Title: "Approved but a required check fails", AuthorLogin: "grace",
					AuthorName: "Grace Green", HTMLURL: "https://github.com/test-org/test-repo/pull/77",
					AgeHours: 7,
				}),
				getTestPR(GetTestPROptions{
					Number: 78, Title: "Spike: retry the uploads", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/78",
					AgeHours: 50, Draft: github.Ptr(true), UpdatedDaysAgo: 0.25,
				}),
				getTestPR(GetTestPROptions{
					Number: 79, Title: "Draft the migration guide", AuthorLogin: "carol",
					AuthorName: "Carol Clark", HTMLURL: "https://github.com/test-org/test-repo/pull/79",
					AgeHours: 400, Draft: github.Ptr(true), UpdatedDaysAgo: 10,
				}),
			},
			prNumbersWithFailingRequiredChecks: []int{77},
			conflictingPRNumbers:               []int{74, 75, 77},
			// Four merges reach the cap of three, newest first.
			mergedPRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 81, Title: "Landed this morning", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/81",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 3,
				}),
				getTestPR(GetTestPROptions{
					Number: 82, Title: "Landed yesterday", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/82",
					AgeHours: 40, State: "closed", Merged: true, MergedHoursAgo: 26,
				}),
				getTestPR(GetTestPROptions{
					Number: 83, Title: "Landed an hour ago", AuthorLogin: "carol",
					AuthorName: "Carol Clark", HTMLURL: "https://github.com/test-org/test-repo/pull/83",
					AgeHours: 12, State: "closed", Merged: true, MergedHoursAgo: 1,
				}),
				getTestPR(GetTestPROptions{
					Number: 84, Title: "Landed three days ago", AuthorLogin: "dana",
					AuthorName: "Dana Davis", HTMLURL: "https://github.com/test-org/test-repo/pull/84",
					AgeHours: 100, State: "closed", Merged: true, MergedHoursAgo: 74,
				}),
			},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				71: {mockgithubclient.NewReview("dana", "Dana Davis", "APPROVED")},
				72: {
					mockgithubclient.NewReview("dana", "Dana Davis", "APPROVED"),
					mockgithubclient.NewReview("erin", "Erin Evans", "APPROVED"),
				},
				73: {
					mockgithubclient.NewReview("bob", "Bob Brown", "DISMISSED"),
					mockgithubclient.NewReview("dana", "Dana Davis", "CHANGES_REQUESTED"),
				},
				74: {
					mockgithubclient.NewReview("erin", "Erin Evans", "COMMENTED"),
					mockgithubclient.NewReview("frank", "Frank Foster", "DISMISSED"),
				},
				77: {
					mockgithubclient.NewReview("dana", "Dana Davis", "APPROVED"),
					mockgithubclient.NewReview("erin", "Erin Evans", "COMMENTED"),
				},
				// Only one of the merged PRs was reviewed, so the snapshot keeps a merged row
				// with reviewers apart from one without.
				83: {
					mockgithubclient.NewReview("dana", "Dana Davis", "APPROVED"),
					mockgithubclient.NewReview("erin", "Erin Evans", "COMMENTED"),
					mockgithubclient.NewReview("grace", "Grace Green", "DISMISSED"),
				},
			},
			// An approval was dismissed on a PR waiting for review (#74), on one waiting for
			// its author (#73) and on a merged one that has a current approver too (#83).
			reviewDismissalsByPRNumber: map[int][]mockgithubclient.ReviewDismissal{
				73: {mockgithubclient.NewDismissedApproval("bob", "Bob Brown")},
				74: {mockgithubclient.NewDismissedApproval("frank", "Frank Foster")},
				83: {mockgithubclient.NewDismissedApproval("grace", "Grace Green")},
			},
		},
		{
			name: "one open PR and one merged PR",
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 91, Title: "The only open PR", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/91",
					AgeHours: 4,
				}),
			},
			mergedPRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 92, Title: "The only merged PR", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/92",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 5,
				}),
			},
		},
		{
			name:         "one open PR and one merged PR, merged section hidden",
			writesCanvas: true,
			configOverrides: map[string]any{
				config.InputShowMergedPRsInMessage: false,
			},
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 91, Title: "The only open PR", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/91",
					AgeHours: 4,
				}),
			},
			mergedPRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 92, Title: "The only merged PR", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/92",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 5,
				}),
			},
		},
		{
			name: "no open PRs and no no-prs-message, but a merged one",
			mergedPRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 93, Title: "Merged with nothing left open", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/93",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 5,
				}),
			},
		},
		{
			// The run sends only when a section has rows, so a collapsed row must count as one.
			name: "only collapsed merged PRs, no open PRs and no no-prs-message",
			configOverrides: map[string]any{
				config.InputCollapsePRsFromAuthors: "dependabot[bot]",
			},
			mergedPRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 95, Title: "Bump dependency 95", AuthorLogin: "dependabot", AuthorType: "Bot",
					HTMLURL:  "https://github.com/test-org/test-repo/pull/95",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 2,
				}),
				getTestPR(GetTestPROptions{
					Number: 96, Title: "Bump dependency 96", AuthorLogin: "dependabot", AuthorType: "Bot",
					HTMLURL:  "https://github.com/test-org/test-repo/pull/96",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 1,
				}),
			},
		},
		{
			name:         "a PR in merge queue beside one ready to merge",
			writesCanvas: true,
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 111, Title: "Fix login redirect", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/111",
					AgeHours: 3,
				}),
				getTestPR(GetTestPROptions{
					Number: 112, Title: "Add dark mode", AuthorLogin: "erin",
					AuthorName: "Erin Evans", HTMLURL: "https://github.com/test-org/test-repo/pull/112",
					AgeHours: 5,
				}),
				getTestPR(GetTestPROptions{
					Number: 113, Title: "Cache API tokens", AuthorLogin: "grace",
					AuthorName: "Grace Green", HTMLURL: "https://github.com/test-org/test-repo/pull/113",
					AgeHours: 48,
				}),
			},
			mergedPRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 114, Title: "Tidy README", AuthorLogin: "ivan",
					AuthorName: "Ivan Ivers", HTMLURL: "https://github.com/test-org/test-repo/pull/114",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 1,
				}),
			},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				112: {mockgithubclient.NewReview("frank", "Frank Foster", "APPROVED")},
				113: {
					mockgithubclient.NewReview("heidi", "Heidi Hill", "APPROVED"),
					mockgithubclient.NewReview("bob", "Bob Brown", "COMMENTED"),
				},
				114: {mockgithubclient.NewReview("judy", "Judy Jones", "APPROVED")},
			},
			inMergeQueuePRNumbers: []int{113},
		},
		{
			// With no-prs-message empty, the run posts only when a section has rows, so the merge
			// queue section must count.
			name: "only a PR in merge queue, no no-prs-message",
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 115, Title: "Cache API tokens", AuthorLogin: "grace",
					AuthorName: "Grace Green", HTMLURL: "https://github.com/test-org/test-repo/pull/115",
					AgeHours: 48,
				}),
			},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				115: {mockgithubclient.NewReview("heidi", "Heidi Hill", "APPROVED")},
			},
			inMergeQueuePRNumbers: []int{115},
		},
		{
			name:         "no PRs message",
			writesCanvas: true,
			configOverrides: map[string]any{
				config.InputNoPRsMessage: "No open PRs, happy coding! 🎉",
			},
		},
		mergeStatsDayScenario("merge stats day", nil),
		previousMergeStatsADayAgoScenario(),
		mergeStatsDayScenario("merge stats day, merged section hidden", map[string]any{
			config.InputShowMergedPRsInMessage: false,
		}),
		mergeStatsDayWithAWeekBeforeScenario(),
		{
			name:            "merge stats day with nothing merged",
			isMergeStatsDay: true,
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 106, Title: "The only open PR", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/106",
					AgeHours: 4,
				}),
			},
		},
	}
}

func runSnapshotScenario(
	t *testing.T,
	scenario snapshotScenario,
	previousState *state.State,
	postedMessageTimestamp string,
) *mockslackclient.MockSlackAPI {
	t.Helper()
	getGitHubClient := mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
		PRs:                        scenario.prs,
		PRsByRepo:                  scenario.prsByRepo,
		MergedPRs:                  scenario.mergedPRs,
		MergedPRsByRepo:            scenario.mergedPRsByRepo,
		ReviewsByPRNumber:          scenario.reviewsByPRNumber,
		TimelineCommentsByPRNumber: scenario.timelineCommentsByPRNumber,
		ReviewDismissalsByPRNumber: scenario.reviewDismissalsByPRNumber,
		MockPreviousState:          previousState,

		FailingRequiredCheckPRNumbers: scenario.prNumbersWithFailingRequiredChecks,
		ConflictingPRNumbers:          scenario.conflictingPRNumbers,
		InMergeQueuePRNumbers:         scenario.inMergeQueuePRNumbers,

		FirstReadyForReviewEventAtByPRNumber: scenario.firstReadyForReviewEventAtByPRNumber,
	})
	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{
		PostMessageTimestamp: postedMessageTimestamp,
	})

	if err := main.Run(getGitHubClient, mockslackclient.MakeSlackClientGetter(mockSlackAPI), scenario.isMergeStatsDay); err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	return mockSlackAPI
}

func TestSnapshotsPostMode(t *testing.T) {
	for _, scenario := range snapshotScenarios() {
		t.Run(scenario.name, func(t *testing.T) {
			overrides, sentSlackBlocksFilePath := getFilePathOverrides(t)
			maps.Copy(overrides, scenario.configOverrides)
			if scenario.writesCanvas {
				overrides[config.InputPRTrackerCanvasLink] = testCanvasLink
			}
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)

			runStart := time.Now()
			mockSlackAPI := runSnapshotScenario(t, scenario, scenario.previousPostState(runStart), "")

			assertSentBlocksMatchSnapshot(t, sentSlackBlocksFilePath)
			assertSavedStateMatchesSnapshot(t, overrides[config.EnvStateFilePath].(string))
			if scenario.writesCanvas {
				assertCanvasMatchesSnapshot(t, mockSlackAPI)
			}
		})
	}
}

func TestSnapshotsPreviousMessageMarkedStale(t *testing.T) {
	testCases := []struct {
		name              string
		scenarioName      string
		editedByUpdateRun bool
	}{
		{name: "every section under load", scenarioName: "every section under load"},
		{name: "grouped by repository over two repositories", scenarioName: "grouped by repository over two repositories"},
		{name: "collapse PRs from authors", scenarioName: "collapse PRs from authors"},
		{
			name:              "merge stats day, edited by an update run",
			scenarioName:      "merge stats day",
			editedByUpdateRun: true,
		},
		{
			name:         "merge stats day with a week before, marked stale by a second post that day",
			scenarioName: "merge stats day with a week before",
		},
		{
			name:              "every section under load, edited by an update run",
			scenarioName:      "every section under load",
			editedByUpdateRun: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			scenario, found := utilities.Find(snapshotScenarios(), func(scenario snapshotScenario) bool {
				return scenario.name == tc.scenarioName
			})
			if !found {
				t.Fatalf("No snapshot scenario named %q", tc.scenarioName)
			}
			overrides, _ := getFilePathOverrides(t)
			maps.Copy(overrides, scenario.configOverrides)
			stateFilePath := overrides[config.EnvStateFilePath].(string)
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)

			runStart := time.Now()
			runSnapshotScenario(t, scenario, scenario.previousPostState(runStart), "1234567890.123456")
			previousState := loadSavedState(t, stateFilePath)
			if tc.editedByUpdateRun {
				updateOverrides := maps.Clone(overrides)
				updateOverrides[config.InputRunMode] = config.RunModeUpdate
				testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &updateOverrides)
				runSnapshotScenario(t, scenario, &previousState, "")
				previousState = loadSavedState(t, stateFilePath)
				testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
			}
			mockSlackAPI := runSnapshotScenario(t, scenario, &previousState, "1234567899.000200")

			markAsStaleEdit := mockSlackAPI.UpdatedMessage
			if markAsStaleEdit.ChannelID != "C12345678" || markAsStaleEdit.Timestamp != "1234567890.123456" {
				t.Fatalf(
					"Expected the mark-as-stale edit on the first post's message, C12345678 at 1234567890.123456, got %s at %s",
					markAsStaleEdit.ChannelID, markAsStaleEdit.Timestamp,
				)
			}
			var indentedMarkedMessageBlocks bytes.Buffer
			if err := json.Indent(&indentedMarkedMessageBlocks, markAsStaleEdit.BlocksAsSent, "", "  "); err != nil {
				t.Fatalf("Failed to indent the marked message blocks: %v", err)
			}
			assertBlocksMatchSnapshot(t, indentedMarkedMessageBlocks.Bytes())
			assertSavedStateMatchesSnapshot(t, stateFilePath)
		})
	}
}

// The week before is 8 days before the run: one looked up off the run's clock misses it.
// -8 % and +30 %.
func mergeStatsOfAPostADayBeforeTheRun(runStart time.Time) (*mergestats.MergeStats, state.RecentMergeStats) {
	postedMergeStats := mergestats.MergeStats{
		MergedCount:             11,
		MedianTimeToFirstReview: github.Ptr(3*time.Hour + 42*time.Minute),
		MedianTimeToMerge:       github.Ptr(31*time.Hour + 12*time.Minute),
		MergedSince:             runStart.Add(-8 * 24 * time.Hour),
		ComputedAt:              runStart.Add(-24 * time.Hour),
	}
	weekBeforeComputedAt := runStart.Add(-8 * 24 * time.Hour)
	weekBefore := mergestats.MergeStats{
		MergedCount:             6,
		MedianTimeToFirstReview: github.Ptr(4 * time.Hour),
		MedianTimeToMerge:       github.Ptr(24 * time.Hour),
		MergedSince:             weekBeforeComputedAt.Add(-7 * 24 * time.Hour),
		ComputedAt:              weekBeforeComputedAt,
	}
	return &postedMergeStats, state.RecentMergeStats{weekBefore, postedMergeStats}
}

func TestSnapshotsUpdateMode(t *testing.T) {
	testCases := []struct {
		name            string
		configOverrides map[string]any
		statePRNumbers  []int
		prByNumber      map[int]*github.PullRequest
		// The open-PR fetch is live, so it returns the state PRs that are still open, by number,
		// and any PR opened since the message was posted.
		openPRNumbers                      []int
		openPRsNotInState                  []*github.PullRequest
		mergedPRsFromSearch                []*github.PullRequest
		reviewsByPRNumber                  map[int][]*github.PullRequestReview
		reviewDismissalsByPRNumber         map[int][]mockgithubclient.ReviewDismissal
		requestedReviewerLoginsByPRNumber  map[int][]string
		prNumbersWithFailingRequiredChecks []int
		conflictingPRNumbers               []int
		inMergeQueuePRNumbers              []int
		mergeStatsOfState                  func(runStart time.Time) (*mergestats.MergeStats, state.RecentMergeStats)
		deletesTheMessage                  bool
	}{
		{
			name: "every section under load",
			configOverrides: map[string]any{
				config.InputOldPRThresholdHours: 48,
			},
			statePRNumbers: []int{60, 61, 62, 63, 64, 65, 66, 67, 68},
			prByNumber: map[int]*github.PullRequest{
				60: getTestPR(GetTestPROptions{
					Number: 60, Title: "Changes made, review re-requested", AuthorLogin: "grace",
					AuthorName: "Grace Green", HTMLURL: "https://github.com/test-org/test-repo/pull/60",
					AgeHours: 20, State: "open",
				}),
				61: getTestPR(GetTestPROptions{
					Number: 61, Title: "Approved and ready to go", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/61",
					AgeHours: 2, State: "open",
				}),
				62: getTestPR(GetTestPROptions{
					Number: 62, Title: "Changes were requested here", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/62",
					AgeHours: 30, State: "open",
				}),
				63: getTestPR(GetTestPROptions{
					Number: 63, Title: "Nobody has looked at this yet", AuthorLogin: "carol",
					AuthorName: "Carol Clark", HTMLURL: "https://github.com/test-org/test-repo/pull/63",
					AgeHours: 1, State: "open",
				}),
				64: getTestPR(GetTestPROptions{
					Number: 64, Title: "Sitting here since last week", AuthorLogin: "dana",
					AuthorName: "Dana Davis", HTMLURL: "https://github.com/test-org/test-repo/pull/64",
					AgeHours: 170, State: "open",
				}),
				65: getTestPR(GetTestPROptions{
					Number: 65, Title: "Commented on, still waiting for review", AuthorLogin: "erin",
					AuthorName: "Erin Evans", HTMLURL: "https://github.com/test-org/test-repo/pull/65",
					AgeHours: 6, State: "open",
				}),
				66: getTestPR(GetTestPROptions{
					Number: 66, Title: "Landed an hour ago", AuthorLogin: "frank",
					AuthorName: "Frank Foster", HTMLURL: "https://github.com/test-org/test-repo/pull/66",
					AgeHours: 12, State: "closed", Merged: true, MergedHoursAgo: 1,
				}),
				67: getTestPR(GetTestPROptions{
					Number: 67, Title: "Landed three days ago", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/67",
					AgeHours: 100, State: "closed", Merged: true, MergedHoursAgo: 74,
				}),
				68: getTestPR(GetTestPROptions{
					Number: 68, Title: "Closed without merging", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/68",
					AgeHours: 50, State: "closed", Merged: false,
				}),
			},
			openPRNumbers: []int{60, 61, 62, 63, 64, 65},
			openPRsNotInState: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 69, Title: "Opened after the message was posted", AuthorLogin: "grace",
					AuthorName: "Grace Green", HTMLURL: "https://github.com/test-org/test-repo/pull/69",
					AgeHours: 3, State: "open",
				}),
				getTestPR(GetTestPROptions{
					Number: 59, Title: "Approved but a required check fails", AuthorLogin: "heidi",
					AuthorName: "Heidi Hill", HTMLURL: "https://github.com/test-org/test-repo/pull/59",
					AgeHours: 8, State: "open",
				}),
			},
			prNumbersWithFailingRequiredChecks: []int{59},
			conflictingPRNumbers:               []int{59},
			mergedPRsFromSearch: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 70, Title: "Merged without ever being listed", AuthorLogin: "heidi",
					AuthorName: "Heidi Hill", HTMLURL: "https://github.com/test-org/test-repo/pull/70",
					AgeHours: 40, State: "closed", Merged: true, MergedHoursAgo: 4,
				}),
			},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				61: {mockgithubclient.NewReview("dana", "Dana Davis", "APPROVED")},
				60: {mockgithubclient.NewReview("frank", "Frank Foster", "CHANGES_REQUESTED")},
				62: {mockgithubclient.NewReview("dana", "Dana Davis", "CHANGES_REQUESTED")},
				65: {
					mockgithubclient.NewReview("frank", "Frank Foster", "COMMENTED"),
					mockgithubclient.NewReview("grace", "Grace Green", "DISMISSED"),
				},
				66: {mockgithubclient.NewReview("erin", "Erin Evans", "APPROVED")},
				59: {mockgithubclient.NewReview("frank", "Frank Foster", "APPROVED")},
			},
			reviewDismissalsByPRNumber: map[int][]mockgithubclient.ReviewDismissal{
				65: {mockgithubclient.NewDismissedApproval("grace", "Grace Green")},
			},
			requestedReviewerLoginsByPRNumber: map[int][]string{60: {"frank"}},
		},
		{
			name:           "one open PR and one merged PR",
			statePRNumbers: []int{71, 72},
			openPRNumbers:  []int{71},
			prByNumber: map[int]*github.PullRequest{
				71: getTestPR(GetTestPROptions{
					Number: 71, Title: "The only open PR", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/71",
					AgeHours: 4, State: "open",
				}),
				72: getTestPR(GetTestPROptions{
					Number: 72, Title: "The only merged PR", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/72",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 5,
				}),
			},
		},
		{
			name:           "one open PR with merge stats in the state",
			statePRNumbers: []int{71},
			openPRNumbers:  []int{71},
			prByNumber: map[int]*github.PullRequest{
				71: getTestPR(GetTestPROptions{
					Number: 71, Title: "The only open PR", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/71",
					AgeHours: 4, State: "open",
				}),
			},
			mergeStatsOfState: func(time.Time) (*mergestats.MergeStats, state.RecentMergeStats) {
				return &mergestats.MergeStats{
					MergedCount:             11,
					MedianTimeToFirstReview: github.Ptr(3*time.Hour + 42*time.Minute),
					MedianTimeToMerge:       github.Ptr(31*time.Hour + 12*time.Minute),
					MergedSince:             time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC),
					ComputedAt:              time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC),
				}, nil
			},
		},
		{
			name:           "one open PR, a day after a post with merge stats and the week before",
			statePRNumbers: []int{71},
			openPRNumbers:  []int{71},
			prByNumber: map[int]*github.PullRequest{
				71: getTestPR(GetTestPROptions{
					Number: 71, Title: "The only open PR", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/71",
					AgeHours: 4, State: "open",
				}),
			},
			mergeStatsOfState: mergeStatsOfAPostADayBeforeTheRun,
		},
		{
			// Saved state: see [run.spec.md § Oddities](run.spec.md#oddities).
			name: "one open PR and a tracked PR merged since the post, merged section hidden",
			configOverrides: map[string]any{
				config.InputShowMergedPRsInMessage: false,
			},
			statePRNumbers: []int{71, 72},
			openPRNumbers:  []int{71},
			prByNumber: map[int]*github.PullRequest{
				71: getTestPR(GetTestPROptions{
					Number: 71, Title: "The only open PR", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/71",
					AgeHours: 4, State: "open",
				}),
				72: getTestPR(GetTestPROptions{
					Number: 72, Title: "The only merged PR", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/72",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 5,
				}),
			},
			mergedPRsFromSearch: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 73, Title: "Merged without ever being listed", AuthorLogin: "carol",
					AuthorName: "Carol Clark", HTMLURL: "https://github.com/test-org/test-repo/pull/73",
					AgeHours: 30, State: "closed", Merged: true, MergedHoursAgo: 3,
				}),
			},
		},
		{
			// With no-prs-message empty, the run edits only when a section has rows, so the merge
			// queue section must count.
			name:           "a PR in merge queue, the only one open",
			statePRNumbers: []int{121},
			openPRNumbers:  []int{121},
			prByNumber: map[int]*github.PullRequest{
				121: getTestPR(GetTestPROptions{
					Number: 121, Title: "Cache API tokens", AuthorLogin: "grace",
					AuthorName: "Grace Green", HTMLURL: "https://github.com/test-org/test-repo/pull/121",
					AgeHours: 48, State: "open",
				}),
			},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				121: {mockgithubclient.NewReview("heidi", "Heidi Hill", "APPROVED")},
			},
			inMergeQueuePRNumbers: []int{121},
		},
		{
			name: "no open PRs left with the no-prs-message set",
			configOverrides: map[string]any{
				config.InputNoPRsMessage: "No open PRs, happy coding! 🎉",
			},
			statePRNumbers: []int{81, 82},
			prByNumber: map[int]*github.PullRequest{
				81: getTestPR(GetTestPROptions{
					Number: 81, Title: "Merged since the message was posted", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/81",
					AgeHours: 20, State: "closed", Merged: true, MergedHoursAgo: 2,
				}),
				82: getTestPR(GetTestPROptions{
					Number: 82, Title: "Closed without merging", AuthorLogin: "bob",
					AuthorName: "Bob Brown", HTMLURL: "https://github.com/test-org/test-repo/pull/82",
					AgeHours: 30, State: "closed", Merged: false,
				}),
			},
		},
		{
			name:           "nothing left to show deletes a message saved before LastWrittenMessage existed",
			statePRNumbers: []int{91},
			prByNumber: map[int]*github.PullRequest{
				91: getTestPR(GetTestPROptions{
					Number: 91, Title: "Closed without merging", AuthorLogin: "alice",
					AuthorName: "Alice Anderson", HTMLURL: "https://github.com/test-org/test-repo/pull/91",
					AgeHours: 30, State: "closed", Merged: false,
				}),
			},
			deletesTheMessage: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			overrides, sentSlackBlocksFilePath := getFilePathOverrides(t)
			overrides[config.InputRunMode] = config.RunModeUpdate
			maps.Copy(overrides, tc.configOverrides)
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)

			runStart := time.Now()
			mockState := getTestState(GetTestStateOptions{PRNumbers: tc.statePRNumbers})
			if tc.mergeStatsOfState != nil {
				mockState.ShownMergeStats, mockState.RecentMergeStats = tc.mergeStatsOfState(runStart)
			}
			getGitHubClient := mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
				PRsByNumber:                       tc.prByNumber,
				PRs:                               openPRsOfFetch(tc.prByNumber, tc.openPRNumbers, tc.openPRsNotInState),
				MergedPRs:                         tc.mergedPRsFromSearch,
				ReviewsByPRNumber:                 tc.reviewsByPRNumber,
				ReviewDismissalsByPRNumber:        tc.reviewDismissalsByPRNumber,
				RequestedReviewerLoginsByPRNumber: tc.requestedReviewerLoginsByPRNumber,
				FailingRequiredCheckPRNumbers:     tc.prNumbersWithFailingRequiredChecks,
				ConflictingPRNumbers:              tc.conflictingPRNumbers,
				InMergeQueuePRNumbers:             tc.inMergeQueuePRNumbers,
				MockPreviousState:                 &mockState,
			})
			mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})

			if err := main.Run(getGitHubClient, mockslackclient.MakeSlackClientGetter(mockSlackAPI), false); err != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", err)
			}

			if tc.deletesTheMessage {
				if mockSlackAPI.DeletedMessage.Timestamp != "1623850245.000200" {
					t.Fatalf("Expected the loaded message deleted, got %+v", mockSlackAPI.DeletedMessage)
				}
			} else {
				assertSentBlocksMatchSnapshot(t, sentSlackBlocksFilePath)
			}
			assertSavedStateMatchesSnapshot(t, overrides[config.EnvStateFilePath].(string))
		})
	}
}
