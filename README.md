[![CI](https://github.com/hellej/pr-slack-reminder-action/actions/workflows/ci.yml/badge.svg)](https://github.com/hellej/pr-slack-reminder-action/actions/workflows/ci.yml) [![Coverage Status](https://coveralls.io/repos/github/hellej/pr-slack-reminder-action/badge.svg?branch=main)](https://coveralls.io/github/hellej/pr-slack-reminder-action?branch=main) [![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/hellej/pr-slack-reminder-action/badge)](https://scorecard.dev/viewer/?uri=github.com/hellej/pr-slack-reminder-action) [![Release](https://img.shields.io/github/v/release/hellej/pr-slack-reminder-action)](https://github.com/hellej/pr-slack-reminder-action/releases) [![Marketplace](https://img.shields.io/badge/marketplace-pr--slack--reminder-blue?logo=github)](https://github.com/marketplace/actions/pr-slack-reminder) [![License](https://img.shields.io/github/license/hellej/pr-slack-reminder-action)](LICENSE)

# PR Slack Reminder Action

This GitHub Action sends a friendly Slack reminder about open Pull Requests. The message groups the PRs by status (waiting for review, waiting for author, ready to merge, recently merged) and can be set to auto-update as statuses of the PRs change.

### Example Output

<img src="docs/examples/example_1.png" alt="Example Slack message" width="600" style="border: 1px solid #ddd; border-radius: 4px; padding: 8px;">

<details>
<summary>Grouped by repository</summary>

<img src="docs/examples/example_1_grouped.png" alt="Example Slack message grouped by repository" width="600" style="border: 1px solid #ddd; border-radius: 4px; padding: 8px;">

</details>

## GitHub's Built-in vs This Action

You may not need this action; GitHub provides [built-in scheduled reminders for teams](https://docs.github.com/en/organizations/organizing-members-into-teams/managing-scheduled-reminders-for-your-team) which works well in many situations.

**When to use GitHub's built-in reminders:**

- Your GitHub teams and CODEOWNERS files match your team
- You monitor 5 repositories or fewer
- You prefer setting up reminders in a GUI over YAML

**What's special about this action:**

- Monitor up to 30 repositories, with global and repository specific filters
- Option to ["refresh" the latest PR reminder](#3-update-mode-enabled) when PRs get opened, reviewed or merged
- Option to keep a [Slack canvas](#pr-tracker-canvas) updated as a live PR tracker
- Snooze individual PRs with a [`/snooze` comment](#-tips)
- Highlight old PRs that need attention
- Weekly merge stats
- Anyone can set it up: no GitHub teams, team maintainer rights or CODEOWNERS files needed

## Getting Started

### Prerequisites

- [Slack bot token](#-slack-bot-token-scopes) with permissions to post messages
- [GitHub token](#-github-token-setup) with read access to your repositories

### Basic Usage Examples

#### 1. Simple Setup (Single Repository)

This monitors open PRs in your current repository.

```yaml
name: PR Reminder

on:
  schedule:
    - cron: "0 9 * * MON-FRI" # 9 AM on weekdays

jobs:
  remind:
    runs-on: ubuntu-latest
    steps:
      - uses: hellej/pr-slack-reminder-action@v3
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          slack-bot-token: ${{ secrets.SLACK_BOT_TOKEN }}
          slack-channel-name: "dev-team"
```

#### 2. Multiple Repositories & Filters

Monitor several repositories with user mentions, filters and custom messaging.

```yaml
name: PR Reminder

on:
  schedule:
    - cron: "0 9 * * MON-FRI" # 9 AM on weekdays

jobs:
  remind:
    runs-on: ubuntu-latest
    steps:
      - uses: hellej/pr-slack-reminder-action@v3
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          slack-bot-token: ${{ secrets.SLACK_BOT_TOKEN }}
          slack-channel-name: "code-reviews"
          github-repositories: |
            myorg/frontend
            myorg/backend
            myorg/mobile-app
          github-user-slack-user-id-mapping: |
            alice: U1234567890
            kronk: U2345678901
            charlie: U3456789012
          no-prs-message: "🎉 All caught up! No PRs waiting for review."
          old-pr-threshold-hours: 48
          filters: |
            {
              "ignored-labels": ["draft", "wip"],
              "ignored-authors": ["dependabot[bot]"]
            }
          repository-filters: |
            backend: {"labels": ["ready-for-review"], "ignored-authors": ["intern-bot"]}
            mobile-app: {} # skips the global filters for this repo
```

#### 3. Update Mode Enabled

Setup where the latest message is also updated when PRs get reviewed, merged or opened.

```yaml
name: PR Reminder

on:
  schedule:
    - cron: "0 9 * * MON-FRI" # 9 AM on weekdays
  push:
    branches: [main]
  pull_request:
    types: [opened, reopened, closed, ready_for_review, converted_to_draft, review_requested, enqueued, dequeued]
  pull_request_review:
    types: [submitted, dismissed]
  issue_comment:
    types: [created, deleted]
  workflow_run:
    workflows: ["CI"] # the workflows running your required checks
    types: [completed]

concurrency:
  group: ${{ github.workflow }}-${{ github.event_name == 'schedule' && 'scheduled' || 'other' }}
  cancel-in-progress: false

jobs:
  send-or-update-pr-reminder:
    runs-on: ubuntu-latest
    permissions:
      pull-requests: read
      checks: read
      issues: read
      actions: read
    steps:
      - uses: hellej/pr-slack-reminder-action@v3
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
          slack-bot-token: ${{ secrets.SLACK_BOT_TOKEN }}
          slack-channel-name: "dev-team"
          run-mode: ${{ github.event_name == 'schedule' && 'post' || 'update' }}

      - uses: actions/upload-artifact@v7
        with:
          name: pr-slack-reminder-state
          path: pr-slack-reminder-state.json
          retention-days: 4
```

## ➡️ Inputs

| Name                                | Required | Description                                                                                                                                                                                |
| ----------------------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `slack-bot-token`                   | ✅       | Slack bot token for sending messages<br>Example: `${{ secrets.SLACK_BOT_TOKEN }}`                                                                                                          |
| `github-token`                      | ✅       | GitHub token for repository access<br>Example: `${{ secrets.GITHUB_TOKEN }}`                                                                                                               |
| `github-token-for-state`            | ❌       | GitHub token that can read the state artifact (`actions: read`). Only needed if `github-token` lacks that permission |
| `run-mode`                          | ❌       | Run mode: `post` (default) posts a new reminder; `update` refreshes an existing reminder                                                                                                   |
| `state-artifact-name`               | ❌       | Name of the artifact holding state from previous runs<br>Default: `pr-slack-reminder-state` |
| `slack-channel-name`                | ❌       | Slack channel name (use this OR `slack-channel-id`)                                                                                                                                        |
| `slack-channel-id`                  | ❌       | Slack channel ID (use this OR `slack-channel-name`)<br>Example: `C1234567890`                                                                                                              |
| `github-repositories`               | ❌       | Repositories to monitor (max 30) - defaults to current repo<br>Example:<br>`owner/repo1`<br>`owner/repo2`                                                                                  |
| `filters`                           | ❌       | Global filters (JSON)<br>Example:<br>`{"authors": ["alice"], "ignored-labels": ["wip"]}`                                                                                                   |
| `repository-filters`                | ❌       | Repository-specific filters<br>Example:<br>`repo1: {"labels": ["bug"]}`<br>`repo2: {"ignored-authors": ["bot"]}`                                                                           |
| `github-user-slack-user-id-mapping` | ❌       | Map of GitHub usernames to Slack user IDs<br>Example:<br>`alice: U1234567890`<br>`kronk: U2345678901`                                                                                      |
| `no-prs-message`                    | ❌       | Line to show above the sections when no open PRs are found (defaults to `No open PRs - happy coding! 🎉`). Set it to `""` to show no line<br>Example: `All caught up! 🎉` |
| `old-pr-threshold-hours`            | ❌       | PR age in hours after which a PR is highlighted as old with alarm emoji and bold age text (defaults to `96`). Weekends don't count |
| `group-by-repository`               | ❌       | Group PRs by repository with repository sub-headings in each section (defaults to `false`).                                                                                               |
| `collapse-prs-from-authors`         | ❌       | GitHub logins whose PRs collapse into one row of linked PR numbers per author, in every section with 2 or more of them (defaults to `dependabot[bot]` and `renovate[bot]`). With `show-assignees-as-authors` on, a PR with assignees keeps its own row and doesn't count. Set it to `""` to collapse nothing<br>Example:<br>`dependabot[bot]`<br>`renovate[bot]` |
| `show-merged-prs-in-message`        | ❌       | Show the recently merged PRs section in the message (defaults to `true`). Set it to `false` to hide the merged section. The [PR Tracker Canvas](#pr-tracker-canvas) keeps its merged section either way |
| `show-merge-stats-in-message`       | ❌       | Post mode only. Unset, posts on a Monday (UTC) carry the merge stats line. `true` puts it on every post, `false` on none. Update runs keep whatever line the post had |
| `show-assignees-as-authors`         | ❌       | Show a PR's assignees as its authors (defaults to `false`), such as when an automation opens PRs under one account on someone's behalf. An assignee's own approval still counts, as on GitHub |
| `pr-tracker-canvas-link`            | ❌       | Link to a Slack canvas to keep updated with a live tracker of open, draft and recently merged PRs (see [PR Tracker Canvas](#pr-tracker-canvas)). Leave empty to disable (default).              |

### Filter Options

Both `filters` and `repository-filters` support:

- `authors` - Only include PRs by these users
- `ignored-authors` - Exclude PRs by these users
- `labels` - Only include PRs with these labels
- `ignored-labels` - Exclude PRs with these (overrides the above)
- `ignored-terms` - Exclude PRs whose title contains any of these terms

⚠️ **Note**: You cannot use both `authors` and `ignored-authors` in the same filter.

## PR Tracker Canvas

Optional: keep a Slack canvas updated with a live view of open, draft and recently merged PRs across all monitored repositories. The canvas is filtered by the same inputs as the scheduled reminder message. Every run rewrites it.

<img src="docs/examples/example_canvas.png" alt="Example PR tracker canvas" width="600" style="border: 1px solid #ddd; border-radius: 4px; padding: 8px;">

It has the same sections as the message, plus draft PRs.

### Setup

1. Add a canvas tab to the channel that gets the reminders.
2. Give the canvas a title.
3. Open that canvas → ⋮ → **Copy link**.
4. Paste the link into `pr-tracker-canvas-link`:

```yaml
pr-tracker-canvas-link: https://myworkspace.slack.com/docs/T01234ABCDE/F01234ABCDE
```

Also grant the bot token the `canvases:write` scope. The bot still needs
to be in the same channel as the canvas to have write access.

### Good to know

- ⚠️ The action owns the whole canvas. A write replaces all of its content, so anything typed there by hand survives only until the next write.
- A canvas that shows duplicated headings or PR rows is a rendering artifact in the Slack client, not corrupted data. Reload the canvas to see its real content (Cmd + R or Ctrl + R).

## 💡 Tips

- **Snooze a PR**: Comment `/snooze for 3 days` (or `/snooze PR reminder for 3 days`) on a PR to temporarily hide it from reminders. To unsnooze, delete the comment or post `/snooze for 0 days`.
- **Customize the empty-day message**: Set `no-prs-message` to fit your team's culture, or to `""` for no message on days with nothing to show

## 💬 Slack Bot Token Scopes

The bot token needs the scopes below. The bot must also be a member of the target channel to post to it.

| Scope            | Required                                                  | Used for                                             |
| ----------------- | ----------------------------------------------------------- | ------------------------------------------------------ |
| `chat:write`       | ✅ Always                                                     | Sending, updating and deleting the reminder message     |
| `channels:read`   | Only with `slack-channel-name` for a **public** channel     | Looking up the channel ID by name                       |
| `groups:read`     | Only with `slack-channel-name` for a **private** channel    | Looking up the channel ID by name                        |
| `canvases:write`  | Only with `pr-tracker-canvas-link`                          | Replacing the content of the [PR tracker canvas](#pr-tracker-canvas) |

💡 You can skip `channels:read`/`groups:read` entirely by using `slack-channel-id` instead of `slack-channel-name` - then only `chat:write` is needed.

## 🔑 GitHub Token Setup

### Required Permissions

PR data is read through GitHub's GraphQL API.

If you're using the default `GITHUB_TOKEN`, grant these via the job's `permissions:` block (same permission names apply to GitHub App installations):

```yaml
permissions:
  pull-requests: read # listing/fetching PRs and reviews
  checks: read # reading required check status (not needed in a public repository)
  issues: read # reading PR comments (incl. /snooze comments)
  actions: read # downloading the state artifact (update mode, stale marking, merge stats)
```

> If your commits carry commit statuses, e.g. from an external CI, also grant `statuses: read`. A missing permission shows as a warning on the run page.

### Option 1: Default Token (Single Repository)

For monitoring just your current repository, the default `GITHUB_TOKEN` (available automatically) works perfectly:

```yaml
github-token: ${{ secrets.GITHUB_TOKEN }}
```

### Option 2: GitHub App (Recommended for Multi-Repository Setups)

For better security and granular permissions, especially when monitoring multiple repositories, using a GitHub App is the recommended approach.

1.  **Create a GitHub App** in your organization or personal account settings.
2.  **Give it necessary permissions** (e.g., "read" access to PRs and Checks, plus Commit statuses if your commits carry them).
3.  **Install the app** on the repositories you want to monitor.
4.  **Add the App ID and Private Key** as secrets in the repository where your workflow runs.
5.  **Use a token generation action** (like `actions/create-github-app-token`) in your workflow to generate a temporary token.

Here is an example of how to implement it in your workflow:

```yaml
name: PR Reminder

on:
  schedule:
    - cron: "0 9 * * MON-FRI"

jobs:
  remind:
    runs-on: ubuntu-latest
    steps:
      - name: Generate GitHub App Token
        id: generate-token
        uses: actions/create-github-app-token@v3
        with:
          app-id: ${{ secrets.APP_ID }}
          private-key: ${{ secrets.APP_PRIVATE_KEY }}

      - name: Send PR Reminder
        uses: hellej/pr-slack-reminder-action@v3
        with:
          github-token: ${{ steps.generate-token.outputs.token }}
          slack-bot-token: ${{ secrets.SLACK_BOT_TOKEN }}
          slack-channel-name: "dev-team"
          github-repositories: |
            my-org/repo1
            my-org/repo2
```

### Option 3: Personal Access Token (Alternative)

To monitor multiple repositories, you may also use a Personal Access Token (PAT):

1. **Go to GitHub Settings** → Developer settings → Personal access tokens → Fine-grained tokens
2. **Click "Generate new token"** → Select the repositories of interest and at least read access to PRs
3. **Add the token as a repository secret** named `PR_REMINDER_GITHUB_TOKEN`
4. **Use it in your workflow:** `github-token: ${{ secrets.PR_REMINDER_GITHUB_TOKEN }}`

## 👋 Contributing

Found a bug? Feel free to open an issue!

## 📄 License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.
