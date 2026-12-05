# Third-party facts

What past work confirmed about things outside this repo: `go-github`, `slack-go`, the
GitHub GraphQL and search APIs, Slack methods and scopes, GitHub token permissions.

- External facts only. Behaviour of a package under `internal/` belongs in its
  `<package>.spec.md`
- Dead ends count as much as confirmations
- Plans and code may cite an entry by its heading, or the source it names
- Correct a wrong entry in place
- Bullets, not prose. One claim each, sub-bullets for the detail under it
- Write entries in the [writing skill](../.agents/skills/writing/SKILL.md)'s style

## Entry format

```
## <the fact, stated as a claim> [YYYY-MM-DD]

- Source: <module cache path at the pinned version, doc URL, or the command that was run>
- <one claim per bullet>
  - <the numbers, the query, what it rules out>
```

The heading list is the index, so a heading has to carry the whole claim on its own, and the
date it was last checked. Re-checking an entry moves that date.

## `Repository.pullRequests` cannot order by merge date [2026-08-22]

- Source: [IssueOrder input object](https://docs.github.com/en/graphql/reference/issues#input-object-issueorder)
- `IssueOrderField` is `COMMENTS`, `CREATED_AT`, `UPDATED_AT`
- `UPDATED_AT DESC` cut client-side is not an approximation of it. Any post-merge comment,
  label or cross-reference bumps `updatedAt`, so the first page fills with old merges
- Measured with `gh api graphql`, one 100-node page against 7 days of merges:
  - `microsoft/vscode`: 348 merged, 33 on the page. 90% missed
  - `rust-lang/rust`: 218 merged, 58 on the page. 73% missed
  - `kubernetes/kubernetes`: the page reached back to 2014. ~25 days of updates, 12 years
    of merges

## GitHub search filters merged PRs by merge date server-side, but cannot sort by it [2026-08-22]

- Source: [searching issues and pull requests](https://docs.github.com/en/search-github/searching-on-github/searching-issues-and-pull-requests), [sorting search results](https://docs.github.com/en/search-github/getting-started-with-searching-on-github/sorting-search-results)
- `search(type: ISSUE)` with `repo:<owner>/<name> is:pr is:merged merged:>=<YYYY-MM-DD>`
  returns the in-window set in one page
- Sort fields: comments, created, interactions, reactions, relevance, updated. Merge order
  is client-side
- Day granularity returns up to one extra day of merges, cut client-side
- Unverified: the date-time form of the qualifier

## A GitHub search query string is capped at 256 characters and five operators [2026-08-22]

- Source: [REST search limits](https://docs.github.com/en/rest/search/search)
- The 256 count the query text, excluding operators and qualifiers
- At most five `AND`, `OR` or `NOT`
- Bounds how many repositories one query string can name
- Unverified for the API: OR semantics for repeated `repo:` qualifiers, the alternative to one aliased
  search per repository. The web search ORs them: see [§ Repeated `repo:` qualifiers in a GitHub web search OR together](#repeated-repo-qualifiers-in-a-github-web-search-or-together-2026-10-04)

## In GraphQL, `pullRequests` filters only by label; `search` also filters authors and drafts [2026-08-22]

- Source: `gh api graphql` against `microsoft/vscode`, comparing `issueCount` and `totalCount` per qualifier; `__type(name:"Repository")` introspection for the argument list

`repository.pullRequests` takes `states`, `labels`, `headRefName`, `baseRefName`, `orderBy`
and the four pagination arguments, introspected, nothing else. Of those only `labels`
filters what this project filters on:

- `labels: ["a","b"]` is OR: 5 + 6 = 11, matching an any-of allow-list
- No author argument, no negation of either, no draft argument

`search(type: ISSUE)` covers the rest, through qualifiers:

- `label:a,b` is OR (11); `label:a label:b` is AND (0)
- Repeated `author:` qualifiers are OR: 14 + 11 = 25
- `-author:` and `-label:` exclude: 2491 down to 2477 for one bot author
- `draft:true` / `draft:false` split the set, 678 / 1813

## No GraphQL query filters PRs by a case-sensitive title substring [2026-08-22]

- Source: `gh api graphql` against `microsoft/vscode`, comparing `issueCount` per qualifier

`repository.pullRequests` has no title argument at all, and `search` matches whole words,
case-insensitively. Of 2491 open PRs: `epo in:title` matched 0 while `repo in:title`
matched 15, and `Fix in:title` and `fix in:title` both matched 1005. A case-sensitive
substring filter has to run client-side.

Negating a free-text term needs `NOT`, not `-`: `NOT Fix in:title` matched 1486, the exact
complement of 1005, while `-Fix in:title` matched 1005, the same as no negation at all. The
`-` prefix does work on qualifiers such as `-label:` and `-author:`.

## The 30 requests/minute GitHub search limit is a REST figure [2026-08-22]

- Source: [rate and node limits](https://docs.github.com/en/graphql/overview/rate-limits-and-node-limits-for-the-graphql-api)
- A GraphQL search connection costs one request, plus one per potential node of a nested
  connection, divided by 100
- The budget is 5,000 points an hour

## The GraphQL cost formula overestimated a search, but matches the enrichment query's logged cost of about 1 per PR: read `rateLimit.cost` [2026-10-03]

- Source: `gh api graphql` against `microsoft/vscode`, `rust-lang/rust`, `kubernetes/kubernetes`, `facebook/react`; [rate and node limits](https://docs.github.com/en/graphql/overview/rate-limits-and-node-limits-for-the-graphql-api); this action's logged `rateLimit.cost`
- The formula predicted 3 points for a two-repository search. GitHub charged 2
- A nested connection is what costs. Aliases carrying one are charged per alias; aliases
  without one are nearly free
- Measured costs of this action's query shapes, against 5,000 points an hour:

| Query | Cost |
|---|---|
| Open PR listing, `pullRequests(first: 100)` + `labels(first: 100)` | 1 per repository |
| Merged PR search, `search(first: 100)` + `labels(first: 100)` | 1 per repository |
| Merged PR search, no `labels` | 1 total, any repository count |
| Enrichment batch, 25 PRs, `reviews(first: 100)` + `comments(first: 100)` | 1 |
| Enrichment batch, 25 PRs, the same plus `reviewThreads(first: 100)` | 1 |
| Enrichment as sent since 2026-09-13, with `comments(last: 1)` under `reviewThreads` | about 1 per PR |

- The two 25-PR enrichment rows were measured on 2026-09-12, with a `commits(last: 1)`
  selection the query no longer carries, and before `reviewThreads` gained its nested
  `comments(last: 1)` (9dc8733, 2026-09-13)
  - Adding a fourth connection per PR left that cost at 1, taking the batch from 7,500 to
    10,000 requested nodes. Individual calls cap at 500,000 nodes, so that is 2% of it
- The last row is logged `rateLimit.cost` from this action's runs, 2026-10-03:
  - 20 open PRs in one batch: 21, both in Build run 36751486175 (2026-09-30, before
    `timelineItems`) and in Build run 37152107647 (after)
  - Merged enrichment: 6 PRs cost 6 before, 3 PRs cost 3 after
  - Single repository under `GITHUB_TOKEN`, PR Reminder run 37152109084: 2 PRs cost 2
- The formula predicts every one of those: `comments(last: 1)` under `reviewThreads(first: 100)`
  is up to 100 requests per PR, so 20 PRs at about 105 requests each come to 21 points
- Unverified: that the nested `comments(last: 1)` drives the cost. Nobody measured the query
  with and without it

## GitHub GraphQL `search` reports an unreadable repository as an empty result, never an error [2026-08-22]

- Source: `gh api graphql`, `search(type: ISSUE)` with a `repo:` qualifier
- Indistinguishable: a nonexistent repository, a private one the token cannot read, and a
  genuinely empty window. All three are `{"issueCount": 0, "nodes": []}`, no `errors` key,
  `data` not null
- No `NOT_FOUND`, unlike `repository(owner:,name:)`
- A malformed qualifier (`merged:>=NOT-A-DATE`) is equally silent
- An empty query string does not error either. It searches all of GitHub: `issueCount`
  707,797,662
- Errors that do occur take the whole operation down:
  - `first: 200` on one alias returned `EXCESSIVE_PAGINATION`, `path: ["s0"]`, and no
    `data` key at all, so a valid second alias returned nothing either
  - Node-limit errors come back pathless
  - Neither carries `extensions.code`

## Several aliased `search` fields work in one GraphQL operation [2026-08-22]

- Source: `gh api graphql`, `s0`/`s1` over `microsoft/vscode`, `kubernetes/kubernetes`, `rust-lang/rust`; [GraphQL queries reference](https://docs.github.com/en/graphql/reference/queries#search)
- `Query.search(query: String!, type: SearchType!, first/last/after/before)` returns
  `SearchResultItemConnection!` with `issueCount`, `nodes`, `pageInfo`
- `... on PullRequest` resolves inside `nodes`. `mergedAt`, `author` and
  `labels(first: 100)` all come back populated
- `first: 100` is the hard maximum, and the connection caps at 1,000 results

## GitHub's PR search index lags a merge by seconds [2026-08-22]

- Source: `gh api graphql`, polling `NixOS/nixpkgs` and `ClickHouse/ClickHouse` every ~7s
- One merge caught in flight: absent 3 seconds after its `mergedAt`, present at 10
- No GitHub doc acknowledges or quantifies a lag
- Irrelevant to a scheduled job. Relevant to one triggered by a merge webhook

## Merging a PR bumps its `updatedAt`, but GitHub never documents what does [2026-08-22]

- Source: `gh api graphql`, 301 merged PR nodes across `golang/go`, `kubernetes/kubernetes`, `microsoft/vscode`, `facebook/react`, `rust-lang/rust`; [PullRequest object](https://docs.github.com/en/graphql/reference/objects#pullrequest)
- Zero of the 301 had `updatedAt` earlier than `mergedAt`
- The schema says only "the date and time when the object was last updated". REST says
  nothing at all
- [Community #79024](https://github.com/orgs/community/discussions/79024) reports
  reactions not bumping `updated_at`, so the triggers are ad hoc
- An observation, not a contract. Ordering hints only, never correctness

## `PullRequest.mergedAt` is a nullable `DateTime` [2026-08-22]

- Source: [PullRequest object](https://docs.github.com/en/graphql/reference/objects#pullrequest)
- `mergedAt` is `DateTime`, not `DateTime!`
- `state` is `OPEN`, `CLOSED` or `MERGED`; `merged` is a `Boolean!`
- `states: MERGED` implies both, so neither has to be selected

## `slack-go` v0.27.0 has `EditCanvas`, and one call replaces a whole canvas [2026-08-19]

- Source: `slack-go/slack@v0.27.0/canvas.go` in `go env GOMODCACHE`; [`canvases.edit` content operations](https://docs.slack.dev/reference/methods/canvases.edit/#content-operations)
- Pinned to `slack-go` v0.27.0 in `go.mod`
- `EditCanvasParams{CanvasID, Changes: []CanvasChange{{Operation: "replace", DocumentContent: ...}}}`
- Omitting `section_id` on a `replace` makes it the whole canvas
- Needs only the `canvases:write` scope

## A Slack canvas has its own access control, separate from OAuth scopes [2026-08-19]

- Source: [`canvases.access.set`](https://docs.slack.dev/reference/methods/canvases.access.set)
- `canvases:write` does not grant access to a given canvas
- Created outside a channel the bot is in: `canvases.edit` fails until it is shared
- Created as a channel tab: writable

## `search` returns private-repository PRs, but the permission granting it is undocumented [2026-08-22]

- Source: `gh api graphql`, `repo:<private repo> is:pr is:merged merged:>=` and `is:pr is:merged is:private`; [permissions for fine-grained PATs](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens); GitHub's docs data for `/search/issues` (`permissions: []`, `allowPermissionlessAccess: true`, `serverToServer: true`)
- Confirmed with a classic token holding `repo`: the per-repository query returns a private
  repository's merged PRs, `repository.isPrivate` true, cost 1
- The endpoint needs no fine-grained permission to call
- What it returns is "private repositories you can access", and no doc defines which
  permission makes a repository accessible to the search index
- Untested: a fine-grained token holding only `pull-requests: read`, which also carries the
  auto-granted `metadata: read`
- The failure mode if that is not enough: silently empty results

## Whether GraphQL `PullRequest.commits` needs `contents: read` is undocumented [2026-08-27]

- Source: [community discussion 62476](https://github.com/orgs/community/discussions/62476); [permissions for fine-grained PATs](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens)
- No GitHub doc lists a permission for the `commits` connection on a `PullRequest`
- The discussion's opening post says commit endpoints need `contents: read` while PR
  endpoints show commits without it, and asks for that to be made consistent. No staff answer
- One commenter (hkdobrev) reports reading commits off the PR timeline with `pull-requests:
  read` alone
- Untested here: this action never ran a token without `contents: read` against the
  `commits(last: 1)` selection it used to carry, so the requirement was never observed
- The selection was dropped anyway: `updatedAt` serves the canvas, and no permission
  question rides on it

## Rapid `canvases.edit` replaces duplicate headings and rows in an open canvas, until a reload [2026-09-05]

- Source: measured against canvas `F0BPS4FKCEL` on 2026-09-05 with a scratch probe sending
  the same form POST `ReplaceCanvasContent` sends
- Reproduced: 15 full-canvas replaces 1.5s apart, each one reshaping the document (cycling
  the grouped, flat and no-open-PRs golden files), with the canvas open in the desktop app
  - `## Open` and `## WIP` each rendered twice, one PR row appeared under two sections,
    `_No open PRs_` rendered next to real rows, and the `_Updated_` footer landed
    mid-document with content below it
  - A "New edits" badge showed while the view was wrong
- It is a client-side merge artifact, not stored corruption. Cmd+R re-rendered the last
  payload exactly, and a viewer's own typing survives as a real edit
- Structural churn is the trigger, not a cursor. 12 replaces 2s apart that only moved the
  footer timestamp rendered clean; the same 12 mangled the view when the first of them
  reshaped the document. A parked cursor and typing straight through a write both stayed clean
- No cap on write rate was hit: every replace in every run returned `ok: true`

## Slack accepts simultaneous `canvases.edit` replaces, and documents no way to read a canvas back [2026-09-05]

- Source: [`canvases.edit`](https://docs.slack.dev/reference/methods/canvases.edit/);
  [canvases surface guide](https://docs.slack.dev/surfaces/canvases/); the 2026-09-05 probe
- Two replaces fired from two threads at once both returned `ok: true`, as did two 1.5s
  apart. `canvas_editing_locked` never appeared, so it can't be relied on to serialize writes
- The docs describe `canvas_editing_locked` as "Another edit to this canvas is currently in
  progress", which rejects a whole call. No documented path applies part of a `replace`
- Nothing documents a viewer's open editor, cursor or selection shielding a section
- No method returns a canvas's markdown, so a write cannot be verified by reading it back
- `document_content.markdown` is capped at 1 MiB per object
- `canvases.create` fails on a free workspace with `free_teams_cannot_create_standalone_canvases`,
  and `conversations.canvases.create` with `free_team_canvas_tab_already_exists`

## Slack's `replace` with a `section_id` has been reported to act like `insert_after` [2026-09-05]

- Source: [slackapi/slack-mcp-plugin issue 30](https://github.com/slackapi/slack-mcp-plugin/issues/30)
- One community report, not confirmed by Slack
- The targeted section stays and the new content lands as a sibling after it, reproduced on
  both a paragraph and a header section. The reporter blames the MCP server's mapping, not
  the Slack method
- A full-canvas `replace` keeps a sticky H1 carrying the canvas title, with an ID stable
  across writes. A body H1 matching the title therefore reads back twice
- Neither applies to this action: `ReplaceCanvasContent` sends no `section_id`, and
  `canvasbuilder` renders no H1

## An Actions artifact cannot be updated in place: each upload is a new artifact, owned by its run [2026-09-05]

- Source: [upload-artifact README](https://github.com/actions/upload-artifact#readme);
  [REST: Actions artifacts](https://docs.github.com/en/rest/actions/artifacts)
- "Artifacts created by upload-artifact@v4 are immutable". Overwriting one "will give the
  Artifact a new ID, the previous one will no longer exist"
- `overwrite: true` deletes a matching name within the same workflow run only. It cannot touch
  an artifact belonging to an earlier run
- The REST API has list, get, download and delete, and no upload, update or replace endpoint.
  Uploading is the runner's own protocol, so only an in-run step can create an artifact
- Deleting an artifact needs `actions: write`, above the `actions: read` an update run uses
- So a state artifact re-uploaded every run accumulates one artifact per run until retention
  expires them

## A workflow-level `concurrency` key can read the `inputs` context, and cancels pending runs [2026-09-05]

- Source: [context availability](https://docs.github.com/en/actions/reference/workflows-and-actions/contexts#context-availability);
  [workflow syntax: concurrency](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#concurrency)
- Available to `concurrency`: `github`, `inputs`, `vars`. So a group can be computed from the
  event name and a `workflow_dispatch` input, and split one workflow's runs into several groups
- `github.token` and `github.job` are the properties restricted to step execution. `run_id` is
  not among them
- For a non-`workflow_dispatch` event `inputs` is null, so `inputs.x == 'y'` is simply false
- With `cancel-in-progress` unset or false, a newly queued run still cancels any *pending* run in
  the group. Only the run in progress and the newest queued one survive a burst
- A shared group therefore lets frequent triggers cancel a pending scheduled run

## A `pull_request` `types:` list replaces the default `opened, synchronize, reopened` [2026-09-06]

- Source: [events that trigger workflows](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows)
- "By default, a workflow only runs when a `pull_request` event's activity type is `opened`,
  `synchronize`, or `reopened`". Naming any `types:` narrows the trigger to exactly that list,
  so `types: [closed, ready_for_review]` never fires on a newly opened PR
- The full type list: `assigned`, `unassigned`, `labeled`, `unlabeled`, `opened`, `edited`,
  `closed`, `reopened`, `synchronize`, `converted_to_draft`, `locked`, `unlocked`, `enqueued`,
  `dequeued`, `milestoned`, `demilestoned`, `ready_for_review`, `review_requested`,
  `review_request_removed`, `auto_merge_enabled`, `auto_merge_disabled`
- `closed` fires for a merge and for a close without merging. `github.event.pull_request.merged`
  tells them apart
- `pull_request_review` (`submitted`, `edited`, `dismissed`) and `pull_request_review_comment`
  (`created`, `edited`, `deleted`): "By default, all activity types trigger workflows"

## `issue_comment` fires for pull request comments, and `github.event.issue.pull_request` filters them [2026-09-06]

- Source: [events that trigger workflows](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows)
- "The `issue_comment` event occurs for comments on both issues and pull requests. You can use
  the `github.event.issue.pull_request` property in a conditional to take different action
  depending on whether the triggering object was an issue or pull request"
- Actions documents three types for it: `created`, `edited`, `deleted`. A bare `issue_comment:`
  takes all three, so an issue-only repository comment triggers a run unless the conditional
  guards it

## A fork's `pull_request` and `pull_request_review` runs get no secrets, and events fire only in the repo holding the workflow [2026-09-06]

- Source: [events that trigger workflows](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows);
  [create a repository dispatch event](https://docs.github.com/en/rest/repos/repos#create-a-repository-dispatch-event)
- "With the exception of `GITHUB_TOKEN`, secrets are not passed to the runner when a workflow is
  triggered from a forked repository. The `GITHUB_TOKEN` has read-only permissions in pull
  requests from forked repositories". The page repeats this under `pull_request` and under
  `pull_request_review`; the `issue_comment` section says nothing about forks or secrets
- So a fork PR triggers the base repository's workflow with no `SLACK_BOT_TOKEN`
- "For pull requests from a forked repository to the base repository, GitHub sends the
  `pull_request`, `issue_comment`, `pull_request_review_comment`, `pull_request_review`, and
  `pull_request_target` events to the base repository. No pull request events occur on the
  forked repository"
- A PR in another repository cannot trigger this repository's workflow. The documented
  cross-repository path is `POST /repos/{owner}/{repo}/dispatches` (`repository_dispatch`) or
  the `workflow_dispatch` API, both needing a PAT or App token, never `GITHUB_TOKEN`
- Workflow file version per event: `pull_request` and `pull_request_review` run the PR merge
  ref's copy; `issue_comment`, `schedule` and `push` run the copy on the ref the event names,
  and "this event will only trigger a workflow run if the workflow file exists on the default
  branch" for `issue_comment` and `schedule`

## A single inline diff comment fires `pull_request_review: submitted` [2026-09-06]

- Source: live test in this repository, PR #58 (closed), workflow run 34025576473
- One comment posted with `POST /repos/{owner}/{repo}/pulls/58/comments`, the endpoint the
  "Add single comment" button calls. No review started, none submitted
- GitHub wrapped it in an implicit review: id 5124970470, `state: COMMENTED`, empty body
- The `PR Reminder` workflow, whose only `pull_request_review` type is `submitted`, ran two
  seconds later: comment at 09:46:12Z, run at 09:46:14Z. So the implicit review submits
- A `pull_request_review_comment` trigger is therefore redundant for catching a lone diff comment
- Not checked: the UI button itself, only the REST endpoint behind it

## `PullRequest.reviewThreads` exposes `isResolved` and `isOutdated` as independent booleans, 100 per page [2026-09-12]

- Source: GraphQL introspection of `PullRequestReviewThread`; [GraphQL pulls reference](https://docs.github.com/en/graphql/reference/pulls); `gh api graphql` against `kubernetes/kubernetes`
- `reviewThreads(first: n)` returns `PullRequestReviewThreadConnection!`, with `totalCount`
- `first: 101` fails with `EXCESSIVE_PAGINATION`, so 100 is the page maximum. `totalCount` is
  the only way to see that a PR has more
- `isResolved`, `isOutdated` and `isCollapsed` are all `Boolean!`
  - `isResolved`: "Whether this thread has been resolved"
  - `isOutdated`: "Indicates whether this thread was outdated by newer changes"
- Outdated does not imply resolved. All four combinations occur across 30 sampled open
  `kubernetes/kubernetes` PRs: PR 141851 held 3 threads outdated and unresolved, PR 141732
  held 3 outdated and resolved
- Which changes make a thread outdated is not documented beyond "newer changes"
- `isCollapsed` matched `isResolved` on all threads in that sample, but GitHub never states
  they are the same, so they are not interchangeable

## `PullRequest.reviewDecision` is null on an approved PR in a repository without required-reviewer rules [2026-09-12]

- Source: [community discussion 24375](https://github.com/orgs/community/discussions/24375); `gh api graphql` against `kubernetes/kubernetes` and `hellej/pr-slack-reminder-action`
- Rules it out as an approval signal. Derive approval from `reviews.nodes[].state` instead
- The field is nullable, with only `APPROVED`, `CHANGES_REQUESTED` and `REVIEW_REQUIRED`
- 59 of 60 sampled open `kubernetes/kubernetes` PRs returned null, including PRs 141630 and
  141345 which each carry an approving review. That repository enforces review through Prow
  and OWNERS, not through GitHub
- Every PR in `hellej/pr-slack-reminder-action` returned non-null, under a ruleset setting
  `requiredApprovingReviewCount: 1`
- GitHub Support states only that the field "will be null if it is not in one of the
  following states", declining to name the setting that drives it. The link to
  required-reviewer rules is this run's measurement, not a documented contract

## `PullRequest.mergeable` returns `UNKNOWN` while GitHub computes it, and only REST documents the retry [2026-09-12]

- Source: [MergeableState enum](https://docs.github.com/en/graphql/reference/pulls); [REST get a pull request](https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28#get-a-pull-request); `gh api graphql` against `kubernetes/kubernetes`
- `mergeable: MergeableState!` is `MERGEABLE`, `CONFLICTING` or `UNKNOWN`, described as
  "whether or not the pull request can be merged based on the existence of merge conflicts"
- `UNKNOWN` means "the mergeability of the pull request is still being calculated"
- A single query does return it: `kubernetes/kubernetes` PR 142050 came back `UNKNOWN` in a
  30-PR batch, then `MERGEABLE` on each of the next three polls seconds later
- REST says to resubmit after giving the background job time. No GraphQL page repeats that
  advice, and the REST-null to GraphQL-`UNKNOWN` mapping is inferred from the enum
  description rather than stated
- `mergeStateStatus` carries richer detail, and returned `BLOCKED` for that PR. It has
  needed a preview `Accept` header on some deployments, so it needs its own check

## No GitHub page documents the token permission for any GraphQL field [2026-09-12]

- Source: [permissions for fine-grained PATs](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens)
- That page is REST-endpoint only. It never mentions GraphQL
- The closest signal for `reviews`, `comments` and `reviewThreads` is that their REST
  equivalents, `pulls/{n}/reviews` and `pulls/{n}/comments`, both sit under Pull requests at
  read with nothing additional
- Confirming a field needs a run with a fine-grained PAT holding only `pull-requests: read`
  plus the automatic `metadata: read`, checking the connection comes back populated
- The failure mode is silent: an ungranted connection can return empty rather than
  `FORBIDDEN`. Same gap as the `commits` entry above

## `mergeable` and `reviewThreads` both populate under `pull-requests: read` on `GITHUB_TOKEN` [2026-09-12]

- Source: workflow run 34711484631, `pr-reminder` on branch `canvas-open-pr-buckets`, whose
  `reminder` job grants `contents: read`, `actions: read`, `pull-requests: read`
- Both fields came back populated on a public repository: PR 61 logged 1 review thread with
  `mergeable: "MERGEABLE"`, and PR 3 logged `mergeable: "CONFLICTING"`, so neither field is
  the silent-empty failure the entry above warns about
- `reviewThreads`' nested `comments(last: 1){ nodes { author { login __typename } } }`
  resolved too: PR 61's own thread, last commented by the PR author, was read as answered
  rather than as a thread with no comments
- This narrows the gap above rather than closing it. The job grants `contents: read` as well,
  so it does not isolate `pull-requests: read`, and the repository is public. Closing it still
  needs a private repository under a fine-grained PAT holding only `pull-requests: read`

## `mergeable` rides on an endpoint needing Pull requests read OR Contents read, not both [2026-09-12]

- Source: [REST get a pull request](https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28#get-a-pull-request); [permissions for fine-grained PATs](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens)
- The endpoint page states the token "must have at least one of the following permission
  sets: Pull requests repository permissions (read), Contents repository permissions (read)"
- So a checkmark in the Contents table against this endpoint is the other arm of the OR, not a
  second requirement. The endpoints that genuinely need Contents are the merge ones, at write
- `pulls/{n}/reviews` and `pulls/{n}/comments` carry no such marker at all: plain Pull requests
  at read
- Unauthenticated `curl` against a public repository returns the `mergeable` attribute, `null`
  on the first call and `true` on the second, which is the background compute, not permission
- Unverified: that the GraphQL field behaves like its REST equivalent under a restricted token.
  Confirming it needs a fine-grained PAT holding only `pull-requests: read` against a private
  repository

## GitHub's GraphQL API has no anonymous access, so REST's public-resource carve-out does not transfer [2026-09-12]

- Source: `curl -X POST https://api.github.com/graphql`; [workflow syntax `permissions`](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#permissions); [choosing permissions for a GitHub App](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/choosing-permissions-for-a-github-app)
- A tokenless GraphQL POST returns HTTP 403. The same-shaped REST read returns 200
- REST documents per endpoint that it "can be used without authentication or the aforementioned
  permissions if only public resources are requested". No page extends that to GraphQL
- Specifying any permission in a workflow sets every unspecified one to `none`
- `GITHUB_TOKEN` is an App installation token, and the implicit public-read fallback GitHub
  documents is scoped to user access tokens, "when acting on behalf of a user". For an
  installation token the page says success "only depends on the app's permissions"
- So a green run in a public repository whose job grants `contents: read` proves the query
  works, never that a permission was unnecessary

## A Slack `header` block takes a `level` of 1-4, and it is a message's only text larger than bold [2026-09-18]

- Source: [header block](https://docs.slack.dev/reference/block-kit/blocks/header-block);
  [rich text block](https://docs.slack.dev/reference/block-kit/blocks/rich-text-block);
  [formatting message text](https://docs.slack.dev/messaging/formatting-message-text);
  `slack-go@v0.29.0/block_header.go`, `block_rich_text.go`
- `level` is an optional integer, 1-4 for H1-H4. `slack-go` builds it with
  `NewHeaderBlock(textObj, HeaderBlockOptionLevel(n))`
- `header` text must be a `plain_text` object, at most 150 characters: no links, no bold,
  no italics inside it
- `rich_text` has no heading element. Its element types are section, list, quote and
  preformatted, and `RichTextSectionTextStyle` carries bold, italic, strike, code,
  underline, highlight and unlink, no size
- `mrkdwn` in a `section` block has no `#` heading syntax

## One Slack `rich_text` block holds any mix of sections and lists, with no documented element cap [2026-09-18]

- Source: [rich text block](https://docs.slack.dev/reference/block-kit/blocks/rich-text-block);
  `slack-go@v0.29.0/block_rich_text.go`
- `elements` is an array of `rich_text_section`, `rich_text_list`, `rich_text_quote` and
  `rich_text_preformatted` objects, freely mixed. The only limit the page states on the block
  is `block_id` at 255 characters
- `slack-go` builds it with the variadic `NewRichTextBlock(blockID, elements...)`, over
  `Elements []RichTextElement`
- So a heading run, sub-heading runs and their lists fit in one block, and block count need not
  grow with the number of lists rendered
- How Slack spaces adjacent elements inside one block is not documented: only a live post shows it

## An undeclared `with:` input warns on every run, it does not fail it [2026-09-19]

- Source: [actions/runner#514](https://github.com/actions/runner/issues/514)
- The runner emits `##[warning]Unexpected input '<name>', valid inputs are [...]` and continues
- So removing an input from `action.yml` leaves every workflow that still sets it with a yellow
  annotation on each run, until the caller deletes the line
- [Metadata syntax](https://docs.github.com/en/actions/reference/workflows-and-actions/metadata-syntax)
  documents `INPUT_<VARIABLE_NAME>` creation for declared inputs only, and does not cover this case

## `chat.update` and `chat.delete` take a channel ID only, where `chat.postMessage` also takes a name [2026-09-19]

- Source: live posts to the dev channel with `.agents/skills/slack-message-probe/send.sh`;
  [chat.update](https://docs.slack.dev/reference/methods/chat.update)
- `chat.postMessage` with `"channel": "pr-reminders-test"` returns `ok` and the channel ID
- The same name on `chat.update` returns `ok: false`, `error: "channel_not_found"`
- So an edit needs the ID the post's response carried

## Slack rewrites a unicode emoji inside a `rich_text` text run into an `emoji` element [2026-09-19]

- Source: live post to the dev channel, comparing the sent payload with the `message.blocks` the
  response returned
- `{"type": "text", "text": "✅ Ready to merge", "style": {"bold": true}}` comes back as an
  `emoji` element with `name: "white_check_mark"` plus a `text` element holding `" Ready to merge"`,
  each keeping the style
- Rendering is unchanged, so a payload does not need to send `emoji` elements itself
- A read-back of a message is therefore not byte-comparable with what was sent

## Slack renders a timestamp in the reader's own timezone with `<!date^unix^{token}|fallback>` [2026-09-23]

- Source: [formatting message text](https://docs.slack.dev/messaging/formatting-message-text);
  live post to the dev channel
- Tokens: `{date_num}`, `{date}`, `{date_short}`, `{date_long}`, the three `_pretty` variants,
  `{time}`, `{time_secs}`, `{ago}`
- `{time}` renders 12-hour or 24-hour by the reading client's own setting. No token forces either
- `{date}` renders `February 18th, 2014`, `{date_short}` `Feb 18, 2014`, `{date_long}`
  `Tuesday, February 18th, 2014`. Each omits the year within six months of now
- The `_pretty` variants read `yesterday`, `today` or `tomorrow` where it applies, otherwise their
  base token's form
- The text after `|` shows when a client cannot process the date, so it carries the timezone the
  sender means
- It works inside a `context` block's `mrkdwn` element, and `_`-wrapping the whole line italicises
  the rendered time with it

## `slack-go` v0.29.0 builds a context block from `MixedElement`s, and `*TextBlockObject` is one [2026-09-19]

- Source: `slack-go@v0.29.0/block_context.go`, `block_object.go`
- `NewContextBlock(blockID string, mixedElements ...MixedElement) *ContextBlock`
- `*TextBlockObject` implements `MixedElement` through `MixedElementType()`, so an mrkdwn context
  line needs no wrapper type: `NewContextBlock("", NewTextBlockObject("mrkdwn", text, false, false))`

## A Slack canvas renders `<!date^…>` as raw text, so canvas markdown has no local-time option [2026-09-19]

- Source: live `canvases.edit` `insert_at_end` against the dev channel canvas, four variants read
  back by eye in the Slack client
- `<!date^1789807636^{time}|08:47 UTC>` renders literally, angle brackets and all. So do
  `{date_num} {time}` and `{ago}`, and the fallback after `|` never takes over
- The token works in message `mrkdwn`, canvas markdown is a different renderer
- A canvas timestamp therefore has to name its timezone in the text, as `canvasbuilder`'s
  `_Updated <date> <time> UTC_` does
- `canvases.create` is refused on a free workspace (`free_teams_cannot_create_standalone_canvases`),
  and `conversations.canvases.create` on a channel that already has one
  (`free_team_canvas_tab_already_exists`). A probe has to edit the existing canvas
- `conversations.info` gives the canvas's file ID under `channel.properties.tabs[]`, where a
  `type: "canvas"` tab carries `data.file_id`. `properties.canvas` was absent

## Two adjacent Slack `header` blocks stack their padding, and Block Kit exposes no spacing control [2026-09-21]

- Source: live `post` runs of this action against the dev channel off
  `message-sections-by-next-action`, read in the Slack client
- A `header` block carries its own vertical padding. An H2 header immediately followed by an H3
  header leaves a gap wider than either alone, with nothing between them in the payload
- No block or element field sets spacing. The only lever is an extra block, a `section` block
  holding a single space
- A spacing block cannot sit inside a `rich_text` block, whose elements are section, list, quote
  and preformatted only. So rows that need a spacing block between them have to be split across
  blocks
- Where a heading precedes a list with no gap wanted, a bold text run at the head of the list's
  own `rich_text` block renders tighter than a `header` block does

## An action input's `default:` applies only when `with:` omits the key, so an explicit `""` stays empty [2026-09-22]

- Source: `actions/runner`, `src/Runner.Worker/ActionRunner.cs` on `main`, line 214:
  `if (!inputs.ContainsKey(key)) { inputs[key] = manifestManager.EvaluateDefaultInput(...) }`
- The runner decides on whether the caller's `with:` block contains the key at all, never on the
  value. A workflow that sets an input to `""` keeps `""`; only omitting the key entirely gets the
  `action.yml` default
- This holds for a string-typed input the same as `old-pr-threshold-hours` (int-shaped) or
  `group-by-repository` (bool-shaped): every action input is a string to the runner regardless of
  how its value reads

## `slack-go` v0.21.1 and later return no `blocks` from `UnsafeApplyMsgOptions` [2026-09-23]

- Source: `slack-go@v0.29.0/CHANGELOG.md`, `## [0.21.1]`; `chat.go` `UnsafeApplyMsgOptions`,
  `formSender.BuildRequestContext`
- Blocks are marshalled at send time inside `formSender.BuildRequestContext`, as
  `json.Marshal(blockSet)`. `UnsafeApplyMsgOptions` returns the values before that, so they carry
  no `blocks` key
- The bytes a message is sent with are therefore `json.Marshal(message.Blocks.BlockSet)`
- `chat.update` goes through the same `formSender` as `chat.postMessage`:
  `sendConfig.BuildRequestContext` picks it for every mode but `chatResponse`

## `slack.BlockFromJSON` re-sends one block's JSON byte for byte [2026-09-23]

- Source: `slack-go@v0.29.0/block_json.go`
- Returns a `RawJSONBlock` whose `MarshalJSON` returns the stored bytes unchanged
- Given a JSON array, it keeps only the first block. A stored message has to be split into
  per-block `json.RawMessage` values first
- `MsgOptionBlocks` sends blocks through `json.Marshal`, so a `RawJSONBlock` goes out as stored
- Unmarshalling into `slack.Blocks` also covers today's block types, but nothing in the library
  tests that round trip for `header`, `rich_text` lists or `context`

## A Slack message link without the workspace subdomain opens the message [2026-09-23]

- Source: the maintainer clicked `https://slack.com/archives/<channel ID>/p<ts>` in the Slack
  client, and it opened the message
- `p<ts>` is the message timestamp with its dot removed: `1790146735.683649` becomes
  `p1790146735683649`
- The link Slack's own "Copy link" gives is `https://<workspace>.slack.com/archives/...`. The
  subdomain is not in any `chat.postMessage` response, and `auth.test` would be an extra call

## `chat.update` errors: `message_not_found`, `cant_update_message`, and `edit_window_closed` from the workspace's edit settings [2026-09-23]

- Source: [chat.update](https://docs.slack.dev/reference/methods/chat.update)
- `message_not_found`: "No message exists with the requested timestamp"
- `cant_update_message`: "Authenticated user does not have permission to update this message",
  also returned for message types the method cannot update
- `edit_window_closed`: "The message cannot be edited due to the team message edit settings".
  Unverified: whether those settings apply to a bot editing its own message
- `block_mismatch`: "Rich-text blocks cannot be replaced with non-rich-text blocks"
- A message with a `bot_id` never shows the `(edited)` label
- Slack always renders from `blocks` when given, and uses `text` only for notifications

## `chat.update` documents no `unfurl_links` or `unfurl_media`, where `chat.postMessage` does [2026-09-23]

- Source: [chat.update](https://docs.slack.dev/reference/methods/chat.update) arguments;
  `slackapi/slack-api-specs` `web-api/slack_web_openapi_v2.json`, `paths["/chat.update"]`
  parameters; `slackapi/node-slack-sdk` `main`, `packages/web-api/src/types/request/chat.ts`
  `ChatUpdateArguments`; `slackapi/python-slack-sdk` `main`, `slack_sdk/web/client.py`
  `chat_update`
- `chat.update` takes `as_user`, `attachments`, `blocks`, `channel`, `link_names`, `parse`,
  `text`, `ts`. The Node SDK adds `file_ids`, `reply_broadcast` and metadata, still no unfurl
  arguments
- slack-go's `MsgOptionDisableLinkUnfurl` sets `unfurl_links=false` on whatever endpoint the
  message goes to (`slack-go@v0.29.0/chat.go`), so it sends on an update, but Slack does not
  document honouring it there
- So an edit that adds a link has no documented way to suppress its preview
- [Unfurling links in messages](https://docs.slack.dev/messaging/unfurling-links-in-messages):
  in its `chat.postMessage` example, a link to text content does not unfurl unless
  `unfurl_links: true` is passed. Media links unfurl by default, inside Block Kit blocks too. The
  page says nothing about edits
- The maintainer sees no preview on PR links, including ones an update run's `chat.update` adds to
  the message after the post

## `slack-go` v0.29.0 returns a Slack API error as `slack.SlackErrorResponse`, its `Err` the error code [2026-09-23]

- Source: `slack-go@v0.29.0/misc.go` `SlackResponse.Err`, `SlackErrorResponse`; `chat.go`
  `sendResponseFull`
- A response with `ok: false` becomes `SlackErrorResponse{Err: t.Error, ...}`, a value type whose
  `Error()` returns `Err` alone
- `UpdateMessage` and `PostMessage` return it unwrapped from `sendResponseFull`, so
  `errors.As(err, &slack.SlackErrorResponse{})` reaches the code

## A bot's `chat.update` of a stored payload renders as posted, and `{date_pretty}` capitalises `Today` [2026-09-24]

- Source: two live `post` runs of this action against the dev channel off
  `claude/inspiring-shannon-2x6up8`, read in the Slack client
- The edited message kept every stored block as it was, showed no `(edited)` label, and grew no
  link preview
- `_⚠️ Stale, updated <!date^…^{date_pretty} at {time}|…>_` in a context block's `mrkdwn`
  rendered as `⚠️ Stale, updated Today at 9:10 PM`: the unicode emoji renders, and `Today` is
  capitalised mid-sentence, where the formatting docs write `today`

## GitHub's repository-level "List artifacts" has no sort parameter and documents no order [2026-09-25]

- Source: [REST: Actions artifacts](https://docs.github.com/en/rest/actions/artifacts), "List
  artifacts for a repository" and "List workflow run artifacts"
- The repository-level list takes only `per_page` (max 100), `page` and `name`. The per-run list
  also takes `direction`, default `desc`
- Observed: the repository-level list returns newest first. A dev-channel run with 385 artifacts
  named `pr-slack-reminder-state` downloaded one created 2 minutes earlier from page 1
- `githubclient.FetchLatestArtifactByName` reads page 1 only, so past 100 artifacts it relies on
  that undocumented order
- Expired artifacts stay listed, with `expired: true`, and cannot be downloaded

## `::warning::` and `::error::` annotations cap at 10 per type per step and 4096 characters each [2026-09-26]

- Source: [Workflow commands](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-commands);
  [REST: check runs](https://docs.github.com/en/rest/checks/runs); `actions/runner@15231be`
  `src/Runner.Worker/ExecutionContext.cs` (`_maxCountPerIssueType = 10`,
  `_maxIssueMessageLength = 4096`)
- Syntax: `::warning file={name},line={line},endLine={endLine},title={title}::{message}`, every
  parameter optional, so `::warning::message` works. Command and parameter names are case
  insensitive
- Each shows in the job log and as an annotation on the run's summary page
- "GitHub Actions are limited to 10 warning annotations and 10 error annotations per step."
  Past that, the line still prints to the log, without an annotation
- The runner truncates a message past 4096 characters. No docs page states this length

## A workflow command's message escapes `%`, CR and LF as `%25`, `%0D` and `%0A` [2026-09-26]

- Source: `actions/toolkit@a7911ca` `packages/core/src/command.ts` (`escapeData`,
  `escapeProperty`); `actions/runner@15231be` `src/Runner.Common/ActionCommand.cs`
  (`UnescapeData`), `src/Runner.Sdk/ProcessInvoker.cs`. The workflow commands docs page never
  mentions escaping
- `escapeData` replaces `%` first, then `\r` and `\n`. Properties such as `title` also map `:` to
  `%3A` and `,` to `%2C`
- The runner reads output one line at a time, so an unescaped multiline message annotates its
  first line only, and the rest prints as plain log lines
- The runner restores real newlines from the escaped form. See [§ An escaped newline is a line break in the job log and the API, but a space on the run's summary page](#an-escaped-newline-is-a-line-break-in-the-job-log-and-the-api-but-a-space-on-the-runs-summary-page-2026-09-26)

## The runner parses workflow commands from stderr as well as stdout, but only at a line's start [2026-09-26]

- Source: `actions/runner@15231be` `src/Runner.Worker/Handlers/NodeScriptActionHandler.cs`
  (one command-parsing `OutputManager` each for stdout and stderr),
  `src/Runner.Common/ActionCommand.cs` `TryParseV2`
- The docs only say commands go "to the runner over `stdout`". Stderr parsing is runner
  behaviour, not a documented contract
- `TryParseV2` trims leading whitespace, then requires the line to start with `::`. Any prefix,
  such as a `log` timestamp, turns the command into plain text
- A child process run with `stdio: 'inherit'` by a node action writes straight to the streams
  the runner reads
- A `run` step parses stderr commands too, and annotates them (probe run 36231600149)

## An escaped newline is a line break in the job log and the API, but a space on the run's summary page [2026-09-26]

- Source: probe run 36231600149 (job 108375674818), `echo` lines from a `run` step on a temp
  branch; its annotations read via `GET /repos/{owner}/{repo}/check-runs/{job_id}/annotations`
  and the summary page's DOM
- `%0A` in a message:
  - Job log: real line breaks. Only the first line carries the `##[error]` prefix
  - API: `\n` kept in `message`
  - Summary page: the `annotation-message` element has `white-space: normal`, so the lines
    run together with spaces. `%0D` shows the same way
- `%25` shows as `%` everywhere
- The summary page shows `title` as the annotation's heading. Without `title`, the heading is the
  job name
- Stdout and stderr are not ordered against each other: a stderr command written after a stdout
  line printed before it in the log

## GitHub's "List artifacts" with a `name` filter returns 200 and an empty list when nothing matches [2026-09-26]

- Source: Build run 36230375245 (job 108372278091, PR #67). Each e2e step logged
  `Found 0 artifacts with name "pr-slack-reminder-e2e-…-state"` using the e2e GitHub App token
- The repository-level list returns HTTP 200 with `total_count` 0, never a 404
- So a missing artifact is detectable only by the empty list

## A public repository's artifacts list and download without `actions: read` [2026-09-26]

- Source: PR Reminder run 36233796342 (job 108381774519, PR #68). With `actions: read` removed
  from the job's `permissions`, leaving `contents: read` and `pull-requests: read`, the
  `GITHUB_TOKEN` listed 12 state artifacts and downloaded the newest
- So removing the permission cannot fake a failed state load on this repository. An invalid
  `github-token-for-state` does: run 36233911019 got `401 Bad credentials` on the list

## A step can list and download an artifact uploaded earlier in the same, still running workflow run [2026-09-26]

- Source: Build run 36234329142 (job 108383254033, PR #69)
- The e2e post step's state was uploaded by `actions/upload-artifact` v7.0.1. The update step, two steps later, logged `Found 1 artifacts with name "pr-slack-reminder-e2e-grouped-canvas-state"` and downloaded ID 10903097879, created 2 seconds earlier
- The next upload's `overwrite: true` logged `Artifact … (ID: 10903097879) deleted`, so the download was this run's artifact, not an earlier run's
- The e2e GitHub App token downloads them too. On this public repository that says nothing about
  `actions: read`. See [§ A public repository's artifacts list and download without `actions: read`](#a-public-repositorys-artifacts-list-and-download-without-actions-read-2026-09-26)

## Dependabot skips Go tool directive modules unless allow-listed [2026-09-26]

- Source: [dependabot/dependabot-core#12050](https://github.com/dependabot/dependabot-core/issues/12050), open since 2025-04-14, and [octomation/go-module#546](https://github.com/octomation/go-module/issues/546)
- Go writes every `tool` module's requirement as `// indirect`, also after `go mod tidy` (checked on `tools/go.mod` with Go 1.26)
- Dependabot version updates skip indirect Go modules by default, so a tool pin never gets a PR
- Reported working: an `allow` entry per tool module with `dependency-type: "all"`
  - An `allow` list replaces the default for its whole update entry, so the tools module needs an entry of its own
- Unverified: whether `dependency-type: "all"` with no `dependency-name` covers them too

## Dependabot never bumps the go.mod `toolchain` directive, so a Go standard library fix needs a manual bump [2026-10-25]

- Source: [dependabot/dependabot-core#13520](https://github.com/dependabot/dependabot-core/issues/13520), a feature request open since 2025-11-11 with no maintainer reply
- Neither version updates nor security updates touch `toolchain`. No Dependabot alert flags a vulnerable `toolchain` either
- `govulncheck` in CI is the only signal: it fails on a standard library vulnerability fixed in a newer patch release
- `actions/setup-go` v7 with `go-version-file: go.mod` installs the `toolchain` version and sets `GOTOOLCHAIN: local` (CI job log, run 40186074161)

## Dependabot cooldown delays version updates only, never security updates [2026-11-22]

- Source: [Dependabot options reference § cooldown](https://docs.github.com/en/code-security/dependabot/working-with-dependabot/dependabot-options-reference), read 2026-11-22
- A new release isn't offered as a version update until its cooldown, counted from the release, has passed. Without a `cooldown` key the default is 3 days
- Keys: `default-days`, `semver-major-days`, `semver-minor-days`, `semver-patch-days`, `include`, `exclude` (up to 150 names each, `*` wildcards). `exclude` beats `include`
- `gomod` and `npm` support the `semver-*-days` keys. `github-actions` supports `default-days` only
- Security updates ignore cooldown. They need Dependabot alerts and security updates turned on in the repository settings
- A group with `applies-to: security-updates` bundles security PRs. Without one each security fix gets its own PR

## `go-github` v78 never retries a 5xx or network error, and sets no HTTP timeout [2026-09-26]

- Source: `go-github/v78@v78.0.0/github/github.go` in the module cache: `bareDo`, `NewClient`
- `bareDo` sends once and returns on error, with no loop
  - Its only retry is opt-in, once, after a primary rate limit resets: the ctx key `SleepUntilPrimaryRateLimitResetWhenRateLimited`
- `NewClient(nil)` builds a bare `&http.Client{}`, so a request has no deadline beyond its ctx
- A failed request returns the `*Response` whenever one arrived, and a nil `*Response` on a network error
  - When the ctx is done, `bareDo` returns `ctx.Err()` itself, unwrapped
- A non-2xx status is a `*ErrorResponse`, its status on `Response.StatusCode` and on the returned `*Response`

## `go-github` v78 reports rate limits only as a 403, and short-circuits a request while one lasts [2026-09-26]

- Source: `go-github/v78@v78.0.0/github/github.go`: `CheckResponse`, `checkRateLimitBeforeDo`, `checkSecondaryRateLimitBeforeDo`
- A 403 with `x-ratelimit-remaining: 0` is a `*RateLimitError`; a 403 naming the secondary or abuse limit is an `*AbuseRateLimitError`
- While a known limit lasts, the next call returns that error with a synthetic 403 `*Response` and sends nothing
- No code handles 429: it arrives as a plain `*ErrorResponse`

## `go-github` v78 `DownloadArtifact` returns a plain error on a non-302, with the `*Response` [2026-09-26]

- Source: `go-github/v78@v78.0.0/github/actions_artifacts.go`: `DownloadArtifact`, `downloadArtifactWithoutRateLimit`
- Unless `RateLimitRedirectionalEndpoints` is set, it calls the transport once, skipping `CheckResponse` and the rate-limit short-circuit
  - A 302 returns the `Location` URL
  - Any other status returns `fmt.Errorf("unexpected status code: …")` and the `*Response`, so the status is read off the `*Response`, not the error
  - A network error returns a nil `*Response`
- The request carries the ctx
- The redirect URL expires after 1 minute, and an expired artifact answers `410 Gone` ([Download an artifact](https://docs.github.com/en/rest/actions/artifacts#download-an-artifact))

## `go-github` v78 returns the 2xx `*Response` with the error when reading or decoding the body fails [2026-09-26]

- Source: `go-github/v78@v78.0.0/github/github.go`: `Client.Do`, which decodes the body after `BareDo` succeeds and returns `resp, decErr`
  - Reproduced against a local httptest server, not GitHub: a server sending headers then hanging gave `ListArtifacts` a `context deadline exceeded` error with a `200 OK` `*Response`
- So a 2xx status alone does not mean the call succeeded, nor that its failure was permanent

## GitHub ends a request after 10 seconds of processing, with a 502 or 504 on GraphQL [2026-09-26]

- Source: [GraphQL rate and query limits](https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api) § Timeouts, [Troubleshooting the REST API](https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api)
- GraphQL answers `502` or `504`. A GraphQL timeout also costs extra primary rate-limit points for the next hour
- REST answers a "Server Error"; the status code is not documented
- GitHub reserves the right to change the window
- Neither page gives backoff advice for a 5xx or a timeout: only "simplify your request or try your request later". The REST best-practices page's backoff rules cover rate limits only

## Claude Code reads `AGENTS.md` natively when no `CLAUDE.md` exists, from v2.1.277 [2026-09-26]

- Source: [Claude Code docs, How Claude remembers your project § AGENTS.md](https://code.claude.com/docs/en/memory#agents-md)
- A `CLAUDE.md`, `.claude/CLAUDE.md` or `CLAUDE.local.md` in the working directory or above it makes Claude read those instead of `AGENTS.md`
- `@path` imports inside `AGENTS.md` expand, and subagents load it as they would a `CLAUDE.md`
- Not read: `AGENTS.local.md`, `AGENTS.override.md`, anything under `.agents/`
- Not read before v2.1.277, with the built-in `agents-md` plugin disabled, or in some first sessions after upgrading from v2.1.276 or earlier
- `InstructionsLoaded` hooks don't fire for it

## GitHub builds a heading's anchor by lowercasing it, dropping punctuation and turning spaces into hyphens [2026-09-26]

- Source: [github-slugger](https://github.com/Flet/github-slugger) `index.js`, the library GitHub-style Markdown tools use to match GitHub's anchors
- `slug()` lowercases, removes the characters its `regex.js` lists (punctuation and symbols, emoji included), then replaces each space with `-`
- A repeated slug gets `-1`, then `-2`: the first copy keeps the bare slug
- Unverified: that github.com renders every heading exactly this way. The README's own anchor links, such as `#-github-token-setup` for a heading opening with an emoji, resolve under it
- `.github/scripts/checkreferences` approximates `regex.js` as "keep letters, digits, `-` and `_`"

## A submitted review removes its author from a PR's requested reviewers [2026-09-29]

- Source: [REST review requests](https://docs.github.com/en/rest/pulls/review-requests), "Get all requested reviewers"
- "Once a requested reviewer submits a review, they are no longer considered a requested reviewer"
- The doc names no review state, so it covers `COMMENTED`, `APPROVED` and `CHANGES_REQUESTED` alike
- A team request is removed once one member reviews, and the review is recorded under that user ([community discussion 16853](https://github.com/orgs/community/discussions/16853), [cli/cli#762](https://github.com/cli/cli/pull/762))
- Unverified: that an implicit review from a single inline comment removes the request too
- `requested_reviewers` needs Pull requests read ([fine-grained PAT permissions](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens))

## Every GraphQL `Team` field needs `read:org`, and selecting one fails the whole query without it [2026-09-29]

- Source: [cli/cli#812](https://github.com/cli/cli/issues/812); [superset#7788](https://github.com/superset-sh/superset/pull/7788/files)
- The error: "The 'name' field requires one of the following scopes: ['read:org', 'read:discussion']"
- `reviewRequests.nodes.requestedReviewer` is the union `Bot | EnterpriseTeam | Mannequin | Team | User`, nullable ([schema](https://raw.githubusercontent.com/github/docs/main/src/graphql/data/fpt/schema.docs.graphql))
- Neither fix narrowed the selection: cli added the scope, superset moved to REST
- Unverified: whether a selection with no `Team` field passes, and how `GITHUB_TOKEN` fares either way
- Third party, unverified: a code-owner team request can come back as `requestedReviewer: null` with `asCodeOwner: true` ([notaharness/n10#231](https://github.com/notaharness/n10/pull/231))

## GraphQL has no push time for a PR's commits: `Commit.pushedDate` is deprecated [2026-09-29]

- Source: [schema](https://raw.githubusercontent.com/github/docs/main/src/graphql/data/fpt/schema.docs.graphql); [changelog.json](https://raw.githubusercontent.com/github/docs/main/src/graphql/data/fpt/changelog.json)
- `pushedDate: DateTime @deprecated(reason: "`pushedDate` is no longer supported. Removal on 2023-07-01 UTC.")`, still in the schema text
- `committedDate` and `authoredDate` are set by git, not by the push
- `PullRequestCommit` carries no timestamp. `HeadRefForcePushedEvent.createdAt` dates force-pushes only
- `PullRequestReview.commit` (nullable) against `PullRequest.headRefOid` shows the head moved since a review, not who moved it: a reviewer's push or "Update branch" moves it too

## Resolving a review thread triggers no GitHub Actions workflow [2026-09-29]

- Source: [events that trigger workflows](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows), its source in `github/docs` `content/actions/reference/workflows-and-actions/events-that-trigger-workflows.md`
- `pull_request_review_thread` exists as a webhook event but is not on the page, which has no occurrence of `review_thread`
- `pull_request` lists `review_requested` and `review_request_removed` among its activity types

## "Re-request review" puts a reviewer back into `reviewRequests`, and their earlier review stays [2026-09-29]

- Source: live check by the maintainer on a team repository PR, 2026-09-29, with `gh api`
- Before the click, REST `GET /pulls/{n}/requested_reviewers` listed `users: []`. After it, `users: ["hellej"]`
- GraphQL `reviewRequests` then held `{"__typename":"User","login":"hellej"}`, and `reviews` still held that user's earlier `APPROVED` review
- The click created a `review_requested` timeline event, `requested_reviewer: "hellej"`, so it fires the `pull_request: review_requested` trigger
- The earlier review was `APPROVED` and the request was to oneself. Unverified whether either changes the result for a `CHANGES_REQUESTED` review by someone else
- Not settled here: `GITHUB_TOKEN` against a `Team` node. The token used can read `Team.slug`

## `assistant.threads.setStatus` works with only `chat:write` and shows a grey line under a channel message [2026-10-03]

- Source: probe in `pr-reminders-test`, 2026-10-03, `.local/message-payloads/027_assistant_status_parent_payload.json`. The token's `x-oauth-scopes` from `auth.test`: `chat:write,users:read,users:read.email,channels:read,groups:read,canvases:write`, no `assistant:write`
- Body `{"channel_id", "thread_ts", "status"}`, `thread_ts` being an ordinary top-level bot message in a public channel, not an assistant thread. Returned `ok: true`
- In the channel view it rendered directly under the parent message: the bot's avatar, then grey text
- With `loading_messages: ["Counting PRs"]` also set, the line showed `Counting PRs`, not the `status` text
- `status: ""` returned `ok: true`. Unverified: whether it cleared the line, and when the line expires on its own
- Unverified: notifications, unread badges, and whether other channel members see the line

## `timelineItems` filters `itemTypes` before paging and returns events oldest first, measured only [2026-10-03]

- Source: [schema](https://docs.github.com/public/fpt/schema.docs.graphql) for the arguments; `gh api graphql` against public repositories for the rest, 2026-10-03
- `PullRequest.timelineItems` takes `first`, `last`, `after`, `before`, `skip`, `since` and `itemTypes: [PullRequestTimelineItemsItemType!]`. `READY_FOR_REVIEW_EVENT` and `CONVERT_TO_DRAFT_EVENT` are values of that enum
- No doc states the order. Measured oldest first:
  - `microsoft/vscode#288294`, filtered on both draft event types: ready, convert, ready, convert, in time order
  - On `microsoft/vscode#339433` and `#339384`, `first: 1` returned an earlier event than `last: 1`
- No doc says the filter runs before paging. Measured: on `kubernetes/kubernetes#141745` (152 timeline items) and `#141020` (144), the ready event sits past the first 100 unfiltered items, and the filtered `first: 1` still returned it
- `totalCount` ignores `itemTypes`: a filtered connection with no nodes still reported the unfiltered count. Read `nodes`, or `filteredCount`

## GitHub records a `ReadyForReviewEvent` on each draft-to-ready switch, never when a PR is opened as non-draft [2026-10-03]

- Source: `gh api graphql`, 2026-10-03. No doc states either way ([issue event types](https://docs.github.com/en/rest/using-the-rest-api/issue-event-types) only says "The pull request was marked as ready for review.")
- `kubernetes/kubernetes#142646`, `#142645`, `#142642`, `#142638`: `isDraft: false`, no ready or convert events
- `microsoft/vscode#288294` holds two ready events, and is `isDraft: true` now: a re-drafted PR keeps its earlier events
- `ReadyForReviewEvent.createdAt` is `DateTime!`; its `actor` is nullable ([schema](https://docs.github.com/public/fpt/schema.docs.graphql))
- Unverified: PRs from before drafts existed, and an `isDraft: false` PR that started as a draft but carries no event

## A filtered `timelineItems(first: 1)` adds no GraphQL cost to a query on 25 aliased PRs [2026-10-03]

- Source: [rate limits](https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api); `gh api graphql` on `kubernetes/kubernetes`, 2026-10-03
- By the formula: 25 PRs × `first: 1` is 25 requests, 0.25 points
- Measured: 25 open PRs with `reviews`, `comments` and `reviewThreads` at `first: 100`, no nested thread `comments`, cost 1, and adding the filtered connection kept it at 1
- This action's own enrichment query costs about 1 per PR, and adding the connection left that unchanged. See [§ The GraphQL cost formula overestimated a search, but matches the enrichment query's logged cost of about 1 per PR: read `rateLimit.cost`](#the-graphql-cost-formula-overestimated-a-search-but-matches-the-enrichment-querys-logged-cost-of-about-1-per-pr-read-ratelimitcost-2026-10-03)

## Filtered `timelineItems` returns `ReadyForReviewEvent` under `GITHUB_TOKEN` and a GitHub App token [2026-10-03]

- Source: Build run 37152107647 (E2E step, GitHub App token, 3 repositories) and PR Reminder run 37152109084 (`build-first=true`, `GITHUB_TOKEN` with `pull-requests: read` and `contents: read`), 2026-10-03
- Both logged `first ready for review: 2026-10-03T20:35:44Z` for `hellej/pr-slack-reminder-action#78`, opened as a draft and marked ready through the API, and `never` for every other PR, all opened as non-draft
- This doesn't isolate the permission granting it: the repository is public and the job grants both permissions. The REST timeline endpoint takes Issues read or Pull requests read ([timeline](https://docs.github.com/en/rest/issues/timeline?apiVersion=2022-11-28)). See [§ No GitHub page documents the token permission for any GraphQL field](#no-github-page-documents-the-token-permission-for-any-graphql-field-2026-09-12)

## A message with `blocks` shows its top-level `text` only in notifications [2026-10-03]

- Source: [chat.postMessage](https://docs.slack.dev/reference/methods/chat.postMessage) `text` argument; [chat.update](https://docs.slack.dev/reference/methods/chat.update); slack-go v0.29.0 `chat.go` `MsgOptionText`
- `chat.update`: Slack renders `blocks` and uses `text` "only for notifications"
- slack-go sets `text` through `MsgOptionText`, apart from `MsgOptionBlocks`
- Unverified: which field feeds the channel list or unread preview, and whether a `chat.update` that changes `text` notifies anyone

## GitHub App bot logins end in `[bot]`, and GraphQL drops the suffix [2026-10-03]

- Source: `gh api 'users/dependabot[bot]'` and `gh api 'users/renovate[bot]'`, 2026-10-03; `gh api graphql` on `hellej/pr-slack-reminder-test-repo-1` PRs #31 and #32
- REST returns `login: "dependabot[bot]"` and `login: "renovate[bot]"`, both `type: "Bot"`
- GraphQL returns a Dependabot PR's author as `{"__typename": "Bot", "login": "dependabot"}`, no suffix. `githubclient` appends it (`collaboratorFromAuthorNode`)
- `renovate[bot]` is Mend's hosted app. A self-hosted Renovate posts under whatever account runs it

## GitHub search matches PRs created by an app with `author:app/USERNAME` [2026-10-04]

- Source: [searching issues and pull requests](https://docs.github.com/en/search-github/searching-on-github/searching-issues-and-pull-requests), `author:app/USERNAME`
- Matches issues and PRs created by the integration account `USERNAME`
- `USERNAME` is the bot login without `[bot]`: `author:app/dependabot` returns `dependabot[bot]` PRs (web search on `hellej/pr-slack-reminder-test-repo-1`, 2026-10-04)

## Repeated `repo:` qualifiers in a GitHub web search OR together [2026-10-04]

- Source: web search `is:pr author:app/dependabot repo:hellej/pr-slack-reminder-test-repo-1 repo:hellej/pr-slack-reminder-action`, 2026-10-04
- It returned 85 PRs, the sum of each repository searched alone
- Unverified for the REST and GraphQL `search`

## `slack-go` v0.29.0 returns a transport error as is, a 429 as `*RateLimitedError` or `StatusCodeError`, any other non-200 as `StatusCodeError` [2026-10-10]

- Source: `slack-go@v0.29.0/misc.go` `doPost`, `checkStatusCode`; `status_code_error.go`
- `doPost` returns the `http.Client.Do` error unwrapped: a `*url.Error`, a DNS failure or refused connection under it as `*net.OpError` with `Op == "dial"`
- A 429 with a `Retry-After` header becomes `*slack.RateLimitedError{RetryAfter}`. An unparseable header returns the `strconv` error instead
- Any other non-200, a 429 without `Retry-After` included, becomes `slack.StatusCodeError{Code, Status}`, its `Error()` `slack server error: <Status>`. The body is not parsed
- A 200 with `ok: false` is `slack.SlackErrorResponse`. See [§ `slack-go` v0.29.0 returns a Slack API error as `slack.SlackErrorResponse`, its `Err` the error code](#slack-go-v0290-returns-a-slack-api-error-as-slackslackerrorresponse-its-err-the-error-code-2026-09-23)
- `PostMessageContext`, `UpdateMessageContext`, `DeleteMessageContext` and `EditCanvasContext` take a ctx, used as the request's ctx
- A ctx deadline hit while reading the body, after the headers arrived, returns a bare `context.DeadlineExceeded`, not a `*url.Error`. One hit before the headers returns a `*url.Error`
  - Source: httptest probe with `slack.New(..., slack.OptionAPIURL(<httptest server>))`, the server sending headers and part of the body then stalling, 200ms ctx, Go 1.26.7, slack-go v0.29.0, `UpdateMessageContext` and `PostMessageContext`

## `chat.postMessage` has no idempotency key, and `internal_error` or `fatal_error` may follow a partial success [2026-10-10]

- Source: [chat.postMessage](https://docs.slack.dev/reference/methods/chat.postMessage), arguments and errors tables, read 2026-10-10
- No argument dedupes a post. `client_msg_id` appears only in two error descriptions, not as an argument
- `internal_error` and `fatal_error`: the docs warn part of the operation may have succeeded
- `ratelimited`: "Refer to the `Retry-After` header for when to retry the request"
- `service_unavailable`: "The service is temporarily unavailable"
- `request_timeout`: the POST data was missing or truncated
- `rate_limited` is a separate code: "Application has posted too many messages"
- Unverified: that Slack never posts on a 429 or `ratelimited`. The docs don't say
- The docs don't say whether a post that got `service_unavailable` went through

## `PullRequestReview.submittedAt` is a nullable `DateTime`, and a scalar adds no GraphQL cost by the formula [2026-10-12]

- Source: [Pulls reference](https://docs.github.com/en/graphql/reference/pulls), `PullRequestReview`. The objects page no longer lists its fields
- `submittedAt` is `DateTime`, nullable: "Identifies when the Pull Request Review was submitted"
- `createdAt` is `DateTime!`
- `publishedAt` is nullable too. Its description says "comment", and the page doesn't say how it differs from `submittedAt`
- Undocumented: that `submittedAt` is null on a `PENDING` review, and that a single inline diff comment's review has it set
- Source: [Rate limits and query limits for the GraphQL API](https://docs.github.com/en/graphql/overview/rate-limits-and-node-limits-for-the-graphql-api)
  - The formula counts the requests each connection needs, at its `first` or `last` limit. A scalar is not a connection, so adding one leaves the formula's cost unchanged
  - The page never mentions scalars, so this follows from the formula only. `rateLimit.cost` is the measured figure

## Slack message metadata caps at 4000 bytes, drops an oversized payload silently, and reads back only with `channels:history` [2026-10-17]

- Source: probe in `pr-reminders-test`, 2026-10-17: `chat.postMessage` and `chat.update` with `metadata: {event_type, event_payload}`, then `conversations.history` with `include_all_metadata=true`, using the dev bot token. Docs: [Message metadata](https://docs.slack.dev/messaging/message-metadata/), [chat.postMessage](https://docs.slack.dev/reference/methods/chat.postMessage/), [conversations.history](https://docs.slack.dev/reference/methods/conversations.history/), read 2026-10-17
- Posting and editing metadata worked with the bot token and `chat:write` only, no manifest schema registered
- Limit: "The total size of a message's metadata should not exceed 4000 bytes"
  - An oversized payload still returns `ok: true`, with `warning: metadata_too_large`, and the metadata is dropped
  - An oversized `chat.update` also left no metadata on a message that had some before
  - The docs list `metadata_too_large` as an error but give no number
- `chat.update` without a `metadata` argument keeps the existing metadata
- The `chat.postMessage` and `chat.update` responses echo the stored metadata under `message.metadata`
- Reading it back: `conversations.history` returned `missing_scope`, needing `channels:history` (`groups:history` for private channels). The dev token has `chat:write,users:read,users:read.email,channels:read,groups:read,canvases:write`
- `conversations.history` is Tier 3 for internal apps. New apps distributed outside the Marketplace get 1 request per minute since 2025-05-29
- Measured against this action's state file:
  - A dev run's state minus `lastWrittenMessage` was 4358 bytes minified, over the limit with 1 tracked PR: `mergedPRCache` alone was 4018 bytes for 6 PRs
  - Tracked PR refs only, plus a 64 character hash: 40 refs took 3121 bytes and fit, 60 refs took 4621 bytes and were dropped

## A user mention in a bot's `canvases.edit` replace notifies the user on every write [2026-10-25]

- Source: manual probe on `pr-reminders-test` with the `slack-message-probe` and `slack-canvas-probe` skills, one human checking. Notifications were "Everything", the canvas closed in their client
- A `chat.postMessage` with `<@U…>` notified the user
- A `canvases.edit` replace with `![](@U…)` notified the user
- 3 more replaces 90 seconds apart, each rewriting the same mention, notified the user each time
- So a canvas that mentions people re-notifies them on every refresh. `canvasbuilder` names people instead
- Not tested: an edit that leaves an existing mention untouched, since every write replaced the whole content

## `PullRequest.statusCheckRollup` and `isRequired` populate under `pull-requests: read` on `GITHUB_TOKEN`, in a public repository [2026-10-31]

- Source: PR Reminder run 41196901365 (workflow dispatch on the plan branch, since reverted). Two probe jobs ran the same queries against closed PR 99 of this repository, one with `pull-requests: read` alone (log: `Metadata: read`, `PullRequests: read`), one with `checks: read` and `statuses: read` added
- Both jobs returned identical data, so `checks: read` and `statuses: read` made no difference here
- `pullRequest { statusCheckRollup { state contexts(first: 100) { totalCount pageInfo { hasNextPage } nodes { __typename ... on CheckRun { name status conclusion isRequired(pullRequestNumber: $n) } ... on StatusContext { context state isRequired(pullRequestNumber: $n) } } } } }` worked directly on `PullRequest`
  - The `commits(last: 1) { nodes { commit { statusCheckRollup ... } } }` path returned the same contexts
- PR 99 read `state: SUCCESS` with 5 contexts, all `CheckRun`:
  - `build` (twice) and `lint & unit tests`: `isRequired: true`
  - `reminder`: `isRequired: false`
  - `publish coverage`: `conclusion: SKIPPED`, `isRequired: false`
  - So `isRequired` marks required checks per context, and the rollup `state` was not enough to tell which
- Each probe query cost 1 point (`rateLimit.cost`), single PR
- `mergeStateStatus` and `mergeable` both read `UNKNOWN` on that closed PR. `reviewDecision` read `REVIEW_REQUIRED` because PR 99 merged without an approval: on this repository merged PRs with an approval on the head commit (57, 59, 63, 89, 97) read `APPROVED`, admin-merged ones without (61, 65, 78, 83, 92, 95, 99, 101) read `REVIEW_REQUIRED`, PR 85 reads null (`gh api graphql`, 2026-11-01)
- Open PR 3, which has no checks, read `statusCheckRollup: null` (probe run by the repository owner with their own `gh` login, same day, `mergeStateStatus: DIRTY`)
  - So a PR with no checks reads a null rollup, not an empty `contexts`
- `build` appears twice in PR 99's contexts, as two distinct check runs, so a consumer keyed by check name would merge them
- Not shown by this run:
  - A private repository, or a fine-grained PAT or App token. The repository is public, so see [§ GitHub's GraphQL API has no anonymous access, so REST's public-resource carve-out does not transfer](#githubs-graphql-api-has-no-anonymous-access-so-rests-public-resource-carve-out-does-not-transfer-2026-09-12). For a GitHub App token in a private repository, see [§ `PullRequest.statusCheckRollup` needs `checks: read` in a private repository: an App token without it gets `FORBIDDEN` on the field](#pullrequeststatuscheckrollup-needs-checks-read-in-a-private-repository-an-app-token-without-it-gets-forbidden-on-the-field-2026-11-01)
  - Where this repository's required checks come from, branch protection or a ruleset
  - A failing or pending required check, or a branch with no protection
- Later, job 124842120624 of run 41304537007: the E2E App token, holding read-only `checks` and no `statuses`, read public `hellej/pr-slack-reminder-test-repo-3` PR 14's ruleset-required commit status `fixture-check` as failing, with no error. So in a public repository an App token reads a `StatusContext` without `statuses`, and `isRequired` reports a ruleset-required status

## GitHub documents nothing about re-run attempts in `statusCheckRollup.contexts`, and third-party reports disagree [2026-10-31]

- Source: research over [GraphQL commits reference](https://docs.github.com/en/graphql/reference/commits), [REST check runs](https://docs.github.com/en/rest/checks/runs), [REST check suites](https://docs.github.com/en/rest/checks/suites), [re-running workflows and jobs](https://docs.github.com/en/actions/managing-workflow-runs-and-deployments/managing-workflow-runs/re-running-workflows-and-jobs). No live check
- `contexts` is described only as "A list of status contexts and check runs for this commit", and the rollup `state` as "The combined status for the commit"
- No page says whether a re-run replaces the failed attempt or lists beside it, nor whether the rollup `state` ignores a superseded attempt
- REST's list endpoints take `filter=latest|all`, and GitHub limits same-name check runs to 1000 per suite. Neither says what "latest" means for a re-run
- Third-party reports contradict each other: one says only the latest attempt is listed, another says the rollup `state` stays `FAILURE` after a successful re-run
- Unverified: settling it needs a live PR whose required check failed and then passed on a re-run

## The GitHub MCP tools wrap a PR description URL over about 150 characters in backticks, breaking the link [2026-10-31]

- Source: plan 019's draft PR, description read back after writing it
- A 145 character URL stayed intact, a 152 character one came back wrapped in backticks
- Unverified: where between 146 and 151 characters the wrapping starts. `checkprdescription` fails a URL over 150

## `workflow_run` runs the default branch's workflow file on another workflow's completion, and `check_suite` and `check_run` skip suites GitHub Actions created [2026-11-01]

- Source: [events that trigger workflows](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows). No live check
- "This event will only trigger a workflow run if the workflow file exists on the default branch." `GITHUB_SHA` and `GITHUB_REF` are the default branch's
- "A workflow run is triggered regardless of the conclusion of the previous workflow." Filter in a job or step `if:` on `github.event.workflow_run.conclusion`
- At most three levels of workflows chain through `workflow_run`
- `check_suite` and `check_run` do "not trigger workflows if the check suite was created by GitHub Actions", so neither reacts to an Actions CI run
- Inferred, not documented: `workflow_run` doesn't react to an external CI app's checks
- Not documented: whether `completed` fires again for a re-run, and whether it fires for a fork PR's run. The [secure use page](https://docs.github.com/en/actions/reference/security/secure-use) only implies the second, by warning against `workflow_run` with untrusted PRs

## GitHub Actions runs no `pull_request` workflow while the PR has a merge conflict [2026-11-01]

- Source: [Events that trigger workflows § pull_request](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows)
- "Workflows will not run on `pull_request` activity if the pull request has a merge conflict. The merge conflict must be resolved first"
- `pull_request_target` runs even with a conflict
- The page says nothing about `pull_request_review` or `issue_comment` on a conflicting PR
- Inferred, not checked live: a push to a conflicting PR's branch gets no check run from a `pull_request` workflow, so that head commit's checks stay missing

## Rulesets need GitHub Pro, Team or Enterprise Cloud in a private repository, and are free in a public one [2026-11-01]

- Source: [About rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets), the availability callout, read with `curl`: WebFetch's markdown conversion drops it
- "Rulesets are available in public repositories with GitHub Free and GitHub Free for organizations, and in public and private repositories with GitHub Pro, GitHub Team, and GitHub Enterprise Cloud"
- So on a free plan, a check required through a ruleset can only be set up in a public repository
- The API agrees: `gh api repos/hellej/pr-slack-reminder-test-repo-1/rulesets`, `.../rules/branches/main` and `.../branches/main/protection` all answer 403, "Upgrade to GitHub Pro or make this repository public to enable this feature." Branch protection is gated the same way, so the private E2E test repositories cannot reproduce any review rule

## A push that dismisses a stale approval leaves the review `DISMISSED` and records a `ReviewDismissedEvent` with `pullRequestCommit` set [2026-11-01]

- Source: `gh api graphql` against `hellej/pr-slack-reminder-action` PRs 5, 6, 19 and 52, whose ruleset sets `dismiss_stale_reviews_on_push: true`
- The dismissed review's `state` reads `DISMISSED`. Its `commit` is the older commit the approval was made on
- `timelineItems(itemTypes: [REVIEW_DISMISSED_EVENT])` returns one event per dismissal, with `previousReviewState: APPROVED`, a non-null `pullRequestCommit` (the pushed commit), `dismissalMessage: null`, and the pusher as `actor` (`dependabot` on all four, without a `[bot]` suffix)
- The schema describes `pullRequestCommit` as "the commit which caused the review to become stale". No page says it is null on a manual dismissal. Unverified
- Every official wording of the rule names approvals only ([about protected branches](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches): "the approving review is dismissed as stale")
- A `CHANGES_REQUESTED` review survives the push: PR 6 of `hellej/pr-slack-reminder-test-repo-3`, under ruleset 26307879 (`dismiss_stale_reviews_on_push: true`), kept its review `CHANGES_REQUESTED` after a later push, with no `ReviewDismissedEvent` (`gh api graphql`, 2026-11-01). The reviewer was the `github-actions` bot. Its approval on PR 1 of the same repository was dismissed by a push under the same ruleset
- The rule also fires on **Update branch** and when the merge base gains changes, per the same page

## With "Require approval of the most recent reviewable push", older approvals stay `APPROVED`, and what `reviewDecision` reports is undocumented [2026-11-01]

- Source: [about protected branches](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches); [2022-10-20 changelog](https://github.blog/changelog/2022-10-20-new-branch-protections-last-pusher-and-locked-branch/)
- The page says stale reviews "are not dismissed" under this rule, and the push must be approved by someone other than its pusher
- No page defines a "reviewable push". A third-party report ([community discussion 37266](https://github.com/orgs/community/discussions/37266)) saw a conflict-free rebase keep the approvals valid
- Undocumented, but measured: `reviewDecision` reads `REVIEW_REQUIRED` while the latest push is unapproved. PR 2 of public `hellej/pr-slack-reminder-test-repo-3`, under ruleset 26307880 (`require_last_push_approval: true`, `dismiss_stale_reviews_on_push: false`), keeps its approval `APPROVED` on an older commit and reads `REVIEW_REQUIRED`. PR 4, approved on its head commit under the same ruleset, reads `APPROVED` (`gh api graphql`, 2026-11-01)
- A `github-actions` bot approval counts toward the ruleset's required approvals: PR 4's only approval is the bot's
- Unverified: whether `REVIEW_REQUIRED` also reads for a required approval count not yet met
- No `PullRequest` field says whether the latest push is approved. `Ref.rules` exposes `PullRequestParameters.requireLastPushApproval`, with an undocumented token permission

## Adding `headRefOid`, `reviewDecision`, a review's `commit { oid }` and a second filtered `timelineItems` added at most 1 point to the enrichment query [2026-11-01]

- Source: the enrichment query as `buildPullRequestsQuery` builds it, over the 18 open PRs of `hellej/pr-slack-reminder-test-repo-1` and `-2`, under the owner's `gh` token, `rateLimit { cost }` and `rateLimit(dryRun: true) { cost }`
- 19 points as-is and 19 with the additions, `errors: null`
- The added connection was `timelineItems(itemTypes: [REVIEW_DISMISSED_EVENT], last: 20)`, under its own alias beside the existing unaliased one
- At `last: 100`, selecting `previousReviewState dismissalMessage review { author { login __typename ... on User { name } } }`, over 25 PRs of `pr-slack-reminder-test-repo-1`, `-2`, `-3` and this repository, under the owner's `gh` token: 26 points without the connection, 27 with it, `errors: null` (2026-11-01)
- Says nothing about `GITHUB_TOKEN` or an App token: see [§ Whether GraphQL `PullRequest.commits` needs `contents: read` is undocumented](#whether-graphql-pullrequestcommits-needs-contents-read-is-undocumented-2026-08-27)

## A review's `commit { oid }`, `headRefOid`, `reviewDecision` and `ReviewDismissedEvent` populate under `pull-requests: read` on `GITHUB_TOKEN`, in a public repository [2026-11-01]

- Source: PR Reminder run 41298863967 (workflow dispatch on branch `plan-020-stale-approvals`, since reverted). One probe job with `pull-requests: read` alone (log: `Metadata: read`, `PullRequests: read`), querying closed PR 52 of this repository
- Every field came back populated, no errors, cost 1 point:
  - `headRefOid`, `reviewDecision: APPROVED`
  - `reviews(last: 100) { nodes { state commit { oid } } }`: a `DISMISSED` review on the older commit, then a fresh `APPROVED` review by the same user on `headRefOid`
  - `timelineItems(itemTypes: [REVIEW_DISMISSED_EVENT], last: 100)` under its own alias: `previousReviewState: APPROVED`, a non-null `pullRequestCommit { id }`, and `review { author { login __typename ... on User { name } } }`
- Doesn't carry over to a private repository, where the review's `commit` is `FORBIDDEN`: see [§ On a private repository, `pull-requests: read` alone makes a review's `commit`, `baseRef` and a `PullRequestCommit` timeline node `FORBIDDEN`, while REST `pulls/{n}/reviews` returns `commit_id`](#on-a-private-repository-pull-requests-read-alone-makes-a-reviews-commit-baseref-and-a-pullrequestcommit-timeline-node-forbidden-while-rest-pullsnreviews-returns-commit_id-2026-11-01)

## On a private repository, `pull-requests: read` alone makes a review's `commit`, `baseRef` and a `PullRequestCommit` timeline node `FORBIDDEN`, while REST `pulls/{n}/reviews` returns `commit_id` [2026-11-01]

- Source: runs 41299479257 and 41299564373 in private `hellej/pr-slack-reminder-test-repo-1`, branch `probe-stale-approval-fields` (since deleted), one job with `permissions: pull-requests: read` (log: `Metadata: read`, `PullRequests: read`), against PRs 1 and 2
- GraphQL answers HTTP 200 with the field null and a `FORBIDDEN` error, "Resource not accessible by integration", at:
  - `reviews.nodes[].commit`
  - `pullRequest.baseRef`, so `Ref.rules` is out of reach too
  - `timelineItems(itemTypes: [PULL_REQUEST_COMMIT])`'s node itself, even selecting only `url`
- Populated in the same query, no error: `headRefOid`, `reviewDecision` (null, no rules on a free private repository), the review's `state` and `author`, and an empty `timelineItems(itemTypes: [REVIEW_DISMISSED_EVENT])`
- A `ReviewDismissedEvent` node populates on a private repository under `pull-requests: read` alone: PR 7 of `hellej/pr-slack-reminder-test-repo-1`, with a manual dismissal, returned `previousReviewState`, `dismissalMessage` and `review { author { login __typename ... on User { name } } }`, no error. Source: the probe reported in [hellej/pr-slack-reminder-test-repo-3#7](https://github.com/hellej/pr-slack-reminder-test-repo-3/issues/7), branch `probe-review-dismissed-event` (since deleted), job log `Metadata: read`, `PullRequests: read`
- REST under the same token: `GET /repos/{o}/{r}/pulls/2/reviews` returns each review's `commit_id`, and `GET /repos/{o}/{r}/pulls/2` returns `head.sha`
- So a public repository is no test of a GraphQL field's permission: the result in a public repository does not carry over to a private one ([§ A review's `commit { oid }`, `headRefOid`, `reviewDecision` and `ReviewDismissedEvent` populate under `pull-requests: read` on `GITHUB_TOKEN`, in a public repository](#a-reviews-commit--oid--headrefoid-reviewdecision-and-reviewdismissedevent-populate-under-pull-requests-read-on-github_token-in-a-public-repository-2026-11-01))
- `Ref.rules` read from another repository's workflow token on public `hellej/pr-slack-reminder-action` returned its ruleset, `requireLastPushApproval: true` and `dismissStaleReviewsOnPush: true`

## A manual review dismissal requires a message, and a push dismissal reads a null `dismissalMessage` [2026-11-01]

- Source: [dismiss a review for a pull request](https://docs.github.com/en/rest/pulls/reviews?apiVersion=2022-11-28#dismiss-a-review-for-a-pull-request): `message` is required, "The message for the pull request review dismissal"
- All four push dismissals read `dismissalMessage: null` ([§ A push that dismisses a stale approval leaves the review `DISMISSED` and records a `ReviewDismissedEvent` with `pullRequestCommit` set](#a-push-that-dismisses-a-stale-approval-leaves-the-review-dismissed-and-records-a-reviewdismissedevent-with-pullrequestcommit-set-2026-11-01))
- Public `hellej/pr-slack-reminder-test-repo-3` confirms both sides on 2026-11-01: PR 1's push dismissal reads `dismissalMessage: null`, PR 5's manual dismissal reads its message, both with `previousReviewState: APPROVED`
- Unverified: what GraphQL returns for a manual dismissal sent with an empty string
- A null message doesn't mark every automatic dismissal: a base branch change dismisses with a message ([§ A base branch change, by hand or by GitHub's retarget of a stacked PR, dismisses approvals with the message "The base branch was changed." and a null `pullRequestCommit`](#a-base-branch-change-by-hand-or-by-githubs-retarget-of-a-stacked-pr-dismisses-approvals-with-the-message-the-base-branch-was-changed-and-a-null-pullrequestcommit-2026-11-06))
- The same page's "List reviews for a pull request" response carries `commit_id`, string or null

## A base branch change, by hand or by GitHub's retarget of a stacked PR, dismisses approvals with the message "The base branch was changed." and a null `pullRequestCommit` [2026-11-06]

- Source: [hellej/pr-slack-reminder-action#111](https://github.com/hellej/pr-slack-reminder-action/issues/111#issuecomment-6693643222), public `hellej/pr-slack-reminder-test-repo-3` under ruleset 26307879 (`dismiss_stale_reviews_on_push: true`). REST `GET /repos/hellej/pr-slack-reminder-test-repo-3/issues/{16,17}/timeline`, and GraphQL `timelineItems` from workflow run 42280476611 (`pull-requests: read`)
- PR 16, stacked on PR 15's branch: after PR 15 merged and its branch was deleted with the web UI's "Delete branch" button, GitHub retargeted PR 16 to `main` and dismissed its `github-actions` bot approval
- PR 17: editing the base by hand dismissed its bot approval the same way
- Both `ReviewDismissedEvent`s read:
  - `dismissalMessage: "The base branch was changed."`, trailing period included
  - `pullRequestCommit: null`. REST `dismissed_review` has no `dismissal_commit_id` key
  - `previousReviewState: APPROVED`, and the review's `state` afterwards `DISMISSED`
  - `actor`: the user who deleted the branch or edited the base, not a bot
- PR 16's `reviewDecision` read `REVIEW_REQUIRED` afterwards
- The retarget records an `AutomaticBaseChangeSucceededEvent` (`oldBase`, `newBase`) at the dismissal's timestamp, and no `BaseRefChangedEvent`. The manual change records a `BaseRefChangedEvent` (`previousRefName`, `currentRefName`)
- Community reports agree: [discussion 45921](https://github.com/orgs/community/discussions/45921) (2023-01-31) quotes the message, and has a 2026-05-14 report of the retarget dismissal. [Discussion 57513](https://github.com/orgs/community/discussions/57513) relays a support reply calling it "by design" (2023-11-27)
- Unverified: whether the dismissal happens with `dismiss_stale_reviews_on_push` off

## Deleting a stacked PR's base branch with `gh pr merge --delete-branch` closed the upper PR instead of retargeting it [2026-11-06]

- Source: [hellej/pr-slack-reminder-action#111](https://github.com/hellej/pr-slack-reminder-action/issues/111#issuecomment-6693643222), PR 16 of public `hellej/pr-slack-reminder-test-repo-3`
- `gh pr merge 15 --merge --delete-branch` deleted PR 15's branch through the API. PR 16's timeline then shows `base_ref_deleted` and `closed`, and its approval stayed `APPROVED`, no dismissal
- Deleting the same branch with the web UI's "Delete branch" button on PR 15 retargeted PR 16 instead
- Unverified: whether only this API path skips the retarget, or the repository's auto-delete setting matters

## `ReviewDismissedEvent.review` and `dismissalMessage` are nullable, `previousReviewState` is not [2026-11-01]

- Source: [schema](https://raw.githubusercontent.com/github/docs/main/src/graphql/data/fpt/schema.docs.graphql), read 2026-11-01
- `review: PullRequestReview`, "Identifies the review associated with the 'review_dismissed' event"
- `dismissalMessage: String`, "Identifies the optional message associated with the 'review_dismissed' event"
- `previousReviewState: PullRequestReviewState!`
- No page says when `review` is null

## GitHub's docs don't say required approvals read only each reviewer's latest review, but an approval was reported to stop counting once the same reviewer's later review was dismissed [2026-11-27]

- Source: [about pull request reviews](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/reviewing-changes-in-pull-requests/about-pull-request-reviews), [about protected branches](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches), [dismissing a pull request review](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/reviewing-changes-in-pull-requests/dismissing-a-pull-request-review) and the GraphQL pulls reference, read 2026-11-27; [issue 124](https://github.com/hellej/pr-slack-reminder-action/issues/124)
- No page says that required approvals or `reviewDecision` read each reviewer's latest review, that a `COMMENTED` review is skipped, or that a later approval clears the same reviewer's changes request
- The closest rule, on about protected branches: "If a person with admin permissions chooses the Request changes option in a review, then that person must approve the pull request before the pull request can be merged"
- GraphQL `PullRequest.latestReviews` is described as "A list of latest reviews per user associated with the pull request that are not also pending review". It doesn't say how a `COMMENTED` review is treated
- Reported in issue 124, not probed here: a reviewer approved, then submitted a later review that was dismissed. The report says GitHub then read `reviewDecision: REVIEW_REQUIRED` and blocked the merge, and the earlier review kept state `APPROVED`. The issue doesn't say what kind of review was dismissed
- Measured since: see [§ `reviewDecision` reads only each reviewer's latest review, skipping `COMMENTED` ones, and a manually dismissed review reads `DISMISSED`](#reviewdecision-reads-only-each-reviewers-latest-review-skipping-commented-ones-and-a-manually-dismissed-review-reads-dismissed-2026-11-28)

## `reviewDecision` reads only each reviewer's latest review, skipping `COMMENTED` ones, and a manually dismissed review reads `DISMISSED` [2026-11-28]

- Source: `gh api graphql` on public `hellej/pr-slack-reminder-test-repo-3` PRs 18 to 21, under ruleset 26307879 (1 approval required). PRs by `github-actions[bot]`, every review by one user, 2 seconds apart
- PR 18, approve then comment: `reviewDecision` stays `APPROVED`, merge state `CLEAN`
- PR 19, changes request then approve: `reviewDecision` `APPROVED`, merge state `CLEAN`. The earlier review keeps state `CHANGES_REQUESTED`
- PR 20, changes request then manual dismissal: the review reads `DISMISSED`, `reviewDecision` `REVIEW_REQUIRED`
- PR 21, approve, changes request, then manual dismissal of the changes request: `reviewDecision` `REVIEW_REQUIRED`, merge state `BLOCKED`. The earlier approval keeps state `APPROVED` but no longer counts. This is issue 124's case
- `latestReviews` returns the latest review of any state, a `COMMENTED` one included
- `latestOpinionatedReviews` returns the latest non-`COMMENTED` review per user, and leaves out a user whose latest such review is `DISMISSED`. Its entries matched `reviewDecision` in all four PRs

## `latestOpinionatedReviews` returns bots' reviews with or without `writersOnly`, and populates on a private repository under the E2E App token at no added cost [2026-11-28]

- `writersOnly` description: "Only return reviews from user who have write access to the repository" (schema introspection, 2026-11-28)
- Bots kept: `gh api graphql` on public `hellej/pr-slack-reminder-test-repo-3` PR 6 returned `github-actions`' review both with and without `writersOnly: true`
- Unverified: that `writersOnly` drops a reviewer without write access. No test repository has such a reviewer
- A push-dismissed approval drops its reviewer, as a manual dismissal does. `gh api graphql` on public `hellej/pr-slack-reminder-test-repo-3`, 2026-11-28, `writersOnly: true`:
  - PR 10, push-dismissed, and PR 11, manually dismissed: no node, `reviewDecision` `REVIEW_REQUIRED`
  - PR 13, re-approved after a push: the reviewer's node reads `APPROVED`, `reviewDecision` `APPROVED`
  - PRs 12 and 14, a current approval: `APPROVED`, `reviewDecision` `APPROVED`
- Which review it picks per user, and its match with `reviewDecision` on 4 PRs: see [§ `reviewDecision` reads only each reviewer's latest review, skipping `COMMENTED` ones, and a manually dismissed review reads `DISMISSED`](#reviewdecision-reads-only-each-reviewers-latest-review-skipping-commented-ones-and-a-manually-dismissed-review-reads-dismissed-2026-11-28)
- E2E: Build workflow run 46129729589, job 140932027598, PR 126's branch. Under the E2E GitHub App installation token, the enrichment and `GetPRs` queries selecting `latestOpinionatedReviews(last: 100, writersOnly: true)` returned no error on private `hellej/pr-slack-reminder-test-repo-1` and `-2`. The field needs nothing beyond the App's current permissions
  - Total logged `rateLimit.cost` over the E2E runs: 205, against 213 on merged PR 125's last Build run (45972553178). Each scenario cost the same or less. The gap comes from a different PR count between the runs, not from the field

## `PullRequest.statusCheckRollup` needs `checks: read` in a private repository: an App token without it gets `FORBIDDEN` on the field [2026-11-01]

- Source: Build workflow E2E job logs, plan 019's branch, reading private `hellej/pr-slack-reminder-test-repo-1` PR 49 through the E2E GitHub App's installation token
- Without `checks` (job 124834970388 of run 41302085617, the App holding `pull-requests: read`): `field error on [p0 pullRequest statusCheckRollup]: FORBIDDEN Resource not accessible by integration`
  - A field error, not a failed request: the rest of the query answered
- With read-only `checks` granted to the App (job 124838563499, attempt 2 of run 41302392021): all five E2E scenarios read PR 49 without an error, `Required check status of PR hellej/pr-slack-reminder-test-repo-1/49: unknown`, `rateLimit.cost` 1 per request of that one PR
  - PR 49 has no required context (free plan, private repository, no ruleset), so unknown was the expected status
- Job 124842120624 of run 41304537007 read 4 PRs in one request at `rateLimit.cost` 1
- Without `checks`, the error lands on the whole field, `[p0 pullRequest statusCheckRollup]`. Without `statuses`, it lands on one context node instead. Neither path names the context type
- Which contexts it covers, inferred from the two entries, not from a GitHub page: `checks` covers `CheckRun` contexts, the ones GitHub Actions and Checks API apps create
- Not shown:
  - `GITHUB_TOKEN` in a private repository: only the App token was run there
  - The cost of a request of 25 PRs
- PR 49 then held check runs only. For a commit status, see [§ `PullRequest.statusCheckRollup` needs `statuses: read` for a commit status in a private repository: an App token without it gets `FORBIDDEN` on that context, required or not](#pullrequeststatuscheckrollup-needs-statuses-read-for-a-commit-status-in-a-private-repository-an-app-token-without-it-gets-forbidden-on-that-context-required-or-not-2026-11-01)

## `PullRequest.statusCheckRollup` needs `statuses: read` for a commit status in a private repository: an App token without it gets `FORBIDDEN` on that context, required or not [2026-11-01]

- Source: Build workflow E2E job 124853212380, attempt 3 of run 41306641743, plan 019's branch, reading private `hellej/pr-slack-reminder-test-repo-1` PR 49 through the E2E GitHub App's installation token, which holds read-only `checks` and no `statuses`
- The owner posted a commit status `probe-status`, `success`, not required, on PR 49's head `0a7770a`, beside its one check run `build`
- All five E2E scenarios logged `field error on [p0 pullRequest statusCheckRollup contexts nodes 1]: FORBIDDEN Resource not accessible by integration`
  - Node 1 is the `StatusContext`. GitHub returned node 0, the `CheckRun`, without an error
  - So a status that is not required still gets `FORBIDDEN`
  - The path names a node index, not the node's type. A missing `checks` permission fails the whole `statusCheckRollup` field instead
  - The action reads any error under a PR as that PR's check status unknown, so it warned `Failed to fetch required check status` and stayed green
- Which contexts it covers, inferred, not from a GitHub page: `statuses` covers `StatusContext` contexts, the ones posted through the Statuses API by an app, a script or a person
- Not shown:
  - `GITHUB_TOKEN` in a private repository
  - The same read with `statuses: read` granted

## CodeQL supports only the autobuild and manual build modes for Go, and Go autobuild first runs `make` [2026-11-21]

- Source: [Build options for compiled languages § Building Go](https://github.com/github/docs/blob/main/content/code-security/reference/code-scanning/codeql/build-options-for-compiled-languages.md), read with `gh api` from the `github/docs` repository
- "CodeQL supports build modes `autobuild` or `manual` for Go code". No `none` mode, unlike C#, Java and Rust
- Autobuild invokes `make`, `ninja`, `./build` or `./build.sh` in that order, until one succeeds and a `go list ./...` after it succeeds too. Only then does it fall back to `go.mod` and `go get`
  - This repository's default `make` target is `test`, so autobuild would run the whole test suite before extracting
- Extraction is "similar to running `go build ./...`". `_test.go` files are left out unless `CODEQL_EXTRACTOR_GO_OPTION_EXTRACT_TESTS` is `true`
- The CodeQL starter workflow marks the job's `actions: read` "only required for workflows in private repositories" ([actions/starter-workflows code-scanning/codeql.yml](https://github.com/actions/starter-workflows/blob/main/code-scanning/codeql.yml))

## OpenSSF Scorecard's Branch-Protection check reads repository rulesets, and any bypass actor in any matching ruleset fails "applies to administrators", whatever its bypass mode [2026-11-21]

- Source: `clients/githubrepo/branches.go` and `checks/evaluation/branch_protection.go` in `ossf/scorecard` v5.7.0, the version `ossf/scorecard-action` v2.6.0 pins in its `go.mod`
- One GraphQL query reads `rulesets(first: 100)` with their rules and `bypassActors(first: 100)`. Only `ACTIVE` rulesets targeting `BRANCH` count. `~DEFAULT_BRANCH`, `~ALL` and fnmatch patterns are matched
- A second query reads classic branch protection. Its "Resource not accessible" error is ignored when a ruleset exists
- `EnforceAdmins` is `len(bypassActors.nodes) == 0`. `bypassMode` is fetched but never read, so `PULL_REQUEST` and `EXEMPT` count the same as `ALWAYS`
- Merging several rulesets keeps the strictest value of each setting, but `EnforceAdmins` turns false if any one ruleset has a bypass actor. A second ruleset without bypass actors can't lift it. Open issue: [ossf/scorecard#3480](https://github.com/ossf/scorecard/issues/3480)
- Tiers must be met in order. A tier partly met adds its share of points, then scoring stops. The final score is truncated to an integer
  - Tier 1, 3 points: block deletion, block force push
  - Tier 2, 3 points: at least 1 required approval (weight 2), PRs required, up-to-date branch or merge queue, last-push approval
  - Tier 3, 2 points: at least 1 required status check
  - Tier 4, 1 point: at least 2 required approvals, code owner review with a `CODEOWNERS` file present
  - Tier 5, 1 point: dismiss stale approvals, applies to administrators
- So any bypass actor caps the check at 9 (9.5 truncated). 1 required approval caps it at 8 (8.5 truncated)
- Release branches are the `target_commitish` of each release, when that is a branch name

## A read-only token sees a ruleset's rules and bypass actor count, but every bypass actor node reads null [2026-11-21]

- Source: `gh api graphql` with the owner's token (`viewerPermission: READ`) against the rulesets of `ossf/scorecard`, `cli/cli`, `github/docs` and `actions/checkout`, `errors` absent from every response
- `bypassActors { totalCount nodes { bypassMode } }` returns `totalCount: 2` with `nodes: [null, null]`. A ruleset without bypass actors returns `nodes: []`
- So Scorecard under a read-only token still finds the bypass actors: its `len(nodes)` counts the nulls
- Unauthenticated REST `GET /repos/{owner}/{repo}/rulesets/{id}` on a public repository returns the rules but `bypass_actors: null`
- Under an Actions `GITHUB_TOKEN` too: `scorecard-action` v2.6.0 published Branch-Protection 8 for this repo on 2026-11-21, the same as the admin token, so it saw the bypass actors
- `ossf/scorecard-action` v2.6.0's README says rulesets "are accessible to Scorecard Action with the workflow's default `GITHUB_TOKEN`". Classic branch protection needs a token with `Administration: Read-only` ([fine-grained-auth-token.md](https://github.com/ossf/scorecard-action/blob/v2.6.0/docs/authentication/fine-grained-auth-token.md))

## OpenSSF Scorecard's overall score weights each check by risk, and leaves out checks scoring -1 [2026-11-21]

- Source: `docs/checks/internal/checks.yaml` in `ossf/scorecard` v5.7.0, and a `scorecard` v5.7.0 CLI run on `hellej/pr-slack-reminder-action` whose 7.8 matches this formula
- Weights: Critical 10, High 7.5, Medium 5, Low 2.5. Overall is the weighted mean of the checks with a score of 0 or more
- Critical: Dangerous-Workflow, Webhooks. High: Binary-Artifacts, Branch-Protection, Code-Review, Dependency-Update-Tool, Maintained, Signed-Releases, Token-Permissions, Vulnerabilities. Medium: Fuzzing, Packaging, Pinned-Dependencies, SAST, SBOM, Security-Policy. Low: CI-Tests, CII-Best-Practices, Contributors, License

## OpenSSF Scorecard scoring rules for Binary-Artifacts, Security-Policy, Code-Review and SAST [2026-11-21]

- Source: `checks/evaluation/*.go`, `checks/raw/security_policy.go` and `probes/codeApproved/impl.go` in `ossf/scorecard` v5.7.0, and a `scorecard` v5.7.0 CLI run on `hellej/pr-slack-reminder-action`
- Binary-Artifacts: 10 minus 1 per binary file found. The run flagged both `dist/main-linux-*` ELF files, which have no extension: score 8
- Security-Policy: a policy file present, then 6 points for a URL or an email in it, 3 for enough text, 1 for disclosure or vulnerability wording
  - URL pattern: `(http|https)://[a-zA-Z0-9./?=_%:-]*`. Prose like "the Security tab" earns nothing
- Code-Review: approved changesets over all changesets among the recent default branch commits. An approval needs a reviewer other than the author
  - An approved bot-authored changeset is dropped from both counts, so approving Dependabot PRs can't lift a solo maintainer's score above 0
- SAST: with CodeQL configured, `(3 × PR share + 7 × 10) / 10`, where PR share is the merged PRs among the recent commits that have a SAST check run, scaled to 10. Direct pushes aren't counted. All PRs checked scores 10

## Merge queue is available only in organization-owned repositories: public ones, or private ones on GitHub Enterprise Cloud [2026-11-21]

- Source: `data/reusables/gated-features/merge-queue.md` in github/docs at d7487f5d, the banner of [managing a merge queue](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-a-merge-queue)
- Quote: "Pull request merge queues are available in any public repository owned by an organization, or in private repositories owned by organizations using GitHub Enterprise Cloud."
- So no repository owned by a user account can have one, public or private. That includes this repository and the `hellej/pr-slack-reminder-test-repo-*` E2E repositories
- An admin turns it on per branch, through the "Require merge queue" branch protection or ruleset setting

## `PullRequest.isInMergeQueue` is a non-null `Boolean!`, and GitHub CLI selects it on every `gh pr merge` whatever the repository [2026-11-21]

- Source: [GitHub's public GraphQL schema](https://docs.github.com/public/fpt/schema.docs.graphql), fetched 2026-11-21. No preview or deprecation directive on any field below
- `PullRequest` has `isInMergeQueue: Boolean!`, `isMergeQueueEnabled: Boolean!` ("whether the pull request's base ref has a merge queue enabled") and a nullable `mergeQueueEntry: MergeQueueEntry` (`position: Int!`, `state: MergeQueueEntryState!`, `enqueuedAt`)
- Timeline item types `ADDED_TO_MERGE_QUEUE_EVENT` and `REMOVED_FROM_MERGE_QUEUE_EVENT`. `RemovedFromMergeQueueEvent` has `createdAt: DateTime!`, `reason: String`, `beforeCommit: Commit`, `actor` and `enqueuer`
- GitHub CLI v2.105.0 (e1219499) selects `isInMergeQueue` and `isMergeQueueEnabled` in `pkg/cmd/pr/merge/merge.go` `NewMergeContext` for every repository, gated only on the schema having the field (`internal/featuredetection/feature_detection.go`). Indirect evidence that a repository without a queue reads `false` rather than an error
- A GitHub App token without the "Merge queues" repository permission reads `isInMergeQueue` with no field error, in private and public repositories alike, at no extra `rateLimit.cost`. Source: this repo's Build E2E run 44934692097, 2026-11-21, enriching the private `hellej/pr-slack-reminder-test-repo-1` and `-2` and the public `-3`
- Unverified: whether `GITHUB_TOKEN` reads it in a private repository. `GITHUB_TOKEN` has no merge queue permission at all (`data/reusables/actions/github-token-scope-descriptions.md` in github/docs)
- Unverified: what the two timeline item types return on a PR that never used a queue. Expected: no items

## `RemovedFromMergeQueueEvent.beforeCommit` is undocumented, and live reports point it at the merge group commit, not the PR head [2026-11-21]

- Source: the schema's only description, "Identifies the before commit SHA for the 'removed_from_merge_queue' event"
- Third-party live data, unverified: [moq-dev/quest#391](https://github.com/moq-dev/quest/pull/391) shows a squash group commit whose parent is the base branch, [sachkov-inside/platform#2378](https://github.com/sachkov-inside/platform/issues/2378) a `beforeCommit` equal to the merge group head SHA
- So comparing it with the PR's `headRefOid` cannot tell whether the author pushed since the removal
- `reason` is a free `String`, not an enum. Third-party reports show `failed_checks` and `checks_timed_out`. The REST issue event types page documents neither merge queue event

## A PR's timeline orders commits by branch order, not push time, and `Commit.pushedDate` is gone [2026-11-21]

- Source: [the 2020-07-14 changelog](https://github.blog/changelog/2020-07-14-pull-request-commits-now-ordered-chronologically/): commits "are ordered according to their chronological order in the head branch", in the REST list commits endpoint and the GraphQL `PullRequest` timeline
- The schema marks `Commit.pushedDate` "no longer supported. Removal on 2023-07-01 UTC."
- `PullRequestCommit` carries no timestamp of its own. `HeadRefForcePushedEvent` has `createdAt`, the push time
- So GitHub documents no push time for a plain push. A commit's `committedDate` is the committer's clock when the commit was made

## `pull_request` activity types `enqueued` and `dequeued` are not defaults, and GitHub publishes `dequeued` for every removal, a merge by the queue included [2026-11-21]

- Source: [events that trigger workflows § pull_request](https://docs.github.com/en/actions/writing-workflows/choosing-when-your-workflow-runs/events-that-trigger-workflows#pull_request), whose table lists `enqueued` and `dequeued`. "By default, a workflow only runs when a `pull_request` event's activity type is `opened`, `synchronize`, or `reopened`."
- [Merge queue GA changelog, 2023-07-12](https://github.blog/changelog/2023-07-12-pull-request-merge-queue-is-now-generally-available/): "A `pull_request.dequeued` webhook event is now consistently published whenever a pull request is removed from the queue for any reason, including when it has been merged by the queue."
- Queue merges are attributed to the GitHub Merge Queue bot, not `GITHUB_TOKEN` ([changelog, 2023-06-21](https://github.blog/changelog/2023-06-21-merges-by-pull-request-merge-queue-now-attributed-to-the-github-merge-queue-bot)), so the rule that `GITHUB_TOKEN` events start no run does not name them
- Unverified in GitHub's docs: that a queue-initiated `dequeued` starts an Actions run. A third-party report saw `dequeued` runs start after queue merges ([zenn.dev scrap, 2024-09-18](https://zenn.dev/ishii1648/scraps/308618fcd7f851))
- `merge_group` (`checks_requested` only in Actions) is "separate from the `pull_request` and `push` events", and runs on the merge group's SHA and ref

## Merge queue checks run on a temporary `gh-readonly-queue/<base branch>` branch with its own SHA, apart from the PR head that `statusCheckRollup` reads [2026-11-21]

- Source: [managing a merge queue](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-a-merge-queue): "the special prefix `gh-readonly-queue/{base_branch}` ... These are the temporary branches that are created on your behalf by a merge queue and contain a different `sha` from the pull request."
- The schema describes `PullRequest.statusCheckRollup` as "Check and Status rollup information for the PR's head ref."
- So a failed merge group check never shows in the PR's own rollup. The queue removes the PR, "Configured CI service is reporting test failures for a merge group" being one documented removal reason (`data/reusables/pull_requests/merge-queue-removal-reasons.md`)

## Scorecard's Signed-Releases matches release asset names only, and a GitHub immutable release scores 10 like provenance [2026-11-22]

- Source: Scorecard `main` source: `probes/releasesAreSigned/impl.go`, `probes/releasesHaveProvenance/impl.go`, `probes/releasesAreImmutable/impl.go`, `checks/evaluation/signed_releases.go`
- An asset name is matched by suffix. Nothing is downloaded or verified
  - Signature: `.asc`, `.minisig`, `.sig`, `.sign`, `.sigstore`, `.sigstore.json`: 8 points for the release
  - Provenance: `.intoto.jsonl`: 10 points
  - A release with GitHub's immutable flag set: 10 points, scored as provenance
- The check takes the first 5 releases `ListReleases` returns. A release without assets uses one of the 5 slots but is not scored
  - With no scored release, the check reports "no releases found" and is left out of the overall score
- Score: the floor of the average points over the scored releases
- Scorecard never queries GitHub's artifact attestations API, so `actions/attest-build-provenance` alone scores nothing
  - Its bundle uploaded as a `.sigstore.json` asset scores 8, not 10
- Unchecked: whether an immutable release without assets is scored

## `PullRequest.assignedActors` is a non-null `AssigneeConnection!` over `union Assignee = Bot | Mannequin | Organization | User` [2026-11-28]

- Source: [GitHub's public GraphQL schema](https://docs.github.com/public/fpt/schema.docs.graphql), read for [plan 023](plans/023_show-assignees-as-authors.md), 2026-11-28. No preview or deprecation directive on the field
- Each node is typed, so `__typename` tells a `User` from the union's other members
- Non-null, so by GraphQL's null propagation an error on the field nulls the whole `pullRequest` node
- Unverified: the token permission it needs. See [§ No GitHub page documents the token permission for any GraphQL field](#no-github-page-documents-the-token-permission-for-any-graphql-field-2026-09-12)

## `assignedActors` reads a private repository's assignees under the E2E GitHub App token, at about 1 more point on the open-PR enrichment [2026-11-28]

- Source: this repo's Build E2E run 46184704379, job 141101883757, scenario "Multi-repository run with merge stats", PR #128, against the previous PR's run 46181883914, job 141093068594, on the same code as `main`. Each enrichment's `rateLimit.cost` line is followed by that batch's assignee log lines, which tell the fetches apart
- `assignedActors` returned `hellej` for PR #69 in the private `hellej/pr-slack-reminder-test-repo-1`. No field error, no `FORBIDDEN`
- The open-PR enrichment of 20 PRs went from 20 to 21
- The `FindRecentlyMergedPRs` enrichment of 6 PRs stayed at 6
- The merge stats enrichment (`FindPRsMergedSince`) of 8 PRs went from 7 to 9, though the earlier run may have had one PR fewer. It no longer selects `assignedActors`, so this figure no longer applies
- Scenarios with `show-assignees-as-authors` off cost the same as before
- Unverified: whether `GITHUB_TOKEN` reads it in a private repository

## The REST API lists draft releases only to users with push access; `releases/latest` skips drafts and prereleases [2026-12-05]

- Source: [GitHub REST docs, Releases](https://docs.github.com/en/rest/releases/releases?apiVersion=2022-11-28), read 2026-12-05
- List releases: published releases are visible to everyone, draft listings only to users with push access
- Get the latest release: the most recent non-prerelease, non-draft release, sorted by `created_at`
- The page names no fine-grained token permission for listing drafts
- Unverified: whether a `GITHUB_TOKEN` with `contents: read` gets the draft listings

## `slackapi/slack-github-action` v4.1.0 reads a JSON or YAML `payload-file-path`, replaces no templated variables in it by default, and continues past a Slack error by default [2026-12-05]

- Source: the action's `action.yml` at commit `0bc3581177d9a0f8d555e07689384b376528e8fa` (v4.1.0), read with `gh api`
- `payload-file-path`: a file of JSON or YAML, usable with `method` and `token`
- `payload-templated` defaults to `false`: templated variables in a payload are left as is
- `errors` defaults to `false`: the step continues on a Slack API error. Set `errors: true` to fail the step instead

## REST compare lists at most 250 commits, the newest ones, oldest first; `ahead_by` counts them all [2026-12-05]

- Source: `gh api repos/hellej/pr-slack-reminder-action/compare/v3.14.0...main` and `gh api repos/cli/cli/compare/v2.40.0...v2.60.0`, run 2026-12-05
- `commits` is oldest first. Each carries `commit.message` and `commit.committer.date`
- Each commit's `author` is the GitHub account, with `login` and `type`: Dependabot's commits read `dependabot[bot]`, type `Bot`. `commit.author.name` is the git author name, such as `Joose` beside login `hellej`
- Unverified live: `author` is null for a commit whose email maps to no GitHub account
- `cli/cli` `v2.40.0...v2.60.0`: `ahead_by` and `total_commits` are 1044, `commits` has 250, dated 2024-09-20 to 2024-10-24, so the newest 250

## A Slack section block's `text` is 1 to 3000 characters [2026-12-05]

- Source: [Slack docs, Section block](https://docs.slack.dev/reference/block-kit/blocks/section-block), read 2026-12-05
- The page gives both bounds for the section's `text` field: minimum 1, maximum 3000 characters
- Unverified: whether Slack rejects or truncates a longer `text`
