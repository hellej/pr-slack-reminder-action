# state

Persists and reloads the tracked PRs, Slack message reference, last written message, merged PR cache, recent merge stats and the PRs last seen failing a required check, so "update" mode can find and edit that message without re-enriching merged PRs, and the next "post" can mark it stale and compare its merge stats against the week before. See [AGENTS.md](../../AGENTS.md) for the two run-modes' overall flow.

## Behaviour

- State carries a schema version, `MessagePostedAt`, `MessageRef` (the sent Slack message's channel/timestamp), the tracked PRs (every PR the message has listed in an open section since it was posted), the hash of the markdown last written to the PR tracker canvas, and `LastWrittenMessage`: the message's blocks as last sent or edited, its summary text, and the `generatedAt` its content was built at
- State also carries `MergedPRCache`, merged PRs as enriched, and `ShownMergeStats`, the [internal/mergestats](../mergestats/mergestats.spec.md) value the post computed, nil when it computed none
- `RecentMergeStats` (type `RecentMergeStats`, a slice of `mergestats.MergeStats`) holds the recent merge stats, oldest `ComputedAt` first, so a post computing stats finds the week before. An entry's date is the UTC date of its `ComputedAt`
- `PRsWithFailingRequiredChecks` holds the refs of the open PRs the last run saw failing a required check
- `PRsWithRememberedFailingChecks(prs, loadedState)` returns copies of the PRs. A PR with `RequiredChecksUnknown` whose ref the loaded state lists becomes `RequiredChecksFailing`. A passing or failing status the run fetched wins. A nil state changes nothing
- `RefsOfPRsWithFailingRequiredChecks(prs)` returns the refs of the `RequiredChecksFailing` PRs, in the PRs' order
- `Load()` fetches the most recent saved state for a repository (via a GitHub Actions artifact)
- `NewPostState()` builds state from a "post" run's PR views, Slack send result, summary text, `generatedAt` and merge stats. The only place stamping the schema version and `MessagePostedAt`, and it leaves the canvas hash empty for the caller to fill in
- `WithLastWrittenMessage()` returns a copy of a state with `LastWrittenMessage` replaced by an edit's blocks, summary text and `generatedAt`
- `WithTrackedPRsAdded()` returns a copy of a state with an edit's listed PR views added to the tracked PRs: loaded refs keep their order, refs not already tracked append in the views' order
- `WithMergedPRCache()` returns a copy of a state with `MergedPRCache` replaced by the given PRs that are merged and have complete reviewer info, one per ref, the first kept
- `RecentMergeStats.WithAdded(newMergeStats, asOf)` returns a new slice: the receiver's entries plus `newMergeStats` when it is not nil, appended last. It drops every entry dated more than 7 days before the UTC date of `asOf`, so one exactly 7 days before stays. It leaves the slice it is called on unchanged
  - The slice stays oldest first only because `newMergeStats` is always the newest: the run passes its own stats
- `RecentMergeStats.WeekBefore(shown)` returns the first entry dated exactly 7 days before the UTC date of `shown.ComputedAt`. Nil when `shown` is nil or there is no such entry
  - The first entry wins, since a later post that day covers only the hours since the first
- `RecentMergeStats.LastComputedAt()` returns the `ComputedAt` of the last entry, the time a post last computed stats. Nil without entries
- `ShownMergeStats` is what this state's message shows, nil when the post computed none or its stats fetch failed. When set, it is also the last entry of `RecentMergeStats`
- The `With*` copies carry `ShownMergeStats` and `RecentMergeStats` through unchanged
- `Save()` writes a state value to a file, for later reloading by `Load()`, and logs what it wrote
- `SaveSentSlackBlocksToFile()` separately writes a sent message's block array to a file, indented, for inspection
  - Errors on empty blocks rather than writing an empty record

## Doesn't Do

- No migration path between schema versions, and nothing checks the version on load: a mismatch goes unnoticed
- Doesn't rotate or clean up old state/blocks files; each run overwrites in place

## Oddities

- `SaveSentSlackBlocksToFile`'s output is never loaded back by this codebase. It exists as a side-channel debug artifact only
- `LastWrittenCanvasMarkdownHash` (JSON key `canvasContentHash`) was added without bumping `CurrentSchemaVersion`. An artifact saved before it decodes an empty hash, which reads as "write the canvas"
- `LastWrittenMessage` was added the same way. An artifact saved before it decodes an empty `LastWrittenMessage`, and an empty one saves and loads back empty
- `MergedPRCache` (JSON key `mergedPRCache`) was added the same way. An artifact saved before it decodes no cache, and an empty cache saves no key
- `ShownMergeStats` (JSON key `shownMergeStats`) was added the same way. An artifact saved before it decodes no stats, and nil stats save no key
- `RecentMergeStats` (JSON key `recentMergeStats`) was added the same way. An artifact saved before it decodes no entries, and an empty slice saves no key
- A merged PR cache entry's `Assignees` key was added the same way, and only an entry with assignees has it: see [githubclient.spec.md § Behaviour](../apiclients/githubclient/githubclient.spec.md#behaviour). A cache saved before it, or with `show-assignees-as-authors` off, has no such key, so an update run shows those merged rows under the GitHub author until the next post re-enriches them
- `PRsWithFailingRequiredChecks` (JSON key `prsWithFailingRequiredChecks`) was added the same way. An artifact saved before the field existed decodes no set, so the first run after an upgrade remembers no failing PR, and an empty set saves no key
- An update run rewrites only `LastWrittenMessage`, the canvas hash, the tracked PRs, the merged PR cache and `PRsWithFailingRequiredChecks`. `MessageRef`, `MessagePostedAt`, `ShownMergeStats` and `RecentMergeStats` stay the post run's
- `Save()` indents the stored blocks with the rest of the file, so they load back with the same JSON but not the same bytes as sent
- `MessagePostedAt`, `MessageRef` and `TrackedPRs` save as `messagePostedAt`, `messageRef` and `trackedPRs`. Loading still reads the keys older releases wrote, `createdAt`, `slackMessage` and `pullRequests`, when the new key is absent or empty. A later release drops that fallback
- A PR ref's repository saves as `"Owner"` and `"Name"`, capitalised: `models.Repository` has no JSON tags. A merged PR cache entry is a `githubclient.PR` saved the same way, its keys its Go field names. A field tagged `omitempty`, such as `StaleApprovedByUsers`, has no key while empty. The state snapshots in `cmd/pr-slack-reminder` pin these keys. Renaming one of those Go fields decodes it empty from older state files
