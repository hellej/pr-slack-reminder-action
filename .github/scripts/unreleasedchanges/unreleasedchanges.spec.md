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
  - One bullet per commit, newest first: its subject and how long ago it landed
    - A subject ending in `(#N)`, as a squash-merged PR's does, links to PR N. Any other subject links to the commit
    - The age is the time since the committer date, rounded down to one whole unit: `just now`, then minutes, hours, days
- A note on the highest newer tag names it as a draft release and links to the repository's releases page, which lists drafts to users with push access. With no commits, the note is the whole message
- Escapes `&`, `<` and `>` in subjects and tags for Slack mrkdwn
- `make test` and `make test-with-coverage` run the script's stdlib `unittest` tests

## Doesn't Do

- Doesn't post itself: the workflow's Slack step does
- Doesn't read a PR: the PR link comes from the commit subject alone
- Doesn't remember past runs: a week with nothing new repeats the last week's list

## Oddities

- The commit list fits one Slack section, at most 3,000 characters. The oldest bullets that don't fit become one `…and N more` line
- The compare API lists at most the newest 250 commits. The heading's commit count is still the full one, so commits older than those 250 get no bullet and are counted in `…and N more`
- A direct push's committer date is when the commit was made, not when it reached `main`
- A directly pushed commit whose subject ends in `(#N)` links to PR N too
- A newer tag whose draft release was deleted, or never created, still reads as a draft waiting to be published
- Tags come from the first 100 the API lists. The repository had 81 in December 2026
