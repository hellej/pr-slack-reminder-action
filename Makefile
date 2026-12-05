TEST=go test -race ./... ./.github/scripts/...
GO_BUILD=go build -ldflags="-s -w"
MAIN_GO=./cmd/pr-slack-reminder
COMMIT_HASH := $(shell git rev-parse --short=10 HEAD)
SNAPSHOT_PACKAGES=./cmd/pr-slack-reminder ./internal/canvasbuilder
SNAPSHOT_DIRS=cmd/pr-slack-reminder/testdata internal/canvasbuilder/testdata
SEMVER =
# Dev tools are pinned in tools/go.mod, kept apart from the action binary's go.mod
GO_TOOL=go tool -modfile=tools/go.mod

.DEFAULT_GOAL := help

help: ## List the targets
	@grep -E '^[a-zA-Z0-9_-]+:.*## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*## "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'

test: test-workflow-scripts ## Run all tests, including .github/scripts/
	$(TEST)

test-workflow-scripts: ## Run the Python tests of the scripts the repo's own workflows run, not of the action
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s .github/scripts/unreleasedchanges

check-fmt: ## Fail if any file needs gofmt
	@set -e; \
	unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt needs to run on:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

check-vet: ## Run go vet over ./... and .github/scripts/
	go vet ./... ./.github/scripts/...

check-dead-code: ## Fail if deadcode finds an unreachable function under ./cmd/...
	@set -e; \
	findings=$$($(GO_TOOL) deadcode ./cmd/...); \
	if [ -n "$$findings" ]; then \
		echo "unreachable functions:"; \
		echo "$$findings"; \
		exit 1; \
	fi

check-vulnerabilities: ## Run govulncheck ./...
	$(GO_TOOL) govulncheck ./...

check-style: ## Fail on style breaches in docs and Go comments, broken references, map names or missing specs
	./.github/scripts/check-style.sh

# FILE is a PR description, such as .local/pr/<branch>.md. MCP=1 also checks link URL lengths. See the pr skill
check-pr-description: ## Check a PR description: make check-pr-description FILE=<path>
	@failed=0; \
	go run ./.github/scripts/checkprdescription $(if $(filter 1,$(MCP)),-mcp) $(FILE) || failed=1; \
	broken_references=$$(go run ./.github/scripts/checkreferences -pr-description $(FILE)) || failed=1; \
	if [ -n "$$broken_references" ]; then echo "$$broken_references"; failed=1; fi; \
	exit $$failed

lint: check-fmt check-vet check-dead-code check-vulnerabilities check-style ## Run every check-* target except check-pr-description

install-hooks: ## Point git at githooks/, a pre-commit hook running the format, vet, style and input checks
	git config core.hooksPath githooks

clean-test-cache: ## Clear the Go test and build caches
	go clean -testcache
	go clean -cache
	@echo "Cleared Go test and build caches"

update-test-snapshots: ## Re-record the Slack, state and canvas snapshots and the canvas builder's golden files
	go test $(SNAPSHOT_PACKAGES) -count=1 -update-snapshots
	@git add -N $(SNAPSHOT_DIRS) && git diff --stat -- $(SNAPSHOT_DIRS)

test-with-coverage: clean-test-cache test-workflow-scripts ## Run all tests with a Go coverage report, clearing the cache first
	$(TEST) -coverprofile=coverage.out -covermode=atomic -coverpkg=./cmd/...,./internal/...
	go tool cover -func=coverage.out

publish-code-coverage: ## Upload coverage.out to Coveralls (CI)
	$(GO_TOOL) goveralls -coverprofile=coverage.out -service=github

run: ## Run locally, with inputs passed as env vars (see the target)
	env \
	'GITHUB_REPOSITORY=$(GITHUB_REPOSITORY)' \
	'INPUT_GITHUB-TOKEN=$(INPUT_GITHUB_TOKEN)' \
	'INPUT_SLACK-BOT-TOKEN=$(INPUT_SLACK_BOT_TOKEN)' \
	'INPUT_RUN-MODE=$(INPUT_RUN_MODE)' \
	'INPUT_STATE-ARTIFACT-NAME=$(INPUT_STATE_ARTIFACT_NAME)' \
	'INPUT_GITHUB-REPOSITORIES=$(INPUT_GITHUB_REPOSITORIES)' \
	'INPUT_SLACK-CHANNEL-NAME=$(INPUT_SLACK_CHANNEL_NAME)' \
	'INPUT_GITHUB-USER-SLACK-USER-ID-MAPPING=$(INPUT_GITHUB_USER_SLACK_USER_ID_MAPPING)' \
	'INPUT_OLD-PR-THRESHOLD-HOURS=$(INPUT_OLD_PR_THRESHOLD_HOURS)' \
	'INPUT_NO-PRS-MESSAGE=$(INPUT_NO_PRS_MESSAGE)' \
	'INPUT_GROUP-BY-REPOSITORY=$(INPUT_GROUP_BY_REPOSITORY)' \
	go run $(MAIN_GO)

build-darwin-amd64: ## Build the macOS amd64 binary into dist/
	env GOOS=darwin GOARCH=amd64 $(GO_BUILD) -o dist/main-darwin-amd64-$(COMMIT_HASH) $(MAIN_GO)

build-darwin-arm64: ## Build the macOS arm64 binary into dist/
	env GOOS=darwin GOARCH=arm64 $(GO_BUILD) -o dist/main-darwin-arm64-$(COMMIT_HASH) $(MAIN_GO)

build-linux-amd64: ## Build the Linux amd64 binary into dist/
	env GOOS=linux GOARCH=amd64 $(GO_BUILD) -o dist/main-linux-amd64-$(COMMIT_HASH) $(MAIN_GO)

build-linux-arm64: ## Build the Linux arm64 binary into dist/
	env GOOS=linux GOARCH=arm64 $(GO_BUILD) -o dist/main-linux-arm64-$(COMMIT_HASH) $(MAIN_GO)

update-invoke-binary-targets: ## Pin invoke-binary.js to the current commit's binaries
	@echo "Updating executable versions to $(COMMIT_HASH) in invoke-binary.js"
	@case "$$(uname)" in \
		Darwin) sed -i '' "s|^const VERSION = '.*'|const VERSION = '$(COMMIT_HASH)'|" ./invoke-binary.js ;; \
		*) sed -i "s|^const VERSION = '.*'|const VERSION = '$(COMMIT_HASH)'|" ./invoke-binary.js ;; \
	esac

build: ## Build the Linux binaries into dist/ and pin invoke-binary.js to them
	rm -rf dist/*
	make build-linux-amd64
	make build-linux-arm64
	make update-invoke-binary-targets

release-tag: ## Push a new version tag and move the major tag: make release-tag SEMVER=[patch|minor|major]
	@if [ -z "$(SEMVER)" ]; then \
		echo "Usage: make release-tag SEMVER=[patch|minor|major]"; \
		exit 1; \
	fi; \
	./create-release-tag.sh $(SEMVER)

draft-release: ## Draft a GitHub release of the latest tag (local, via gh)
	./create-draft-release.sh
