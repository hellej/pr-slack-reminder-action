# canvasbuilder

Renders `canvascontent.Content` as the markdown of a Slack canvas, as one string.

## Behaviour

- `BuildMarkdown(content)` renders six sections, each with its own list: the open PRs split into `## 👀 Waiting for review`, `## 💬 Waiting for author`, `## ✅ Ready to merge` and `## 🚛 In merge queue`, then `## 🚀 Merged`, then `## 🔧 WIP`. The most urgent ask leads. Drafts are the least actionable, so they come last
- An open section with no rows renders nothing at all, heading included, so a reader scanning the headings sees only the buckets asking something of them. `## 🚀 Merged` and `## 🔧 WIP` always render
- All four open sections empty renders one `## Open` heading with `_No open PRs_` in their place, the zero state the canvas had before the open split: a canvas opening at `## 🚀 Merged` would read as a broken render
- `## Open` is the one heading without an emoji: it stands for all four open buckets, so no single emoji fits it
- Any section can render grouped: its rows then get one `###` sub-heading per repository, the repository name without its owner, linking to `models.Repository.GetPullsURL()`. The section heading above them already scopes the rows, so it is not repeated. Each section reads its own grouped slice, so all of them group together, off the one `Content.GroupedByRepository` flag. Nothing dedupes a repository across sections, so one repository can carry a `###` heading under each
- The four open sections share one PR row renderer, one empty-state line and one heading level: only the heading text and the rows differ. A PR's bucket is `canvascontent`'s to decide
- Open PR row: linked title, age text (`🚨` plus a code span past the old-PR threshold, italic otherwise), shown authors, approvers as `prview` holds them, then the stale approvers and commenters as `prview.PR.ReviewerGroupsForOpenRow()` returns them, then a last group in the reviewer list naming the PR's `MergeBlockers()`, such as `CI failing, conflicts`
- WIP PR row: linked title, shown authors, commenters, then the activity text, styled as a code span when `prview.PR.IsRecentlyUpdated` and in italics otherwise. Unknown activity renders no activity segment at all
- Merged PR row: linked title, the merge text in italics, the shown authors, then the approvers, stale approvers and commenters as `prview` holds them: never split by next action, and never with a merge blocker. An unknown merge time drops that segment only
- Collapsed row (`prview.CollapsedRow`), in any section: `**[🤖 <label>:](<search URL>)** **[#101](url)** **[#102](url)**`, the label from `GetAuthorLabel()`, escaped, the URL from `GetSearchURL()`. No age, activity, author, reviewers, old-PR marker or merge time. One renderer serves every section
- Every section renders through one path, differing only in heading, rows, PR row renderer, empty text and whether it hides while empty, so a further section costs one call
- An empty section that does not hide keeps its heading and shows one italic line: `_No work in progress_` or `_No merged PRs_`, and `_No open PRs_` in the all-empty open case. A merged section whose fetch failed shows `_Merged PRs could not be fetched_` instead, so a failure never reads as an empty week. Grouped mode with such a section shows that section's line and no sub-headings
- Footer: a blank line, a line holding a lone non-breaking space, another blank line, a `---` divider, then `_Updated <YYYY-MM-DD HH:MM UTC>_` from `Content.GeneratedAt`. `GeneratedAt` is converted to UTC
- No cap note for the merged section, though open and WIP get one: it is always the newest 6 by design. A capped open or WIP fetch adds an italic line above the `Updated` line naming the fetch limit, with the counts read from `githubclient.MaxPRsToFetch` and `MaxDraftPRsToFetch`. Both caps are named in one line. It never claims how many rows the canvas shows: `canvascontent` prunes inactive drafts after the fetch
- The shown authors are `prview.PR.ShownAuthors`, each by its escaped GitHub name, in their order, joined with `, `
- Everything coming from GitHub (PR titles, author and reviewer names, collapsed row labels, repository names) is backslash-escaped for `\`, `` ` ``, `*`, `_`, `[`, `]`, `~`, `<`, `>` and `&`, the backslash first so later replacements aren't double-escaped
  - The reviewer list's glue segments, the merge blocker group included, go through the same escaping. None of the glue segments holds a character the escaping changes, so they come out unchanged
- The rendered markdown is covered by golden files in `testdata/`, and by the canvas snapshots of full runs in `cmd/pr-slack-reminder/testdata/snapshots/`. `make update-test-snapshots` re-records both

## Doesn't Do

- No top-level heading: the canvas title is its own field, set by a `rename` change on `canvases.edit`, so it survives a full content replace. Slack renders it as an H1 at the top of the document and doesn't dedupe a matching one from the body, so a body H1 would show the title twice
- No Slack mentions: authors and reviewers render through `GetGitHubName()`, never `SlackUserID`, so refreshing the canvas notifies nobody
- Never approvers or stale approvers on a WIP row, and never the old-PR `🚨` marker or a merge blocker there: nobody has been asked to review a draft yet
- No strike-through, and no `🚀` on a row: the `## 🚀 Merged` heading already says what its rows are, and an open or WIP row can never carry a closed or merged PR
- Doesn't escape link targets: they come from GitHub and can't contain a space or a closing parenthesis
- Doesn't decide a PR's bucket, nor derive a heading from `prview.PRNextAction`: the heading strings are this package's, and the bucketing is `canvascontent`'s
- Doesn't sort, group, filter or collapse, that is `canvascontent`'s job
- Doesn't limit the canvas size: an oversized canvas fails the write in `slackclient`

## Oddities

- Escaping is context-free, so characters that would be inert anyway (a spaced `*`, a mid-word `_`) still get a backslash. The escape survives as the literal character, so this is invisible in the rendered canvas
- Slack's canvas renderer collapses a truly empty markdown line, so the extra footer spacing above `---` uses a line holding one non-breaking space (`U+00A0`) instead of an empty string
- Same-named repositories under different owners get identical sub-headings: they still group separately, only their link targets differ
- Ungrouped, a collapsed row can span repositories, and its numbers carry no repository prefix: the same number can show twice in one row, and only the link targets tell those PRs apart
