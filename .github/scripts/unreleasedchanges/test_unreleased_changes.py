from __future__ import annotations

import json
import unittest
from datetime import datetime, timedelta, timezone
from typing import Any

from unreleased_changes import (
    Commit,
    CommitRowLead,
    Release,
    UnreleasedChanges,
    build_payload,
    commit_row_lead,
    escape_mrkdwn,
    fetch_unreleased_changes,
    github_api_request,
    newest_release_after,
    payload_json,
    time_ago,
)

REPO = "owner/repo"
CHANNEL = "C123"
NOW = datetime(2026, 12, 6, 7, 0, tzinfo=timezone.utc)
BASE_RELEASE = Release(tag="v3.14.0", url="https://github.com/owner/repo/releases/tag/v3.14.0")


def commit(subject: str, landed_hours_ago: float = 1, sha: str = "abc123", author: str = "hellej") -> Commit:
    return Commit(
        subject=subject,
        commit_url=f"https://github.com/owner/repo/commit/{sha}",
        landed_at=NOW - timedelta(hours=landed_hours_ago),
        author=author,
    )


def changes(
    commits: list[Commit], commit_count: int | None = None, unpublished_release: Release | None = None
) -> UnreleasedChanges:
    return UnreleasedChanges(
        base_release=BASE_RELEASE,
        commit_count=len(commits) if commit_count is None else commit_count,
        commits=commits,
        compare_url="https://github.com/owner/repo/compare/v3.14.0...main",
        unpublished_release=unpublished_release,
    )


def section_texts(payload_dict: dict[str, Any]) -> list[str]:
    return [block["text"]["text"] for block in payload_dict["blocks"] if block["type"] == "section"]


def rich_text_block(payload_dict: dict[str, Any]) -> dict[str, Any]:
    return next(block for block in payload_dict["blocks"] if block["type"] == "rich_text")


def bullet(url: str, link_text: str, landed_text: str, author: str = "hellej") -> dict[str, Any]:
    return {
        "type": "rich_text_section",
        "elements": [
            {"type": "link", "url": url, "text": link_text, "style": {"bold": True}},
            {"type": "text", "text": f" {landed_text}", "style": {"italic": True}},
            {"type": "text", "text": " by "},
            {"type": "text", "text": author},
        ],
    }


class TimeAgoTest(unittest.TestCase):
    def test_rounds_down_to_one_whole_unit(self) -> None:
        cases = [
            (timedelta(seconds=59), "just now"),
            (timedelta(minutes=1, seconds=59), "1 minute ago"),
            (timedelta(minutes=59, seconds=59), "59 minutes ago"),
            (timedelta(hours=1), "1 hour ago"),
            (timedelta(hours=23, minutes=59), "23 hours ago"),
            (timedelta(days=1), "1 day ago"),
            (timedelta(days=6, hours=23), "6 days ago"),
            (timedelta(days=45), "45 days ago"),
            (timedelta(minutes=-5), "just now"),
        ]
        for age, expected in cases:
            with self.subTest(age=age):
                self.assertEqual(time_ago(NOW - age, NOW), expected)


class EscapeMrkdwnTest(unittest.TestCase):
    def test_escapes_the_three_control_characters(self) -> None:
        self.assertEqual(
            escape_mrkdwn("Fix <script> & <!channel> &amp;"),
            "Fix &lt;script&gt; &amp; &lt;!channel&gt; &amp;amp;",
        )


class CommitRowLeadTest(unittest.TestCase):
    def test_leads_a_squash_merged_pr_row_with_its_title_and_any_other_row_with_the_subject(self) -> None:
        commit_url = "https://github.com/owner/repo/commit/abc123"
        cases = [
            (
                "Bump the dev-tools group (#130)",
                CommitRowLead(
                    url="https://github.com/owner/repo/pull/130", title="Bump the dev-tools group", verb="merged"
                ),
            ),
            (
                "Port agent workflow improvements",
                CommitRowLead(url=commit_url, title="Port agent workflow improvements", verb="committed"),
            ),
            ("Revert (#12) partly", CommitRowLead(url=commit_url, title="Revert (#12) partly", verb="committed")),
            ("Fix #12", CommitRowLead(url=commit_url, title="Fix #12", verb="committed")),
        ]
        for subject, expected in cases:
            with self.subTest(subject=subject):
                self.assertEqual(commit_row_lead(commit(subject), REPO), expected)


class NewestReleaseAfterTest(unittest.TestCase):
    def test_picks_the_newest_release_tag_with_a_higher_version_than_the_base(self) -> None:
        base = Release(tag="v3.9.0", url="")
        tagged_releases = [
            Release(tag="v3.8.5", url="old"),
            Release(tag="v3.10.0", url="newest"),
            Release(tag="v3.9.1", url="newer"),
            Release(tag="v4", url="moving major tag"),
            Release(tag="v3.11.0-beta", url="not a release version"),
        ]
        self.assertEqual(newest_release_after(base, tagged_releases), Release(tag="v3.10.0", url="newest"))

    def test_finds_none_when_every_tag_is_older_or_equal(self) -> None:
        base = Release(tag="v3.9.0", url="")
        tagged_releases = [Release(tag="v3.9.0", url="same"), Release(tag="v2.20.0", url="older")]
        self.assertIsNone(newest_release_after(base, tagged_releases))

    def test_finds_none_when_the_base_tag_is_not_a_version(self) -> None:
        base = Release(tag="nightly", url="")
        self.assertIsNone(newest_release_after(base, [Release(tag="v3.10.0", url="newer")]))


class BuildPayloadTest(unittest.TestCase):
    def test_builds_no_payload_when_nothing_is_pending(self) -> None:
        self.assertIsNone(build_payload(changes([]), REPO, CHANNEL, NOW))

    def test_lists_each_commit_newest_first_with_its_link_and_age(self) -> None:
        unreleased = changes(
            [
                commit("Add the report-issue skill", landed_hours_ago=30, sha="aaa"),
                commit("Bump the dev-tools group (#130)", landed_hours_ago=3, sha="bbb", author="dependabot[bot]"),
            ]
        )

        payload = json.loads(payload_json(build_payload(unreleased, REPO, CHANNEL, NOW)))

        self.assertEqual(payload["channel"], CHANNEL)
        self.assertEqual(payload["text"], "2 unreleased commits on main since v3.14.0")
        self.assertEqual(
            section_texts(payload),
            [
                "*2 unreleased commits* on `main` since "
                "<https://github.com/owner/repo/releases/tag/v3.14.0|v3.14.0>: "
                "<https://github.com/owner/repo/compare/v3.14.0...main|compare>",
            ],
        )
        self.assertEqual(
            rich_text_block(payload),
            {
                "type": "rich_text",
                "elements": [
                    {
                        "type": "rich_text_list",
                        "style": "bullet",
                        "elements": [
                            bullet(
                                "https://github.com/owner/repo/pull/130",
                                "Bump the dev-tools group",
                                "merged 3 hours ago",
                                author="dependabot[bot]",
                            ),
                            bullet(
                                "https://github.com/owner/repo/commit/aaa",
                                "Add the report-issue skill",
                                "committed 1 day ago",
                            ),
                        ],
                    }
                ],
            },
        )

    def test_says_commit_in_the_singular_for_one(self) -> None:
        payload = json.loads(payload_json(build_payload(changes([commit("Fix")]), REPO, CHANNEL, NOW)))

        self.assertEqual(payload["text"], "1 unreleased commit on main since v3.14.0")

    def test_notes_a_draft_release_after_the_commit_list(self) -> None:
        draft = Release(tag="v3.15.0", url="https://github.com/owner/repo/releases")

        payload = json.loads(
            payload_json(build_payload(changes([commit("Fix")], unpublished_release=draft), REPO, CHANNEL, NOW))
        )

        self.assertEqual(
            section_texts(payload)[-1],
            ":package: Draft release <https://github.com/owner/repo/releases|v3.15.0> "
            "is waiting to be published.",
        )

    def test_posts_only_the_draft_note_when_no_commit_is_pending(self) -> None:
        draft = Release(tag="v3.15.0", url="https://github.com/owner/repo/releases")

        payload = json.loads(payload_json(build_payload(changes([], unpublished_release=draft), REPO, CHANNEL, NOW)))

        self.assertEqual(payload["text"], "Draft release v3.15.0 is waiting to be published")
        self.assertEqual(len(payload["blocks"]), 1)
        self.assertEqual(
            section_texts(payload),
            [
                ":package: Draft release <https://github.com/owner/repo/releases|v3.15.0> "
                "is waiting to be published."
            ],
        )

    def test_keeps_a_subject_as_plain_text_inside_the_json_string(self) -> None:
        subject = 'Fix <script>alert("x")</script> & "quotes" \\ back\nslash'

        payload = json.loads(payload_json(build_payload(changes([commit(subject)]), REPO, CHANNEL, NOW)))

        self.assertEqual(
            rich_text_block(payload)["elements"][0]["elements"],
            [bullet("https://github.com/owner/repo/commit/abc123", subject, "committed 1 hour ago")],
        )

    def test_counts_the_commits_the_compare_api_left_out_after_the_list(self) -> None:
        listed = [commit("Older", landed_hours_ago=2, sha="old"), commit("Newer", landed_hours_ago=1, sha="new")]

        payload = json.loads(payload_json(build_payload(changes(listed, commit_count=300), REPO, CHANNEL, NOW)))

        self.assertEqual(
            rich_text_block(payload)["elements"],
            [
                {
                    "type": "rich_text_list",
                    "style": "bullet",
                    "elements": [
                        bullet("https://github.com/owner/repo/commit/new", "Newer", "committed 1 hour ago"),
                        bullet("https://github.com/owner/repo/commit/old", "Older", "committed 2 hours ago"),
                    ],
                },
                {"type": "rich_text_section", "elements": [{"type": "text", "text": "…and 298 more"}]},
            ],
        )

    def test_escapes_tags_in_the_notification_text(self) -> None:
        odd_base = Release(tag="v1&<b>", url="")
        odd_draft = Release(tag="v2&<b>", url="")
        with_commit = UnreleasedChanges(
            base_release=odd_base, commit_count=1, commits=[commit("Fix")], compare_url="", unpublished_release=None
        )
        draft_only = UnreleasedChanges(
            base_release=odd_base, commit_count=0, commits=[], compare_url="", unpublished_release=odd_draft
        )

        self.assertEqual(
            build_payload(with_commit, REPO, CHANNEL, NOW).text,
            "1 unreleased commit on main since v1&amp;&lt;b&gt;",
        )
        self.assertEqual(
            build_payload(draft_only, REPO, CHANNEL, NOW).text,
            "Draft release v2&amp;&lt;b&gt; is waiting to be published",
        )


class GitHubAPIRequestTest(unittest.TestCase):
    def test_keeps_the_token_off_redirects(self) -> None:
        request = github_api_request("/repos/owner/repo/tags", "secret")

        self.assertEqual(request.full_url, "https://api.github.com/repos/owner/repo/tags")
        self.assertEqual(request.unredirected_hdrs, {"Authorization": "Bearer secret"})
        self.assertNotIn("Authorization", request.headers)


class FetchUnreleasedChangesTest(unittest.TestCase):
    def test_reads_the_base_release_newer_tags_and_commits_from_the_github_api(self) -> None:
        responses_by_path: dict[str, Any] = {
            "/repos/owner/repo/releases/latest": {
                "tag_name": "v3.14.0",
                "html_url": "https://github.com/owner/repo/releases/tag/v3.14.0",
            },
            "/repos/owner/repo/tags?per_page=100": [
                {"name": "v3.15.0"},
                {"name": "v3.14.0"},
                {"name": "v3"},
            ],
            "/repos/owner/repo/compare/v3.14.0...main": {
                "ahead_by": 300,
                "commits": [
                    {
                        "html_url": "https://github.com/owner/repo/commit/old",
                        "author": None,
                        "commit": {
                            "message": "Older commit\n\nBody",
                            "author": {"name": "Git Name Only"},
                            "committer": {"date": "2026-12-01T10:00:00Z"},
                        },
                    },
                    {
                        "html_url": "https://github.com/owner/repo/commit/new",
                        "author": {"login": "dependabot[bot]"},
                        "commit": {
                            "message": "Newer commit (#5)",
                            "author": {"name": "dependabot[bot] git name"},
                            "committer": {"date": "2026-12-05T10:00:00Z"},
                        },
                    },
                ],
            },
        }

        unreleased = fetch_unreleased_changes(responses_by_path.__getitem__, REPO)

        self.assertEqual(
            unreleased,
            UnreleasedChanges(
                base_release=BASE_RELEASE,
                commit_count=300,
                commits=[
                    Commit(
                        subject="Older commit",
                        commit_url="https://github.com/owner/repo/commit/old",
                        landed_at=datetime(2026, 12, 1, 10, 0, tzinfo=timezone.utc),
                        author="Git Name Only",
                    ),
                    Commit(
                        subject="Newer commit (#5)",
                        commit_url="https://github.com/owner/repo/commit/new",
                        landed_at=datetime(2026, 12, 5, 10, 0, tzinfo=timezone.utc),
                        author="dependabot[bot]",
                    ),
                ],
                compare_url="https://github.com/owner/repo/compare/v3.14.0...main",
                unpublished_release=Release(tag="v3.15.0", url="https://github.com/owner/repo/releases"),
            ),
        )


if __name__ == "__main__":
    unittest.main()
