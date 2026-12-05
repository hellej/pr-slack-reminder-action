"""Writes a Slack payload listing the commits on main since the latest published release.

Writes nothing when no commit and no newer release tag is pending.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import urllib.request
from dataclasses import dataclass
from datetime import datetime, timezone
from typing import Any, Callable, Optional
from urllib.parse import quote

GITHUB_API_URL = "https://api.github.com"
GITHUB_URL = "https://github.com"

SQUASH_MERGED_PR_SUFFIX = re.compile(r" ?\(#(\d+)\)$")
RELEASE_VERSION = re.compile(r"^v(\d+)\.(\d+)\.(\d+)$")

FetchJSON = Callable[[str], Any]


@dataclass(frozen=True)
class Release:
    tag: str
    url: str


@dataclass(frozen=True, order=True)
class Version:
    major: int
    minor: int
    patch: int


@dataclass(frozen=True)
class Commit:
    subject: str
    commit_url: str
    landed_at: datetime
    author: str


@dataclass(frozen=True)
class CommitRowLink:
    url: str
    text: str
    verb: str


@dataclass(frozen=True)
class UnreleasedChanges:
    base_release: Release
    commit_count: int
    # Oldest first, at most the newest 250. See [third-party-facts.md § REST compare lists at most 250 commits, the newest ones, oldest first; `ahead_by` counts them all](../../../docs/third-party-facts.md#rest-compare-lists-at-most-250-commits-the-newest-ones-oldest-first-ahead_by-counts-them-all-2026-12-05)
    commits: list[Commit]
    compare_url: str
    unpublished_release: Optional[Release]


@dataclass(frozen=True)
class SlackPayload:
    channel: str
    text: str
    blocks: list[dict[str, Any]]


def fetch_unreleased_changes(fetch_json: FetchJSON, repo: str) -> UnreleasedChanges:
    base_release = release_from_api(fetch_json(f"/repos/{repo}/releases/latest"))
    tags = fetch_json(f"/repos/{repo}/tags?per_page=100")
    tagged_releases = [unpublished_release_from_tag(t["name"], repo) for t in tags]
    comparison = fetch_json(f"/repos/{repo}/compare/{quote(base_release.tag)}...main")
    return UnreleasedChanges(
        base_release=base_release,
        commit_count=comparison["ahead_by"],
        commits=[commit_from_api(c) for c in comparison["commits"]],
        compare_url=f"{GITHUB_URL}/{repo}/compare/{quote(base_release.tag)}...main",
        unpublished_release=newest_release_after(base_release, tagged_releases),
    )


def release_from_api(release: dict[str, Any]) -> Release:
    return Release(tag=release["tag_name"], url=release["html_url"])


def unpublished_release_from_tag(tag: str, repo: str) -> Release:
    return Release(tag=tag, url=f"{GITHUB_URL}/{repo}/releases")


def commit_from_api(commit: dict[str, Any]) -> Commit:
    return Commit(
        subject=commit["commit"]["message"].splitlines()[0],
        commit_url=commit["html_url"],
        landed_at=datetime.fromisoformat(commit["commit"]["committer"]["date"].replace("Z", "+00:00")),
        author=commit["author"]["login"] if commit["author"] else commit["commit"]["author"]["name"],
    )


def newest_release_after(base_release: Release, tagged_releases: list[Release]) -> Optional[Release]:
    newer_releases = [r for r in tagged_releases if is_newer_release(r, base_release)]
    return max(newer_releases, key=release_version, default=None)


def is_newer_release(release: Release, base_release: Release) -> bool:
    version = release_version(release)
    base_version = release_version(base_release)
    return version is not None and base_version is not None and version > base_version


def release_version(release: Release) -> Optional[Version]:
    """None for a tag that is not vX.Y.Z, such as the moving major tag `v3`."""
    version = RELEASE_VERSION.match(release.tag)
    if not version:
        return None
    major, minor, patch = (int(part) for part in version.groups())
    return Version(major=major, minor=minor, patch=patch)


def build_payload(changes: UnreleasedChanges, repo: str, channel: str, now: datetime) -> Optional[SlackPayload]:
    draft_note_blocks = [section(draft_note_text(changes.unpublished_release))] if changes.unpublished_release else []
    if changes.commit_count == 0:
        if not changes.unpublished_release:
            return None
        return SlackPayload(
            channel=channel,
            text=f"Draft release {escape_mrkdwn(changes.unpublished_release.tag)} is waiting to be published",
            blocks=draft_note_blocks,
        )
    return SlackPayload(
        channel=channel,
        text=f"{commit_count_text(changes.commit_count)} on main since {escape_mrkdwn(changes.base_release.tag)}",
        blocks=[
            section(heading_text(changes)),
            commit_list_block(changes, repo, now),
            *draft_note_blocks,
        ],
    )


def heading_text(changes: UnreleasedChanges) -> str:
    base_release = changes.base_release
    return (
        f"*{commit_count_text(changes.commit_count)}* on `main` since "
        f"<{base_release.url}|{escape_mrkdwn(base_release.tag)}>: <{changes.compare_url}|compare>"
    )


def commit_count_text(commit_count: int) -> str:
    return f"{commit_count} unreleased commit{'' if commit_count == 1 else 's'}"


def commit_list_block(changes: UnreleasedChanges, repo: str, now: datetime) -> dict[str, Any]:
    newest_first_bullets = [commit_bullet(c, repo, now) for c in reversed(changes.commits)]
    bullet_list = {"type": "rich_text_list", "style": "bullet", "elements": newest_first_bullets}
    left_out_count = changes.commit_count - len(changes.commits)
    left_out_line = [rich_text_section([plain_text(f"…and {left_out_count} more")])] if left_out_count > 0 else []
    return {"type": "rich_text", "elements": [bullet_list, *left_out_line]}


def commit_bullet(commit: Commit, repo: str, now: datetime) -> dict[str, Any]:
    link = commit_row_link(commit, repo)
    return rich_text_section(
        [
            {"type": "link", "url": link.url, "text": link.text, "style": {"bold": True}},
            {"type": "text", "text": f" {link.verb} {time_ago(commit.landed_at, now)}", "style": {"italic": True}},
            plain_text(" by "),
            plain_text(commit.author),
        ]
    )


def commit_row_link(commit: Commit, repo: str) -> CommitRowLink:
    pr_suffix = SQUASH_MERGED_PR_SUFFIX.search(commit.subject)
    if not pr_suffix:
        return CommitRowLink(url=commit.commit_url, text=commit.subject, verb="committed")
    return CommitRowLink(
        url=f"{GITHUB_URL}/{repo}/pull/{pr_suffix.group(1)}",
        text=commit.subject[: pr_suffix.start()],
        verb="merged",
    )


def rich_text_section(elements: list[dict[str, Any]]) -> dict[str, Any]:
    return {"type": "rich_text_section", "elements": elements}


def plain_text(text: str) -> dict[str, Any]:
    return {"type": "text", "text": text}


def draft_note_text(unpublished_release: Release) -> str:
    link = f"<{unpublished_release.url}|{escape_mrkdwn(unpublished_release.tag)}>"
    return f":package: Draft release {link} is waiting to be published."


def section(mrkdwn: str) -> dict[str, Any]:
    return {"type": "section", "text": {"type": "mrkdwn", "text": mrkdwn}}


def escape_mrkdwn(text: str) -> str:
    return text.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def time_ago(then: datetime, now: datetime) -> str:
    age_minutes = int((now - then).total_seconds() // 60)
    if age_minutes < 1:
        return "just now"
    if age_minutes < 60:
        return pluralized_count(age_minutes, "minute") + " ago"
    if age_minutes < 24 * 60:
        return pluralized_count(age_minutes // 60, "hour") + " ago"
    return pluralized_count(age_minutes // (24 * 60), "day") + " ago"


def pluralized_count(count: int, unit: str) -> str:
    return f"{count} {unit}{'' if count == 1 else 's'}"


def payload_json(payload: SlackPayload) -> str:
    return json.dumps({"channel": payload.channel, "text": payload.text, "blocks": payload.blocks}, ensure_ascii=False)


def github_api_fetcher(token: str) -> FetchJSON:
    def fetch_json(path: str) -> Any:
        with urllib.request.urlopen(github_api_request(path, token), timeout=30) as response:
            return json.load(response)

    return fetch_json


def github_api_request(path: str, token: str) -> urllib.request.Request:
    """Builds the request with the token as an unredirected header.

    CPython's `urllib.request` copies a request's regular headers to every redirect target,
    whatever that target's host, but never its unredirected headers.
    """
    request = urllib.request.Request(
        GITHUB_API_URL + path,
        headers={"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"},
    )
    request.add_unredirected_header("Authorization", f"Bearer {token}")
    return request


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--channel", required=True, help="Slack channel ID to post to")
    parser.add_argument("--payload-file", required=True, help="written only when something is pending")
    args = parser.parse_args()
    repo = os.environ["GITHUB_REPOSITORY"]

    changes = fetch_unreleased_changes(github_api_fetcher(os.environ["GITHUB_TOKEN"]), repo)
    payload = build_payload(changes, repo, args.channel, datetime.now(timezone.utc))
    if payload is None:
        print(f"Nothing pending since {changes.base_release.tag}: no message")
        return
    with open(args.payload_file, "w", encoding="utf-8") as payload_file:
        payload_file.write(payload_json(payload))
    print(f"{payload.text}: payload written to {args.payload_file}")


if __name__ == "__main__":
    main()
