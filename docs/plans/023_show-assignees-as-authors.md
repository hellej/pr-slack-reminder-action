# Show assignees as authors

date: 2026-11-28
status: draft

## Requirements

- Problem: some AI automations open PRs under one named GitHub account, while someone else triggered the run and owns the PR. Rows then name and mention the automation account, and a PR waiting for its author waits on an account nobody reads
- Goal: a new opt-in input, `show-assignees-as-authors`, default `false`. When on, a PR's human assignees stand in for its author:
  - Rows in the message and on the canvas name them, and the message mentions them
  - A reply by an assignee hands a review thread back to the reviewer. The GitHub author's reply no longer does on a PR with assignees: the thread waits for the PR's assignees
  - An assignee's own comments and reviews don't make them a commenter. The GitHub author's do, on a PR with assignees
  - Time to first review is unchanged: it leaves out the GitHub author's reviews only, so an assignee's review counts as the first review
  - A PR with assignees never collapses: assigning a bot's PR makes it someone's, so it gets its own row under its assignees
- Non-goals:
  - Approvals, "ready to merge", outstanding changes requests and stale approvers keep following the GitHub author. GitHub enforces approvals on the GitHub author only, so an assignee's approval counts on GitHub, and the rows must agree with GitHub
  - `filters` and `repository-filters` author lists keep the GitHub author. `collapse-prs-from-authors` and the `🤖` link of a collapsed row, a GitHub search by author, also keep the GitHub author, for the PRs that still collapse
  - No marker on an approval by the PR's own assignee
  - No other source of the real owner, such as a PR body marker or a branch prefix
  - The GitHub author is not shown beside the assignees
- Lands on feature branch `show-assignees-as-authors`, through a PR opened with the [pr skill](../../.agents/skills/pr/SKILL.md)
- Serves [AGENTS.md § Purpose](../../AGENTS.md#purpose): a ping for a PR's next step reaches the person who owns it, not an automation account. In the [AGENTS.md § Reference Deployment](../../AGENTS.md#reference-deployment) setup, this covers every AI-opened PR among the 0 to 8 open ones, and any Dependabot PR someone took on

## Target shape

### Input

- `action.yml`: `show-assignees-as-authors`, not required, default `'false'`. Description: `Show a PR's assignees as its authors, such as when an automation opens PRs under one account on someone's behalf. An assignee's own approval still counts, as on GitHub.`
- Go reads it with a `false` default, so an unset input and an empty one both mean off
- No new token permission, subject to the [Step 1](#1-read-assignees-behind-the-input-checkpoint) checkpoint

### Concepts

- **Assignees**: the PR's assigned actors that GitHub types `User`, in the order GitHub returns them. Bots, mannequins and organizations are skipped
- **Shown authors**: with the input on and at least one assignee, the assignees. Otherwise the GitHub author alone

### GitHub API

- `assignedActors(first: 10)`, nodes `__typename` and `... on User { login name }`. Not `assignees`: `assignedActors` types each node, so the client keeps `User` nodes by `__typename`
- `assignedActors` has type `AssigneeConnection!`, whose nodes are `union Assignee = Bot | Mannequin | Organization | User`. The field is not deprecated and not in preview ([public schema](https://docs.github.com/public/fpt/schema.docs.graphql))
- `assignedActors` returned assignee `hellej` for private `hellej/pr-slack-reminder-test-repo-1` PR #69, queried with the repository owner's OAuth token. `rateLimit.cost` was 1 for a query of that one PR. Under the E2E App token, the Build E2E run of PR #128 read it too, with no field error, at about 1 more point on the open-PR enrichment. See [third-party-facts.md § `assignedActors` reads a private repository's assignees under the E2E GitHub App token, at about 1 more point on the open-PR enrichment](../third-party-facts.md#assignedactors-reads-a-private-repositorys-assignees-under-the-e2e-github-app-token-at-about-1-more-point-on-the-open-pr-enrichment-2026-11-28)
- With the input on, the enrichment query of the open and recently merged PRs and `GetPRs`' query select `assignedActors`. The merge stats' enrichment doesn't: the merge stats read nothing assignees change. The open-PR listing query and the merged search query don't: see [§ Select assignees on the 25 PR batches](#select-assignees-on-the-25-pr-batches)
- Cost by the formula: 25 requests per 25 PR batch, 0.25 points ([rate and node limits](https://docs.github.com/en/graphql/overview/rate-limits-and-node-limits-for-the-graphql-api)). The formula has disagreed with the logged cost before ([third-party-facts.md § The GraphQL cost formula overestimated a search, but matches the enrichment query's logged cost of about 1 per PR: read `rateLimit.cost`](../third-party-facts.md#the-graphql-cost-formula-overestimated-a-search-but-matches-the-enrichment-querys-logged-cost-of-about-1-per-pr-read-ratelimitcost-2026-10-03)), so the pull request description states the measured difference
- `pull-requests: read` should cover `assignedActors` on `GITHUB_TOKEN`. No GitHub page names a GraphQL field's permission ([third-party-facts.md § No GitHub page documents the token permission for any GraphQL field](../third-party-facts.md#no-github-page-documents-the-token-permission-for-any-graphql-field-2026-09-12)), but REST's [Get a pull request](https://docs.github.com/en/rest/pulls/pulls#get-a-pull-request) returns `assignees`, and no page points to another permission
- The field is non-null, so by GraphQL's null propagation an error on it would null the whole `pullRequest` node. [Step 1](#1-read-assignees-behind-the-input-checkpoint)'s E2E run checks it under the App token

### Data shapes

- `githubclient.PR` embeds `githubclient.PullRequest`, which holds the GitHub author as `Author`
- `githubclient.PR.Assignees []Collaborator`, tagged `json:",omitempty"`. Empty when the input is off. It is saved in the merged PR cache under the key `Assignees`
- `prview.PR.ShownAuthors []Collaborator` replaces `prview.PR.Author`: the shown authors, each with its Slack user ID from `github-user-slack-user-id-mapping`
- Collapsing still matches the GitHub author's login (`PullRequest.Author`). A PR whose shown authors are its assignees never collapses

### Rows

PR #12 is opened by `acme-ai` and assigned to `alice` (mapped to a Slack user, name Alice Adams) and `bob` (unmapped, name Bob Brown). Carol Clark approved it.

- Message, open or merged row, input on. Posted, edited by `update` and marked stale alike (marking stale re-sends the stored blocks):
  - `• *Add retries to the fetch* _3 hours ago_ by @Alice, Bob Brown (✅ Carol Clark)`
  - The same PR without assignees, or with the input off: `… by acme-ai (✅ Carol Clark)`
- Canvas, open, WIP and merged rows: `- **[Add retries to the fetch](url)** _3 hours ago_ by Alice Adams, Bob Brown (✅ Carol Clark)`. Names only, never mentions
- Several shown authors join with `, `, in the order of the assignees
- If Alice approves instead of Carol, the row shows `(✅ Alice Adams)` and the PR is ready to merge, as GitHub reports it
- Dependabot PRs #72, #73 and #74 without assignees, and #69 assigned to `alice`, in one section:
  - `• *Bump eslint from 8.40.0 to 10.15.0* _2 days ago_ by @Alice`
  - `• 🤖 dependabot: #72 #73 #74`
  - A lone remaining Dependabot PR gets a normal row, as today

## Breaking Change

- Minor: a new input, off by default. With it off, no query, row or saved state changes
- State: a merged PR cache entry gains an `Assignees` key, only with the input on and assignees found. A merged PR cache saved before this change has no `Assignees` key, so an `update` run shows its merged rows under the GitHub author until the next `post` re-enriches them. A downgrade ignores the key

## Summary

1. (checkpoint) Read assignees behind the new input, prove the field live, and document the input
2. Treat the assignees as the author in thread turns and commenters
3. Show the shown authors on message and canvas rows, and keep PRs with assignees out of collapsed rows

## Steps

### 1. Read assignees behind the input (checkpoint)

- `internal/config`: parse `show-assignees-as-authors` into the config. `action.yml` gains the input, and the README inputs table gains a row. The row says what it does and that an assignee's own approval still counts. ~1 const, 1 field. `config.spec.md` names the input and its default
- `internal/apiclients/githubclient`: with the input on, the enrichment query and `GetPRs`' query select `assignedActors` as in [§ GitHub API](#github-api), and `PR.Assignees` gets the `User` nodes. `FindOpenPRs` and `FindRecentlyMergedPRs` fill it through their enrichment, `GetPRs` through its own query. The input reaches the client per call, as `PRFetchOptions.IsReadingAssignees` on those three fetches, beside `FindOpenPRs`' `IncludeDrafts`. `FindPRsMergedSince` takes no options and never selects `assignedActors`
  - A null node is skipped
  - With the input on, the enrichment and `GetPRs` log one line per PR with its assignees' logins
- `.github/actions/e2e-tests/`: set `show-assignees-as-authors: true` on "Multi-repository run with merge stats", which lists the private test repositories and has the Slack mapping
- Risk: the field errors per [§ GitHub API](#github-api). Tests pin that neither query selects `assignedActors` with the input off
- Done when:
  - The PR's Build E2E log shows assignee `hellej` on the log line for Dependabot PR #69 in private `hellej/pr-slack-reminder-test-repo-1`, with no field error. No E2E scenario calls `GetPRs` with the input on, so this enrichment check stands in for it
  - The findings go in `docs/third-party-facts.md`
  - `make check-style` and `go run .github/scripts/check_inputs.go` pass
- If the Build E2E log shows a `FORBIDDEN` error or no assignee on PR #69, stop and report: the needed permission is the user's call

### 2. Assignees as the author in thread turns and commenters

- `internal/apiclients/githubclient`, 2 comparisons in `prWithReviewers`' helpers. They read the PR's assignees, else its GitHub author: its shown authors, as [§ Concepts](#concepts) defines them. `Assignees` is empty with the input off, so the input doesn't reach the helpers:
  - `HasThreadWaitingForAuthor`: a thread whose last commenter is one of the shown authors is not waiting. On a PR with assignees, the GitHub author's reply keeps it waiting
  - `CommentedByUsers` leaves out the shown authors. On a PR with assignees, the GitHub author who commented is a commenter
- Unchanged: `FirstReviewAt` leaves out the GitHub author's reviews only. `ApprovedByUsers`, `StaleApprovedByUsers` and `HasOutstandingChangesRequest` compare against the GitHub author only
- Tests pin: an assignee's reply hands a thread back, the GitHub author's reply keeps it waiting when the PR has assignees and hands it back when it has none, the GitHub author's comments make them a commenter when the PR has assignees and an assignee's don't, an assignee's review counts as the first review and the GitHub author's doesn't, and an assignee's approval still approves. An assignee's dismissed approval still makes a stale approver, and their changes request still counts as outstanding
- `githubclient.spec.md`: the two rules, plus two oddities: any PR left without reviewer info has no assignees, so it shows, and can collapse, under the GitHub author. A merged PR cache entry keeps the commenters it was saved with until the next post

### 3. Shown authors on rows

- `internal/prview`: `PR.ShownAuthors` per [§ Data shapes](#data-shapes), replacing `PR.Author` in one helper per renderer, each called from every row kind. `BuildPRViews` also marks a PR shown under its assignees, and `RowsCollapsingPRsFromAuthors` gives such a PR its own row, and counts only the other PRs toward `MinPRsToCollapse`
- Risk: removing `prview.PR.Author` exposes the GitHub author (`PullRequest.Author`), so a renderer read left on `pr.Author` still compiles and renders the GitHub author. `canvasbuilder` has such a read. The new snapshot catches it
- `internal/messagebuilder`: the `by` segment renders each shown author as a mention when mapped, else by GitHub name, joined with `, `
- `internal/canvasbuilder`: the `by` segment renders each shown author's escaped GitHub name, joined with `, `
- A new full run snapshot with the input on, covering both the message payload and the canvas markdown: a PR with two assignees, one mapped, a PR without assignees, and three Dependabot PRs, one of them assigned. Also an assigned draft for the canvas WIP row, and an assigned merged PR its assignee approved. The existing snapshots stay unchanged
- `prview.spec.md`: the shown authors rule, the collapse rule, and an oddity: an assignee can approve their own PR, AI-opened ones included, and it shows ✅ and moves the PR to ready to merge, as GitHub allows. Update `messagebuilder.spec.md`, `canvasbuilder.spec.md` and `state.spec.md` (the new cache key)
- Done also when, after the PR's Build E2E run, the dev channel's "Multi-repository run with merge stats" message shows #69 on its own row `by @Joose`. The user checks it

## Consequences

### Positive

- An AI-opened PR pings its assignees, and it leaves "waiting for author" when an assignee replies
- On an AI-opened PR with assignees, the automation account's reply no longer ends a thread's wait for the assignees, and its own comments show under 💬
- A Dependabot PR someone took on leaves the bot row and names that person

### Negative

- None

### Caveats

- An assignee can approve their own AI-opened PR, and the row shows it as approved, as GitHub does
- A team that assigns reviewers through assignees gets those reviewers named as authors. They also drop out of 💬, and their own thread comment ends that thread's wait for the author, while the PR's opener stays under 💬, and the opener's reply no longer ends that wait. The input is off by default
- A PR with several assignees mentions each one in the message
- `update` keeps the commenters of the merged rows it cached before the input changed until the next `post`. Rows cached before the input was turned on also stay under the GitHub author
- A PR whose author is mapped but whose assignees aren't gets no mention

### Neutral

- None

## Justification

### Select assignees on the 25 PR batches

- The listing nests PRs under `pullRequests(first: 100)` per repository, and the merged search under `search(first: 100)`. A connection there adds 100 requests, 1 point, per repository per query, by the formula
- The enrichment and `GetPRs` batches nest 25 PRs, adding 0.25 points per batch
- The rows and the review rules read assignees only off enriched PRs, so the listing has no use for them
