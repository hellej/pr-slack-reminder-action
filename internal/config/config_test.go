package config_test

import (
	"errors"
	"fmt"
	"log"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hellej/pr-slack-reminder-action/internal/config"
	"github.com/hellej/pr-slack-reminder-action/internal/models"
)

const (
	TestSlackBotToken       = "xoxb-slack-token"
	TestGithubToken         = "gh_token_123"
	TestGithubTokenForState = "gh_token_456"
	TestDefaultRunMode      = "post"
	TestSlackChannelName    = "test-channel"
	TestSlackChannelID      = "C1234567890"
	TestNoPRsMessage        = "No PRs found!"
	TestOldPRThresholdHours = 24
	TestDefaultRepository   = "test-org/test-repo"
	TestRepository1         = "test-org/repo1"
	TestRepository2         = "test-org/repo2"
	TestFallbackRepository  = "fallback-org/fallback-repo"
	TestAliceSlackID        = "U1234567890"
	TestBobSlackID          = "U2234567890"
	TestMaskedToken         = "XXXXX"
	TestStateArtifactName   = "test-state-artifact"
)

// ConfigTestHelpers provides helper functions for setting up test environments
// similar to the ones in testhelpers/confighelpers.go but focused on config package testing
type ConfigTestHelpers struct {
	t *testing.T
}

func newConfigTestHelpers(t *testing.T) *ConfigTestHelpers {
	return &ConfigTestHelpers{t: t}
}

func (h *ConfigTestHelpers) setEnv(key, value string) {
	h.t.Setenv(key, value)
}

func (h *ConfigTestHelpers) setInput(inputName, value string) {
	envName := h.inputNameAsEnv(inputName)
	h.t.Setenv(envName, value)
}

func (h *ConfigTestHelpers) setInputInt(inputName string, value int) {
	h.setInput(inputName, strconv.Itoa(value))
}

func (h *ConfigTestHelpers) setInputMapping(inputName string, mapping map[string]string) {
	if mapping == nil {
		return
	}
	var parts []string
	for key, value := range mapping {
		parts = append(parts, key+":"+value)
	}
	h.setInput(inputName, strings.Join(parts, ";"))
}

func (h *ConfigTestHelpers) setInputList(inputName string, list []string) {
	if list == nil {
		return
	}
	h.setInput(inputName, strings.Join(list, ";"))
}

func (h *ConfigTestHelpers) inputNameAsEnv(name string) string {
	e := strings.ReplaceAll(name, " ", "_")
	e = strings.ToUpper(e)
	return "INPUT_" + e
}

// createRepositories creates a slice of Repository structs from a slice of "owner/name" strings for testing
func (h *ConfigTestHelpers) createRepositories(repoPaths ...string) []models.Repository {
	repos := make([]models.Repository, len(repoPaths))
	for i, path := range repoPaths {
		repos[i] = h.createRepository(path)
	}
	return repos
}

// createRepository creates a Repository struct from a "owner/name" string for testing
func (h *ConfigTestHelpers) createRepository(repoPath string) models.Repository {
	parts := strings.Split(repoPath, "/")
	if len(parts) != 2 {
		h.t.Fatalf("Invalid repository path format: %s (expected owner/name)", repoPath)
	}
	if parts[0] == "" || parts[1] == "" {
		h.t.Fatalf("Owner and repository name cannot be empty in: %s", repoPath)
	}
	return models.Repository{
		Owner: parts[0],
		Name:  parts[1],
	}
}

// MinimalConfigOptions allows selectively disabling certain inputs in setupMinimalValidConfig
type MinimalConfigOptions struct {
	SkipRunMode          bool // Skip setting mode
	SkipGithubRepository bool // Skip setting GITHUB_REPOSITORY
	SkipGithubToken      bool // Skip setting github-token
	SkipSlackBotToken    bool // Skip setting slack-bot-token
	SkipSlackChannelName bool // Skip setting slack-channel-name
}

func (h *ConfigTestHelpers) setupMinimalValidConfig(opts ...MinimalConfigOptions) {
	var options MinimalConfigOptions
	if len(opts) > 1 {
		h.t.Fatalf("setupMinimalValidConfig accepts at most one MinimalConfigOptions argument, got %d", len(opts))
	}
	if len(opts) > 0 {
		options = opts[0]
	}

	if !options.SkipRunMode {
		h.setInput(config.InputRunMode, TestDefaultRunMode)
	} else {
		h.setEnv(config.InputRunMode, "")
	}
	if !options.SkipGithubRepository {
		h.setEnv(config.EnvGithubRepository, TestDefaultRepository)
	} else {
		h.setEnv(config.EnvGithubRepository, "")
	}
	if !options.SkipGithubToken {
		h.setInput(config.InputGithubToken, TestGithubToken)
	}
	if !options.SkipSlackBotToken {
		h.setInput(config.InputSlackBotToken, TestSlackBotToken)
	}
	if !options.SkipSlackChannelName {
		h.setInput(config.InputSlackChannelName, TestSlackChannelName)
	}
}

func (h *ConfigTestHelpers) setupFullValidConfig() {
	h.setupMinimalValidConfig()
	h.setInput(config.InputGithubTokenForState, TestGithubTokenForState)
	h.setInput(config.InputSlackChannelID, TestSlackChannelID)
	h.setInputInt(config.InputOldPRThresholdHours, TestOldPRThresholdHours)
	h.setInput(config.InputNoPRsMessage, TestNoPRsMessage)
	h.setInputMapping(config.InputSlackUserIdByGitHubUsername, map[string]string{
		"alice": TestAliceSlackID,
		"bob":   TestBobSlackID,
	})
	h.setInputList(config.InputGithubRepositories, []string{
		TestRepository1,
		TestRepository2,
	})
	h.setInput(config.InputGlobalFilters, `{"authors": ["alice"], "labels": ["feature"]}`)
	h.setInput(config.InputRepositoryFilters, `repo1: {"ignored-labels": ["wip"]}`)
}

func TestGetConfig_MinimalValid(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if cfg.GithubToken != TestGithubToken {
		t.Errorf("Expected GithubToken '%s', got '%s'", TestGithubToken, cfg.GithubToken)
	}
	if cfg.SlackBotToken != TestSlackBotToken {
		t.Errorf("Expected SlackBotToken '%s', got '%s'", TestSlackBotToken, cfg.SlackBotToken)
	}
	if cfg.SlackChannelName != TestSlackChannelName {
		t.Errorf("Expected SlackChannelName '%s', got '%s'", TestSlackChannelName, cfg.SlackChannelName)
	}
	if len(cfg.Repositories) != 1 {
		t.Fatalf("Expected 1 repository, got %d", len(cfg.Repositories))
	}
	if cfg.Repositories[0].GetPath() != TestDefaultRepository {
		t.Errorf("Expected repository path '%s', got '%s'", TestDefaultRepository, cfg.Repositories[0].GetPath())
	}
	if cfg.Repositories[0].Owner != "test-org" {
		t.Errorf("Expected repository owner 'test-org', got '%s'", cfg.Repositories[0].Owner)
	}
	if cfg.Repositories[0].Name != "test-repo" {
		t.Errorf("Expected repository name 'test-repo', got '%s'", cfg.Repositories[0].Name)
	}

	// Verify optional fields have default values
	if cfg.ContentInputs.OldPRThresholdHours != 0 {
		t.Errorf("Expected OldPRThresholdHours 0, got %d", cfg.ContentInputs.OldPRThresholdHours)
	}
	if cfg.ContentInputs.NoPRsMessage != "" {
		t.Errorf("Expected empty NoPRsMessage, got '%s'", cfg.ContentInputs.NoPRsMessage)
	}
}

func TestGetConfig_FullValid(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupFullValidConfig()

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if cfg.SlackChannelID != TestSlackChannelID {
		t.Errorf("Expected SlackChannelID '%s', got '%s'", TestSlackChannelID, cfg.SlackChannelID)
	}
	if cfg.ContentInputs.OldPRThresholdHours != TestOldPRThresholdHours {
		t.Errorf("Expected OldPRThresholdHours %d, got %d", TestOldPRThresholdHours, cfg.ContentInputs.OldPRThresholdHours)
	}
	if cfg.ContentInputs.NoPRsMessage != TestNoPRsMessage {
		t.Errorf("Expected NoPRsMessage '%s', got '%s'", TestNoPRsMessage, cfg.ContentInputs.NoPRsMessage)
	}

	expectedUsers := map[string]string{
		"alice": TestAliceSlackID,
		"bob":   TestBobSlackID,
	}
	for username, expectedSlackID := range expectedUsers {
		if slackID, exists := cfg.ContentInputs.SlackUserIdByGitHubUsername[username]; !exists {
			t.Errorf("Expected user mapping for '%s' to exist", username)
		} else if slackID != expectedSlackID {
			t.Errorf("Expected slack ID '%s' for user '%s', got '%s'", expectedSlackID, username, slackID)
		}
	}

	if len(cfg.Repositories) != 2 {
		t.Fatalf("Expected 2 repositories, got %d", len(cfg.Repositories))
	}
	expectedRepos := []string{TestRepository1, TestRepository2}
	for i, expectedRepo := range expectedRepos {
		if cfg.Repositories[i].GetPath() != expectedRepo {
			t.Errorf("Expected repository %d path '%s', got '%s'", i, expectedRepo, cfg.Repositories[i].GetPath())
		}
	}

	if len(cfg.GlobalFilters.Authors) != 1 || cfg.GlobalFilters.Authors[0] != "alice" {
		t.Errorf("Expected global authors filter ['alice'], got %v", cfg.GlobalFilters.Authors)
	}
	if len(cfg.GlobalFilters.Labels) != 1 || cfg.GlobalFilters.Labels[0] != "feature" {
		t.Errorf("Expected global labels filter ['feature'], got %v", cfg.GlobalFilters.Labels)
	}

	if len(cfg.RepositoryFilters) != 1 {
		t.Fatalf("Expected 1 repository filter, got %d", len(cfg.RepositoryFilters))
	}
	repo1Filters, exists := cfg.RepositoryFilters["repo1"]
	if !exists {
		t.Fatalf("Expected repository filters for 'repo1' to exist")
	}
	if len(repo1Filters.IgnoredLabels) != 1 || repo1Filters.IgnoredLabels[0] != "wip" {
		t.Errorf("Expected repo1 ignored-labels filter ['wip'], got %v", repo1Filters.IgnoredLabels)
	}
}

func TestGetConfig_MissingRequiredInputs(t *testing.T) {
	testCases := []struct {
		name           string
		setupOptions   MinimalConfigOptions
		expectedErrMsg string
	}{
		{
			name: "missing github repository",
			setupOptions: MinimalConfigOptions{
				SkipGithubRepository: true,
			},
			expectedErrMsg: "required input GITHUB_REPOSITORY is not set",
		},
		{
			name: "missing github token",
			setupOptions: MinimalConfigOptions{
				SkipGithubToken: true,
			},
			expectedErrMsg: "required input github-token is not set",
		},
		{
			name: "missing slack bot token",
			setupOptions: MinimalConfigOptions{
				SkipSlackBotToken: true,
			},
			expectedErrMsg: "required input slack-bot-token is not set",
		},
		{
			name: "missing slack channel",
			setupOptions: MinimalConfigOptions{
				SkipSlackChannelName: true,
			},
			expectedErrMsg: "either slack-channel-id or slack-channel-name must be set",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			h.setupMinimalValidConfig(tc.setupOptions)

			_, err := config.GetConfig()
			if err == nil {
				t.Fatalf("Expected error, got nil")
			}
			if !strings.Contains(err.Error(), tc.expectedErrMsg) {
				t.Errorf("Expected error to contain '%s', got '%s'", tc.expectedErrMsg, err.Error())
			}
		})
	}
}

func TestMultipleRepositories(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()

	repositories := []string{"org1/repo1", "org2/repo2", "org3/repo3"}
	h.setInputList(config.InputGithubRepositories, repositories)

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	expectedRepos := h.createRepositories(repositories...)

	if len(cfg.Repositories) != len(expectedRepos) {
		t.Fatalf("Expected %d repositories, got %d", len(expectedRepos), len(cfg.Repositories))
	}

	for i, expectedRepo := range expectedRepos {
		repo := cfg.Repositories[i]
		if repo.GetPath() != expectedRepo.GetPath() {
			t.Errorf("Repository %d: expected path '%s', got '%s'", i, expectedRepo.GetPath(), repo.GetPath())
		}
		if repo.Owner != expectedRepo.Owner {
			t.Errorf("Repository %d: expected owner '%s', got '%s'", i, expectedRepo.Owner, repo.Owner)
		}
		if repo.Name != expectedRepo.Name {
			t.Errorf("Repository %d: expected name '%s', got '%s'", i, expectedRepo.Name, repo.Name)
		}
	}
}

func TestMultipleRepositories_WithInvalid(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	h.setInputList(config.InputGithubRepositories, []string{
		"org1/repo1",
		"invalid-repo", // This should cause an error
		"org3/repo3",
	})

	_, err := config.GetConfig()
	if err == nil {
		t.Fatalf("Expected error due to invalid repository, got nil")
	}
	expectedErrMsg := "invalid repositories input: invalid owner/repository format: invalid-repo"
	if !strings.Contains(err.Error(), expectedErrMsg) {
		t.Errorf("Expected error to contain '%s', got '%s'", expectedErrMsg, err.Error())
	}
}

func TestRepositoriesFallbackToDefault(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig(MinimalConfigOptions{SkipGithubRepository: true})
	h.setEnv(config.EnvGithubRepository, TestFallbackRepository)

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if len(cfg.Repositories) != 1 {
		t.Fatalf("Expected 1 repository, got %d", len(cfg.Repositories))
	}

	repo := cfg.Repositories[0]
	if repo.GetPath() != TestFallbackRepository {
		t.Errorf("Expected repository path '%s', got '%s'", TestFallbackRepository, repo.GetPath())
	}
	if repo.Owner != "fallback-org" {
		t.Errorf("Expected repository owner 'fallback-org', got '%s'", repo.Owner)
	}
	if repo.Name != "fallback-repo" {
		t.Errorf("Expected repository name 'fallback-repo', got '%s'", repo.Name)
	}
}

func TestGetConfig_InvalidRepository(t *testing.T) {
	testCases := []struct {
		name           string
		repository     string
		expectedErrMsg string
	}{
		{
			name:           "too many slashes",
			repository:     "org/repo/extra",
			expectedErrMsg: "invalid owner/repository format: org/repo/extra",
		},
		{
			name:           "missing repository name",
			repository:     "org/",
			expectedErrMsg: "owner or repository name cannot be empty in: org/",
		},
		{
			name:           "missing owner",
			repository:     "/repo",
			expectedErrMsg: "owner or repository name cannot be empty in: /repo",
		},
		{
			name:           "no slash",
			repository:     "invalid",
			expectedErrMsg: "invalid owner/repository format: invalid",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			h.setupMinimalValidConfig()
			h.setEnv(config.EnvGithubRepository, tc.repository)

			_, err := config.GetConfig()
			if err == nil {
				t.Fatalf("Expected error, got nil")
			}
			if !strings.Contains(err.Error(), tc.expectedErrMsg) {
				t.Errorf("Expected error to contain '%s', got '%s'", tc.expectedErrMsg, err.Error())
			}
		})
	}
}

func TestGetConfig_InvalidFilters(t *testing.T) {
	testCases := []struct {
		name           string
		setupFilters   func(*ConfigTestHelpers)
		expectedErrMsg string
	}{
		{
			name: "invalid global filters JSON",
			setupFilters: func(h *ConfigTestHelpers) {
				h.setInput(config.InputGlobalFilters, `{"invalid": "json"}`)
			},
			expectedErrMsg: "error reading input filters: unable to parse filters from",
		},
		{
			name: "conflicting global authors filters",
			setupFilters: func(h *ConfigTestHelpers) {
				h.setInput(config.InputGlobalFilters, `{"authors": ["alice"], "ignored-authors": ["bob"]}`)
			},
			expectedErrMsg: "cannot use both authors and ignored-authors filters at the same time",
		},
		{
			name: "conflicting global labels filters",
			setupFilters: func(h *ConfigTestHelpers) {
				h.setInput(config.InputGlobalFilters, `{"labels": ["feature"], "ignored-labels": ["feature"]}`)
			},
			expectedErrMsg: "labels filter cannot contain labels that are in ignored-labels filter",
		},
		{
			name: "invalid repository filters format",
			setupFilters: func(h *ConfigTestHelpers) {
				h.setInput(config.InputRepositoryFilters, "invalid-format")
			},
			expectedErrMsg: "error reading input repository-filters: invalid mapping format",
		},
		{
			name: "invalid repository filters JSON",
			setupFilters: func(h *ConfigTestHelpers) {
				h.setInput(config.InputRepositoryFilters, `repo1: {"invalid": "json"}`)
			},
			expectedErrMsg: "error parsing filters for repository repo1",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			h.setupMinimalValidConfig()
			tc.setupFilters(h)

			_, err := config.GetConfig()
			if err == nil {
				t.Fatalf("Expected error, got nil")
			}
			if !strings.Contains(err.Error(), tc.expectedErrMsg) {
				t.Errorf("Expected error to contain '%s', got '%s'", tc.expectedErrMsg, err.Error())
			}
		})
	}
}

func TestGetConfig_InvalidOldPRThreshold(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	h.setInput(config.InputOldPRThresholdHours, "not-a-number")

	_, err := config.GetConfig()
	if err == nil {
		t.Fatalf("Expected error, got nil")
	}
	expectedErrMsg := "error parsing input old-pr-threshold-hours as integer"
	if !strings.Contains(err.Error(), expectedErrMsg) {
		t.Errorf("Expected error to contain '%s', got '%s'", expectedErrMsg, err.Error())
	}
}

func TestGetConfig_Validation(t *testing.T) {
	testCases := []struct {
		name           string
		setupConfig    func(*ConfigTestHelpers)
		expectError    bool
		expectedErrMsg string
	}{
		{
			name: "valid config with channel name",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
			},
			expectError: false,
		},
		{
			name: "valid config with channel ID",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig(MinimalConfigOptions{SkipSlackChannelName: true})
				h.setInput(config.InputSlackChannelID, TestSlackChannelID)
			},
			expectError: false,
		},
		{
			name: "invalid config - no slack channel",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig(MinimalConfigOptions{SkipSlackChannelName: true})
			},
			expectError:    true,
			expectedErrMsg: "either slack-channel-id or slack-channel-name must be set",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			tc.setupConfig(h)

			cfg, err := config.GetConfig()

			if tc.expectError {
				if err == nil {
					t.Fatalf("Expected error, got nil")
				}
				if err.Error() != tc.expectedErrMsg {
					t.Errorf("Expected error '%s', got '%s'", tc.expectedErrMsg, err.Error())
				}
			} else {
				if err != nil {
					t.Fatalf("Expected no error, got: %v", err)
				}
				// Verify we got a valid config back
				if cfg.GithubToken == "" {
					t.Error("Expected GithubToken to be set")
				}
			}
		})
	}
}

func TestGetConfig_RepositoryValidation(t *testing.T) {
	testCases := []struct {
		name           string
		setupConfig    func(*ConfigTestHelpers)
		expectError    bool
		expectedErrMsg string
	}{
		{
			name: "valid - repository filters match existing repositories",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				h.setInputList(config.InputGithubRepositories, []string{"org/repo1", "org/repo2"})
				h.setInput(
					config.InputRepositoryFilters,
					`repo1: {"authors": ["alice"]}; org/repo2: {"labels": ["bug"]}`,
				)
			},
			expectError: false,
		},
		{
			name: "valid - empty filters",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
			},
			expectError: false,
		},
		{
			name: "valid - no duplicates with different organizations",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				h.setInputList(config.InputGithubRepositories, []string{
					"org1/repo1", "org1/repo2", "org2/repo1",
				})
			},
			expectError: false,
		},
		{
			name: "invalid - filter for non-existent repository",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				h.setInputList(config.InputGithubRepositories, []string{"org/repo1"})
				h.setInput(config.InputRepositoryFilters, `repo2: {"authors": ["alice"]}`)
			},
			expectError:    true,
			expectedErrMsg: "repository-filters contains entry for 'repo2' which does not match any repository",
		},
		{
			name: "invalid - multiple non-existent repository names in filters",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				h.setInputList(config.InputGithubRepositories, []string{"org/repo1"})
				h.setInput(config.InputRepositoryFilters, `repo2: {"authors": ["alice"]}; repo3: {"labels": ["bug"]}`)
			},
			expectError:    true,
			expectedErrMsg: "contains entry for", // Map iteration order is not deterministic
		},
		{
			name: "invalid - ambiguous identifier for repository in filters",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				h.setInputList(config.InputGithubRepositories, []string{"org1/same-repo", "org2/same-repo"})
				h.setInput(config.InputRepositoryFilters, `same-repo: {"authors": ["alice"]}`)
			},
			expectError:    true,
			expectedErrMsg: "repository-filters contains ambiguous entry for 'same-repo' which matches multiple repositories (needs owner/repo format)",
		},
		{
			name: "invalid - exact duplicate repositories",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				h.setInputList(config.InputGithubRepositories, []string{
					"org/repo1", "org/repo2", "org/repo1",
				})
			},
			expectError:    true,
			expectedErrMsg: "duplicate repository 'org/repo1' found in github-repositories",
		},
		{
			name: "invalid - multiple duplicates (reports first one)",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				h.setInputList(config.InputGithubRepositories, []string{
					"org/repo1", "org/repo2", "org/repo1", "org/repo2",
				})
			},
			expectError:    true,
			expectedErrMsg: "duplicate repository 'org/repo1' found in github-repositories",
		},
		{
			name: "valid - below repository limit",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				var repos []string
				for i := 1; i <= 5; i++ {
					repos = append(repos, fmt.Sprintf("org%d/repo%d", i, i))
				}
				h.setInputList(config.InputGithubRepositories, repos)
			},
			expectError: false,
		},
		{
			name: "valid - at repository limit",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				var repos []string
				for i := 1; i <= 30; i++ {
					repos = append(repos, fmt.Sprintf("org%d/repo%d", i, i))
				}
				h.setInputList(config.InputGithubRepositories, repos)
			},
			expectError: false,
		},
		{
			name: "invalid - exceeds repository limit",
			setupConfig: func(h *ConfigTestHelpers) {
				h.setupMinimalValidConfig()
				var repos []string
				for i := 1; i <= 31; i++ { // 31 exceeds the limit of 30
					repos = append(repos, fmt.Sprintf("org%d/repo%d", i, i))
				}
				h.setInputList(config.InputGithubRepositories, repos)
			},
			expectError:    true,
			expectedErrMsg: "too many repositories: maximum of 30 repositories allowed, got 31",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			tc.setupConfig(h)

			cfg, err := config.GetConfig()

			if tc.expectError {
				if err == nil {
					t.Fatalf("Expected error, got nil")
				}
				if !strings.Contains(err.Error(), tc.expectedErrMsg) {
					t.Errorf("Expected error to contain '%s', got '%s'", tc.expectedErrMsg, err.Error())
				}
			} else {
				if err != nil {
					t.Fatalf("Expected no error, got: %v", err)
				}
				// Verify we got a valid config back
				if cfg.GithubToken == "" {
					t.Error("Expected GithubToken to be set")
				}
			}
		})
	}
}

func TestConfigPrint(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig(MinimalConfigOptions{})

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Failed to get config: %v", err)
	}

	cfg.Print() // should not panic
}

func TestConfigPrint_MasksTokens(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupFullValidConfig()

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Failed to get config: %v", err)
	}

	var capturedOutput strings.Builder
	originalFlags := log.Flags()
	originalOutput := log.Writer()

	log.SetFlags(0)
	log.SetOutput(&capturedOutput)

	defer func() {
		log.SetFlags(originalFlags)
		log.SetOutput(originalOutput)
	}()

	cfg.Print()

	output := capturedOutput.String()

	if strings.Contains(output, TestGithubToken) {
		t.Error("GitHub token should be masked, but actual token found in output")
	}
	if strings.Contains(output, TestGithubTokenForState) {
		t.Error("GitHub token for state should be masked, but actual token found in output")
	}
	if strings.Contains(output, TestSlackBotToken) {
		t.Error("Slack bot token should be masked, but actual token found in output")
	}

	if !strings.Contains(output, `"GithubToken": "`+TestMaskedToken+`"`) {
		t.Errorf("Expected masked GitHub token '%s' not found in output", TestMaskedToken)
	}
	if !strings.Contains(output, `"SlackBotToken": "`+TestMaskedToken+`"`) {
		t.Errorf("Expected masked Slack bot token '%s' not found in output", TestMaskedToken)
	}
	if !strings.Contains(output, TestSlackChannelName) {
		t.Error("Expected slack channel name to be present in output")
	}
}

func TestGetConfig_RunMode_DefaultsToPost(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()

	cfg, err := config.GetConfig()
	if err != nil {
		// Use Fatalf to ensure immediate test failure with context
		t.Fatalf("Expected no error, got: %v", err)
	}
	if cfg.RunMode != "post" {
		// Validate default when input absent
		t.Errorf("Expected RunMode 'post' by default, got '%s'", cfg.RunMode)
	}
}

func TestGetConfig_RunMode_ParsedCorrectly(t *testing.T) {
	testCases := []struct {
		name     string
		inputVal string
	}{
		{name: "post", inputVal: "post"},
		{name: "update", inputVal: "update"},
	}

	for _, tc := range testCases {
		// Table-driven scenarios for valid run modes
		t.Run(tc.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			h.setupMinimalValidConfig()
			h.setInput(config.InputRunMode, tc.inputVal)

			// state-artifact-name is required when run-mode is update
			if tc.inputVal == "update" {
				h.setInput(config.InputStateArtifactName, TestStateArtifactName)
			}

			cfg, err := config.GetConfig()
			if err != nil {
				// Fail if parsing fails for valid modes
				t.Fatalf("Expected no error, got: %v", err)
			}
			if string(cfg.RunMode) != tc.inputVal {
				t.Errorf("Expected RunMode '%s', got '%s'", tc.inputVal, cfg.RunMode)
			}
		})
	}
}

func TestGetConfig_RunMode_Invalid(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	h.setInput(config.InputRunMode, "invalid-mode")

	_, err := config.GetConfig()
	if err == nil {
		// Expect failure for unsupported mode values
		t.Fatalf("Expected error for invalid run mode, got nil")
	}
	if !strings.Contains(err.Error(), "invalid run mode") {
		// Confirm error message includes context
		t.Errorf("Expected error to mention 'invalid run mode', got '%s'", err.Error())
	}
}

func TestGetConfig_StateArtifactName_ValidWhenProvided(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	h.setInput(config.InputStateArtifactName, "test-artifact")

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Expected no error, got '%v'", err)
	}
	if cfg.StateArtifactName != "test-artifact" {
		t.Errorf("Expected StateArtifactName to be 'test-artifact', got '%s'", cfg.StateArtifactName)
	}
}

func TestGetConfig_StateArtifactName_EmptyWhenNotProvided(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Expected no error, got '%v'", err)
	}
	if cfg.StateArtifactName != "" {
		t.Errorf("Expected StateArtifactName to be empty, got '%s'", cfg.StateArtifactName)
	}
}

func TestGetConfig_StateArtifactName_RequiredForUpdateMode(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	h.setInput(config.InputRunMode, "update")

	_, err := config.GetConfig()
	if err == nil {
		t.Fatalf("Expected error when state-artifact-name is missing for update mode, got nil")
	}
	expectedErrMsg := "state-artifact-name is required when run mode is 'update'"
	if !strings.Contains(err.Error(), expectedErrMsg) {
		t.Errorf("Expected error to contain '%s', got '%s'", expectedErrMsg, err.Error())
	}
}

func TestGetConfig_StateArtifactName_ValidForUpdateMode(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	h.setInput(config.InputRunMode, "update")
	h.setInput(config.InputStateArtifactName, "my-state-artifact")

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Expected no error when state-artifact-name is provided for update mode, got '%v'", err)
	}
	if cfg.StateArtifactName != "my-state-artifact" {
		t.Errorf("Expected StateArtifactName to be 'my-state-artifact', got '%s'", cfg.StateArtifactName)
	}
}

func TestGetConfig_StateFilePath_Default(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	expectedPath := "pr-slack-reminder-state.json"
	if cfg.StateFilePath != expectedPath {
		t.Errorf("Expected default StateFilePath '%s', got '%s'", expectedPath, cfg.StateFilePath)
	}
}

func TestGetConfig_StateFilePath_Custom(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	custom := "custom/path/state.json"
	h.setEnv(config.EnvStateFilePath, custom)

	cfg, err := config.GetConfig()
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}
	if cfg.StateFilePath != custom {
		t.Errorf("Expected custom StateFilePath '%s', got '%s'", custom, cfg.StateFilePath)
	}
}

func TestConfig_GetFiltersForRepository(t *testing.T) {
	testCases := []struct {
		name              string
		globalFilters     config.Filters
		repositoryFilters map[string]config.Filters
		repository        string
		expectedAuthors   []string
		expectedLabels    []string
	}{
		{
			name: "no repository-specific filters - returns global",
			globalFilters: config.Filters{
				Authors: []string{"global-author"},
				Labels:  []string{"global-label"},
			},
			repositoryFilters: map[string]config.Filters{},
			repository:        "test-org/test-repo",
			expectedAuthors:   []string{"global-author"},
			expectedLabels:    []string{"global-label"},
		},
		{
			name: "match by full path",
			globalFilters: config.Filters{
				Authors: []string{"global-author"},
			},
			repositoryFilters: map[string]config.Filters{
				"test-org/test-repo": {
					Authors: []string{"path-specific-author"},
					Labels:  []string{"path-specific-label"},
				},
			},
			repository:      "test-org/test-repo",
			expectedAuthors: []string{"path-specific-author"},
			expectedLabels:  []string{"path-specific-label"},
		},
		{
			name: "match by repository name only",
			globalFilters: config.Filters{
				Authors: []string{"global-author"},
			},
			repositoryFilters: map[string]config.Filters{
				"test-repo": {
					Authors: []string{"name-specific-author"},
					Labels:  []string{"name-specific-label"},
				},
			},
			repository:      "test-org/test-repo",
			expectedAuthors: []string{"name-specific-author"},
			expectedLabels:  []string{"name-specific-label"},
		},
		{
			name: "full path takes precedence over name",
			globalFilters: config.Filters{
				Authors: []string{"global-author"},
			},
			repositoryFilters: map[string]config.Filters{
				"test-repo": {
					Authors: []string{"name-match-author"},
				},
				"test-org/test-repo": {
					Authors: []string{"full-path-author"},
					Labels:  []string{"full-path-label"},
				},
			},
			repository:      "test-org/test-repo",
			expectedAuthors: []string{"full-path-author"},
			expectedLabels:  []string{"full-path-label"},
		},
		{
			name: "no match - fallback to global filters",
			globalFilters: config.Filters{
				Authors: []string{"fallback-author"},
				Labels:  []string{"fallback-label"},
			},
			repositoryFilters: map[string]config.Filters{
				"other-repo": {
					Authors: []string{"other-author"},
				},
			},
			repository:      "test-org/test-repo",
			expectedAuthors: []string{"fallback-author"},
			expectedLabels:  []string{"fallback-label"},
		},
		{
			name:              "empty filters everywhere",
			globalFilters:     config.Filters{},
			repositoryFilters: map[string]config.Filters{},
			repository:        "test-org/test-repo",
			expectedAuthors:   []string(nil),
			expectedLabels:    []string(nil),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			repo := h.createRepository(tc.repository)

			cfg := config.Config{
				GlobalFilters:     tc.globalFilters,
				RepositoryFilters: tc.repositoryFilters,
			}

			actualFilters := cfg.GetFiltersForRepository(repo)

			if len(actualFilters.Authors) != len(tc.expectedAuthors) {
				t.Errorf("Expected authors length %d, got %d", len(tc.expectedAuthors), len(actualFilters.Authors))
			}
			for i, expectedAuthor := range tc.expectedAuthors {
				if i >= len(actualFilters.Authors) || actualFilters.Authors[i] != expectedAuthor {
					t.Errorf("Expected author[%d] '%s', got '%s'", i, expectedAuthor, actualFilters.Authors[i])
				}
			}

			if len(actualFilters.Labels) != len(tc.expectedLabels) {
				t.Errorf("Expected labels length %d, got %d", len(tc.expectedLabels), len(actualFilters.Labels))
			}
			for i, expectedLabel := range tc.expectedLabels {
				if i >= len(actualFilters.Labels) || actualFilters.Labels[i] != expectedLabel {
					t.Errorf("Expected label[%d] '%s', got '%s'", i, expectedLabel, actualFilters.Labels[i])
				}
			}
		})
	}
}

func TestGetConfig_PRTrackerCanvasLink(t *testing.T) {
	tests := []struct {
		name        string
		link        string
		expectedID  string
		expectError bool
	}{
		{
			name:       "canvas link as copied from Slack",
			link:       "https://hellej.slack.com/docs/T08SGDGNB2B/F0BMEPVR1DL",
			expectedID: "F0BMEPVR1DL",
		},
		{
			name:       "trailing slash",
			link:       "https://hellej.slack.com/docs/T08SGDGNB2B/F0BMEPVR1DL/",
			expectedID: "F0BMEPVR1DL",
		},
		{
			name:       "query parameters",
			link:       "https://hellej.slack.com/docs/T08SGDGNB2B/F0BMEPVR1DL?focus_section_id=temp%3AC%3A123",
			expectedID: "F0BMEPVR1DL",
		},
		{
			name:       "trailing title slug",
			link:       "https://hellej.slack.com/docs/T08SGDGNB2B/F0BMEPVR1DL/pr-tracker-canvas",
			expectedID: "F0BMEPVR1DL",
		},
		{
			name:       "http scheme",
			link:       "http://hellej.slack.com/docs/T08SGDGNB2B/F0BMEPVR1DL",
			expectedID: "F0BMEPVR1DL",
		},
		{
			name:        "unrelated URL",
			link:        "https://example.com/some/page",
			expectError: true,
		},
		{
			name:        "Slack file link",
			link:        "https://hellej.slack.com/files/T08SGDGNB2B/F0BMEPVR1DL/some_file",
			expectError: true,
		},
		{
			name:        "bare canvas ID",
			link:        "F0BMEPVR1DL",
			expectError: true,
		},
		{
			name:        "link without scheme",
			link:        "hellej.slack.com/docs/T08SGDGNB2B/F0BMEPVR1DL",
			expectError: true,
		},
		{
			name:        "link truncated before the canvas ID",
			link:        "https://hellej.slack.com/docs/T08SGDGNB2B",
			expectError: true,
		},
		{
			name:       "unset input disables the feature",
			link:       "",
			expectedID: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			h.setupMinimalValidConfig()
			h.setInput(config.InputPRTrackerCanvasLink, tt.link)

			cfg, err := config.GetConfig()

			if tt.expectError {
				if err == nil {
					t.Fatalf("Expected error for link '%s', got none", tt.link)
				}
				for _, expectedInError := range []string{
					"slack.com/docs/", "Copy link", config.InputPRTrackerCanvasLink,
				} {
					if !strings.Contains(err.Error(), expectedInError) {
						t.Errorf("Expected error to contain '%s', got: %v", expectedInError, err)
					}
				}
				return
			}

			if err != nil {
				t.Fatalf("Expected no error, got: %v", err)
			}
			if cfg.PRTrackerCanvasID != tt.expectedID {
				t.Errorf("Expected PRTrackerCanvasID '%s', got '%s'", tt.expectedID, cfg.PRTrackerCanvasID)
			}
		})
	}
}

func TestGetConfig_CollapsePRsFromAuthors(t *testing.T) {
	tests := []struct {
		name     string
		input    *string
		expected []string
	}{
		{name: "unset input applies no default", input: nil, expected: []string{}},
		{name: "explicitly empty input collapses nothing", input: new(""), expected: []string{}},
		{
			name:     "semicolon separated",
			input:    new("dependabot[bot]; renovate[bot]"),
			expected: []string{"dependabot[bot]", "renovate[bot]"},
		},
		{
			name:     "newline separated",
			input:    new("dependabot[bot]\nrenovate[bot]\n"),
			expected: []string{"dependabot[bot]", "renovate[bot]"},
		},
		{
			name:     "empty item between separators is dropped",
			input:    new("dependabot[bot];;renovate[bot]"),
			expected: []string{"dependabot[bot]", "renovate[bot]"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			h.setupMinimalValidConfig()
			if tt.input != nil {
				h.setInput(config.InputCollapsePRsFromAuthors, *tt.input)
			}

			cfg, err := config.GetConfig()
			if err != nil {
				t.Fatalf("Expected no error, got: %v", err)
			}
			if !slices.Equal(cfg.ContentInputs.CollapsePRsFromAuthors, tt.expected) {
				t.Errorf("Expected CollapsePRsFromAuthors %q, got %q", tt.expected, cfg.ContentInputs.CollapsePRsFromAuthors)
			}
		})
	}
}

func TestGetConfig_ShowMergedPRsInMessage(t *testing.T) {
	tests := []struct {
		name     string
		input    *string
		expected bool
	}{
		{name: "unset input shows the section", input: nil, expected: true},
		{name: "explicitly empty input shows the section", input: new(""), expected: true},
		{name: "false hides the section", input: new("false"), expected: false},
		{name: "true shows the section", input: new("true"), expected: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			h.setupMinimalValidConfig()
			if tt.input != nil {
				h.setInput(config.InputShowMergedPRsInMessage, *tt.input)
			}

			cfg, err := config.GetConfig()
			if err != nil {
				t.Fatalf("Expected no error, got: %v", err)
			}
			if cfg.ContentInputs.ShowMergedPRsInMessage != tt.expected {
				t.Errorf("Expected ShowMergedPRsInMessage %v, got %v", tt.expected, cfg.ContentInputs.ShowMergedPRsInMessage)
			}
		})
	}
}

func TestGetConfig_ShowMergedPRsInMessage_Invalid(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	h.setInput(config.InputShowMergedPRsInMessage, "sometimes")

	_, err := config.GetConfig()

	if !errors.Is(err, strconv.ErrSyntax) {
		t.Errorf("Expected an error wrapping strconv.ErrSyntax, got %v", err)
	}
}

func TestGetConfig_ShowAssigneesAsAuthors(t *testing.T) {
	tests := []struct {
		name     string
		input    *string
		expected bool
	}{
		{name: "unset input is off", input: nil, expected: false},
		{name: "explicitly empty input is off", input: new(""), expected: false},
		{name: "true", input: new("true"), expected: true},
		{name: "false", input: new("false"), expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			h.setupMinimalValidConfig()
			if tt.input != nil {
				h.setInput(config.InputShowAssigneesAsAuthors, *tt.input)
			}

			cfg, err := config.GetConfig()
			if err != nil {
				t.Fatalf("Expected no error, got: %v", err)
			}
			if cfg.ContentInputs.ShowAssigneesAsAuthors != tt.expected {
				t.Errorf("Expected ShowAssigneesAsAuthors %v, got %v", tt.expected, cfg.ContentInputs.ShowAssigneesAsAuthors)
			}
		})
	}
}

func TestGetConfig_ShowAssigneesAsAuthors_Invalid(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	h.setInput(config.InputShowAssigneesAsAuthors, "sometimes")

	_, err := config.GetConfig()

	if !errors.Is(err, strconv.ErrSyntax) {
		t.Errorf("Expected an error wrapping strconv.ErrSyntax, got %v", err)
	}
}

func TestGetConfig_ShowMergeStatsInMessage(t *testing.T) {
	tests := []struct {
		name     string
		input    *string
		expected *bool
	}{
		{name: "unset input leaves the choice to the run", input: nil, expected: nil},
		{name: "explicitly empty input leaves the choice to the run", input: new(""), expected: nil},
		{name: "true", input: new("true"), expected: new(true)},
		{name: "false", input: new("false"), expected: new(false)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newConfigTestHelpers(t)
			h.setupMinimalValidConfig()
			if tt.input != nil {
				h.setInput(config.InputShowMergeStatsInMessage, *tt.input)
			}

			cfg, err := config.GetConfig()
			if err != nil {
				t.Fatalf("Expected no error, got: %v", err)
			}
			if !reflect.DeepEqual(cfg.ContentInputs.ShowMergeStatsInMessage, tt.expected) {
				t.Errorf("Expected ShowMergeStatsInMessage %v, got %v",
					describeOptionalBool(tt.expected), describeOptionalBool(cfg.ContentInputs.ShowMergeStatsInMessage))
			}
		})
	}
}

func describeOptionalBool(value *bool) string {
	if value == nil {
		return "unset"
	}
	return strconv.FormatBool(*value)
}

func TestGetConfig_ShowMergeStatsInMessage_Invalid(t *testing.T) {
	h := newConfigTestHelpers(t)
	h.setupMinimalValidConfig()
	h.setInput(config.InputShowMergeStatsInMessage, "mondays")

	_, err := config.GetConfig()

	if !errors.Is(err, strconv.ErrSyntax) {
		t.Errorf("Expected an error wrapping strconv.ErrSyntax, got %v", err)
	}
}
