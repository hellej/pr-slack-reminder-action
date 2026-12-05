# AGENTS.md

GitHub Action written in Go that fetches open PRs from GitHub repositories and sends or updates a Slack reminder listing them.

## Purpose

Improve a software team's development velocity and flow.

- Listing PRs so they get reviewed and merged is the current means, not the goal
- Anything else that removes friction from the team's flow is in scope
- Favour signal over noise: every notification interrupts the team, so it must earn the interruption
- When planning or implementing, weigh changes against this goal, and propose new ideas serving it

## Reference Deployment

One known setup as an example. It's not the only supported one. Use it to weigh a change against [§ Purpose](#purpose), never to drop support for setups it doesn't cover.

Most users run the action on private repositories. Docs and examples assume a private repository: a significant public-only difference is an optional side note.

- One team, one Slack channel, no one outside the team in it. Every member both authors and reviews PRs
- A monorepo the team owns, plus PRs the team has open in repos owned by others
- The repositories are mostly private. A change that reads a new GitHub field is checked against a private repository, never only a public one
- 0 to 8 open PRs at a time. A weekly Dependabot batch adds ~5 at once
- A draft PR with recent activity is a real WIP signal. A quiet one is just left open
- Human approval gates merges: every PR needs an approving review from a human other than its author, bot-authored PRs included
- Bot accounts post review comments on every commit, so bot activity never counts as human review and never moves a PR out of "waiting for review"
- A daily scheduled `post` at 09:00, plus event-driven `update` runs on PR, review, comment and push events
- The PR tracker canvas runs alongside the message as the persistent live view

## GitHub API Budget

- Target: a run over 20 open PRs costs at most 80 GraphQL points, so 60 runs an hour fit in a token's 5,000-point hourly limit
  - Now about 30: about 1 point per enriched PR, plus 1 per repository for each listing. See [third-party-facts.md § The GraphQL cost formula overestimated a search, but matches the enrichment query's logged cost of about 1 per PR: read `rateLimit.cost`](docs/third-party-facts.md#the-graphql-cost-formula-overestimated-a-search-but-matches-the-enrichment-querys-logged-cost-of-about-1-per-pr-read-ratelimitcost-2026-10-03). The required check status fetch is not in that figure: it adds one request per 25 approved PRs. A Build E2E log showed a request of one PR costing 1 point. The cost at 25 PRs is not read yet
- The limit is shared: `GITHUB_TOKEN`'s with the whole repository, a personal token's with everything its owner runs
- Adding or widening a workflow trigger is the user's call: ask first. An event firing for every commit, such as `workflow_run` completed, multiplies the runs an hour
- A change to a GraphQL query compares `rateLimit.cost` in the Build E2E job log against the last run on `main`, and states the difference in its plan or PR

## Output Style

Applies to all agent output: chat answers, docstrings, plans, and text written to project files (docs, plans, skills, AGENTS.md).

- Use plain, simple words. Keep answers short and direct
- Prefer bullet points over prose
- Prefer short bullet points over long ones
- Avoid filler words
- Avoid duplication and overlap with what's already said or written
- Avoid dashes as punctuation. Use a comma, a colon, or a new sentence
- Short never beats unambiguous: a reader without the code must get one meaning
- Say it plainly: of two sentences with the same meaning, pick the one you'd say to a colleague

### Examples

Don't add trailing justification for an obvious rule:

- ✗ `Return an error instead of calling os.Exit, so callers can decide what to do.`
- ✓ `Return an error instead of calling os.Exit.`

Don't restate the rule as its own reason (circular justification):

- ✗ `The mock goes in testhelpers/ rather than the package under test, because testhelpers/ is where shared mocks live.`
- ✓ `The mock goes in testhelpers/.`

Don't let a sentence's second half restate its first:

- ✗ `Evidence from this run only, and nothing that would fit any run.`
- ✓ `Evidence from this run only.`

Don't frame before saying the thing (meta framing):

- ✗ `One thing worth calling out before the details: the 2-month cutoff is hardcoded.`
- ✓ `The 2-month cutoff is hardcoded.`

Don't narrate how you found the answer, when the route doesn't change how much to trust it:

- ✗ `I went through the config package and checked each call site, and can confirm the input is unused.`
- ✓ `The input is unused.`

Do name the source when it does change how much to trust it, third-party APIs above all:

- ✗ `EditCanvas takes a CanvasID and a list of changes.`
- ✓ `EditCanvas takes a CanvasID and a list of changes (slack-go v0.27.0 source).`

Don't stack hedges:

- ✗ `This should probably work in most cases, though it may be worth verifying.`
- ✓ `Unverified: whether Slack rejects payloads over the 50-block limit.`

Don't open a sentence with a modifier that describes something other than its subject:

- ✗ `Grouped by repository, each section carries a sub-heading.`
- ✓ `When grouped by repository, each section carries a sub-heading.`

Don't use a pronoun when an earlier noun in the same sentence could equally be its antecedent:

- ✗ `...every PR in the tracked set, plus the newest 3 entries of the fetch that are not already in it`
- ✓ `...every PR in the tracked set, plus the newest 3 entries of the fetch not already in that set`

Don't leave a trailing clause to imply what it changes:

- ✗ `...is the new stats' time, else the loaded state's, a failed fetch included`
- ✓ `...is the new stats' time, else the loaded state's. A failed stats fetch keeps the loaded time too`

Don't write a sentence stiffer than you'd say it:

- ✗ `The implement loop sends a medium Fix to the implementer, and any medium Fix holds back a PASS`
- ✓ `A medium Fix goes to the implementer and blocks a PASS`

Don't use a bare noun when two of its kind exist, or a count that doesn't add up:

- ✗ `A failed fetch leaves them out` / `At most 50 blocks: capped at 48, plus the line`
- ✓ `A failed stats fetch leaves the merge stats out` / `At most 50 blocks: 48 content blocks, the line and the staleness warning`

## References

- Markdown files and code comments link a heading: `[AGENTS.md § Testing](AGENTS.md#testing)`. A path is relative to the file holding the link
  - A heading of the same Markdown file: `[§ Oddities](#oddities)`. A code comment names the target file too: `[state.spec.md § Oddities](state.spec.md#oddities)`
  - A skill or agent goes by its name: `[plan skill § Structure](.agents/skills/plan/SKILL.md#structure)`, `[reviewer agent § Verify, Don't Trust](.agents/agents/reviewer.md#verify-dont-trust)`
  - Facts file: `[third-party-facts.md § <full heading, date left out>](docs/third-party-facts.md#<anchor>)`
  - A plain pointer only for a bold label, which has no anchor: `AGENTS.md § <bold label>`
  - `README.md` may use free text: `[tips](#-tips)`
- Anywhere: `` the `coding` skill ``, `` `internal/state/` ``, `` `make test` ``
- `make check-style` checks these. What it skips: [checkreferences.spec.md](.github/scripts/checkreferences/checkreferences.spec.md)

## README

- Keep it short. Let the example screenshots show the behaviour
- Explain only what a user can't see in them or guess: setup, inputs, and "hidden features" such as `/snooze`
- Edge cases and section rules go in the package specs, not the README

## Releasing

- Release procedure: [.agents/skills/release/SKILL.md](.agents/skills/release/SKILL.md)

## Package Specs

- Each Go package under `internal/` has a `<package>.spec.md` describing its current behaviour, non-goals, and oddities. Read it before reading the package's source, plus any related package's spec needed to understand how a change fits
- `cmd/pr-slack-reminder` has one too, [run.spec.md](cmd/pr-slack-reminder/run.spec.md), covering the run orchestration in `run.go`, `canvas.go` and `annotations.go`
- `.github/scripts/checkreferences/`, `.github/scripts/checkprdescription/` and `.github/scripts/unreleasedchanges/` have one too: [checkreferences.spec.md](.github/scripts/checkreferences/checkreferences.spec.md), [checkprdescription.spec.md](.github/scripts/checkprdescription/checkprdescription.spec.md), [unreleasedchanges.spec.md](.github/scripts/unreleasedchanges/unreleasedchanges.spec.md)
- The root `retry.sh`, used by the release workflow's pushes, has one too: [retry.spec.md](retry.spec.md)
- Writing/updating procedure: [.agents/skills/spec-writer/SKILL.md](.agents/skills/spec-writer/SKILL.md)
- Update a package's spec file whenever its behaviour changes, in the same change
  - A rough edge you knowingly leave, because the fix would need significant complexity for a rare case, goes in the spec's **Oddities** section
- `make check-style` fails when a package directory has no spec file
- A `git commit` with staged `internal/**/*.go` or `cmd/pr-slack-reminder/**/*.go` changes but no staged spec update triggers a non-blocking reminder (`.claude/hooks/check-spec-sync.sh`): safe to proceed if the change was a pure refactor

## Third-party Facts

- [docs/third-party-facts.md](docs/third-party-facts.md) records what past work confirmed about external APIs and libraries, each entry with its source
- Grep its `##` headings before verifying such a claim yourself. Each heading carries the whole claim, so read a body only when it bears on your work
- Add to it whenever you confirm such a fact, or rule an approach out
  - File only what outlives the task: a method's shape, a scope, a limit. Dead ends above all: nothing else records them
- Plans and code may cite an entry by its heading, per [§ References](#references), or the source it names

## Third-party Tools

- Pin every third-party tool and action to an immutable reference. Never `@latest` or a moving tag
  - GitHub Actions: the full commit SHA, with the version in a trailing comment
  - Go dev tools: `tool` directives in `tools/go.mod`, a module apart from the action binary's `go.mod`. `tools/go.sum` hashes lock the versions
  - Add one with `go get -modfile=tools/go.mod -tool <package>@<version>`, run it with `go tool -modfile=tools/go.mod <tool>` (`GO_TOOL` in the Makefile)
- Dependabot updates the pins weekly. A new Go tool also needs an `allow` entry in `.github/dependabot.yml`. See [third-party-facts.md § Dependabot skips Go tool directive modules unless allow-listed](docs/third-party-facts.md#dependabot-skips-go-tool-directive-modules-unless-allow-listed-2026-09-26)

## Git

- Never amend commits or force push
- Work on `main` by default. Branch only if the user asks for a branch or mentions a PR
- Before starting a change, fetch and bring the branch up to date with `origin/main`: `git pull --ff-only` on `main`, `git merge origin/main` on a feature branch
- Merge the latest `main` into a feature branch before each push and before its PR merges. Resolve conflicts, never rebase
- Open a PR with [.agents/skills/pr/SKILL.md](.agents/skills/pr/SKILL.md)
- Stage only the files for the task you were given. Another agent may have unrelated work
  in the same working tree, so never use `git add -A` or `git commit -a`
- Commit with an explicit pathspec: `git commit -m "..." -- <paths>`. The index is shared too, so a bare `git commit` takes what another agent staged
  - `.claude/hooks/require-commit-pathspec.sh` blocks a `git commit` without one

## Code Style

- **Readability > Speed:** Data sets are tiny; never trade clarity for execution speed or micro-optimizations.
- **KISS, YAGNI, & Avoid Hasty Abstractions (AHA):** Implement only what is required right now. Prefer concrete types and minor duplication over speculative wrappers, single-use interfaces, or generic helpers built for callers that don't exist yet.
- **Simple means easy to read, not fewest functions or lines added or changed:** Small refactors in (and near) the code the change touches are in scope, whether for readability, maintainability or ease of change, e.g.:
  - Extract a helper that explicitly names a step or a pattern the function repeats inline, even with just one caller
  - A function doing several steps often reads best when those steps are named (vs imperative code blocks)
  - Rename to a clearer name, even one only slightly more explicit
  - Inline an indirection that hides nothing
  - Flip a negated condition, or reorder so the function reads top-down
  - Split a function doing two jobs
  - Drop a parameter, branch or field no caller needs any more
- **Intent-driven naming over comments:** Names must reveal *why* a variable or function exists (e.g., `activeSubscribers` over `filteredUsers`). If code feels complex enough to need a comment, refactor and/or rename instead. A long descriptive name is better than a short enigmatic name. A long descriptive name is better than a long descriptive comment.
  - Name a UI element by what it shows: `updateTimeFooter`, not `liveFooter`. Don't put an adjective before a noun it doesn't describe: the edit marking a message stale is a `markAsStaleEdit`, not a `staleEdit`
  - Name a variable for the value it holds, not for where it came from: the previous post's `state.State` is `previousPostState`, not `previousPost`
  - Short-lived names may be short: receivers, loop variables, a value used within a few lines. Maps still follow `<value>By<key>`
- **A comment must state something the code cannot:** an external fact earns its place, such as an API's behaviour, a measured limit, or why a decision went one way. A comment that restates what the code says means the code needs a better name. A comment decoding an expression, a double negative above all, means the expression should be written the other way round.
  - When the fact is already in the package's `.spec.md`, point to it instead of repeating it: at most one short line of the fact, then the link, e.g. `// An artifact saved before this field decodes an empty hash. See [state.spec.md § Oddities](state.spec.md#oddities)`
- **Declarative slice transformations:** Prefer `./internal/utilities` (`Map`, `Filter`, `Find` etc), `slices` and `maps` over manual `for` loops and index management when transforming data. Extend `utilities` when no helper fits. A plain loop is fine where a helper reads worse, such as one building several values at once.
- **Pure functions:** Prefer pure, side-effect-free functions. Return new slices or structs rather than mutating input pointers or package-level state.
- **Flat structure:** Use early returns and guard clauses. Do not nest `if` blocks deeper than 2 levels.
- **Keep exported type names exported:** Don't unexport a type just to shrink a package's API surface. Unexporting renames it, and lowercase type names read worse here. Funcs and consts are fine to unexport.
- **Name a map `<value>By<key>`:** e.g. `isTrackedByPRRef` for a `map[PullRequestRef]bool`.

## Testing

- **Always use TDD**: write failing tests first, implement minimal code to pass, then refactor. No exceptions for small changes
  - Run the new test and confirm it fails for the expected reason before implementing
  - When a snapshot or golden file already covers the change's visible effect, that file is the test. Change the code, read the failing diff to confirm it is what you meant, then re-record. Add a separate assertion only for a mutant that fails it but passes the goldens
- Use table-driven tests for functions with multiple input scenarios
- Coverage counts across the whole suite, not per package
  - Snapshot anything a user sees in Slack or on the canvas, whenever feasible
  - Use `main_test.go` integration tests for behaviour a snapshot can't show, such as what gets saved, skipped or failed
  - Add a package test only for what neither reaches cheaply, such as limits and error mapping
  - Don't repeat a case a broader test already pins, so internals stay free to refactor
- Pick fixture values a wrong implementation would get wrong: `len(prs) == MaxDraftPRsToFetch` passes whatever that constant becomes, and input already in the expected order can't tell "kept" from "sorted". Reusing test-owned input in an assertion is fine
  - An expectation derived from the value under test asserts nothing. Pin the value literally, and feed the boundary itself
- Check for existing helpers in `testhelpers/` before creating new ones
- `cmd/pr-slack-reminder/main_test.go`: integration tests using full pipeline with mocks
- `testhelpers/confighelpers.go`: `TestConfig` struct and `SetTestEnvironment()` for consistent test setup
- `testhelpers/mockgithubclient/` and `testhelpers/mockslackclient/`: injectable mock dependencies

## Development Commands

- `make help`, or a bare `make`: list the Makefile's targets and their descriptions
- `make test`: run all tests, including `.github/scripts/`
- `make test-with-coverage`: run all tests, with a Go coverage report (clears cache first)
- `make update-test-snapshots`: re-record the Slack payload, saved state and canvas markdown snapshots of full runs in `cmd/pr-slack-reminder/testdata/snapshots/`, and the canvas builder's golden files in `internal/canvasbuilder/testdata/`
- `make run`: run locally (requires env vars, see Makefile for the pattern)
- `make build`: build linux binaries
- `gh workflow run pr-reminder.yml --ref <branch> -f run-mode=post -f build-first=true`: try a branch's own code against the real Slack workspace, a dev channel, so WIP work is safe to run. Without `build-first` the job runs the committed `dist/` binary that `invoke-binary.js` pins by version, so it goes green without ever executing the change
- The Build workflow's "Smoke/E2E test" step (`.github/actions/e2e-tests/`): runs each PR's own build against the real GitHub API and the dev Slack channels, in post and update mode. Its job log shows a query or Slack call working live
  - It uses a GitHub App token, not `GITHUB_TOKEN`. Fork PRs skip it
  - It lists PRs from `hellej/pr-slack-reminder-test-repo-1` and `-2`, both private, so its log checks a new GitHub field against a private repository ([§ Reference Deployment](#reference-deployment))
  - Its grouped canvas runs ("Run with filters, canvas link and merge stats: post" and its update) also list the public `hellej/pr-slack-reminder-test-repo-3`. Its standing PR 14 is approved and fails a check that a ruleset makes required
- `make check-fmt`: fail if any file needs `gofmt`
- `make check-vet`: run `go vet` over `./...` and `.github/scripts/`
- `make check-dead-code`: fail if `deadcode` finds an unreachable function under `./cmd/...`
- `make check-vulnerabilities`: run `govulncheck ./...`
- `make check-style`: fail on a dash used as punctuation in `AGENTS.md`, agent skills and agents, spec files, `README.md`, `docs/third-party-facts.md` and Go comments, a broken reference (see [§ References](#references)), a map not named `<value>By<Key>`, or a package missing its spec
- `make check-pr-description FILE=<path>`: fail on a PR description over the [pr skill](.agents/skills/pr/SKILL.md)'s limits, or with a link into this repo that doesn't resolve
- `make install-hooks`: point git at `githooks/`, a pre-commit hook running `check-fmt`, `check-vet`, `check-style` and `check_inputs.go`. One-time opt-in per clone
- `go run .github/scripts/check_inputs.go`: validate action.yml, config.go constants and the README inputs table are in sync
- `make test-workflow-scripts`: run only the Python `unittest` tests of `.github/scripts/unreleasedchanges/`, a script one of the repo's own workflows runs, not part of the action. `make test` and `make test-with-coverage` run it too
- Go LSP (gopls), when available, is reachable via the LSP tool. Leverage it for finding real references or definitions of a Go symbol, especially short or common names, since grep also matches comments and strings

### Cloud Agent Sessions

- Claude Code web sessions run `make install-hooks` at start (`.claude/hooks/session-start.sh`)
- GitHub's GraphQL API is blocked, so `gh pr` and `gh issue` fail. The pr and report-issue skills give REST fallbacks
- Once a usage limit that stopped the work has reset, resume on your own. Don't ask the user whether to continue

## Architecture

Two run modes (`run-mode` input): **post** sends a new reminder, marks the previous one stale, and saves state; **update** lists the PRs open right now, re-fetches the state's PRs for the merged section, and edits or deletes the existing message.

Shared input, in order:

1. **Config** (`internal/config/`): parses GitHub Action inputs via `INPUT_` prefix env vars
2. **GitHub Client** (`internal/apiclients/githubclient/`): fetches PR data and reviews, applies filtering
3. **PR View** (`internal/prview/`): enriches PRs with Slack user mappings and display metadata, and provides the models and helpers both tracks share, such as display texts and repository grouping

Then two tracks; channel message & canvas, the message first. A failure in one doesn't skip the other. In each, the content package decides which PR goes in which section, group and row, and in what order. The builder renders that as given, with no sorting, grouping or filtering:

- Message track:
  1. **Message Content** (`internal/messagecontent/`): structures data for messaging
  2. **Message Builder** (`internal/messagebuilder/`): constructs Slack Block Kit messages
  3. **Slack Client** (`internal/apiclients/slackclient/`): sends, updates, or deletes messages
- Canvas track:
  1. **Canvas Content** (`internal/canvascontent/`): structures open, draft and merged PRs into the PR tracker canvas sections
  2. **Canvas Builder** (`internal/canvasbuilder/`): renders the canvas content as markdown
  3. **Canvas Refresh** (`cmd/pr-slack-reminder/canvas.go`): writes the markdown to the canvas when configured, skipping the write when it is unchanged since the last run

Around the run:

- **State** (`internal/state/`): loaded from a GitHub Actions artifact where a mode needs it (update: before building content; post: before the merge stats fetch, also used to look up the merge stats of 7 days before and to mark the previous message stale). Saved last when the mode produced one, holding PR refs, the Slack message ref, the last written message, the canvas markdown hash, the merge stats, the merge stats of every post that computed them in the 7 days before the run, and the PRs last seen failing a required check. Both modes apply that set to the open PRs right after the load, before either track
- **Merge Stats** (`internal/mergestats/`): on a post computing them (Monday by default, per `show-merge-stats-in-message`), the count and median time to first review and to merge of the PRs merged since the previous stats, at most 7 days back, for the message's merge stats line, and each median's change against the stats from 7 days before
- **Annotations** (`cmd/pr-slack-reminder/annotations.go`): reports warnings as they happen and the run's errors at exit, as annotations on the run page

Shared by all:

- **Models** (`internal/models/`): value types `Repository` and `PullRequestRef`
- **Utilities** (`internal/utilities/`): generic slice helpers used in place of manual loops
- **Retry** (`internal/apiclients/retry/`): retries an API call's transient failures, for both API clients

## Key Patterns

### Input Configuration

- GitHub Action inputs are accessed via `inputhelpers.GetInput()` (`internal/config/inputhelpers/`) which converts `input-name` to `INPUT_INPUT_NAME` env vars
- Repository-specific mappings use semicolon/newline-separated format: `"repo1: value1; repo2: value2"`
- JSON inputs are parsed with `DisallowUnknownFields()` for strict validation

### Error Handling

- Wrap an underlying error with `%w`, never `%v`: `fmt.Errorf("sending message: %w", err)`
- Only `main.go` exits: it writes one `::error` annotation per part of the run's error, then exits 1. Packages return errors
- Problems that don't fail the run are `::warning` annotations instead of plain log lines. See [run.spec.md § Behaviour](cmd/pr-slack-reminder/run.spec.md#behaviour) for both
- Independent side effects fail independently: a failed message send doesn't skip the canvas refresh or vice versa, and a failed mark-as-stale edit doesn't stop state being saved. Their errors are joined into the run's error. See [run.spec.md](cmd/pr-slack-reminder/run.spec.md)
- Filters validate mutual exclusivity (e.g., can't use both `authors` and `ignored-authors`)
