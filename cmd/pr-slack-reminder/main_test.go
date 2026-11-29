package main_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/google/go-github/v78/github"
	"github.com/slack-go/slack"

	main "github.com/hellej/pr-slack-reminder-action/cmd/pr-slack-reminder"
	"github.com/hellej/pr-slack-reminder-action/internal/apiclients/githubclient"
	"github.com/hellej/pr-slack-reminder-action/internal/config"
	"github.com/hellej/pr-slack-reminder-action/internal/mergestats"
	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/state"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
	"github.com/hellej/pr-slack-reminder-action/testhelpers"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/loghelpers"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/mockgithubclient"
	"github.com/hellej/pr-slack-reminder-action/testhelpers/mockslackclient"
)

type GetTestPROptions struct {
	Number         int
	Title          string
	HTMLURL        string // left unset by default
	AuthorLogin    string
	AuthorName     string
	AuthorType     string // "Bot" for a GitHub App; left unset, the author is a "User"
	Labels         []string
	AgeHours       float32
	Draft          *bool  // nil means unset, github.Ptr(true) means draft, github.Ptr(false) means not draft
	State          string // "open", "closed"
	Merged         bool   // true if PR is merged
	MergedHoursAgo float32
	UpdatedDaysAgo float32 // 0 leaves the update time unset, which reads as unknown activity
}

var now = time.Now()

func getTestPR(options GetTestPROptions) *github.PullRequest {
	number := cmp.Or(options.Number, testhelpers.RandomPositiveInt())
	title := cmp.Or(options.Title, testhelpers.RandomString(10))
	authorLogin := cmp.Or(options.AuthorLogin, testhelpers.RandomString(10))
	authorName := cmp.Or(options.AuthorName, cases.Title(language.English).String(authorLogin))

	var githubLabels []*github.Label
	if len(options.Labels) == 0 {
		// Fixed, not random: the merged PR cache saves labels into the state snapshots.
		options.Labels = []string{"label-no-filter-names"}
	}
	for _, label := range options.Labels {
		githubLabels = append(githubLabels, &github.Label{
			Name: &label,
		})
	}

	ageMinutes := int(
		math.Round(
			float64(cmp.Or(options.AgeHours, float32(5.0)) * 60),
		),
	)
	prTime := now.Add(-time.Duration(ageMinutes) * time.Minute)

	state := cmp.Or(options.State, "open")

	var mergedAt *github.Timestamp
	if options.MergedHoursAgo > 0 {
		mergedAt = &github.Timestamp{
			Time: now.Add(-time.Duration(options.MergedHoursAgo * float32(time.Hour))),
		}
	}

	var updatedAt *github.Timestamp
	if options.UpdatedDaysAgo > 0 {
		updatedAt = &github.Timestamp{
			Time: now.Add(-time.Duration(options.UpdatedDaysAgo * float32(24*time.Hour))),
		}
	}

	return &github.PullRequest{
		Number:  &number,
		Title:   &title,
		HTMLURL: &options.HTMLURL,
		User: &github.User{
			Login: &authorLogin,
			Name:  &authorName,
			Type:  &options.AuthorType,
		},
		Labels:    githubLabels,
		CreatedAt: &github.Timestamp{Time: prTime},
		UpdatedAt: updatedAt,
		Draft:     options.Draft,
		State:     &state,
		Merged:    &options.Merged,
		MergedAt:  mergedAt,
	}
}

// GitHub returns a null name for accounts that have not set one.
func withoutAuthorName(pr *github.PullRequest) *github.PullRequest {
	authorWithoutName := *pr.User
	authorWithoutName.Name = nil

	prWithNamelessAuthor := *pr
	prWithNamelessAuthor.User = &authorWithoutName
	return &prWithNamelessAuthor
}

type GetTestPRsOptions struct {
	Labels     []string
	AuthorUser string
}

type TestPRs struct {
	PRNumbers []int
	PRs       []*github.PullRequest
	PR1       *github.PullRequest
	PR2       *github.PullRequest
	PR3       *github.PullRequest
	PR4       *github.PullRequest
	PR5       *github.PullRequest
}

func getTestPRs(options GetTestPRsOptions) TestPRs {
	pr1 := getTestPR(GetTestPROptions{
		Number:      1,
		Title:       "This is a test PR",
		AuthorLogin: cmp.Or(options.AuthorUser, "stitch"),
		AuthorName:  cmp.Or(options.AuthorUser, "Stitch"),
		Labels:      options.Labels,
		AgeHours:    0.083, // 5 minutes
	})
	pr2 := getTestPR(GetTestPROptions{
		Number:      2,
		Title:       "This PR was created 3 hours ago and contains important changes",
		AuthorLogin: cmp.Or(options.AuthorUser, "alice"),
		AuthorName:  cmp.Or(options.AuthorUser, "Alice"),
		Labels:      options.Labels,
		AgeHours:    3,
	})
	pr3 := getTestPR(GetTestPROptions{
		Number:      3,
		Title:       "This PR has the same time as PR2 but a longer title",
		AuthorLogin: cmp.Or(options.AuthorUser, "alice"),
		AuthorName:  cmp.Or(options.AuthorUser, "Alice"),
		Labels:      options.Labels,
		AgeHours:    3,
	})
	pr4 := getTestPR(GetTestPROptions{
		Number:      4,
		Title:       "This PR is getting old and needs attention",
		AuthorLogin: cmp.Or(options.AuthorUser, "bob"),
		Labels:      options.Labels,
		AgeHours:    120,
	})
	pr5 := getTestPR(GetTestPROptions{
		Number:      5,
		Title:       "This is a big PR that no one dares to review",
		AuthorLogin: cmp.Or(options.AuthorUser, ""), // to cover the case where username is not set
		AuthorName:  cmp.Or(options.AuthorUser, "Jim"),
		Labels:      options.Labels,
		AgeHours:    168,
	})

	return TestPRs{
		PRNumbers: []int{1, 2, 3, 4, 5},
		PRs:       []*github.PullRequest{pr1, pr2, pr3, pr4, pr5},
		PR1:       pr1,
		PR2:       pr2,
		PR3:       pr3,
		PR4:       pr4,
		PR5:       pr5,
	}
}

func filterPRsByNumbers(
	prs []*github.PullRequest,
	prsByRepo map[string][]*github.PullRequest,
	numbers []int,
) []*github.PullRequest {
	var filteredPRs []*github.PullRequest
	for _, pr := range prs {
		if slices.Contains(numbers, *pr.Number) {
			filteredPRs = append(filteredPRs, pr)
		}
	}
	for _, prList := range prsByRepo {
		for _, pr := range prList {
			if slices.Contains(numbers, *pr.Number) {
				filteredPRs = append(filteredPRs, pr)
			}
		}
	}
	return filteredPRs
}

type GetTestStateOptions struct {
	PRNumbers []int
	// Defaults to an hour ago.
	PostedHoursAgo                     float32
	PRNumbersWithFailingRequiredChecks []int
}

func getTestState(options GetTestStateOptions) state.State {
	prRefs := utilities.Map(options.PRNumbers, stateRef)
	postedHoursAgo := options.PostedHoursAgo
	if postedHoursAgo == 0 {
		postedHoursAgo = 1
	}

	return state.State{
		SchemaVersion:   1,
		MessagePostedAt: time.Now().Add(-time.Duration(postedHoursAgo * float32(time.Hour))),
		MessageRef: state.SlackRef{
			ChannelID: "C12345678",
			MessageTS: "1623850245.000200",
		},
		TrackedPRs:                   prRefs,
		PRsWithFailingRequiredChecks: utilities.Map(options.PRNumbersWithFailingRequiredChecks, stateRef),
	}
}

func TestScenarios(t *testing.T) {
	testCases := []struct {
		name                       string
		config                     testhelpers.TestConfig
		configOverrides            *map[string]any
		fetchPRsStatus             int
		prServiceError             error
		issueServiceError          error
		prs                        []*github.PullRequest
		prsByRepo                  map[string][]*github.PullRequest
		reviewsByPRNumber          map[int][]*github.PullRequestReview
		timelineCommentsByPRNumber map[int][]*github.IssueComment
		foundSlackChannels         []*mockslackclient.SlackChannel
		findChannelError           error
		sendMessageError           error
		expectedErrorMsg           string
		expectedPRNumbers          []int
		expectedPRItemTexts        []string
		expectedSummary            string
		expectedHeadings           []string // For group-by-repository mode to check repository headings
	}{
		{
			name:   "unset required inputs",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputSlackBotToken: nil,
			},
			expectedErrorMsg: "configuration error: required input slack-bot-token is not set",
		},
		{
			name:   "missing Slack inputs",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputSlackChannelID:   "",
				config.InputSlackChannelName: "",
			},
			expectedErrorMsg: "configuration error: either slack-channel-id or slack-channel-name must be set",
		},
		{
			name:             "invalid repository input 1",
			config:           testhelpers.GetDefaultConfigMinimal(),
			configOverrides:  &map[string]any{config.InputGithubRepositories: []string{"invalid/repo/name"}},
			expectedErrorMsg: "configuration error: invalid repositories input: invalid owner/repository format: invalid/repo/name",
		},
		{
			name:             "invalid repository input 2",
			config:           testhelpers.GetDefaultConfigMinimal(),
			configOverrides:  &map[string]any{config.InputGithubRepositories: []string{"invalid/"}},
			expectedErrorMsg: "configuration error: invalid repositories input: owner or repository name cannot be empty in: invalid/",
		},
		{
			name:   "too many repositories",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputGithubRepositories: func() string {
					var repos []string
					for i := 1; i <= 31; i++ {
						repos = append(repos, "org"+strconv.Itoa(i)+"/repo"+strconv.Itoa(i))
					}
					return strings.Join(repos, "\n")
				}(),
			},
			expectedErrorMsg: "configuration error: too many repositories: maximum of 30 repositories allowed, got 31",
		},
		{
			name:            "no PRs found with message",
			config:          testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{config.InputNoPRsMessage: "No PRs found, happy coding! 🎉"},
			expectedSummary: "Nothing waiting for review 🎉",
		},
		{
			name:             "invalid global filters input 1",
			config:           testhelpers.GetDefaultConfigMinimal(),
			configOverrides:  &map[string]any{config.InputGlobalFilters: "{\"invalid\": \"json\"}"},
			expectedErrorMsg: "configuration error: error reading input filters: unable to parse filters from {\"invalid\": \"json\"}: json: unknown field \"invalid\"",
		},
		{
			name:             "invalid global filters input 2",
			config:           testhelpers.GetDefaultConfigMinimal(),
			configOverrides:  &map[string]any{config.InputGlobalFilters: "{\"authors\": [\"alice\"], \"ignored-authors\": [\"bob\"]}"},
			expectedErrorMsg: "configuration error: error reading input filters: invalid filters: {\"authors\": [\"alice\"], \"ignored-authors\": [\"bob\"]}, error: cannot use both authors and ignored-authors filters at the same time",
		},
		{
			name:             "invalid global filters input: conflicting labels and ignored-labels",
			config:           testhelpers.GetDefaultConfigMinimal(),
			configOverrides:  &map[string]any{config.InputGlobalFilters: "{\"labels\": [\"infra\"], \"ignored-labels\": [\"infra\"]}"},
			expectedErrorMsg: "configuration error: error reading input filters: invalid filters: {\"labels\": [\"infra\"], \"ignored-labels\": [\"infra\"]}, error: labels filter cannot contain labels that are in ignored-labels filter",
		},
		{
			name:             "invalid repository filters input: invalid mapping",
			config:           testhelpers.GetDefaultConfigMinimal(),
			configOverrides:  &map[string]any{config.InputRepositoryFilters: "asdf"},
			expectedErrorMsg: "configuration error: error reading input repository-filters: invalid mapping format for repository-filters: 'asdf'",
		},
		{
			name:             "invalid repository filters input: conflicting labels and ignored-labels",
			config:           testhelpers.GetDefaultConfigMinimal(),
			configOverrides:  &map[string]any{config.InputRepositoryFilters: "\"test-repo\": {\"labels\": [\"infra\"], \"ignored-labels\": [\"infra\"]}"},
			expectedErrorMsg: "configuration error: error parsing filters for repository \"test-repo\": invalid filters: {\"labels\": [\"infra\"], \"ignored-labels\": [\"infra\"]}, error: labels filter cannot contain labels that are in ignored-labels filter",
		},
		{
			name:            "no PRs found without message",
			config:          testhelpers.GetDefaultConfigMinimal(),
			expectedSummary: "", // no message should be sent
		},
		{
			name:             "repo not found",
			config:           testhelpers.GetDefaultConfigMinimal(),
			fetchPRsStatus:   404,
			prServiceError:   errors.New("repository not found"),
			expectedErrorMsg: "repository test-org/test-repo not found - check the repository name and permissions",
		},
		{
			name:             "unable to fetch PRs",
			config:           testhelpers.GetDefaultConfigMinimal(),
			fetchPRsStatus:   403,
			prServiceError:   errors.New("unable to fetch PRs"),
			expectedErrorMsg: "error fetching pull requests: GraphQL request failed with status 403",
		},
		{
			name:   "no Slack channel found",
			config: testhelpers.GetDefaultConfigMinimal(),
			foundSlackChannels: []*mockslackclient.SlackChannel{
				{
					ID:   "C32345678",
					Name: "not-the-channel-name-provided-in-input",
				},
			},
			expectedErrorMsg: "error getting channel ID by name: channel not found",
		},
		{
			name:             "unable to fetch Slack channel(s)",
			config:           testhelpers.GetDefaultConfigMinimal(),
			findChannelError: errors.New("unable to get channels"),
			expectedErrorMsg: "error getting channel ID by name: unable to get channels, unable to get channels (unable to fetch channels, check token and permissions or use channel ID input instead)",
		},
		{
			name:             "unable to send Slack message",
			config:           testhelpers.GetDefaultConfigMinimal(),
			prs:              getTestPRs(GetTestPRsOptions{}).PRs,
			sendMessageError: errors.New("error in sending Slack message"),
			expectedErrorMsg: "failed to send Slack message: error in sending Slack message",
		},
		{
			name:              "timeline comments fetch error is handled gracefully",
			config:            testhelpers.GetDefaultConfigMinimal(),
			prs:               getTestPRs(GetTestPRsOptions{}).PRs,
			issueServiceError: errors.New("error fetching timeline comments"),
			expectedPRNumbers: getTestPRs(GetTestPRsOptions{}).PRNumbers,
			expectedSummary:   "5 PRs to review 👀",
		},
		{
			name:              "minimal config with 5 PRs",
			config:            testhelpers.GetDefaultConfigMinimal(),
			prs:               getTestPRs(GetTestPRsOptions{}).PRs,
			expectedPRNumbers: getTestPRs(GetTestPRsOptions{}).PRNumbers,
			expectedSummary:   "5 PRs to review 👀",
		},
		{
			name:            "all PRs filtered out by labels (by inclusion)",
			config:          testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{config.InputGlobalFilters: "{\"labels\": [\"infra\"]}"},
			prs:             getTestPRs(GetTestPRsOptions{}).PRs,
			expectedSummary: "", // no message should be sent
		},
		{
			name:            "all PRs filtered out by labels (by exclusion)",
			config:          testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{config.InputGlobalFilters: "{\"ignored-labels\": [\"label-to-ignore\"]}"},
			prs:             getTestPRs(GetTestPRsOptions{Labels: []string{"label-to-ignore"}}).PRs,
			expectedSummary: "", // no message should be sent
		},
		{
			name:            "PRs by one user filtered out",
			config:          testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{config.InputGlobalFilters: "{\"ignored-authors\": [\"alice\"]}"},
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, AuthorLogin: "alice", Title: "PR by Alice"}),
				getTestPR(GetTestPROptions{Number: 2, AuthorLogin: "bob", Title: "PR by Bob"}),
			},
			expectedPRNumbers: []int{2},
			expectedSummary:   "1 PR to review 👀",
		},
		{
			name:            "all PRs filtered out by users (by inclusion)",
			config:          testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{config.InputGlobalFilters: "{\"authors\": [\"lilo\"]}"},
			prs:             getTestPRs(GetTestPRsOptions{}).PRs,
			expectedSummary: "", // no message should be sent
		},
		{
			name:            "all PRs filtered out by users (by exclusion)",
			config:          testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{config.InputGlobalFilters: "{\"ignored-authors\": [\"lilo\"]}"},
			prs:             getTestPRs(GetTestPRsOptions{AuthorUser: "lilo"}).PRs,
			expectedSummary: "", // no message should be sent
		},
		{
			name:   "draft PRs are filtered out",
			config: testhelpers.GetDefaultConfigMinimal(),
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "Regular PR", AuthorLogin: "alice", Draft: github.Ptr(false)}),
				getTestPR(GetTestPROptions{Number: 2, Title: "Draft PR", AuthorLogin: "bob", Draft: github.Ptr(true)}),
				getTestPR(GetTestPROptions{Number: 3, Title: "Unset draft PR", AuthorLogin: "charlie", Draft: nil}),
			},
			expectedPRNumbers: []int{1, 3}, // draft PR should be excluded, nil should be included
			expectedSummary:   "2 PRs to review 👀",
		},
		{
			name:   "all PRs filtered out when all are drafts",
			config: testhelpers.GetDefaultConfigMinimal(),
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "Draft PR 1", AuthorLogin: "alice", Draft: github.Ptr(true)}),
				getTestPR(GetTestPROptions{Number: 2, Title: "Draft PR 2", AuthorLogin: "bob", Draft: github.Ptr(true)}),
			},
			expectedSummary: "", // no message should be sent since all PRs are drafts
		},
		{
			name:   "PRs by user in one repo filtered",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputGithubRepositories: "some-org/repo1; some-org/repo2",
				config.InputRepositoryFilters:  "repo1: {\"ignored-authors\": [\"alice\"]}",
			},
			prsByRepo: map[string][]*github.PullRequest{
				"repo1": {
					getTestPR(GetTestPROptions{Number: 1, AuthorLogin: "alice", Title: "The PR by Alice that should be excluded"}),
				},
				"repo2": {
					getTestPR(GetTestPROptions{Number: 2, AuthorLogin: "alice", Title: "PR by Alice that should be included"}),
				},
			},
			expectedPRNumbers: []int{2},
			expectedSummary:   "1 PR to review 👀",
		},
		{
			name:   "PRs by user in one repo filtered by repository filter using full owner/repo reference",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputGithubRepositories: "some-org/repo1; some-org/repo2",
				config.InputRepositoryFilters:  "some-org/repo1: {\"ignored-authors\": [\"alice\"]}",
			},
			prsByRepo: map[string][]*github.PullRequest{
				"repo1": {
					getTestPR(GetTestPROptions{Number: 1, AuthorLogin: "alice", Title: "The PR by Alice that should be excluded"}),
				},
				"repo2": {
					getTestPR(GetTestPROptions{Number: 2, AuthorLogin: "alice", Title: "PR by Alice that should be included"}),
				},
			},
			expectedPRNumbers: []int{2},
			expectedSummary:   "1 PR to review 👀",
		},
		{
			name:   "PRs not filtered out from repo2 by overriding global filters with empty repository filters for repo2",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputGithubRepositories: "some-org/repo1; some-org/repo2",
				config.InputGlobalFilters:      "{\"ignored-authors\": [\"alice\"]}",
				config.InputRepositoryFilters:  "repo2: {}",
			},
			prsByRepo: map[string][]*github.PullRequest{
				"repo1": {
					getTestPR(GetTestPROptions{Number: 1, AuthorLogin: "alice", Title: "The PR by Alice that should be excluded"}),
				},
				"repo2": {
					getTestPR(GetTestPROptions{Number: 2, AuthorLogin: "alice", Title: "PR by Alice that should be included"}),
				},
			},
			expectedPRNumbers: []int{2},
			expectedSummary:   "1 PR to review 👀",
		},
		{
			name:   "full config with 5 PRs including old PRs",
			config: testhelpers.GetDefaultConfigFull(),
			configOverrides: &map[string]any{
				config.InputOldPRThresholdHours: 12,
				config.InputGlobalFilters:       "{\"labels\": [\"feature\", \"fix\"]}",
			},
			prs:               getTestPRs(GetTestPRsOptions{Labels: []string{"feature"}}).PRs,
			expectedPRNumbers: getTestPRs(GetTestPRsOptions{}).PRNumbers,
			expectedPRItemTexts: []string{
				"This is a test PR 5 minutes ago by Stitch",
				"This PR was created 3 hours ago and contains important changes 3 hours ago by U2234567890",
				"This PR has the same time as PR2 but a longer title 3 hours ago by U2234567890",
				"This PR is getting old and needs attention 🚨 5 days old by U3234567890",
				"This is a big PR that no one dares to review 🚨 7 days old by Jim",
			},
			expectedSummary: "5 PRs to review 👀",
		},
		{
			name:   "old PR highlighting with alarm emojis",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputOldPRThresholdHours: 24,
			},
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number:      1,
					Title:       "Recent PR",
					AuthorLogin: "alice",
					AgeHours:    2,
				}),
				getTestPR(GetTestPROptions{
					Number:      2,
					Title:       "Old PR needs attention",
					AuthorLogin: "bob",
					AgeHours:    96,
				}),
			},
			expectedPRNumbers: []int{1, 2},
			expectedPRItemTexts: []string{
				"Recent PR 2 hours ago by Alice",
				"Old PR needs attention 🚨 4 days old by Bob",
			},
			expectedSummary: "2 PRs to review 👀",
		},
		{
			name:   "5 PRs of which some are approved and some are commented",
			config: testhelpers.GetDefaultConfigMinimal(),
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number:      1,
					Title:       "PR 1",
					AuthorLogin: "stitch",
					AuthorName:  "Stitch",
					AgeHours:    0.083, // 5 minutes
				}),
				getTestPR(GetTestPROptions{
					Number:      2,
					Title:       "PR 2",
					AuthorLogin: "alice",
					AuthorName:  "Alice",
					AgeHours:    3,
				}),
				getTestPR(GetTestPROptions{
					Number:      3,
					Title:       "PR 3",
					AuthorLogin: "alice",
					AuthorName:  "Alice",
					AgeHours:    48,
				}),
				getTestPR(GetTestPROptions{
					Number:      4,
					Title:       "PR 4",
					AuthorLogin: "jim",
					AuthorName:  "Jim",
					AgeHours:    5,
				}),
			},
			expectedPRNumbers: []int{1, 2, 3, 4},
			expectedPRItemTexts: []string{
				"PR 1 5 minutes ago by Stitch (✅ reviewer1, reviewer2)",
				"PR 2 3 hours ago by Alice (💬 reviewer1, reviewer2)",
				"PR 3 2 days ago by Alice (💬 reviewer3)",
				"PR 4 5 hours ago by Jim (✅ reviewer2 / 💬 reviewer3)",
			},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				*getTestPRs(GetTestPRsOptions{}).PR1.Number: {
					mockgithubclient.NewReview("reviewer1", "", "APPROVED"),
					mockgithubclient.NewReview("reviewer2", "", "APPROVED"),
				},
				*getTestPRs(GetTestPRsOptions{}).PR2.Number: {
					mockgithubclient.NewReview("reviewer1", "", "COMMENTED"),
					mockgithubclient.NewReview("reviewer2", "", "COMMENTED"),
				},
				*getTestPRs(GetTestPRsOptions{}).PR3.Number: {
					mockgithubclient.NewReview("reviewer3", "", "COMMENTED"),
				},
				*getTestPRs(GetTestPRsOptions{}).PR4.Number: {
					mockgithubclient.NewReview("reviewer3", "", "COMMENTED"),
					mockgithubclient.NewReview("reviewer3", "", "COMMENTED"), // duplicate review by reviewer3 should be omitted
					mockgithubclient.NewReview("reviewer2", "", "APPROVED"),
					mockgithubclient.NewReview("reviewer2", "", "APPROVED"), // GitHub returns only reviewer2's latest approval
				},
			},
			expectedSummary: "2 PRs to review, 2 to merge 👀",
		},
		{
			name:   "group by repository with single repo",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputGroupByRepository: true,
			},
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "PR 1", AuthorLogin: "alice"}),
				getTestPR(GetTestPROptions{Number: 2, Title: "PR 2", AuthorLogin: "bob"}),
			},
			expectedPRNumbers: []int{1, 2},
			expectedSummary:   "2 PRs to review 👀",
			expectedHeadings:  []string{"test-repo"},
		},
		{
			name:   "group by repository with multiple repos",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputGithubRepositories: "org/repo1; org/repo2",
				config.InputGroupByRepository:  true,
			},
			prsByRepo: map[string][]*github.PullRequest{
				"repo1": {
					getTestPR(GetTestPROptions{Number: 1, Title: "PR from repo1", AuthorLogin: "alice"}),
				},
				"repo2": {
					getTestPR(GetTestPROptions{Number: 2, Title: "PR from repo2", AuthorLogin: "bob"}),
					getTestPR(GetTestPROptions{Number: 3, Title: "Another PR from repo2", AuthorLogin: "charlie"}),
				},
			},
			expectedPRNumbers: []int{1, 2, 3},
			expectedSummary:   "3 PRs to review 👀",
			expectedHeadings:  []string{"repo1", "repo2"},
		},
		{
			name:   "reviews by bots and author are excluded from review status",
			config: testhelpers.GetDefaultConfigMinimal(),
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "PR with bot and human reviewers", AuthorLogin: "alice"}),
			},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				1: {
					mockgithubclient.NewReview("human-reviewer", "Human Reviewer", "COMMENTED", "User"),
					mockgithubclient.NewReview("alice", "Alice", "COMMENTED", "User"),
					mockgithubclient.NewReview("dependabot", "Dependabot", "COMMENTED", "Bot"),
					mockgithubclient.NewReview("codecov", "Codecov", "APPROVED", "Bot"),
				},
			},
			expectedPRNumbers: []int{1},
			expectedSummary:   "1 PR to review 👀",
			expectedPRItemTexts: []string{
				"PR with bot and human reviewers 5 hours ago by Alice (💬 Human Reviewer)",
			},
		},
		{
			name:   "snoozed PR is excluded from message",
			config: testhelpers.GetDefaultConfigMinimal(),
			prs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "Active PR", AuthorLogin: "alice"}),
				getTestPR(GetTestPROptions{Number: 2, Title: "Snoozed PR", AuthorLogin: "bob"}),
				getTestPR(GetTestPROptions{Number: 3, Title: "Another active PR", AuthorLogin: "charlie"}),
			},
			timelineCommentsByPRNumber: map[int][]*github.IssueComment{
				2: {
					mockgithubclient.NewTimelineComment("bob", "", "/snooze PR reminder for 7 days", now.Add(-1*time.Hour)),
				},
			},
			expectedPRNumbers: []int{1, 3},
			expectedSummary:   "2 PRs to review 👀",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			testhelpers.SetTestEnvironment(t, tc.config, tc.configOverrides)

			getGitHubClient := mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
				PRs:                        tc.prs,
				PRsByRepo:                  tc.prsByRepo,
				ListPRsResponseStatus:      cmp.Or(tc.fetchPRsStatus, 200),
				ReviewsByPRNumber:          tc.reviewsByPRNumber,
				TimelineCommentsByPRNumber: tc.timelineCommentsByPRNumber,
				PRServiceError:             tc.prServiceError,
				IssueServiceError:          tc.issueServiceError,
			})
			mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{
				SlackChannels:    tc.foundSlackChannels,
				FindChannelError: tc.findChannelError,
				PostMessageError: tc.sendMessageError,
			})
			getSlackClient := mockslackclient.MakeSlackClientGetter(mockSlackAPI)
			err := main.Run(getGitHubClient, getSlackClient, false)

			if tc.expectedErrorMsg == "" && err != nil {
				t.Errorf("Expected no error, got: %v", err)
			}
			if tc.expectedErrorMsg != "" && err == nil {
				t.Errorf("Expected error: %v, got no error", tc.expectedErrorMsg)
			}
			if tc.expectedErrorMsg != "" && err != nil && !strings.Contains(err.Error(), tc.expectedErrorMsg) {
				t.Errorf("Expected error message '%v', got: %v", tc.expectedErrorMsg, err)
			}
			if tc.expectedSummary == "" && mockSlackAPI.SentMessage.Text != "" {
				t.Errorf("Expected no summary message, but got: %v", mockSlackAPI.SentMessage.Text)
			}
			if tc.expectedSummary != "" && mockSlackAPI.SentMessage.Text != tc.expectedSummary {
				t.Errorf(
					"Expected summary to be %v, but got: %v",
					tc.expectedSummary,
					mockSlackAPI.SentMessage.Text,
				)
			}
			if tc.expectedErrorMsg != "" {
				return
			}
			expectedPRs := filterPRsByNumbers(tc.prs, tc.prsByRepo, tc.expectedPRNumbers)
			if len(expectedPRs) != len(tc.expectedPRNumbers) {
				t.Errorf("Test config error: test PRs do not contain all PRs by expectedPRNumbers")
			}
			if len(expectedPRs) > 0 {
				for _, pr := range expectedPRs {
					if !mockSlackAPI.SentMessage.Blocks.SomePRItemContainsText(*pr.Title) {
						t.Errorf("Expected PR title '%s' to be included in the sent message blocks", *pr.Title)
					}
				}
			}
			if len(tc.expectedPRItemTexts) > 0 {
				for _, expectedText := range tc.expectedPRItemTexts {
					if !mockSlackAPI.SentMessage.Blocks.SomePRItemTextIsEqualTo(expectedText) {
						t.Errorf(
							"Expected list item text '%s' to be in the sent message blocks", expectedText,
						)
						prItems := mockSlackAPI.SentMessage.Blocks.GetAllPRItemTexts()
						t.Logf("Found PR items:")
						for _, prItem := range prItems {
							t.Log(prItem)
						}
					}
				}
			}
			if len(expectedPRs) != mockSlackAPI.SentMessage.Blocks.GetPRCount() {
				t.Errorf(
					"Expected %v PRs to be included in the message (was %v)",
					len(expectedPRs), mockSlackAPI.SentMessage.Blocks.GetPRCount(),
				)
			}
			// Check for expected repository headings (used in group-by-repository mode)
			for _, expectedHeading := range tc.expectedHeadings {
				if !mockSlackAPI.SentMessage.Blocks.ContainsHeading(expectedHeading) {
					t.Errorf(
						"Expected repository heading '%s' to be included in the Slack message", expectedHeading,
					)
					prLists := mockSlackAPI.SentMessage.Blocks.GetPRLists()
					t.Logf("Found headings:")
					for _, prList := range prLists {
						t.Logf("  - '%s'", prList.Heading)
					}
				}
			}
		})
	}
}

// State that points at a message Slack never accepted would make the next update run edit
// somebody else's message, or nothing at all.
func TestPostModeSavesNoStateWhenSendFails(t *testing.T) {
	stateFilePath := filepath.Join(t.TempDir(), stateFileName)
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
		config.InputRunMode:     config.RunModePost,
		config.EnvStateFilePath: stateFilePath,
	})

	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs: getTestPRs(GetTestPRsOptions{}).PRs,
		}),
		mockslackclient.MakeSlackClientGetter(
			mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{
				PostMessageError: errors.New("error in sending Slack message"),
			}),
		),
		false,
	)

	if err == nil {
		t.Fatal("Expected Run to fail when sending the message fails")
	}
	if _, statErr := os.Stat(stateFilePath); !os.IsNotExist(statErr) {
		t.Errorf("Expected no state file at %s, got: %v", stateFilePath, statErr)
	}
}

// Update mode tracks every PR the message it edits has listed, so the state it writes back has to be
// the loaded one plus the PRs this edit listed, not only the PRs that survived this run's filters.
func TestUpdateModeSavesTheLoadedState(t *testing.T) {
	stateFilePath := filepath.Join(t.TempDir(), stateFileName)
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
		config.InputRunMode:       config.RunModeUpdate,
		config.EnvStateFilePath:   stateFilePath,
		config.InputGlobalFilters: "{\"ignored-authors\": [\"bob\"]}",
	})
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})

	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRsByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "Surviving PR", AuthorLogin: "alice"}),
				2: getTestPR(GetTestPROptions{Number: 2, Title: "Filtered out PR", AuthorLogin: "bob"}),
			},
			MockPreviousState: &loadedState,
		}),
		mockslackclient.MakeSlackClientGetter(
			mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{}),
		),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	var savedState state.State
	if loadErr := testhelpers.LoadJSONFromFile(stateFilePath, &savedState); loadErr != nil {
		t.Fatalf("Failed to load the saved state file: %v", loadErr)
	}

	savedPRNumbers := utilities.Map(savedState.TrackedPRs, func(ref models.PullRequestRef) int {
		return ref.Number
	})
	if !slices.Equal(savedPRNumbers, []int{1, 2}) {
		t.Errorf("Expected the loaded PRs 1 and 2 in the saved state, got %v", savedPRNumbers)
	}
	if savedState.MessageRef != loadedState.MessageRef {
		t.Errorf(
			"Expected the loaded Slack message ref %+v, got %+v",
			loadedState.MessageRef, savedState.MessageRef,
		)
	}
	if !savedState.MessagePostedAt.Equal(loadedState.MessagePostedAt) {
		t.Errorf(
			"Expected the loaded MessagePostedAt %v, got %v", loadedState.MessagePostedAt, savedState.MessagePostedAt,
		)
	}
	if savedState.SchemaVersion != 1 {
		t.Errorf("Expected schema version 1 in the saved state, got %d", savedState.SchemaVersion)
	}
}

var seededLastWrittenMessage = state.LastWrittenMessage{
	Blocks:      []byte(`[{"type":"divider"}]`),
	SummaryText: "3 open PRs are waiting for attention 👀",
	GeneratedAt: time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC),
}

func loadSavedState(t *testing.T, stateFilePath string) state.State {
	t.Helper()
	var savedState state.State
	if err := testhelpers.LoadJSONFromFile(stateFilePath, &savedState); err != nil {
		t.Fatalf("Failed to load the saved state file: %v", err)
	}
	return savedState
}

func withoutStateSaveIndentation(t *testing.T, jsonBytes []byte) string {
	t.Helper()
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, jsonBytes); err != nil {
		t.Fatalf("Expected valid JSON, got %v: %s", err, jsonBytes)
	}
	return compacted.String()
}

func assertLastWrittenMessageIsTheSeededOne(t *testing.T, saved state.LastWrittenMessage) {
	t.Helper()
	if len(saved.Blocks) == 0 || withoutStateSaveIndentation(t, saved.Blocks) != `[{"type":"divider"}]` {
		t.Errorf("Expected the seeded blocks, got %s", saved.Blocks)
	}
	if saved.SummaryText != "3 open PRs are waiting for attention 👀" {
		t.Errorf("Expected the seeded summary text, got %q", saved.SummaryText)
	}
	if !saved.GeneratedAt.Equal(time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("Expected the seeded generatedAt, got %v", saved.GeneratedAt)
	}
}

// The run stamps generatedAt from the real clock, which the snapshots normalise, so it can only
// be pinned between the run's start and end.
func assertLastWrittenMessageGeneratedDuringTheRun(
	t *testing.T, saved state.LastWrittenMessage, runStart time.Time, runEnd time.Time,
) {
	t.Helper()
	if saved.GeneratedAt.Before(runStart) || saved.GeneratedAt.After(runEnd) {
		t.Errorf("Expected generatedAt between %v and %v, got %v", runStart, runEnd, saved.GeneratedAt)
	}
}

func assertLastWrittenMessageEndsWithTheUpdateTimeFooterOfItsGeneratedAt(t *testing.T, saved state.LastWrittenMessage) {
	t.Helper()
	var blocks []struct {
		Type     string `json:"type"`
		Elements []struct {
			Text string `json:"text"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(saved.Blocks, &blocks); err != nil {
		t.Fatalf("Failed to parse saved blocks: %v", err)
	}
	footer := blocks[len(blocks)-1]
	expectedFooterText := fmt.Sprintf(
		"_Live, updated <!date^%d^{time}|%s UTC>_",
		saved.GeneratedAt.Unix(), saved.GeneratedAt.UTC().Format("15:04"),
	)
	if footer.Type != "context" || len(footer.Elements) != 1 || footer.Elements[0].Text != expectedFooterText {
		t.Errorf("Expected a last block with footer %q, got %+v", expectedFooterText, footer)
	}
}

func TestPostModeSavesTheRunsGeneratedAt(t *testing.T) {
	overrides, _ := getFilePathOverrides(t)
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)

	runStart := time.Now()
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "Mark the previous message stale", AuthorLogin: "alice"}),
				getTestPR(GetTestPROptions{Number: 2, Title: "Store the last written message", AuthorLogin: "bob"}),
			},
		}),
		mockslackclient.MakeSlackClientGetter(
			mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{}),
		),
		false,
	)
	runEnd := time.Now()

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	savedState := loadSavedState(t, overrides[config.EnvStateFilePath].(string))
	assertLastWrittenMessageGeneratedDuringTheRun(t, savedState.LastWrittenMessage, runStart, runEnd)
}

func TestUpdateModeSavesTheEditedMessage(t *testing.T) {
	overrides, _ := getFilePathOverrides(t)
	overrides[config.InputRunMode] = config.RunModeUpdate
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1}})
	loadedState.LastWrittenMessage = seededLastWrittenMessage
	openPR := getTestPR(GetTestPROptions{Number: 1, Title: "Still open since the post", AuthorLogin: "alice"})

	runStart := time.Now()
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs:               []*github.PullRequest{openPR},
			PRsByNumber:       map[int]*github.PullRequest{1: openPR},
			MockPreviousState: &loadedState,
		}),
		mockslackclient.MakeSlackClientGetter(
			mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{}),
		),
		false,
	)
	runEnd := time.Now()

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	savedState := loadSavedState(t, overrides[config.EnvStateFilePath].(string))
	assertLastWrittenMessageGeneratedDuringTheRun(t, savedState.LastWrittenMessage, runStart, runEnd)
	assertLastWrittenMessageEndsWithTheUpdateTimeFooterOfItsGeneratedAt(t, savedState.LastWrittenMessage)
	expectedMessageRef := state.SlackRef{ChannelID: "C12345678", MessageTS: "1623850245.000200"}
	if savedState.MessageRef != expectedMessageRef {
		t.Errorf("Expected the loaded message ref %+v, got %+v", expectedMessageRef, savedState.MessageRef)
	}
	if !slices.Equal(savedState.TrackedPRs, []models.PullRequestRef{stateRef(1)}) {
		t.Errorf("Expected the loaded PR 1, got %+v", savedState.TrackedPRs)
	}
	if !savedState.MessagePostedAt.Equal(loadedState.MessagePostedAt) {
		t.Errorf("Expected the loaded MessagePostedAt %v, got %v", loadedState.MessagePostedAt, savedState.MessagePostedAt)
	}
}

// The edit already succeeded, so the PRs it listed are tracked even though saving its blocks failed.
// The canvas makes the open fetch include drafts, which the message doesn't list.
func TestUpdateModeTracksTheListedPRsWhenSavingTheSentBlocksFails(t *testing.T) {
	stateFilePath := filepath.Join(t.TempDir(), stateFileName)
	existingDirectoryAsTheSentBlocksFilePath := t.TempDir()
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
		config.InputRunMode:               config.RunModeUpdate,
		config.EnvStateFilePath:           stateFilePath,
		config.EnvSentSlackBlocksFilePath: existingDirectoryAsTheSentBlocksFilePath,
		config.InputPRTrackerCanvasLink:   testCanvasLink,
	})
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1}})
	openPRInState := getTestPR(GetTestPROptions{Number: 1, Title: "Still open since the post", AuthorLogin: "alice"})
	openPRNotInState := getTestPR(GetTestPROptions{Number: 2, Title: "Opened after the post", AuthorLogin: "bob"})
	openDraftPR := getTestPR(GetTestPROptions{
		Number: 3, Title: "Draft the message leaves out", AuthorLogin: "carol", Draft: github.Ptr(true),
	})

	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs:               []*github.PullRequest{openPRInState, openPRNotInState, openDraftPR},
			PRsByNumber:       map[int]*github.PullRequest{1: openPRInState},
			MockPreviousState: &loadedState,
		}),
		mockslackclient.MakeSlackClientGetter(
			mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{}),
		),
		false,
	)

	if err == nil {
		t.Fatal("Expected Run to fail when saving the sent blocks fails")
	}
	savedState := loadSavedState(t, stateFilePath)
	if !slices.Equal(savedState.TrackedPRs, []models.PullRequestRef{stateRef(1), stateRef(2)}) {
		t.Errorf("Expected the loaded PR 1 and the listed PR 2, not the draft PR 3, got %+v", savedState.TrackedPRs)
	}
}

const (
	previousHeadingBlock          = `{"type":"header","text":{"type":"plain_text","text":"👀 Waiting for review","emoji":true},"block_id":"heading_waiting_for_review","level":2}`
	previousRowsBlock             = `{"type":"rich_text","block_id":"section_waiting_for_review","elements":[{"type":"rich_text_list","elements":[{"type":"rich_text_section","elements":[{"type":"link","url":"https://github.com/test-org/test-repo/pull/7","text":"Listed yesterday","style":{"bold":true}}]}],"style":"bullet","indent":0,"border":0,"offset":0}]}`
	previousUpdateTimeFooterBlock = `{"type":"context","block_id":"update_time_footer","elements":[{"type":"mrkdwn","text":"_Live, updated \u003c!date^1788253200^{time}|09:00 UTC\u003e_"}]}`
)

func previousStateInThisChannelEditedByAnUpdateRun() state.State {
	previousState := getTestState(GetTestStateOptions{PRNumbers: []int{7}})
	previousState.MessageRef = state.SlackRef{ChannelID: "C12345678", MessageTS: "1788253200.000100"}
	previousState.LastWrittenMessage = state.LastWrittenMessage{
		Blocks:      []byte("[" + previousHeadingBlock + "," + previousRowsBlock + "," + previousUpdateTimeFooterBlock + "]"),
		SummaryText: "3 open PRs are waiting for attention 👀",
		GeneratedAt: time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC),
	}
	return previousState
}

type postOverPreviousStateOptions struct {
	previousState      *state.State
	listArtifactsError error
	updateMessageError error
	postMessageError   error
	nothingToSend      bool
}

type postOverPreviousStateResult struct {
	runErr                  error
	logOutput               *bytes.Buffer
	mockSlackAPI            *mockslackclient.MockSlackAPI
	stateFilePath           string
	sentSlackBlocksFilePath string
}

func runPostModeOverPreviousState(t *testing.T, options postOverPreviousStateOptions) postOverPreviousStateResult {
	t.Helper()
	logOutput := loghelpers.CaptureLog(t)
	overrides, sentSlackBlocksFilePath := getFilePathOverrides(t)
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{
		UpdateMessageError: options.updateMessageError,
		PostMessageError:   options.postMessageError,
	})
	openPRs := []*github.PullRequest{
		getTestPR(GetTestPROptions{Number: 8, Title: "Opened today", AuthorLogin: "alice"}),
	}
	if options.nothingToSend {
		openPRs = nil
	}

	runErr := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs:                openPRs,
			MockPreviousState:  options.previousState,
			ListArtifactsError: options.listArtifactsError,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	return postOverPreviousStateResult{
		runErr:                  runErr,
		logOutput:               logOutput,
		mockSlackAPI:            mockSlackAPI,
		stateFilePath:           overrides[config.EnvStateFilePath].(string),
		sentSlackBlocksFilePath: sentSlackBlocksFilePath,
	}
}

const warningAnnotationPrefix = "::warning title=PR Slack Reminder::"

func assertWarningAnnotations(t *testing.T, logOutput *bytes.Buffer, expectedWarningLines []string) {
	t.Helper()
	warningLines := testhelpers.LogLinesStartingWith(logOutput, "::warning")
	if !slices.Equal(warningLines, expectedWarningLines) {
		t.Errorf("Expected the warning annotations\n%s\ngot\n%s",
			strings.Join(expectedWarningLines, "\n"), strings.Join(warningLines, "\n"))
	}
	for _, warningLine := range expectedWarningLines {
		assertWarnedErrorIsLoggedOnlyInItsWarning(t, logOutput, warningLine)
	}
	if errorLines := testhelpers.LogLinesStartingWith(logOutput, "::error"); len(errorLines) > 0 {
		t.Errorf("Expected no error annotations, got\n%s", strings.Join(errorLines, "\n"))
	}
}

func assertWarnedErrorIsLoggedOnlyInItsWarning(t *testing.T, logOutput *bytes.Buffer, warningLine string) {
	t.Helper()
	message := strings.TrimPrefix(warningLine, warningAnnotationPrefix)
	_, warnedErrorText, _ := strings.Cut(message, ": ")
	if count := strings.Count(logOutput.String(), warnedErrorText); count != 1 {
		t.Errorf("Expected %q once in the log, got it %d times:\n%s", warnedErrorText, count, logOutput)
	}
}

func assertNewPostStateSaved(t *testing.T, stateFilePath string) {
	t.Helper()
	savedState := loadSavedState(t, stateFilePath)
	expectedMessageRef := state.SlackRef{ChannelID: "C12345678", MessageTS: "1234567890.123456"}
	if savedState.MessageRef != expectedMessageRef {
		t.Errorf("Expected the new message ref %+v, got %+v", expectedMessageRef, savedState.MessageRef)
	}
	if savedState.LastWrittenMessage.SummaryText != "1 PR to review 👀" {
		t.Errorf("Expected the new message's summary text, got %q", savedState.LastWrittenMessage.SummaryText)
	}
}

func assertSentBlocksRecordTheNewMessageOnly(t *testing.T, sentSlackBlocksFilePath string) {
	t.Helper()
	sentBlocks, err := os.ReadFile(sentSlackBlocksFilePath)
	if err != nil {
		t.Fatalf("Failed to read sent Slack blocks: %v", err)
	}
	if !strings.Contains(string(sentBlocks), "Opened today") || strings.Contains(string(sentBlocks), "Stale") {
		t.Errorf("Expected the sent-blocks record to hold the new message only, got:\n%s", sentBlocks)
	}
}

func TestPostModeMarksThePreviousMessageStale(t *testing.T) {
	previousState := previousStateInThisChannelEditedByAnUpdateRun()

	result := runPostModeOverPreviousState(t, postOverPreviousStateOptions{previousState: &previousState})

	if result.runErr != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", result.runErr)
	}
	markAsStaleEdit := result.mockSlackAPI.UpdatedMessage
	if markAsStaleEdit.ChannelID != "C12345678" || markAsStaleEdit.Timestamp != "1788253200.000100" {
		t.Errorf(
			"Expected the edit on C12345678 at 1788253200.000100, got %s at %s",
			markAsStaleEdit.ChannelID, markAsStaleEdit.Timestamp,
		)
	}
	if markAsStaleEdit.Text != "3 open PRs are waiting for attention 👀" {
		t.Errorf("Expected the stored summary text, got %q", markAsStaleEdit.Text)
	}
	// The snapshots normalise the staleness warning's time, so only this pins that time to the
	// stored GeneratedAt, not the clock
	storedTimeInStalenessWarning := "!date^1788253200^{date_pretty} at {time}|Sep 1 09:00 UTC"
	if strings.Count(string(markAsStaleEdit.BlocksAsSent), storedTimeInStalenessWarning) != 1 {
		t.Errorf("Expected the staleness warning alone to show %s, got\n%s", storedTimeInStalenessWarning, markAsStaleEdit.BlocksAsSent)
	}
	assertNewPostStateSaved(t, result.stateFilePath)
	assertSentBlocksRecordTheNewMessageOnly(t, result.sentSlackBlocksFilePath)
}

func TestPostModeMarksNothingWithoutASuccessfulSend(t *testing.T) {
	previousState := previousStateInThisChannelEditedByAnUpdateRun()

	t.Run("the send fails", func(t *testing.T) {
		result := runPostModeOverPreviousState(t, postOverPreviousStateOptions{
			previousState:    &previousState,
			postMessageError: errors.New("invalid_auth"),
		})

		if result.runErr == nil || !strings.Contains(result.runErr.Error(), "invalid_auth") {
			t.Fatalf("Expected Run to fail with the send error, got %v", result.runErr)
		}
		if result.mockSlackAPI.UpdatedMessage.ChannelID != "" {
			t.Errorf("Expected no mark-as-stale edit, got %+v", result.mockSlackAPI.UpdatedMessage)
		}
	})

	t.Run("there is nothing to send", func(t *testing.T) {
		result := runPostModeOverPreviousState(t, postOverPreviousStateOptions{
			previousState: &previousState,
			nothingToSend: true,
		})

		if result.runErr != nil {
			t.Fatalf("Expected Run to succeed, got error: %v", result.runErr)
		}
		if result.mockSlackAPI.SentMessage.ChannelID != "" {
			t.Fatalf("Expected nothing sent, got %+v", result.mockSlackAPI.SentMessage)
		}
		if result.mockSlackAPI.UpdatedMessage.ChannelID != "" {
			t.Errorf("Expected no mark-as-stale edit, got %+v", result.mockSlackAPI.UpdatedMessage)
		}
	})
}

func TestPostModeWarnsOnAFailedStateLoadWithoutASuccessfulSend(t *testing.T) {
	testCases := []struct {
		name    string
		options postOverPreviousStateOptions
	}{
		{
			name: "the send fails",
			options: postOverPreviousStateOptions{
				listArtifactsError: errors.New("403 Forbidden"),
				postMessageError:   errors.New("invalid_auth"),
			},
		},
		{
			name: "there is nothing to send",
			options: postOverPreviousStateOptions{
				listArtifactsError: errors.New("403 Forbidden"),
				nothingToSend:      true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := runPostModeOverPreviousState(t, tc.options)

			assertWarningAnnotations(t, result.logOutput, []string{
				warningAnnotationPrefix + "Not marking the previous message stale, its state did not load: failed to list artifacts: 403 Forbidden",
			})
		})
	}
}

func TestPostModeSkipsMarkingThePreviousMessage(t *testing.T) {
	previousStateWithoutLastWrittenMessage := getTestState(GetTestStateOptions{PRNumbers: []int{7}})
	previousState := previousStateInThisChannelEditedByAnUpdateRun()
	previousStateOfASetupInAnotherChannel := previousStateInThisChannelEditedByAnUpdateRun()
	previousStateOfASetupInAnotherChannel.MessageRef.ChannelID = "C0OTHERCHANNEL"

	testCases := []struct {
		name                string
		options             postOverPreviousStateOptions
		expectedWarningLine string
		expectedSkipLine    string
	}{
		{
			name:             "there is no previous state",
			options:          postOverPreviousStateOptions{},
			expectedSkipLine: `Not marking the previous message stale, there is no previous state: no artifacts found with name "pr-slack-reminder-state"`,
		},
		{
			name:                "the previous state does not load",
			options:             postOverPreviousStateOptions{listArtifactsError: errors.New("403 Forbidden")},
			expectedWarningLine: warningAnnotationPrefix + "Not marking the previous message stale, its state did not load: failed to list artifacts: 403 Forbidden",
		},
		{
			name:             "the previous message is in another channel",
			options:          postOverPreviousStateOptions{previousState: &previousStateOfASetupInAnotherChannel},
			expectedSkipLine: "Not marking the previous message stale, it is in channel C0OTHERCHANNEL, not in C12345678 where this run posted",
		},
		{
			name:             "the previous state predates the last written message",
			options:          postOverPreviousStateOptions{previousState: &previousStateWithoutLastWrittenMessage},
			expectedSkipLine: "Not marking the previous message stale, its state records no sent message",
		},
		{
			name: "message_not_found",
			options: postOverPreviousStateOptions{
				previousState:      &previousState,
				updateMessageError: slack.SlackErrorResponse{Err: "message_not_found"},
			},
			expectedWarningLine: warningAnnotationPrefix + "Not marking the previous message stale: failed to update Slack message: message cannot be edited: message_not_found",
		},
		{
			name: "cant_update_message",
			options: postOverPreviousStateOptions{
				previousState:      &previousState,
				updateMessageError: slack.SlackErrorResponse{Err: "cant_update_message"},
			},
			expectedWarningLine: warningAnnotationPrefix + "Not marking the previous message stale: failed to update Slack message: message cannot be edited: cant_update_message",
		},
		{
			name: "edit_window_closed",
			options: postOverPreviousStateOptions{
				previousState:      &previousState,
				updateMessageError: slack.SlackErrorResponse{Err: "edit_window_closed"},
			},
			expectedWarningLine: warningAnnotationPrefix + "Not marking the previous message stale: failed to update Slack message: message cannot be edited: edit_window_closed",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := runPostModeOverPreviousState(t, tc.options)

			if result.runErr != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", result.runErr)
			}
			if markAsStaleEdit := result.mockSlackAPI.UpdatedMessage; markAsStaleEdit.ChannelID != "" {
				t.Errorf("Expected no mark-as-stale edit, got one on %s at %s", markAsStaleEdit.ChannelID, markAsStaleEdit.Timestamp)
			}
			assertNewPostStateSaved(t, result.stateFilePath)
			assertSentBlocksRecordTheNewMessageOnly(t, result.sentSlackBlocksFilePath)
			if tc.expectedWarningLine == "" {
				assertWarningAnnotations(t, result.logOutput, nil)
				skipLines := testhelpers.LogLinesStartingWith(result.logOutput, tc.expectedSkipLine)
				if len(skipLines) != 1 || skipLines[0] != tc.expectedSkipLine {
					t.Errorf("Expected the plain log line %q once, got %q", tc.expectedSkipLine, skipLines)
				}
				return
			}
			assertWarningAnnotations(t, result.logOutput, []string{tc.expectedWarningLine})
		})
	}
}

func TestPostModeFailsTheRunOnAMarkAsStaleEditErrorButSavesTheNewState(t *testing.T) {
	previousState := previousStateInThisChannelEditedByAnUpdateRun()
	previousStateWithUnbuildableBlocks := previousStateInThisChannelEditedByAnUpdateRun()
	previousStateWithUnbuildableBlocks.LastWrittenMessage.Blocks = []byte(
		`[{"text":"no type"},` + previousUpdateTimeFooterBlock + `]`,
	)

	testCases := []struct {
		name                  string
		options               postOverPreviousStateOptions
		expectedErrorFragment string
	}{
		{
			name: "another Slack error",
			options: postOverPreviousStateOptions{
				previousState:      &previousState,
				updateMessageError: slack.SlackErrorResponse{Err: "channel_not_found"},
			},
			expectedErrorFragment: "channel_not_found",
		},
		{
			name:                  "stored blocks that do not rebuild",
			options:               postOverPreviousStateOptions{previousState: &previousStateWithUnbuildableBlocks},
			expectedErrorFragment: "block missing required 'type' field",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := runPostModeOverPreviousState(t, tc.options)

			if result.runErr == nil || !strings.Contains(result.runErr.Error(), tc.expectedErrorFragment) {
				t.Fatalf("Expected Run to fail with %q, got %v", tc.expectedErrorFragment, result.runErr)
			}
			assertNewPostStateSaved(t, result.stateFilePath)
			assertSentBlocksRecordTheNewMessageOnly(t, result.sentSlackBlocksFilePath)
		})
	}
}

func TestUpdateModeStateSavingOnEarlyReturns(t *testing.T) {
	testCases := []struct {
		name                 string
		configOverrides      map[string]any
		prNumbersInState     []int
		prByNumber           map[int]*github.PullRequest
		openPRs              []*github.PullRequest
		mergedPRsSearchError error
		updateMessageError   error
		listArtifactError    error
		expectRunError       bool
		expectStateSaved     bool
	}{
		{
			name:             "message deleted because all PRs are gone",
			configOverrides:  map[string]any{config.InputGlobalFilters: "{\"ignored-authors\": [\"alice\"]}"},
			prNumbersInState: []int{1},
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "Filtered out PR", AuthorLogin: "alice"}),
			},
			expectStateSaved: true,
		},
		{
			name:             "message kept because the merged PR fetch failed",
			configOverrides:  map[string]any{config.InputGlobalFilters: "{\"ignored-authors\": [\"alice\"]}"},
			prNumbersInState: []int{1},
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "Filtered out PR", AuthorLogin: "alice"}),
			},
			mergedPRsSearchError: errors.New("search failed"),
			expectStateSaved:     true,
		},
		{
			name:             "message edit fails",
			prNumbersInState: []int{1},
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "Open PR", AuthorLogin: "alice"}),
			},
			openPRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "Open PR", AuthorLogin: "alice"}),
				getTestPR(GetTestPROptions{Number: 2, Title: "Opened after the post", AuthorLogin: "bob"}),
			},
			updateMessageError: errors.New("cant_update_message"),
			expectRunError:     true,
			expectStateSaved:   true,
		},
		{
			name:             "loaded state has no PRs",
			prNumbersInState: []int{},
			expectStateSaved: true,
		},
		{
			name:              "state load fails",
			prNumbersInState:  []int{1},
			listArtifactError: errors.New("artifact listing error"),
			expectRunError:    true,
			expectStateSaved:  false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			stateFilePath := filepath.Join(t.TempDir(), stateFileName)
			overrides := map[string]any{
				config.InputRunMode:     config.RunModeUpdate,
				config.EnvStateFilePath: stateFilePath,
			}
			maps.Copy(overrides, tc.configOverrides)
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
			loadedState := getTestState(GetTestStateOptions{PRNumbers: tc.prNumbersInState})
			loadedState.LastWrittenMessage = seededLastWrittenMessage
			loadedState.MergedPRCache = []githubclient.PR{cachedMergedPR(50, "Cached nine days ago", 9*24)}

			err := main.Run(
				mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
					PRsByNumber:          tc.prByNumber,
					PRs:                  tc.openPRs,
					MergedPRsSearchError: tc.mergedPRsSearchError,
					MockPreviousState:    &loadedState,
					ListArtifactsError:   tc.listArtifactError,
				}),
				mockslackclient.MakeSlackClientGetter(
					mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{
						UpdateMessageError: tc.updateMessageError,
					}),
				),
				false,
			)

			if !tc.expectRunError && err != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", err)
			}
			if tc.expectRunError && err == nil {
				t.Fatal("Expected Run to fail, got no error")
			}
			_, statErr := os.Stat(stateFilePath)
			if !tc.expectStateSaved {
				if !os.IsNotExist(statErr) {
					t.Errorf("Expected no state file at %s, got: %v", stateFilePath, statErr)
				}
				return
			}
			if statErr != nil {
				t.Fatalf("Expected the state file to be saved: %v", statErr)
			}
			savedState := loadSavedState(t, stateFilePath)
			assertLastWrittenMessageIsTheSeededOne(t, savedState.LastWrittenMessage)
			if !slices.Equal(savedState.TrackedPRs, loadedState.TrackedPRs) {
				t.Errorf("Expected the loaded tracked PRs %+v, got %+v", loadedState.TrackedPRs, savedState.TrackedPRs)
			}
			if !slices.Equal(mergedPRCacheRefs(savedState), []models.PullRequestRef{stateRef(50)}) {
				t.Errorf("Expected the loaded merged PR cache, got %v", mergedPRCacheRefs(savedState))
			}
		})
	}
}

// The PRs the open-PR fetch returns in update mode: the named state PRs, rendered from the same
// fixtures the tracked-PR fetch renders, plus the PRs opened since the message was posted.
func openPRsOfFetch(
	prByNumber map[int]*github.PullRequest,
	openPRNumbers []int,
	openPRsNotInState []*github.PullRequest,
) []*github.PullRequest {
	openPRs := make([]*github.PullRequest, 0, len(openPRNumbers)+len(openPRsNotInState))
	for _, number := range openPRNumbers {
		openPRs = append(openPRs, prByNumber[number])
	}
	return append(openPRs, openPRsNotInState...)
}

func TestScenariosUpdateMode(t *testing.T) {
	testCases := []struct {
		name            string
		config          testhelpers.TestConfig
		configOverrides *map[string]any
		mockState       *state.State
		prByNumber      map[int]*github.PullRequest
		// The open-PR fetch is live, so it returns the state PRs that are still open, by number,
		// and any PR opened since the message was posted.
		openPRNumbers         []int
		openPRsNotInState     []*github.PullRequest
		mergedPRsFromSearch   []*github.PullRequest
		mergedPRsSearchError  error
		reviewsByPRNumber     map[int][]*github.PullRequestReview
		listArtifactsError    error
		downloadArtifactError error
		updateMessageError    error
		deleteMessageError    error
		expectedErrorMsg      string
		expectedPRItemTexts   []string
		expectMessageDeleted  bool
		expectedWarningLines  []string
	}{
		{
			name:   "unset required inputs",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputSlackBotToken: nil,
			},
			expectedErrorMsg: "configuration error: required input slack-bot-token is not set",
		},
		{
			// A message posted with no PRs still has the live ones to show.
			name:   "update mode with an empty state lists the PRs open now",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{}})),
			openPRsNotInState: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "Opened since the post", AuthorLogin: "alice"}),
			},
			expectedPRItemTexts: []string{"Opened since the post 5 hours ago by Alice"},
		},
		{
			name:   "update mode with all PRs filtered out deletes message",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode:       config.RunModeUpdate,
				config.InputGlobalFilters: "{\"ignored-authors\": [\"alice\", \"bob\"]}",
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "First PR", AuthorLogin: "alice"}),
				2: getTestPR(GetTestPROptions{Number: 2, Title: "Second PR", AuthorLogin: "bob"}),
			},
			openPRNumbers:        []int{1, 2},
			expectMessageDeleted: true,
		},
		{
			name:   "update mode with all PRs filtered out and no-prs-message updates message",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode:       config.RunModeUpdate,
				config.InputGlobalFilters: "{\"ignored-authors\": [\"alice\", \"bob\"]}",
				config.InputNoPRsMessage:  "All PRs have been resolved! 🎉",
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "First PR", AuthorLogin: "alice"}),
				2: getTestPR(GetTestPROptions{Number: 2, Title: "Second PR", AuthorLogin: "bob"}),
			},
		},
		{
			name:   "update mode with all PRs as drafts deletes message",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "Draft PR 1", AuthorLogin: "alice", Draft: github.Ptr(true)}),
				2: getTestPR(GetTestPROptions{Number: 2, Title: "Draft PR 2", AuthorLogin: "bob", Draft: github.Ptr(true)}),
			},
			openPRNumbers:        []int{1, 2},
			expectMessageDeleted: true,
		},
		{
			name:   "update mode handles delete failure gracefully",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode:       config.RunModeUpdate,
				config.InputGlobalFilters: "{\"ignored-authors\": [\"alice\"]}",
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "First PR", AuthorLogin: "alice"}),
			},
			deleteMessageError:   errors.New("slack delete failed"),
			expectMessageDeleted: true,
			expectedWarningLines: []string{
				warningAnnotationPrefix + "Keeping the Slack message with nothing left to show, its delete failed: failed to delete Slack message: slack delete failed",
			},
		},
		{
			name:   "update mode with message_not_found error exits gracefully",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode:       config.RunModeUpdate,
				config.InputGlobalFilters: "{\"ignored-authors\": [\"alice\"]}",
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "First PR", AuthorLogin: "alice"}),
			},
			deleteMessageError:   errors.New("message_not_found"),
			expectMessageDeleted: true,
		},
		{
			name:   "update mode with two PRs with reviewers",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "First PR", AuthorLogin: "alice"}),
				2: getTestPR(GetTestPROptions{Number: 2, Title: "Second PR", AuthorLogin: "bob"}),
			},
			openPRNumbers: []int{1, 2},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				1: {
					mockgithubclient.NewReview("reviewer1", "Reviewer One", "APPROVED"),
					mockgithubclient.NewReview("reviewer2", "Reviewer Two", "APPROVED"),
				},
				2: {
					mockgithubclient.NewReview("reviewer3", "Reviewer Three", "COMMENTED"),
				},
			},
			expectedPRItemTexts: []string{
				"First PR 5 hours ago by Alice (✅ Reviewer One, Reviewer Two)",
				"Second PR 5 hours ago by Bob (💬 Reviewer Three)",
			},
		},
		{
			name:   "update mode renders the login of an author without a display name",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1}})),
			prByNumber: map[int]*github.PullRequest{
				1: withoutAuthorName(
					getTestPR(GetTestPROptions{Number: 1, Title: "First PR", AuthorLogin: "nameless-author"}),
				),
			},
			openPRNumbers:       []int{1},
			expectedPRItemTexts: []string{"First PR 5 hours ago by nameless-author"},
		},
		{
			name:   "update mode fails when artifact listing fails",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState:          testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1}})),
			listArtifactsError: errors.New("artifact listing error"),
			expectedErrorMsg:   "artifact listing error",
		},
		{
			name:   "update mode fails when artifact download fails",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState:             testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1}})),
			downloadArtifactError: errors.New("artifact download URL error"),
			expectedErrorMsg:      "get artifact download URL: artifact download URL error",
		},
		{
			name:   "update mode fails when state artifact is not found",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState:        nil,
			expectedErrorMsg: "no artifacts found with name",
		},
		{
			name:   "update mode fails when updating Slack message fails",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "First PR", AuthorLogin: "alice"}),
				2: getTestPR(GetTestPROptions{Number: 2, Title: "Second PR", AuthorLogin: "bob"}),
			},
			openPRNumbers:      []int{1, 2},
			updateMessageError: errors.New("slack update failed"),
			expectedErrorMsg:   "failed to update Slack message: slack update failed",
		},
		{
			// The message the reminder exists to show is the one it would otherwise delete here:
			// every PR it was posted with has landed, and no no-prs-message is configured.
			name:   "update mode keeps a message whose only rows are merged PRs",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{
					Number: 1, Title: "First PR", AuthorLogin: "alice",
					State: "closed", Merged: true, MergedHoursAgo: 3,
				}),
				2: getTestPR(GetTestPROptions{
					Number: 2, Title: "Second PR", AuthorLogin: "bob",
					State: "closed", Merged: true, MergedHoursAgo: 1,
				}),
			},
			expectedPRItemTexts: []string{
				"Second PR merged 1 hour ago by Bob",
				"First PR merged 3 hours ago by Alice",
			},
		},
		{
			name:   "update mode lists merged PRs in their own section and drops closed ones",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1, 2, 3, 4}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{
					Number:      1,
					Title:       "Open PR with approvals",
					AuthorLogin: "alice",
					State:       "open",
				}),
				2: getTestPR(GetTestPROptions{
					Number:         2,
					Title:          "Merged PR with reviewer",
					AuthorLogin:    "bob",
					State:          "closed",
					Merged:         true,
					MergedHoursAgo: 6,
				}),
				3: getTestPR(GetTestPROptions{
					Number:      3,
					Title:       "Closed PR without merge",
					AuthorLogin: "charlie",
					State:       "closed",
					Merged:      false,
				}),
				4: getTestPR(GetTestPROptions{
					Number:         4,
					Title:          "Merged PR without reviewers",
					AuthorLogin:    "dave",
					State:          "closed",
					Merged:         true,
					MergedHoursAgo: 2,
				}),
			},
			openPRNumbers: []int{1},
			reviewsByPRNumber: map[int][]*github.PullRequestReview{
				1: {
					mockgithubclient.NewReview("reviewer1", "Reviewer One", "APPROVED"),
				},
				2: {
					mockgithubclient.NewReview("reviewer2", "Reviewer Two", "APPROVED"),
				},
			},
			// The closed-but-not-merged PR reaches no section.
			expectedPRItemTexts: []string{
				"Open PR with approvals 5 hours ago by Alice (✅ Reviewer One)",
				"Merged PR without reviewers merged 2 hours ago by Dave",
				"Merged PR with reviewer merged 6 hours ago by Bob (✅ Reviewer Two)",
			},
		},
		{
			name:   "update mode lists the PRs open right now, not the ones in state",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{Number: 1, Title: "Still open PR", AuthorLogin: "alice"}),
				2: getTestPR(GetTestPROptions{
					Number: 2, Title: "Closed since the post", AuthorLogin: "bob", State: "closed",
				}),
			},
			openPRNumbers: []int{1},
			openPRsNotInState: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 3, Title: "Opened since the post", AuthorLogin: "carol"}),
			},
			expectedPRItemTexts: []string{
				"Still open PR 5 hours ago by Alice",
				"Opened since the post 5 hours ago by Carol",
			},
		},
		{
			// 7 days is githubclient.RecentlyMergedWindow, so the merged fetch drops this PR even
			// though the search returns it. Only the state artifact can still name it.
			name:   "update mode keeps a state PR merged before the recently merged window",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{
					Number: 1, Title: "Merged last week", AuthorLogin: "alice",
					State: "closed", Merged: true, MergedHoursAgo: 7*24 + 1,
				}),
			},
			mergedPRsFromSearch: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 1, Title: "Merged last week", AuthorLogin: "alice",
					State: "closed", Merged: true, MergedHoursAgo: 7*24 + 1,
				}),
			},
			expectedPRItemTexts: []string{"Merged last week merged 7 days ago by Alice"},
		},
		{
			// A post made with no open PRs and a no-prs-message saves a state with no PRs, so an
			// update run can find one. With the input gone by then, nothing is left to show.
			name:   "update mode with an empty state and nothing open deletes the message",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState:            testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{}})),
			expectMessageDeleted: true,
		},
		{
			// A failed merged search leaves the run unable to tell an empty day from an outage,
			// and only one of the two should remove a message this run cannot rebuild.
			name:   "update mode keeps the message when the merged PR search failed",
			config: testhelpers.GetDefaultConfigMinimal(),
			configOverrides: &map[string]any{
				config.InputRunMode: config.RunModeUpdate,
			},
			mockState: testhelpers.AsPointer(getTestState(GetTestStateOptions{PRNumbers: []int{1}})),
			prByNumber: map[int]*github.PullRequest{
				1: getTestPR(GetTestPROptions{
					Number: 1, Title: "Closed without merging", AuthorLogin: "alice", State: "closed",
				}),
			},
			mergedPRsSearchError: errors.New("merged PR search failed"),
			expectedWarningLines: []string{
				warningAnnotationPrefix + `Failed to fetch recently merged PRs: error fetching merged pull requests: GraphQL request failed with status 403: unexpected response: {"message":"merged PR search failed"}`,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			logOutput := loghelpers.CaptureLog(t)
			testhelpers.SetTestEnvironment(t, tc.config, tc.configOverrides)

			getGitHubClient := mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
				PRsByNumber:           tc.prByNumber,
				PRs:                   openPRsOfFetch(tc.prByNumber, tc.openPRNumbers, tc.openPRsNotInState),
				MergedPRs:             tc.mergedPRsFromSearch,
				MergedPRsSearchError:  tc.mergedPRsSearchError,
				ReviewsByPRNumber:     tc.reviewsByPRNumber,
				MockPreviousState:     tc.mockState,
				ListArtifactsError:    tc.listArtifactsError,
				DownloadArtifactError: tc.downloadArtifactError,
			})
			mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{
				UpdateMessageError: tc.updateMessageError,
				DeleteMessageError: tc.deleteMessageError,
			})
			getSlackClient := mockslackclient.MakeSlackClientGetter(mockSlackAPI)

			err := main.Run(getGitHubClient, getSlackClient, false)

			assertWarningAnnotations(t, logOutput, tc.expectedWarningLines)
			if tc.expectedErrorMsg == "" && err != nil {
				t.Errorf("Expected no error, got: %v", err)
			}
			if tc.expectedErrorMsg != "" && err == nil {
				t.Errorf("Expected error: %v, got no error", tc.expectedErrorMsg)
			}
			if tc.expectedErrorMsg != "" && err != nil && !strings.Contains(err.Error(), tc.expectedErrorMsg) {
				t.Errorf("Expected error message '%v', got: %v", tc.expectedErrorMsg, err)
				t.Logf("Got error: %v", err)
			}
			if tc.expectedErrorMsg != "" {
				return
			}

			if tc.expectMessageDeleted {
				if mockSlackAPI.DeletedMessage.ChannelID == "" {
					t.Error("Expected message to be deleted, but DeleteMessage was not called")
				}
				expectedChannelID := "C12345678"
				expectedTimestamp := "1623850245.000200"
				if mockSlackAPI.DeletedMessage.ChannelID != expectedChannelID {
					t.Errorf("Expected deleted message channel ID to be %s, got %s",
						expectedChannelID, mockSlackAPI.DeletedMessage.ChannelID)
				}
				if mockSlackAPI.DeletedMessage.Timestamp != expectedTimestamp {
					t.Errorf("Expected deleted message timestamp to be %s, got %s",
						expectedTimestamp, mockSlackAPI.DeletedMessage.Timestamp)
				}
				if mockSlackAPI.UpdatedMessage.Blocks.GetPRCount() != 0 {
					t.Errorf("Expected no PRs in updated message when deleting, got %d",
						mockSlackAPI.UpdatedMessage.Blocks.GetPRCount())
				}
				return
			}

			if mockSlackAPI.DeletedMessage.ChannelID != "" {
				t.Error("Expected the message to be kept, but DeleteMessage was called")
			}
			if len(tc.expectedPRItemTexts) != mockSlackAPI.UpdatedMessage.Blocks.GetPRCount() {
				t.Errorf(
					"Expected %v PRs to be included in the message (was %v)",
					len(tc.expectedPRItemTexts), mockSlackAPI.UpdatedMessage.Blocks.GetPRCount(),
				)
			}
			if len(tc.expectedPRItemTexts) > 0 {
				missingPRItems := false
				for _, expectedText := range tc.expectedPRItemTexts {
					if !mockSlackAPI.UpdatedMessage.Blocks.SomePRItemTextIsEqualTo(expectedText) {
						t.Errorf(
							"Expected list item text '%s' to be in the updated message blocks", expectedText,
						)
						missingPRItems = true
					}
				}
				if missingPRItems {
					prItems := mockSlackAPI.UpdatedMessage.Blocks.GetAllPRItemTexts()
					t.Logf("Found PR items:")
					for _, prItem := range prItems {
						t.Log(prItem)
					}
				}
			}
		})
	}
}

// Both fetches are made before the run-mode switch, so an update run makes them with the canvas
// off too, and its message is built from them.
func TestUpdateModeFetchesOpenAndMergedPRsWithTheCanvasDisabled(t *testing.T) {
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
		config.InputRunMode: config.RunModeUpdate,
	})
	trackedPR := getTestPR(GetTestPROptions{Number: 1, Title: "Tracked PR", AuthorLogin: "alice"})
	openPRNotInState := getTestPR(GetTestPROptions{Number: 2, Title: "Open PR not in state", AuthorLogin: "bob"})
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1}})
	recording := mockgithubclient.FetchRecording{}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRsByNumber: map[int]*github.PullRequest{1: trackedPR},
			PRs:         []*github.PullRequest{trackedPR, openPRNotInState},
			MergedPRs: []*github.PullRequest{getTestPR(GetTestPROptions{
				Number: 3, Title: "Merged PR", AuthorLogin: "carol", MergedHoursAgo: 2,
			})},
			MockPreviousState: &loadedState,
			Recording:         &recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	if recording.OpenPRFetches != 1 {
		t.Errorf("Expected 1 open PR fetch, got %d", recording.OpenPRFetches)
	}
	if recording.MergedPRFetches != 1 {
		t.Errorf("Expected 1 merged PR fetch, got %d", recording.MergedPRFetches)
	}
	updatedMessage := mockSlackAPI.UpdatedMessage.Blocks
	if !updatedMessage.SomePRItemContainsText("Tracked PR") {
		t.Error("Expected the state-tracked PR in the updated message")
	}
	if !updatedMessage.SomePRItemContainsText("Open PR not in state") {
		t.Error("Expected a PR opened since the post in the updated message")
	}
	if !updatedMessage.SomePRItemContainsText("Merged PR") {
		t.Error("Expected the searched merged PR in the updated message")
	}
}

func stateRef(number int) models.PullRequestRef {
	return models.PullRequestRef{
		Repository: models.Repository{Owner: "test-org", Name: "test-repo"},
		Number:     number,
	}
}

func setUpdateModeEnvironment(t *testing.T) {
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
		config.InputRunMode: config.RunModeUpdate,
	})
}

func TestUpdateModeSkipsTheTrackedPRFetchWhenTheStatePRsAreStillOpen(t *testing.T) {
	setUpdateModeEnvironment(t)
	openPR1 := getTestPR(GetTestPROptions{Number: 1, Title: "Still open PR", AuthorLogin: "alice"})
	openPR2 := getTestPR(GetTestPROptions{Number: 2, Title: "Also still open PR", AuthorLogin: "bob"})
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})
	recording := mockgithubclient.FetchRecording{}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs:               []*github.PullRequest{openPR1, openPR2},
			MockPreviousState: &loadedState,
			Recording:         &recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	if len(recording.GetPRsRequests) != 0 {
		t.Errorf("Expected no GetPRs request, got %v", recording.GetPRsRequests)
	}
	if !mockSlackAPI.UpdatedMessage.Blocks.SomePRItemContainsText("Still open PR") {
		t.Error("Expected the state PR in the updated message, rendered from the open PR fetch")
	}
}

func TestUpdateModeSkipsTheTrackedPRFetchWhenAStatePRMergedInsideTheWindow(t *testing.T) {
	setUpdateModeEnvironment(t)
	mergedStatePR := getTestPR(GetTestPROptions{
		Number: 1, Title: "Merged state PR", AuthorLogin: "alice",
		State: "closed", Merged: true, MergedHoursAgo: 2,
	})
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1}})
	recording := mockgithubclient.FetchRecording{}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs:               []*github.PullRequest{getTestPR(GetTestPROptions{Number: 9, Title: "Open PR"})},
			MergedPRs:         []*github.PullRequest{mergedStatePR},
			MockPreviousState: &loadedState,
			Recording:         &recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	if len(recording.GetPRsRequests) != 0 {
		t.Errorf("Expected no GetPRs request, got %v", recording.GetPRsRequests)
	}
	if !mockSlackAPI.UpdatedMessage.Blocks.SomePRItemContainsText("Merged state PR") {
		t.Error("Expected the merged state PR in the updated message, taken from the merged PR fetch")
	}
}

// A state PR merged before the merged fetch's window reaches neither fetch, so the run asks for
// that one ref alone, and the answer carries its reviewers.
func TestUpdateModeFetchesOnlyTheStatePRsNeitherFetchResolved(t *testing.T) {
	setUpdateModeEnvironment(t)
	openStatePR := getTestPR(GetTestPROptions{Number: 1, Title: "Still open PR", AuthorLogin: "alice"})
	longAgoMergedStatePR := getTestPR(GetTestPROptions{
		Number: 2, Title: "Merged nine days ago", AuthorLogin: "bob",
		State: "closed", Merged: true, MergedHoursAgo: 9 * 24,
	})
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})
	recording := mockgithubclient.FetchRecording{}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs:         []*github.PullRequest{openStatePR},
			MergedPRs:   []*github.PullRequest{longAgoMergedStatePR},
			PRsByNumber: map[int]*github.PullRequest{2: longAgoMergedStatePR},
			ReviewsByPRNumber: map[int][]*github.PullRequestReview{
				2: {mockgithubclient.NewReview("dana", "Dana", "APPROVED")},
			},
			MockPreviousState: &loadedState,
			Recording:         &recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	expectedRequests := [][]models.PullRequestRef{{stateRef(2)}}
	if !slices.EqualFunc(recording.GetPRsRequests, expectedRequests, slices.Equal) {
		t.Errorf("Expected GetPRs requests %v, got %v", expectedRequests, recording.GetPRsRequests)
	}
	if !mockSlackAPI.UpdatedMessage.Blocks.SomePRItemContainsText("Merged nine days ago") {
		t.Error("Expected the long ago merged state PR in the updated message")
	}
	if !mockSlackAPI.UpdatedMessage.Blocks.SomePRItemContainsText("✅ Dana") {
		t.Errorf(
			"Expected the fetched merged PR to name its approver, got items %v",
			mockSlackAPI.UpdatedMessage.Blocks.GetAllPRItemTexts(),
		)
	}
}

// The cap of 3 applies to the untracked merges alone, so a state PR the merged fetch resolved
// has to arrive as tracked: counted as untracked it would fall behind the three newest merges.
func TestUpdateModeKeepsAStatePRTheMergedFetchResolvedPastTheUntrackedCap(t *testing.T) {
	setUpdateModeEnvironment(t)
	mergedStatePR := getTestPR(GetTestPROptions{
		Number: 1, Title: "Merged state PR", AuthorLogin: "alice",
		State: "closed", Merged: true, MergedHoursAgo: 30,
	})
	newerMerges := []*github.PullRequest{}
	for hoursAgo := 1; hoursAgo <= 4; hoursAgo++ {
		newerMerges = append(newerMerges, getTestPR(GetTestPROptions{
			Number: 10 + hoursAgo, Title: fmt.Sprintf("Merged %dh ago", hoursAgo),
			AuthorLogin: "bob", State: "closed", Merged: true, MergedHoursAgo: float32(hoursAgo),
		}))
	}
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1}, PostedHoursAgo: 0.5})
	recording := mockgithubclient.FetchRecording{}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			MergedPRs:         append([]*github.PullRequest{mergedStatePR}, newerMerges...),
			MockPreviousState: &loadedState,
			Recording:         &recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	if len(recording.GetPRsRequests) != 0 {
		t.Errorf("Expected no GetPRs request, got %v", recording.GetPRsRequests)
	}
	updatedMessage := mockSlackAPI.UpdatedMessage.Blocks
	if !updatedMessage.SomePRItemContainsText("Merged state PR") {
		t.Errorf(
			"Expected the tracked merge to survive the untracked cap, got items %v",
			updatedMessage.GetAllPRItemTexts(),
		)
	}
	if updatedMessage.SomePRItemContainsText("Merged 4h ago") {
		t.Error("Expected the 4th newest untracked merge to be dropped by the cap")
	}
	if updatedMessage.GetPRCount() != 4 {
		t.Errorf("Expected 4 merged PRs in the message, got %d", updatedMessage.GetPRCount())
	}
}

// One more merge since the post than the untracked cap, so a capped run drops the oldest.
func TestUpdateModeShowsEveryPRMergedSinceThePost(t *testing.T) {
	setUpdateModeEnvironment(t)
	mergesSincePost := []*github.PullRequest{}
	for hoursAgo := 1; hoursAgo <= 4; hoursAgo++ {
		mergesSincePost = append(mergesSincePost, getTestPR(GetTestPROptions{
			Number: 10 + hoursAgo, Title: fmt.Sprintf("Merged %dh ago", hoursAgo),
			AuthorLogin: "bob", State: "closed", Merged: true, MergedHoursAgo: float32(hoursAgo),
		}))
	}
	loadedState := getTestState(GetTestStateOptions{PostedHoursAgo: 5})

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			MergedPRs:         mergesSincePost,
			MockPreviousState: &loadedState,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	updatedMessage := mockSlackAPI.UpdatedMessage.Blocks
	if !updatedMessage.SomePRItemContainsText("Merged 4h ago") {
		t.Errorf(
			"Expected the oldest merge since the post to be kept, got items %v",
			updatedMessage.GetAllPRItemTexts(),
		)
	}
	if updatedMessage.GetPRCount() != 4 {
		t.Errorf("Expected 4 merged PRs in the message, got %d", updatedMessage.GetPRCount())
	}
}

const trackedPRFetchFailedWarningLine = warningAnnotationPrefix +
	"Failed to fetch the tracked PRs the run's own fetches left unresolved: error fetching pull request test-org/test-repo/2: pull request error on alias p0: tracked PR fetch failed"

func TestUpdateModeEditsTheMessageWhenTheTrackedPRFetchFails(t *testing.T) {
	logOutput := loghelpers.CaptureLog(t)
	setUpdateModeEnvironment(t)
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{2}})

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "Open PR not in state", AuthorLogin: "alice"}),
			},
			ErrByPRNumber:     map[int]error{2: errors.New("tracked PR fetch failed")},
			MockPreviousState: &loadedState,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed despite the tracked PR fetch failure, got error: %v", err)
	}
	if mockSlackAPI.DeletedMessage.ChannelID != "" {
		t.Error("Expected the message to be kept, but DeleteMessage was called")
	}
	if !mockSlackAPI.UpdatedMessage.Blocks.SomePRItemContainsText("Open PR not in state") {
		t.Error("Expected the message to be edited with the open PRs the run did fetch")
	}
	assertWarningAnnotations(t, logOutput, []string{trackedPRFetchFailedWarningLine})
}

// Without the residue, an empty message is a fetch outage as much as an empty day.
func TestUpdateModeKeepsTheMessageWhenTheTrackedPRFetchFailsAndNothingElseIsLeft(t *testing.T) {
	logOutput := loghelpers.CaptureLog(t)
	setUpdateModeEnvironment(t)
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{2}})

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			ErrByPRNumber:     map[int]error{2: errors.New("tracked PR fetch failed")},
			MockPreviousState: &loadedState,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed despite the tracked PR fetch failure, got error: %v", err)
	}
	if mockSlackAPI.DeletedMessage.ChannelID != "" {
		t.Error("Expected the message to be kept, but DeleteMessage was called")
	}
	assertWarningAnnotations(t, logOutput, []string{trackedPRFetchFailedWarningLine})
}

func TestPostModeWarnsWhenTheRecentlyMergedPRFetchFails(t *testing.T) {
	testCases := []struct {
		name           string
		canvasLink     string
		expectRunError bool
	}{
		{name: "the canvas is off"},
		{
			name:           "the canvas is on, so the run fails too",
			canvasLink:     testCanvasLink,
			expectRunError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			logOutput := loghelpers.CaptureLog(t)
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
				config.InputPRTrackerCanvasLink: tc.canvasLink,
			})

			err := main.Run(
				mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
					PRs: []*github.PullRequest{
						getTestPR(GetTestPROptions{Number: 1, Title: "Open PR", AuthorLogin: "alice"}),
					},
					MergedPRsSearchError: errors.New("search failed"),
				}),
				mockslackclient.MakeSlackClientGetter(mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})),
				false,
			)

			if (err != nil) != tc.expectRunError {
				t.Fatalf("Expected a run error: %v, got %v", tc.expectRunError, err)
			}
			assertWarningAnnotations(t, logOutput, []string{
				warningAnnotationPrefix + `Failed to fetch recently merged PRs: error fetching merged pull requests: GraphQL request failed with status 403: unexpected response: {"message":"search failed"}`,
			})
		})
	}
}

func cachedMergedPR(number int, title string, mergedHoursAgo float32) githubclient.PR {
	mergedAt := now.Add(-time.Duration(mergedHoursAgo * float32(time.Hour)))
	return githubclient.PR{
		PullRequest: &githubclient.PullRequest{
			Number:    number,
			Title:     title,
			CreatedAt: mergedAt.Add(-24 * time.Hour),
			State:     "closed",
			Merged:    true,
			MergedAt:  &mergedAt,
			Author:    githubclient.Collaborator{Login: "carol", Name: "Carol"},
		},
		Repository:              models.Repository{Owner: "test-org", Name: "test-repo"},
		ApprovedByUsers:         []githubclient.Collaborator{{Login: "dana", Name: "Dana"}},
		HasCompleteReviewerInfo: true,
	}
}

func mergedPRCacheRefs(savedState state.State) []models.PullRequestRef {
	return utilities.Map(savedState.MergedPRCache, githubclient.PR.GetPullRequestRef)
}

// PR 1 is merged inside the window and tracked, PR 2 merged before it and tracked. PR 3 and 4 are
// merged since the last run, one before and one after PR 1, so cached and uncached interleave.
// PR 5 is a cache entry this run no longer uses.
func TestUpdateModeTakesCachedMergedPRsInsteadOfFetchingThem(t *testing.T) {
	overrides, _ := getFilePathOverrides(t)
	overrides[config.InputRunMode] = config.RunModeUpdate
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})
	loadedState.MergedPRCache = []githubclient.PR{
		cachedMergedPR(5, "Cache entry no longer used", 3),
		cachedMergedPR(2, "Cached PR 2, merged nine days ago", 9*24),
		cachedMergedPR(1, "Cached PR 1", 2),
	}
	recording := mockgithubclient.FetchRecording{}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			MergedPRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{
					Number: 1, Title: "Searched PR 1", AuthorLogin: "carol",
					State: "closed", Merged: true, MergedHoursAgo: 2,
				}),
				getTestPR(GetTestPROptions{
					Number: 3, Title: "Merged since the last run", AuthorLogin: "bob",
					State: "closed", Merged: true, MergedHoursAgo: 1,
				}),
				getTestPR(GetTestPROptions{
					Number: 4, Title: "Also merged since the last run", AuthorLogin: "bob",
					State: "closed", Merged: true, MergedHoursAgo: 3,
				}),
			},
			PRsByNumber: map[int]*github.PullRequest{
				2: getTestPR(GetTestPROptions{
					Number: 2, Title: "Fetched PR 2", AuthorLogin: "carol",
					State: "closed", Merged: true, MergedHoursAgo: 9 * 24,
				}),
			},
			MockPreviousState: &loadedState,
			Recording:         &recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	expectedEnrichmentRequests := [][]models.PullRequestRef{{stateRef(3), stateRef(4)}}
	if !slices.EqualFunc(recording.EnrichmentRequests, expectedEnrichmentRequests, slices.Equal) {
		t.Errorf("Expected enrichment requests %v, got %v", expectedEnrichmentRequests, recording.EnrichmentRequests)
	}
	if len(recording.GetPRsRequests) != 0 {
		t.Errorf("Expected no GetPRs request, got %v", recording.GetPRsRequests)
	}
	updatedMessage := mockSlackAPI.UpdatedMessage.Blocks
	for _, expectedTitle := range []string{"Cached PR 1", "Cached PR 2, merged nine days ago", "Merged since the last run"} {
		if !updatedMessage.SomePRItemContainsText(expectedTitle) {
			t.Errorf("Expected %q in the updated message, got items %v", expectedTitle, updatedMessage.GetAllPRItemTexts())
		}
	}
	savedState := loadSavedState(t, overrides[config.EnvStateFilePath].(string))
	expectedCacheRefs := []models.PullRequestRef{stateRef(3), stateRef(1), stateRef(4), stateRef(2)}
	if !slices.Equal(mergedPRCacheRefs(savedState), expectedCacheRefs) {
		t.Errorf("Expected the cache to hold %v, got %v", expectedCacheRefs, mergedPRCacheRefs(savedState))
	}
	if savedState.MergedPRCache[1].GetTitle() != "Cached PR 1" {
		t.Errorf("Expected PR 1 saved as it was cached, got %+v", savedState.MergedPRCache[1])
	}
}

// The merged search finds PR 1 without assignees, so only the cache can name Alice.
func TestUpdateModeShowsACachedMergedPRUnderItsCachedAssigneesWithTheInputOn(t *testing.T) {
	tests := []struct {
		name              string
		input             *string
		expectedRowByLine string
	}{
		{name: "input on", input: new("true"), expectedRowByLine: "by Alice Adams"},
		{name: "unset input", input: nil, expectedRowByLine: "by Carol"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			overrides, _ := getFilePathOverrides(t)
			overrides[config.InputRunMode] = config.RunModeUpdate
			if tt.input != nil {
				overrides[config.InputShowAssigneesAsAuthors] = *tt.input
			}
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
			loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1}})
			cachedPR := cachedMergedPR(1, "Cached PR 1", 2)
			cachedPR.Assignees = []githubclient.Collaborator{{Login: "alice", Name: "Alice Adams"}}
			loadedState.MergedPRCache = []githubclient.PR{cachedPR}

			mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
			err := main.Run(
				mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
					MergedPRs: []*github.PullRequest{getTestPR(GetTestPROptions{
						Number: 1, Title: "Searched PR 1", AuthorLogin: "carol",
						State: "closed", Merged: true, MergedHoursAgo: 2,
					})},
					MockPreviousState: &loadedState,
				}),
				mockslackclient.MakeSlackClientGetter(mockSlackAPI),
				false,
			)

			if err != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", err)
			}
			updatedMessage := mockSlackAPI.UpdatedMessage.Blocks
			if !updatedMessage.SomePRItemContainsText("Cached PR 1") ||
				!updatedMessage.SomePRItemContainsText(tt.expectedRowByLine) {
				t.Errorf("Expected the cached PR 1 %s, got items %v", tt.expectedRowByLine, updatedMessage.GetAllPRItemTexts())
			}
		})
	}
}

// Tracked PR 7 merged before the window, so only GetPRs fetches it.
func TestUpdateModeShowsATrackedPRFetchedByRefUnderItsAssigneesWithTheInputOn(t *testing.T) {
	overrides, _ := getFilePathOverrides(t)
	overrides[config.InputRunMode] = config.RunModeUpdate
	overrides[config.InputShowAssigneesAsAuthors] = "true"
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{7}})
	trackedPR := getTestPR(GetTestPROptions{
		Number: 7, Title: "Merged nine days ago", AuthorLogin: "carol", AuthorName: "Carol",
		State: "closed", Merged: true, MergedHoursAgo: 9 * 24,
	})
	trackedPR.Assignees = []*github.User{{Login: github.Ptr("alice"), Name: github.Ptr("Alice Adams")}}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRsByNumber:       map[int]*github.PullRequest{7: trackedPR},
			MockPreviousState: &loadedState,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	updatedMessage := mockSlackAPI.UpdatedMessage.Blocks
	if !updatedMessage.SomePRItemContainsText("Merged nine days ago") ||
		!updatedMessage.SomePRItemContainsText("by Alice Adams") {
		t.Errorf("Expected tracked PR 7 by Alice Adams, got items %v", updatedMessage.GetAllPRItemTexts())
	}
}

// The merged PR's only review is its assignee's, which starts no time to first review once the
// merge stats fetch reads the assignees.
func TestPostModeMergeStatsLeaveTheAssigneesReviewOutWithTheInputOn(t *testing.T) {
	tests := []struct {
		name                           string
		input                          *string
		expectsMedianTimeToFirstReview bool
	}{
		{name: "input on", input: new("true"), expectsMedianTimeToFirstReview: false},
		{name: "unset input", input: nil, expectsMedianTimeToFirstReview: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			overrides, _ := getFilePathOverrides(t)
			overrides[config.InputShowMergedPRsInMessage] = false
			if tt.input != nil {
				overrides[config.InputShowAssigneesAsAuthors] = *tt.input
			}
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
			mergedPR := mergedTestPR(2)
			mergedPR.Assignees = []*github.User{{Login: github.Ptr("alice"), Name: github.Ptr("Alice Adams")}}

			err := main.Run(
				mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
					PRs:       []*github.PullRequest{getTestPR(GetTestPROptions{Number: 1, Title: "Open PR"})},
					MergedPRs: []*github.PullRequest{mergedPR},
					ReviewsByPRNumber: map[int][]*github.PullRequestReview{
						2: {mockgithubclient.NewReview("alice", "Alice Adams", "COMMENTED")},
					},
				}),
				mockslackclient.MakeSlackClientGetter(
					mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{}),
				),
				true,
			)

			if err != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", err)
			}
			shownMergeStats := loadSavedState(t, overrides[config.EnvStateFilePath].(string)).ShownMergeStats
			if shownMergeStats == nil {
				t.Fatal("Expected merge stats saved")
			}
			if (shownMergeStats.MedianTimeToFirstReview != nil) != tt.expectsMedianTimeToFirstReview {
				t.Errorf("MedianTimeToFirstReview = %v, expected one: %v",
					shownMergeStats.MedianTimeToFirstReview, tt.expectsMedianTimeToFirstReview)
			}
		})
	}
}

// PR 3 and 4 are merged inside the window. PR 6 is tracked and closed without merging, PR 7
// tracked and merged before the window, PR 8 tracked and still open.
func TestUpdateModeCachesOnlyMergedPRsWithCompleteReviewerInfo(t *testing.T) {
	testCases := []struct {
		name              string
		errByPRNumber     map[int]error
		issueServiceError error
		expectedCacheRefs []models.PullRequestRef
	}{
		{
			name:              "every enrichment succeeds",
			expectedCacheRefs: []models.PullRequestRef{stateRef(4), stateRef(3), stateRef(7)},
		},
		{
			name:              "a pull request error on PR 3",
			errByPRNumber:     map[int]error{3: errors.New("enrichment failed")},
			expectedCacheRefs: []models.PullRequestRef{stateRef(4), stateRef(7)},
		},
		{
			name:              "a field error under every pull request",
			issueServiceError: errors.New("comments failed"),
			expectedCacheRefs: []models.PullRequestRef{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			overrides, _ := getFilePathOverrides(t)
			overrides[config.InputRunMode] = config.RunModeUpdate
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
			loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{6, 7, 8}})
			openPR := getTestPR(GetTestPROptions{Number: 8, Title: "Still open", AuthorLogin: "alice"})

			err := main.Run(
				mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
					PRs: []*github.PullRequest{openPR},
					MergedPRs: []*github.PullRequest{
						getTestPR(GetTestPROptions{
							Number: 3, Title: "Merged two hours ago", State: "closed", Merged: true, MergedHoursAgo: 2,
						}),
						getTestPR(GetTestPROptions{
							Number: 4, Title: "Merged an hour ago", State: "closed", Merged: true, MergedHoursAgo: 1,
						}),
					},
					PRsByNumber: map[int]*github.PullRequest{
						6: getTestPR(GetTestPROptions{Number: 6, Title: "Closed without merging", State: "closed"}),
						7: getTestPR(GetTestPROptions{
							Number: 7, Title: "Merged nine days ago", State: "closed", Merged: true, MergedHoursAgo: 9 * 24,
						}),
						8: openPR,
					},
					ErrByPRNumber:     tc.errByPRNumber,
					IssueServiceError: tc.issueServiceError,
					MockPreviousState: &loadedState,
				}),
				mockslackclient.MakeSlackClientGetter(
					mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{}),
				),
				false,
			)

			if err != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", err)
			}
			savedState := loadSavedState(t, overrides[config.EnvStateFilePath].(string))
			if !slices.Equal(mergedPRCacheRefs(savedState), tc.expectedCacheRefs) {
				t.Errorf("Expected the cache to hold %v, got %v", tc.expectedCacheRefs, mergedPRCacheRefs(savedState))
			}
		})
	}
}

func TestPostModeEnrichesMergedPRsDespiteACachedPreviousState(t *testing.T) {
	overrides, _ := getFilePathOverrides(t)
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
	previousState := getTestState(GetTestStateOptions{})
	previousState.MergedPRCache = []githubclient.PR{cachedMergedPR(3, "Cached PR 3", 2)}
	recording := mockgithubclient.FetchRecording{}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			MergedPRs: []*github.PullRequest{getTestPR(GetTestPROptions{
				Number: 3, Title: "Searched PR 3", State: "closed", Merged: true, MergedHoursAgo: 2,
			})},
			MockPreviousState: &previousState,
			Recording:         &recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	expectedEnrichmentRequests := [][]models.PullRequestRef{{stateRef(3)}}
	if !slices.EqualFunc(recording.EnrichmentRequests, expectedEnrichmentRequests, slices.Equal) {
		t.Errorf("Expected enrichment requests %v, got %v", expectedEnrichmentRequests, recording.EnrichmentRequests)
	}
	if !mockSlackAPI.SentMessage.Blocks.SomePRItemContainsText("Searched PR 3") {
		t.Errorf("Expected the searched PR in the message, got items %v", mockSlackAPI.SentMessage.Blocks.GetAllPRItemTexts())
	}
	savedState := loadSavedState(t, overrides[config.EnvStateFilePath].(string))
	if len(savedState.MergedPRCache) != 1 || savedState.MergedPRCache[0].GetTitle() != "Searched PR 3" {
		t.Errorf("Expected the cache to hold the searched PR 3 alone, got %+v", savedState.MergedPRCache)
	}
}

func TestUpdateModeRefreshesTheCanvasWhenTheStateFailsToLoad(t *testing.T) {
	stateFilePath := filepath.Join(t.TempDir(), stateFileName)
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
		config.InputRunMode:             config.RunModeUpdate,
		config.EnvStateFilePath:         stateFilePath,
		config.InputPRTrackerCanvasLink: testCanvasLink,
	})
	recording := mockgithubclient.FetchRecording{}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			MergedPRs: []*github.PullRequest{getTestPR(GetTestPROptions{
				Number: 3, Title: "Merged two hours ago", State: "closed", Merged: true, MergedHoursAgo: 2,
			})},
			ListArtifactsError: errors.New("artifact listing error"),
			Recording:          &recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err == nil || !strings.Contains(err.Error(), "failed to load state") {
		t.Fatalf("Expected Run to fail on the state load, got %v", err)
	}
	if recording.MergedPRFetches != 1 {
		t.Errorf("Expected 1 merged PR fetch, got %d", recording.MergedPRFetches)
	}
	if !strings.Contains(mockSlackAPI.ReplacedCanvas.Markdown, "Merged two hours ago") {
		t.Errorf("Expected the canvas written with the merged PR, got:\n%s", mockSlackAPI.ReplacedCanvas.Markdown)
	}
	if _, statErr := os.Stat(stateFilePath); !os.IsNotExist(statErr) {
		t.Errorf("Expected no state file at %s, got: %v", stateFilePath, statErr)
	}
}

// PR 1 is tracked, cached and merged before the window. PR 2 is tracked and uncached, and its
// GetPRs fetch fails.
func TestUpdateModeKeepsTheCachedTrackedPRsWhenTheTrackedPRFetchFails(t *testing.T) {
	overrides, _ := getFilePathOverrides(t)
	overrides[config.InputRunMode] = config.RunModeUpdate
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})
	loadedState.MergedPRCache = []githubclient.PR{cachedMergedPR(1, "Cached PR 1, merged nine days ago", 9*24)}

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			ErrByPRNumber:     map[int]error{2: errors.New("tracked PR fetch failed")},
			MockPreviousState: &loadedState,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed despite the tracked PR fetch failure, got error: %v", err)
	}
	if !mockSlackAPI.UpdatedMessage.Blocks.SomePRItemContainsText("Cached PR 1, merged nine days ago") {
		t.Errorf("Expected the cached PR in the message, got items %v", mockSlackAPI.UpdatedMessage.Blocks.GetAllPRItemTexts())
	}
}

func TestPostModeCachesTheMergedPRsAssigneesOnlyWithTheInputOn(t *testing.T) {
	tests := []struct {
		name              string
		input             *string
		expectedAssignees []githubclient.Collaborator
	}{
		{name: "unset input", input: nil, expectedAssignees: nil},
		{
			name:              "input on",
			input:             new("true"),
			expectedAssignees: []githubclient.Collaborator{{Login: "alice", Name: "Alice Adams"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			overrides, _ := getFilePathOverrides(t)
			if tt.input != nil {
				overrides[config.InputShowAssigneesAsAuthors] = *tt.input
			}
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
			mergedPR := getTestPR(GetTestPROptions{
				Number: 3, State: "closed", Merged: true, MergedHoursAgo: 2,
			})
			mergedPR.Assignees = []*github.User{{Login: github.Ptr("alice"), Name: github.Ptr("Alice Adams")}}

			err := main.Run(
				mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
					MergedPRs: []*github.PullRequest{mergedPR},
				}),
				mockslackclient.MakeSlackClientGetter(
					mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{}),
				),
				false,
			)

			if err != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", err)
			}
			savedState := loadSavedState(t, overrides[config.EnvStateFilePath].(string))
			if len(savedState.MergedPRCache) != 1 {
				t.Fatalf("Expected one cached merged PR, got %+v", savedState.MergedPRCache)
			}
			if !slices.Equal(savedState.MergedPRCache[0].Assignees, tt.expectedAssignees) {
				t.Errorf("Expected cached assignees %+v, got %+v", tt.expectedAssignees, savedState.MergedPRCache[0].Assignees)
			}
		})
	}
}

func TestPostModeCachesSameNumberedMergedPRsFromTwoRepositories(t *testing.T) {
	overrides, _ := getFilePathOverrides(t)
	overrides[config.InputGithubRepositories] = "test-org/app; test-org/infra"
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)

	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			MergedPRsByRepo: map[string][]*github.PullRequest{
				"app": {getTestPR(GetTestPROptions{
					Number: 5, Title: "Merged in app", State: "closed", Merged: true, MergedHoursAgo: 1,
				})},
				"infra": {getTestPR(GetTestPROptions{
					Number: 5, Title: "Merged in infra", State: "closed", Merged: true, MergedHoursAgo: 2,
				})},
			},
		}),
		mockslackclient.MakeSlackClientGetter(
			mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{}),
		),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	savedState := loadSavedState(t, overrides[config.EnvStateFilePath].(string))
	expectedCacheRefs := []models.PullRequestRef{
		{Repository: models.Repository{Owner: "test-org", Name: "app"}, Number: 5},
		{Repository: models.Repository{Owner: "test-org", Name: "infra"}, Number: 5},
	}
	if !slices.Equal(mergedPRCacheRefs(savedState), expectedCacheRefs) {
		t.Errorf("Expected the cache to hold %v, got %v", expectedCacheRefs, mergedPRCacheRefs(savedState))
	}
}

func messageBlocksOfRun(mockSlackAPI *mockslackclient.MockSlackAPI, runMode config.RunMode) mockslackclient.BlocksWrapper {
	if runMode == config.RunModeUpdate {
		return mockSlackAPI.UpdatedMessage.Blocks
	}
	return mockSlackAPI.SentMessage.Blocks
}

// PR 2 is tracked and merged before the merged fetch's window, so only a GetPRs request
// resolves it.
func runWithMergedSectionHidden(
	t *testing.T, runMode config.RunMode, canvasLink string, recording *mockgithubclient.FetchRecording,
) (*mockslackclient.MockSlackAPI, error) {
	t.Helper()
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
		config.InputRunMode:                runMode,
		config.InputPRTrackerCanvasLink:    canvasLink,
		config.InputShowMergedPRsInMessage: false,
	})
	trackedPRMergedLongAgo := getTestPR(GetTestPROptions{
		Number: 2, Title: "Tracked PR merged nine days ago", AuthorLogin: "bob",
		State: "closed", Merged: true, MergedHoursAgo: 9 * 24,
	})
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1, 2}})

	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "Open PR", AuthorLogin: "alice"}),
			},
			PRsByNumber: map[int]*github.PullRequest{2: trackedPRMergedLongAgo},
			MergedPRs: []*github.PullRequest{getTestPR(GetTestPROptions{
				Number: 3, Title: "Merged two hours ago", AuthorLogin: "carol",
				State: "closed", Merged: true, MergedHoursAgo: 2,
			})},
			MockPreviousState: &loadedState,
			Recording:         recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)
	return mockSlackAPI, err
}

func TestHiddenMergedSectionSkipsTheMergedAndTrackedPRFetchesWithTheCanvasDisabled(t *testing.T) {
	for _, runMode := range []config.RunMode{config.RunModePost, config.RunModeUpdate} {
		t.Run(string(runMode), func(t *testing.T) {
			recording := mockgithubclient.FetchRecording{}

			mockSlackAPI, err := runWithMergedSectionHidden(t, runMode, "", &recording)

			if err != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", err)
			}
			if recording.MergedPRFetches != 0 {
				t.Errorf("Expected no merged PR fetch, got %d", recording.MergedPRFetches)
			}
			if len(recording.GetPRsRequests) != 0 {
				t.Errorf("Expected no GetPRs request, got %v", recording.GetPRsRequests)
			}
			messageBlocks := messageBlocksOfRun(mockSlackAPI, runMode)
			if !messageBlocks.SomePRItemContainsText("Open PR") || messageBlocks.GetPRCount() != 1 {
				t.Errorf("Expected only the open PR in the message, got items %v", messageBlocks.GetAllPRItemTexts())
			}
		})
	}
}

func TestHiddenMergedSectionStillFetchesMergedPRsForTheCanvas(t *testing.T) {
	for _, runMode := range []config.RunMode{config.RunModePost, config.RunModeUpdate} {
		t.Run(string(runMode), func(t *testing.T) {
			recording := mockgithubclient.FetchRecording{}

			mockSlackAPI, err := runWithMergedSectionHidden(t, runMode, testCanvasLink, &recording)

			if err != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", err)
			}
			if recording.MergedPRFetches != 1 {
				t.Errorf("Expected 1 merged PR fetch, got %d", recording.MergedPRFetches)
			}
			if len(recording.GetPRsRequests) != 0 {
				t.Errorf("Expected no GetPRs request, got %v", recording.GetPRsRequests)
			}
			assertCanvasContains(t, mockSlackAPI.ReplacedCanvas.Markdown, "## 🚀 Merged\n", "Merged two hours ago")
			messageBlocks := messageBlocksOfRun(mockSlackAPI, runMode)
			if !messageBlocks.SomePRItemContainsText("Open PR") || messageBlocks.GetPRCount() != 1 {
				t.Errorf("Expected only the open PR in the message, got items %v", messageBlocks.GetAllPRItemTexts())
			}
		})
	}
}

// The canvas is on, so the merged fetch runs. See [run.spec.md § Behaviour](run.spec.md#behaviour).
func TestHiddenMergedSectionLeavesNothingToShowWithoutOpenPRs(t *testing.T) {
	testCases := []struct {
		name                 string
		runMode              config.RunMode
		mergedPRsSearchError error
	}{
		{name: "post sends nothing", runMode: config.RunModePost},
		{name: "update deletes the message", runMode: config.RunModeUpdate},
		{
			name:                 "update deletes the message despite a failed merged fetch",
			runMode:              config.RunModeUpdate,
			mergedPRsSearchError: errors.New("unable to search merged PRs"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
				config.InputRunMode:                tc.runMode,
				config.InputPRTrackerCanvasLink:    testCanvasLink,
				config.InputShowMergedPRsInMessage: false,
			})
			loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1}})

			mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
			err := main.Run(
				mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
					MergedPRs: []*github.PullRequest{getTestPR(GetTestPROptions{
						Number: 1, Title: "Merged two hours ago", AuthorLogin: "alice",
						State: "closed", Merged: true, MergedHoursAgo: 2,
					})},
					MergedPRsSearchError: tc.mergedPRsSearchError,
					MockPreviousState:    &loadedState,
				}),
				mockslackclient.MakeSlackClientGetter(mockSlackAPI),
				false,
			)

			if tc.mergedPRsSearchError == nil && err != nil {
				t.Fatalf("Expected Run to succeed, got error: %v", err)
			}
			if mockSlackAPI.SentMessage.ChannelID != "" {
				t.Errorf("Expected no message sent, got one with items %v", mockSlackAPI.SentMessage.Blocks.GetAllPRItemTexts())
			}
			if mockSlackAPI.UpdatedMessage.ChannelID != "" {
				t.Errorf("Expected no message edited, got one with items %v", mockSlackAPI.UpdatedMessage.Blocks.GetAllPRItemTexts())
			}
			expectedDeletedTimestamp := ""
			if tc.runMode == config.RunModeUpdate {
				expectedDeletedTimestamp = "1623850245.000200"
			}
			if mockSlackAPI.DeletedMessage.Timestamp != expectedDeletedTimestamp {
				t.Errorf("Expected deleted message timestamp %q, got %+v", expectedDeletedTimestamp, mockSlackAPI.DeletedMessage)
			}
		})
	}
}

type mergeStatsPostRun struct {
	recording    *mockgithubclient.FetchRecording
	mockSlackAPI *mockslackclient.MockSlackAPI
	savedState   state.State
}

type mergeStatsPostOptions struct {
	showMergeStatsInMessage *string // nil leaves the input unset
	isMergeStatsDay         bool
	previousState           *state.State
	mergedPRs               []*github.PullRequest
	mergedPRsSearchError    error
	mergedSectionHidden     bool
	listArtifactsError      error
}

func runMergeStatsPost(t *testing.T, options mergeStatsPostOptions) mergeStatsPostRun {
	t.Helper()
	overrides, _ := getFilePathOverrides(t)
	if options.showMergeStatsInMessage != nil {
		overrides[config.InputShowMergeStatsInMessage] = *options.showMergeStatsInMessage
	}
	if options.mergedSectionHidden {
		overrides[config.InputShowMergedPRsInMessage] = false
	}
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
	recording := mockgithubclient.FetchRecording{}
	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	mergedPRs := options.mergedPRs
	if mergedPRs == nil {
		mergedPRs = []*github.PullRequest{getTestPR(GetTestPROptions{
			Number: 2, Title: "Merged PR", AuthorLogin: "bob",
			State: "closed", Merged: true, MergedHoursAgo: 2,
		})}
	}

	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs: []*github.PullRequest{
				getTestPR(GetTestPROptions{Number: 1, Title: "Open PR", AuthorLogin: "alice"}),
			},
			MergedPRs:            mergedPRs,
			MergedPRsSearchError: options.mergedPRsSearchError,
			MockPreviousState:    options.previousState,
			ListArtifactsError:   options.listArtifactsError,
			Recording:            &recording,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		options.isMergeStatsDay,
	)
	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	return mergeStatsPostRun{
		recording:    &recording,
		mockSlackAPI: mockSlackAPI,
		savedState:   loadSavedState(t, overrides[config.EnvStateFilePath].(string)),
	}
}

// Unset defers to the merge stats day, true and false override it either way.
func TestPostModeComputesTheMergeStatsPerTheInputAndTheDay(t *testing.T) {
	testCases := []struct {
		name                           string
		showMergeStatsInMessage        *string
		isMergeStatsDay                bool
		expectedMergedPRFetches        int
		expectsMergeStatsSavedAndShown bool
	}{
		{name: "unset, another day", expectedMergedPRFetches: 1},
		{name: "unset, a merge stats day", isMergeStatsDay: true, expectedMergedPRFetches: 2, expectsMergeStatsSavedAndShown: true},
		{name: "true, another day", showMergeStatsInMessage: new("true"), expectedMergedPRFetches: 2, expectsMergeStatsSavedAndShown: true},
		{name: "true, a merge stats day", showMergeStatsInMessage: new("true"), isMergeStatsDay: true, expectedMergedPRFetches: 2, expectsMergeStatsSavedAndShown: true},
		{name: "false, another day", showMergeStatsInMessage: new("false"), expectedMergedPRFetches: 1},
		{name: "false, a merge stats day", showMergeStatsInMessage: new("false"), isMergeStatsDay: true, expectedMergedPRFetches: 1},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			run := runMergeStatsPost(t, mergeStatsPostOptions{
				showMergeStatsInMessage: tc.showMergeStatsInMessage,
				isMergeStatsDay:         tc.isMergeStatsDay,
			})

			if run.recording.MergedPRFetches != tc.expectedMergedPRFetches {
				t.Errorf("Expected %d merged PR fetches, got %d", tc.expectedMergedPRFetches, run.recording.MergedPRFetches)
			}
			if (run.savedState.ShownMergeStats != nil) != tc.expectsMergeStatsSavedAndShown {
				t.Errorf("Expected merge stats saved: %t, got %+v", tc.expectsMergeStatsSavedAndShown, run.savedState.ShownMergeStats)
			}
			if run.mockSlackAPI.SentMessage.Blocks.ContainsBlockWithID("merge_stats_line") != tc.expectsMergeStatsSavedAndShown {
				t.Errorf("Expected the merge stats line: %t", tc.expectsMergeStatsSavedAndShown)
			}
		})
	}
}

func TestUpdateModeRendersTheLoadedMergeStatsWhateverTheInput(t *testing.T) {
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &map[string]any{
		config.InputRunMode:                 config.RunModeUpdate,
		config.InputShowMergeStatsInMessage: "false",
	})
	loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1}})
	loadedState.ShownMergeStats = &mergestats.MergeStats{
		MergedCount: 4, MergedSince: now.Add(-7 * 24 * time.Hour), ComputedAt: now,
	}
	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})

	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs:               []*github.PullRequest{getTestPR(GetTestPROptions{Number: 1, Title: "Open PR", AuthorLogin: "alice"})},
			MockPreviousState: &loadedState,
		}),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		false,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	if text := mockSlackAPI.UpdatedMessage.Blocks.ContextBlockText("merge_stats_line"); text != "_Last 7 days: 4 merged_" {
		t.Errorf("Expected the loaded merge stats line, got %q", text)
	}
}

func mergedSinceQualifier(mergedSince time.Time) string {
	return "merged:>=" + mergedSince.UTC().Format("2006-01-02")
}

// One merge 2 hours ago, one 3 days ago. The window starts at the previous stats, at most 7 days
// back. The search names a day, so the merged count shows the exact cut.
func TestPostModeMergeStatsWindowStartsAtThePreviousStats(t *testing.T) {
	testCases := []struct {
		name                           string
		previousComputedAgo            time.Duration // 0: the previous state has no recent merge stats
		earlierComputedAgo             time.Duration // 0: no entry before the previous stats
		previousStateLoadError         error
		expectsWindowFromPreviousStats bool // else 7 days before the run
		expectedLineStart              string
	}{
		{
			name:                           "previous stats a day ago",
			previousComputedAgo:            24 * time.Hour,
			expectsWindowFromPreviousStats: true,
			expectedLineStart:              "_Last 1 day: 1 merged",
		},
		{
			name:                           "previous stats a day ago, after earlier ones 5 days ago",
			previousComputedAgo:            24 * time.Hour,
			earlierComputedAgo:             5 * 24 * time.Hour,
			expectsWindowFromPreviousStats: true,
			expectedLineStart:              "_Last 1 day: 1 merged",
		},
		{name: "previous stats 10 days ago", previousComputedAgo: 10 * 24 * time.Hour, expectedLineStart: "_Last 7 days: 2 merged"},
		{name: "no previous stats", expectedLineStart: "_Last 7 days: 2 merged"},
		{
			name:                   "previous stats a day ago, but the state fails to load",
			previousComputedAgo:    24 * time.Hour,
			previousStateLoadError: errors.New("artifact listing failed"),
			expectedLineStart:      "_Last 7 days: 2 merged",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			previousComputedAt := now.Add(-tc.previousComputedAgo)
			previousState := getTestState(GetTestStateOptions{})
			if tc.earlierComputedAgo != 0 {
				previousState.RecentMergeStats = state.RecentMergeStats{{ComputedAt: now.Add(-tc.earlierComputedAgo)}}
			}
			if tc.previousComputedAgo != 0 {
				previousState.RecentMergeStats = append(previousState.RecentMergeStats, mergestats.MergeStats{ComputedAt: previousComputedAt})
			}
			sevenDaysBeforeTheRun := time.Now().Add(-7 * 24 * time.Hour)
			expectedMergedSince := sevenDaysBeforeTheRun
			if tc.expectsWindowFromPreviousStats {
				expectedMergedSince = previousComputedAt
			}

			run := runMergeStatsPost(t, mergeStatsPostOptions{
				showMergeStatsInMessage: new("true"),
				previousState:           &previousState,
				listArtifactsError:      tc.previousStateLoadError,
				mergedPRs: []*github.PullRequest{
					getTestPR(GetTestPROptions{Number: 2, Title: "Merged today", AuthorLogin: "bob", State: "closed", Merged: true, MergedHoursAgo: 2}),
					getTestPR(GetTestPROptions{Number: 3, Title: "Merged 3 days ago", AuthorLogin: "bob", State: "closed", Merged: true, MergedHoursAgo: 72}),
				},
			})

			searches := run.recording.MergedPRSearchQueries
			if len(searches) != 2 {
				t.Fatalf("Expected the recently merged and the merge stats searches, got %v", searches)
			}
			if recentlyMergedSearch := searches[0][0]; recentlyMergedSearch != recentlyMergedSearchQuery(sevenDaysBeforeTheRun) {
				t.Errorf("Expected the recently merged search over 7 days, got %q", recentlyMergedSearch)
			}
			if mergeStatsSearch := searches[1][0]; !strings.HasSuffix(mergeStatsSearch, mergedSinceQualifier(expectedMergedSince)) {
				t.Errorf("Expected the merge stats search to end with %q, got %q", mergedSinceQualifier(expectedMergedSince), mergeStatsSearch)
			}
			line := run.mockSlackAPI.SentMessage.Blocks.ContextBlockText("merge_stats_line")
			if !strings.HasPrefix(line, tc.expectedLineStart) {
				t.Errorf("Expected the line to start with %q, got %q", tc.expectedLineStart, line)
			}
		})
	}
}

func recentlyMergedSearchQuery(mergedSince time.Time) string {
	return "repo:test-org/test-repo is:pr is:merged " + mergedSinceQualifier(mergedSince)
}

// The loaded stats were computed at the start of the run's UTC day, so stats the run computes
// are a second entry of that day.
func TestPostModeSavesWhenTheMergeStatsWereLastComputed(t *testing.T) {
	year, month, day := time.Now().UTC().Date()
	previousComputedAt := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	testCases := []struct {
		name                    string
		showMergeStatsInMessage string
		mergedPRsSearchError    error
		expectsItsOwnStatsTime  bool
	}{
		{name: "a post computing no stats carries the loaded time", showMergeStatsInMessage: "false"},
		{name: "a post computing stats saves their time", showMergeStatsInMessage: "true", expectsItsOwnStatsTime: true},
		{
			name:                    "a failed stats fetch carries the loaded time",
			showMergeStatsInMessage: "true",
			mergedPRsSearchError:    errors.New("search failed"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			previousState := getTestState(GetTestStateOptions{})
			previousState.RecentMergeStats = state.RecentMergeStats{{ComputedAt: previousComputedAt}}

			run := runMergeStatsPost(t, mergeStatsPostOptions{
				showMergeStatsInMessage: new(tc.showMergeStatsInMessage),
				previousState:           &previousState,
				mergedPRsSearchError:    tc.mergedPRsSearchError,
				mergedSectionHidden:     true,
			})

			saved := run.savedState.RecentMergeStats.LastComputedAt()
			if saved == nil {
				t.Fatal("Expected a saved merge stats time, got none")
			}
			if !tc.expectsItsOwnStatsTime {
				if !saved.Equal(previousComputedAt) {
					t.Errorf("Expected the loaded time %v, got %v", previousComputedAt, saved)
				}
				return
			}
			if run.savedState.ShownMergeStats == nil || !saved.Equal(run.savedState.ShownMergeStats.ComputedAt) || saved.Equal(previousComputedAt) {
				t.Errorf("Expected the new stats' time, got %v with stats %+v", saved, run.savedState.ShownMergeStats)
			}
		})
	}
}

func TestPostModeDownloadsThePreviousStateOnce(t *testing.T) {
	previousState := previousStateInThisChannelEditedByAnUpdateRun()

	run := runMergeStatsPost(t, mergeStatsPostOptions{
		showMergeStatsInMessage: new("true"),
		previousState:           &previousState,
	})

	if run.recording.StateArtifactDownloads != 1 {
		t.Errorf("Expected 1 state artifact download, got %d", run.recording.StateArtifactDownloads)
	}
	if run.mockSlackAPI.UpdatedMessage.Timestamp != "1788253200.000100" {
		t.Errorf("Expected the previous message marked stale, got %+v", run.mockSlackAPI.UpdatedMessage)
	}
	if run.savedState.ShownMergeStats == nil {
		t.Error("Expected merge stats saved")
	}
}

// The merged section is hidden and the canvas off, so the merge stats fetch is the only merged one.
func runMergeStatsPostWithMergedSectionHidden(
	t *testing.T, options mockgithubclient.MockGitHubClientOptions,
) (*bytes.Buffer, *mockslackclient.MockSlackAPI, state.State) {
	t.Helper()
	logOutput := loghelpers.CaptureLog(t)
	overrides, _ := getFilePathOverrides(t)
	overrides[config.InputShowMergedPRsInMessage] = false
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
	mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})
	options.PRs = []*github.PullRequest{
		getTestPR(GetTestPROptions{Number: 1, Title: "Open PR", AuthorLogin: "alice"}),
	}

	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(options),
		mockslackclient.MakeSlackClientGetter(mockSlackAPI),
		true,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	return logOutput, mockSlackAPI, loadSavedState(t, overrides[config.EnvStateFilePath].(string))
}

func mergedTestPR(number int) *github.PullRequest {
	return getTestPR(GetTestPROptions{
		Number: number, Title: fmt.Sprintf("Merged PR %d", number), AuthorLogin: "bob",
		State: "closed", Merged: true, MergedHoursAgo: 2,
	})
}

func TestPostModeLeavesTheMergeStatsOutWhenTheirFetchFails(t *testing.T) {
	weekBefore := mergeStatsComputedDaysBefore(time.Now(), 7)
	previousPostState := getTestState(GetTestStateOptions{})
	previousPostState.RecentMergeStats = state.RecentMergeStats{weekBefore}

	logOutput, mockSlackAPI, savedState := runMergeStatsPostWithMergedSectionHidden(t, mockgithubclient.MockGitHubClientOptions{
		MergedPRs:            []*github.PullRequest{mergedTestPR(2)},
		MergedPRsSearchError: errors.New("search failed"),
		MockPreviousState:    &previousPostState,
	})

	assertWarningAnnotations(t, logOutput, []string{
		warningAnnotationPrefix + "Leaving the merge stats out, their merged PR fetch failed: " +
			`error fetching merged pull requests: GraphQL request failed with status 403: unexpected response: {"message":"search failed"}`,
	})
	sentBlocks := mockSlackAPI.SentMessage.Blocks
	if !sentBlocks.SomePRItemContainsText("Open PR") || sentBlocks.ContainsBlockWithID("merge_stats_line") {
		t.Errorf("Expected the open PR sent without the merge stats line, got items %v", sentBlocks.GetAllPRItemTexts())
	}
	if savedState.ShownMergeStats != nil {
		t.Errorf("Expected no merge stats saved, got %+v", savedState.ShownMergeStats)
	}
	if len(savedState.RecentMergeStats) != 1 || savedState.RecentMergeStats[0].MergedCount != 7 {
		t.Errorf("Expected the saved merge stats to hold the week before alone, got %+v", savedState.RecentMergeStats)
	}
}

func TestPostModeLeavesMergedPRsWithIncompleteReviewerInfoOutOfTheMedians(t *testing.T) {
	logOutput, mockSlackAPI, savedState := runMergeStatsPostWithMergedSectionHidden(t, mockgithubclient.MockGitHubClientOptions{
		MergedPRs:         []*github.PullRequest{mergedTestPR(2), mergedTestPR(3), mergedTestPR(4)},
		ErrByPRNumber:     map[int]error{2: errors.New("reviews unavailable"), 3: errors.New("reviews unavailable")},
		ReviewsByPRNumber: map[int][]*github.PullRequestReview{4: {mockgithubclient.NewReview("carol", "Carol", "APPROVED")}},
	})

	assertWarningAnnotations(t, logOutput, []string{
		warningAnnotationPrefix + "Leaving a merged PR out of the merge stats medians, it came without complete reviewer info: test-org/test-repo#2",
		warningAnnotationPrefix + "Leaving a merged PR out of the merge stats medians, it came without complete reviewer info: test-org/test-repo#3",
	})
	line := mockSlackAPI.SentMessage.Blocks.ContextBlockText("merge_stats_line")
	if !strings.HasPrefix(line, "_Last 7 days: 3 merged · median ") || !strings.Contains(line, " to first review, ") {
		t.Errorf("Expected 3 merged with both medians, got %q", line)
	}
	if savedState.ShownMergeStats == nil || savedState.ShownMergeStats.MergedCount != 3 {
		t.Errorf("Expected merge stats over 3 merged PRs saved, got %+v", savedState.ShownMergeStats)
	}
}

func TestMergeStatsLineAloneIsNothingToShow(t *testing.T) {
	t.Run("post sends nothing", func(t *testing.T) {
		overrides, _ := getFilePathOverrides(t)
		overrides[config.InputShowMergedPRsInMessage] = false
		testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
		mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})

		err := main.Run(
			mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
				MergedPRs: []*github.PullRequest{getTestPR(GetTestPROptions{
					Number: 2, Title: "Merged PR", AuthorLogin: "bob",
					State: "closed", Merged: true, MergedHoursAgo: 2,
				})},
			}),
			mockslackclient.MakeSlackClientGetter(mockSlackAPI),
			true,
		)

		if err != nil {
			t.Fatalf("Expected Run to succeed, got error: %v", err)
		}
		if mockSlackAPI.SentMessage.ChannelID != "" {
			t.Errorf("Expected no message sent, got %v", mockSlackAPI.SentMessage.Blocks)
		}
		stateFilePath := overrides[config.EnvStateFilePath].(string)
		if _, statErr := os.Stat(stateFilePath); !os.IsNotExist(statErr) {
			t.Errorf("Expected no state file at %s, got: %v", stateFilePath, statErr)
		}
	})

	t.Run("update deletes the message", func(t *testing.T) {
		setUpdateModeEnvironment(t)
		loadedState := getTestState(GetTestStateOptions{PRNumbers: []int{1}})
		loadedState.ShownMergeStats = &mergestats.MergeStats{MergedCount: 4}
		mockSlackAPI := mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})

		err := main.Run(
			mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
				PRsByNumber: map[int]*github.PullRequest{1: getTestPR(GetTestPROptions{
					Number: 1, Title: "Closed without merging", AuthorLogin: "alice", State: "closed",
				})},
				MockPreviousState: &loadedState,
			}),
			mockslackclient.MakeSlackClientGetter(mockSlackAPI),
			false,
		)

		if err != nil {
			t.Fatalf("Expected Run to succeed, got error: %v", err)
		}
		if mockSlackAPI.DeletedMessage.Timestamp != "1623850245.000200" {
			t.Errorf("Expected the loaded message deleted, got %+v", mockSlackAPI.DeletedMessage)
		}
	})
}

func mergeStatsComputedDaysBefore(runStart time.Time, days int) mergestats.MergeStats {
	computedAt := runStart.Add(-time.Duration(days) * 24 * time.Hour)
	return mergestats.MergeStats{
		MergedCount:       days,
		MedianTimeToMerge: github.Ptr(time.Duration(days) * time.Hour),
		ComputedAt:        computedAt,
	}
}

func mergeStatsComputedDaysBeforeTheRun(days ...int) func(runStart time.Time) state.RecentMergeStats {
	return func(runStart time.Time) state.RecentMergeStats {
		return utilities.Map(days, func(daysBefore int) mergestats.MergeStats {
			return mergeStatsComputedDaysBefore(runStart, daysBefore)
		})
	}
}

// Builds the previous post's merge stats off the clock read right before the run, so their days
// back count from the run's own date.
func runPostModeAfterAPostWithMergeStats(
	t *testing.T, previousMergeStats func(runStart time.Time) state.RecentMergeStats, isMergeStatsDay bool,
) state.State {
	t.Helper()
	overrides, _ := getFilePathOverrides(t)
	testhelpers.SetTestEnvironment(t, testhelpers.GetDefaultConfigMinimal(), &overrides)
	runStart := time.Now()
	previousPostState := getTestState(GetTestStateOptions{})
	previousPostState.RecentMergeStats = previousMergeStats(runStart)

	err := main.Run(
		mockgithubclient.MakeMockGitHubClientGetter(mockgithubclient.MockGitHubClientOptions{
			PRs: []*github.PullRequest{getTestPR(GetTestPROptions{Number: 1, Title: "Open PR", AuthorLogin: "alice"})},
			MergedPRs: []*github.PullRequest{getTestPR(GetTestPROptions{
				Number: 2, Title: "Merged PR", AuthorLogin: "bob", AgeHours: 30,
				State: "closed", Merged: true, MergedHoursAgo: 2,
			})},
			MockPreviousState: &previousPostState,
		}),
		mockslackclient.MakeSlackClientGetter(mockslackclient.GetMockSlackAPI(mockslackclient.MockSlackClientOptions{})),
		isMergeStatsDay,
	)

	if err != nil {
		t.Fatalf("Expected Run to succeed, got error: %v", err)
	}
	return loadSavedState(t, overrides[config.EnvStateFilePath].(string))
}

func TestPostModeOnAnotherDayCarriesTheRecentMergeStatsAndPrunesThem(t *testing.T) {
	savedState := runPostModeAfterAPostWithMergeStats(t, mergeStatsComputedDaysBeforeTheRun(7, 8), false)

	if len(savedState.RecentMergeStats) != 1 || savedState.RecentMergeStats[0].MergedCount != 7 {
		t.Errorf("Expected the saved merge stats to hold the entry 7 days old alone, got %+v", savedState.RecentMergeStats)
	}
}

func TestPostModeComparesOnlyAgainstMergeStatsComputedExactlyAWeekBefore(t *testing.T) {
	testCases := []struct {
		name                  string
		previousMergeStats    func(runStart time.Time) state.RecentMergeStats
		expectsAPercentChange bool
	}{
		{name: "6 days ago", previousMergeStats: mergeStatsComputedDaysBeforeTheRun(6)},
		{name: "7 days ago", previousMergeStats: mergeStatsComputedDaysBeforeTheRun(7), expectsAPercentChange: true},
		{name: "8 days ago", previousMergeStats: mergeStatsComputedDaysBeforeTheRun(8)},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			savedState := runPostModeAfterAPostWithMergeStats(t, tc.previousMergeStats, true)

			sentBlocks := string(savedState.LastWrittenMessage.Blocks)
			if !strings.Contains(sentBlocks, ": 1 merged") {
				t.Fatalf("Expected the merge stats line, got %s", sentBlocks)
			}
			if strings.Contains(sentBlocks, " %)") != tc.expectsAPercentChange {
				t.Errorf("Expected a percent change: %t, got %s", tc.expectsAPercentChange, sentBlocks)
			}
		})
	}
}
