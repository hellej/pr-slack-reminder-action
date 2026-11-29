# prview

Enriches fetched PRs with display-ready metadata, and owns the section model both content packages fill and both builders render.

## Behaviour

- `BuildPRViews(prs, contentInputs)` returns PRs enriched for display, in the given order
- `ShownAuthors` holds the PR's `githubclient.PR.Assignees`, in their order, when `show-assignees-as-authors` is on and the PR has at least one. Otherwise it holds the GitHub author alone. The GitHub author is never shown beside the assignees
- Each collaborator (shown authors, approvers, stale approvers, commenters) gets a Slack user ID attached when one is mapped for their GitHub login; unmapped users get an empty Slack ID
- A PR's age counts from its ready-for-review time, `githubclient.PR.ReadyForReviewAt()`: its first switch from draft to ready, else its creation
- A PR is flagged `IsOldPR` when an old-PR age threshold is configured and the PR's weekday age is past it. Weekday age leaves out Saturdays and Sundays, whole UTC days, so a PR that turned ready on a weekend starts counting Monday 00:00 UTC
- `WeekdayTimeBetween(from, to)` is that weekday time, also read by [internal/mergestats](../mergestats/mergestats.spec.md). Zero when `from` is not before `to`. It walks one day at a time, so on a zero `from` it walks from year 1: callers guard it
- Everything else, the age text included, reads calendar time
- `GetPRAgeText` renders age as days, hours, or minutes depending on magnitude; `GetPRAgeDisplayText` adds the suffix, "N days old" for a PR flagged old and "N days ago" otherwise. The old-PR warning marker belongs to the renderer
- `GetActivityText` renders time since `UpdatedAt` in the same magnitudes: "updated N minutes/hours ago" under a day, "idle N days" from a day onwards
- Each "... ago" text reads "just now" under a minute
- `GetMergedText` renders time since `MergedAt` as "merged N minutes/hours/days ago", prefixed like the activity text so a merge time cannot be misread as an age. A PR that was never merged yields no text
- `IsActiveAsOf(asOf, threshold)` is true when `UpdatedAt` is within `threshold` of `asOf`, inclusive at the boundary. Callers give both, so a caller that can't read the clock passes `time.Now()` itself, and a canvas-generation timestamp stays reusable
- `IsRecentlyUpdated` is `IsActiveAsOf(time.Now(), RecentActivityThreshold)`, for a caller that can read the wall clock directly. `RecentActivityThreshold` (24 hours) is exported so other packages bucket by the same boundary; it matches where `GetActivityText` flips from "updated" to "idle"
- Unknown activity (a zero `UpdatedAt`) yields empty activity text but counts as active for both `IsActiveAsOf` and `IsRecentlyUpdated`
- `SortPRsOldestToNewest(prs)` orders PRs by ready-for-review time, oldest first, a tie going to the earlier `UpdatedAt`. It sorts the given slice in place and returns it
- `SortPRsNewestFirst(prs, timestamp)` returns PRs ordered newest first by the given timestamp, nil timestamps last, given order kept among equals. It leaves the given slice untouched
- `SortPRsWithStaleApproversFirst(prs)` returns the PRs with any `StaleApprovers` first, then the rest. Both sets keep their given order. It leaves the given slice untouched
- `GetReviewersTextSegments(approvers, staleApprovers, commenters, mergeBlockers)` renders reviewer names as `(✅ a, b / 🔁 c / 💬 d)`, returning one text run per segment so a renderer can style or escape names separately from the glue. The groups keep that order, and a group without names is left out. Every group is a parameter, so the caller decides who goes where
  - Merge blockers add a last glue segment, ` / ` and the blockers joined by `, `, such as ` / CI failing`. Without reviewers, the blockers render alone, as ` (conflicts)`
  - No reviewers and no merge blockers yield no segments
- `StaleApprovers` are the users whose approval was dismissed, from `githubclient.PR.StaleApprovedByUsers`
- `ReviewerGroupsForOpenRow()` returns the stale approvers and commenters an open row shows. On a `NextActionWaitingForReview` PR: `StaleApprovers` and `Commenters` as they are, since a stale approver approving again can move the PR on. On any other PR: no stale approvers, and `Commenters` followed by `StaleApprovers`, all under `💬`
- `IsMerged` reports whether a PR was merged
- `GetPullRequestRef()` returns the `models.PullRequestRef` (repository + number) that identifies a PR across fetches, independent of its current state
- `IsOpen` and `IsDraft` are inverse views of `GetDraft()`
- `LastActivityAt` returns `UpdatedAt` as a pointer, nil when it's zero, the nil convention `SortPRsNewestFirst` expects for unknown activity
- `GetNextAction()` says what a PR needs next, as the first of four ordered checks that matches: `IsInMergeQueue` is `NextActionInMergeQueue`, whatever else is true of the PR; approved with no waiting thread, no conflict and no failing required check is `NextActionReadyToMerge`; an approval, an outstanding changes request or a thread waiting for the author is `NextActionWaitingForAuthor`; anything else is `NextActionWaitingForReview`. A `PRNextAction` is an identifier, not a heading: each renderer supplies its own wording
- The checks being ordered is what settles the overlaps: one reviewer's approval beside another reviewer's outstanding changes request leaves the PR ready to merge, since the approval is read before the changes request
- A conflict only demotes. It keeps an approved PR out of `NextActionReadyToMerge`, while an unreviewed conflicting PR stays in `NextActionWaitingForReview`, where reviewing around a coming rebase is not wasted work
- A failing required check (`RequiredChecksStatus` is `RequiredChecksFailing`) also only demotes: it keeps an approved PR out of `NextActionReadyToMerge` and moves an unapproved one nowhere
- A `MergeBlocker` names one thing blocking a PR's merge, its value the text the row shows. The values are `MergeBlockerFailingChecks` (`"CI failing"`) and `MergeBlockerConflicts` (`"conflicts"`)
- `MergeBlockers()` returns, in this order:
  - `MergeBlockerFailingChecks` for a PR that has an approver and is `RequiredChecksFailing`, also when a waiting thread or a conflict keeps it in `NextActionWaitingForAuthor`
  - `MergeBlockerConflicts` for a `Conflicting` PR, whatever its review state
  - Nil when neither applies, and for a PR without its fetched half
- `GetNextAction` reads `IsInMergeQueue`, `Conflicting`, `HasThreadWaitingForAuthor`, `HasOutstandingChangesRequest` and `RequiredChecksStatus` off the fetched PR, and the approvals off `Approvers`, the same list a row's reviewer segment names, so a next action can never disagree with the row beside it
- `GroupPRsByRepositoriesInGivenOrder(prs)` buckets PRs into `[]RepositoryPRs`, ordered by each repository's first PR in the given list; PRs keep their given order within a bucket. Feeding it an already-sorted list puts the repository holding the leading PR first, whatever the sort was. It carries no display text, so each renderer supplies its own headings and links
- `PRSection` is one section's rows: the flat `Rows`, or `Groups` of `RepositoryRows` (a `models.Repository` and its `Rows`). `HasRows` reports whether either holds anything
- `Row` is a sealed interface, implemented by `PR` and `CollapsedRow` only, so a renderer's type switch covers every row kind
- `CollapsedRow` holds the PRs of one author, `AuthorLogin`. `GetAuthorLabel()` is that login without a trailing `[bot]`; a `[bot]` anywhere else stays
- `CollapsedRow.GetSearchURL()` links to a GitHub PR search for the row's author:
  - query: `is:pr`, then `is:merged` when every PR of the row is merged, else `is:open`, then `author:app/<label>` for a login ending in `[bot]`, else `author:<login>`
  - one repository: that repository's pulls page with `?q=<query>`
  - several: `https://github.com/search?type=pullrequests&q=<query>`, the query ending in one `repo:<owner>/<name>` per repository, in the row's order
  - the query is form-encoded: spaces as `+`, `:` and `/` escaped
- `RowsCollapsingPRsFromAuthors(prs, collapsePRsFromAuthors)` turns PRs into rows:
  - an author in `collapsePRsFromAuthors` with at least `MinPRsToCollapse` (2) of the given PRs not shown under assignees gets one `CollapsedRow`; a lone PR by such an author stays a `PR` row
  - first every PR not collapsed, in the given order, then the collapsed rows, in `collapsePRsFromAuthors` order. Each collapsed row keeps the given order of its PRs
  - logins match exactly, case included, and an author listed twice still gets one row
  - it reads only the PRs it is given, so a caller collapsing per repository group gets a per group threshold
  - a PR shown under its assignees keeps its own row, among the PRs not collapsed, and doesn't count toward `MinPRsToCollapse`. So when only one PR by a listed author is not shown under assignees, that PR keeps its own row, as a lone PR does
  - authors match by the GitHub author's login, whatever the PR shows. `GetSearchURL()` searches by it too

## Doesn't Do

- Doesn't validate that mapped Slack user IDs are well-formed
- Doesn't handle a ready-for-review time in the future: the age text goes negative, e.g. "-30 minutes"
- Doesn't leave out holidays from weekday age
- The search URL doesn't follow the row's section: a row in one open section links to every open PR of that author in its repositories
- `RowsCollapsingPRsFromAuthors` doesn't skip an empty login: given `""`, it collapses PRs whose author GitHub no longer reports. [internal/config](../config/config.spec.md) drops empty items before they get here

## Oddities

- One reviewer's approval files a PR as ready to merge over another reviewer's outstanding changes request, with every thread answered, no conflict and no failing required check
- A failing required check on an unapproved PR moves nothing: it stays in `NextActionWaitingForReview` with no `CI failing`. The check status of an unapproved PR is never fetched, so a failing status on such a PR is only one the state remembers
- A PR the merge queue removed, such as for a failing merge group check, gets the next action its own state gives it, often `NextActionReadyToMerge`: a merge group's checks never reach the PR's head commit. The PR leaves that action when its own checks or reviews change. See [third-party-facts.md § Merge queue checks run on a temporary `gh-readonly-queue/<base branch>` branch with its own SHA, apart from the PR head that `statusCheckRollup` reads](../../docs/third-party-facts.md#merge-queue-checks-run-on-a-temporary-gh-readonly-queuebase-branch-branch-with-its-own-sha-apart-from-the-pr-head-that-statuscheckrollup-reads-2026-11-21)
- `GetNextAction` on a PR without its fetched half, a nil embedded `githubclient.PR`, reports `NextActionWaitingForReview`. It carries no signal to read, and keeping it in the review queue beats panicking a canvas render
- Age and activity text are rounded to whole units, singular at a count of 1 and plural otherwise (0 included), so a one-day-old PR reads "1 day" (and "idle 1 day") and a 23.6-hour-old PR reads "24 hours"
- A PR with a zero ready-for-review time, which takes a zero creation time and no ready-for-review event, counts as old whenever a threshold is set, whatever the threshold value
- Weekday age takes weekends as UTC days, so far from UTC they sit hours off local midnight: in Helsinki, Saturday starts at 02:00 or 03:00
- The age text counts weekends while the old-PR check doesn't, so a PR reading "4 days ago" can sit unflagged under a 72 hour threshold
- An assignee can approve their own PR, an AI-opened one included. The approval counts, the row shows them under ✅ with no marker, and the PR can be ready to merge, as GitHub allows
- An old-PR threshold of 0 turns the check off instead of flagging every PR as old
