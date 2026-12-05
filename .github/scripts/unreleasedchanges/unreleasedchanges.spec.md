# unreleasedchanges

## Behaviour

- `unreleased_changes.py` builds the weekly unreleased changes reminder for `.github/workflows/unreleased-changes.yml`, which runs it every Sunday at 07:00 UTC and on `workflow_dispatch`
  - The workflow posts the payload to Slack channel `C0A0ES10NDR` with `DEV_SLACK_TOKEN`, only when the script wrote one
- The base is GitHub's latest release: the newest published one, neither draft nor prerelease
- Reads the commits on `main` after the base tag from GitHub's compare API. Every commit counts, Dependabot's included
- A `vX.Y.Z` tag higher than the base tag, compared as numbers, counts as a draft release waiting to be published. Other tags, such as the moving major tag `v3`, don't count
  - The script reads tags, not draft releases: GitHub lists drafts only to users with push access. Whether the workflow's `contents: read` token gets them is not confirmed
- Writes a Slack payload to `--payload-file` when `main` has commits after the base, or a `vX.Y.Z` tag higher than the base tag exists. Otherwise it writes no file and exits 0
- With commits, the message has:
  - A heading: the commit count, the base tag linking to its release, and a compare link from the base tag to `main`
  - A Block Kit bullet list (`rich_text_list`), one row per commit, newest first. Each row has the same format as a merged PR row in the PR reminder message ([messagebuilder.spec.md § Behaviour](../../../internal/messagebuilder/messagebuilder.spec.md#behaviour)), but leaves out that row's approvers and commenters: a bold link, an italic text such as `merged 3 days ago`, then ` by ` and the author
    - A subject ending in `(#N)`, as a squash-merged PR's does, is a PR row: the link goes to PR N, with the subject minus ` (#N)` as its text, and the italic text reads `merged 3 days ago`
    - Any other row links to the commit, with the whole subject as its text, and reads `committed 3 days ago`
    - The age is the time since the committer date, rounded down to one whole unit: `just now`, then minutes, hours, days
    - The author is the commit's GitHub login, such as `dependabot[bot]`. A commit whose email maps to no GitHub account shows its git author name
  - When the compare API listed fewer commits than the heading's commit count, a `…and N more` line after the list counts the rest
- A note on the highest newer tag names it as a draft release and links to the repository's releases page, which lists drafts to users with push access. With no commits, the note is the whole message
- Escapes `&`, `<` and `>` for Slack mrkdwn in the base tag and the draft tag, wherever they appear: the heading, the draft note and the notification text. Commit rows are `rich_text`, plain text, so subjects and authors go in as is
- `make test-workflow-scripts` runs the script's stdlib `unittest` tests. `make test` and `make test-with-coverage` run it first

## Doesn't Do

- Doesn't post itself: the workflow's Slack step does
- Doesn't read a PR: the PR link comes from the commit subject alone
- Doesn't remember past runs: a week with nothing new repeats the last week's list

## Oddities

- The commit list has no length cap in the script: Slack documents no element cap for one `rich_text` block. Unverified: whether Slack accepts a message with all 250 rows
- The compare API lists at most the newest 250 commits. The heading's commit count is still the full one, so commits older than those 250 get no bullet and are counted in `…and N more`
- A direct push's committer date is when the commit was made, not when it reached `main`
- A directly pushed commit whose subject ends in `(#N)` reads as a merged PR row too
- A newer tag whose draft release was deleted, or never created, still reads as a draft waiting to be published
- Tags come from the first 100 the API lists. The repository had 81 in December 2026
