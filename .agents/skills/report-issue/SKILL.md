---
name: report-issue
description: "Draft a bug report or feature request for this repo as a GitHub issue, scrubbed of every private detail of the setup it was found in, and create it only after the user approves the draft. Use when: reporting a bug, requesting a feature, filing or submitting an issue, or the user runs /report-issue."
argument-hint: "What happened, or what you'd like the action to do"
---

# Report an Issue

The user runs the action at work. The issue goes to this repo, so it describes the general case only: what happens, what should happen. Nothing of the work setup, data, users, case or other private context goes in it.

This repo is public: anyone can read the issue, search engines index it, and a later edit doesn't remove what was already seen. When unsure whether a detail is private, leave it out.

1. Gather the facts from the user's words and the session. Ask only for what a reader couldn't do without, e.g. the steps for a bug
2. Pick the kind: a bug (the action does something wrong) or a feature request (anything else)
3. Search this repo's issues and PRs, in any state, for related ones, per [§ Related](#related)
   - An issue or PR already covers the same problem or wish: show it to the user and ask whether to comment there instead
4. Write the draft to `.local/issues/<short-slug>.md`, following [§ The Issue](#the-issue) and the `writing` skill
5. Scrub it per [§ Keep It Private](#keep-it-private)
6. Show the user the title, the label and the whole body, exactly as they will be posted. Ask for a yes
   - Any change: edit the file, scrub again, show it again
7. On a yes, and only then:
   `gh issue create --repo hellej/pr-slack-reminder-action --title "<title>" --label <bug|enhancement> --body-file .local/issues/<short-slug>.md`
   - When `gh issue` fails: [§ When gh Fails](#when-gh-fails)
8. Reply with the issue's link

## Keep It Private

Leave out everything that names or hints at the work setup/context/data:

- Org, repo, team, people and bot names; GitHub logins
- Slack workspace, channel and canvas names or IDs; Slack user IDs and display names
- PR titles, numbers, branch names, labels, check names, commit messages, comment text
- Input values that hold any of the above, such as a user mapping or a repository list. Name the input, not its value
- URLs, file paths, product or customer names, ticket keys
- Screenshots, raw logs and error text holding any of the above. Paraphrase them instead

Use generic stand-ins: "a private repo", "a repo owned by another team", "a colleague", "PR A", "a required check". Keep the counts and timings that matter, e.g. "6 Dependabot PRs opened at once", "after about 2 hours".

Before showing the draft, read it once more for proper nouns, numbers and quoted text. Each must be generic, or about this action itself (a message section, the canvas, an input, a run mode, an issue or PR in this repo).

## Related

- Search this repo's issues and PRs (open, closed and merged) with a few keyword sets from the issue's wording, e.g. a message section, an input, a run mode:
  - `gh issue list --repo hellej/pr-slack-reminder-action --state all --search "<keywords>" --limit 20`
  - `gh pr list --repo hellej/pr-slack-reminder-action --state all --search "<keywords>" --limit 20`
  - When these fail: [§ When gh Fails](#when-gh-fails)
- Only `hellej/pr-slack-reminder-action`: never search, read or list an issue or PR of another repo, e.g. one of the work setup's repos
- Read a likely match's body (`gh issue view` or `gh pr view <number> --repo hellej/pr-slack-reminder-action`) before calling it related
- Related: the same area of the action, a cause or fix one would share, one that blocks the other, or a PR that added or last changed the behaviour. Not just a shared word
- List each under the draft's last heading, `### Related`, with its kind and state:
  - `- #<number> (open issue | closed issue | open PR | merged PR | closed PR): <how it relates, in a few words>`

## When gh Fails

`gh issue` and `gh pr` run on GitHub's GraphQL API, which Claude Code cloud sessions block. Use the GitHub MCP tools, or the REST API through `gh api`:

- Search, once with `is:issue` and once with `is:pull-request`, since the search needs one of them:
  `gh api -X GET search/issues -f q='repo:hellej/pr-slack-reminder-action is:issue <keywords>' -f per_page=20 -q '.items[] | "#\(.number) \(.state) merged: \(.pull_request.merged_at // "no") \(.title)"'`
- Read an issue or PR: `gh api repos/hellej/pr-slack-reminder-action/issues/<number> -q .body`. This endpoint serves PRs too
- Create: `gh api repos/hellej/pr-slack-reminder-action/issues -f title='<title>' -f 'labels[]=<bug|enhancement>' -F body=@.local/issues/<short-slug>.md -q .html_url`

## The Issue

- Title: under 80 characters, says the problem or the wish, not the fix
  - ✗ `Bug in canvas`
  - ✓ `Merged PRs stay in the canvas's open section after an update run`
- Describe the problem or the wish as the user sees it: the action's behaviour, not its code
  - No code change, file, function or design for a fix. That waits for a plan
  - A guess at the cause goes under `### Notes`, marked as a guess
- Bullets under headings, no prose. Short, plain words
- Drop a heading that would be empty
- `### Related` comes last, after the kind's headings below. See [§ Related](#related)

### Bug

```markdown
### What happens
- ...

### What should happen
- ...

### Steps to reproduce
1. ...

### Setup
- Action version: <release tag or commit SHA>
- Run mode: post or update, and the event that triggered it
- Inputs that matter, by name only
- Anything else that matters, generic: repo kind (private, owned by another team), PR state (draft, approved, failing a required check), token kind (`GITHUB_TOKEN`, GitHub App, personal token)
```

- Add `### Notes` for a workaround, a guess at the cause, or how often it happens

### Feature Request

Free form. These headings fit most:

```markdown
### The problem
- What the user is trying to do, and what gets in the way

### Idea
- What the action could do, as the user would see it in Slack. Several options are fine

### Why it matters
- How it helps the team's development velocity and flow, e.g. PRs reviewed or merged sooner, less noise, fewer trips to GitHub
```
