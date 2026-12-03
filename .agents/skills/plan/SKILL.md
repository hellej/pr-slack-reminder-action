---
name: plan
description: "Force the mandatory pre-plan read sequence and the required plan structure (requirements, target shape, breaking-change call, ordered steps) before drafting or finalizing an implementation plan. Use when: entering plan mode, designing an implementation approach, or the user runs /plan."
argument-hint: "Optional: what you're about to plan"
---

# Mandatory Pre-Plan Read Sequence

Before drafting an implementation plan, bring the branch up to date with `origin/main`, per [AGENTS.md § Git](../../../AGENTS.md#git). Then read the following. Each read is mandatory:

- **[AGENTS.md § Package Specs](../../../AGENTS.md#package-specs)**, then every touched package's `<package>.spec.md` in full
- **[AGENTS.md § Purpose](../../../AGENTS.md#purpose), [AGENTS.md § Reference Deployment](../../../AGENTS.md#reference-deployment), [AGENTS.md § Testing](../../../AGENTS.md#testing) and [AGENTS.md § Third-party Facts](../../../AGENTS.md#third-party-facts)**
- **[AGENTS.md § Code Style](../../../AGENTS.md#code-style)**, in full: the names a plan gives new types, fields and funcs follow its naming rules
- **Code**: only the parts still unclear after reading the specs
- **Third-party APIs and libraries**: verify any method, capability, documented behavior, or required permission/scope the plan relies on (`github.com/google/go-github`, `github.com/slack-go/slack`, GitHub token permissions, Slack OAuth scopes, etc.) against the library's source or the provider's official docs. Check the local module cache, a vendor dir, or a local checkout (ask the user for its path, or search near the repo). Link the confirming doc page, or cite the facts entry or its source, at the point in the plan that depends on it. Never assume or guess
- **Other runs of the action**: when a change makes a run mode read or write something new (state, artifacts, messages), list every workflow and composite action that runs it (`.github/workflows/`, `.github/actions/`) and what each reads and writes
- **What starts a run**: when a change makes a run's output depend on time or on earlier runs, list the events that start a run (the README's trigger examples, `.github/workflows/`) and what the message and canvas show between two consecutive runs. Adding or widening a trigger is a question for the user ([AGENTS.md § GitHub API Budget](../../../AGENTS.md#github-api-budget))
- **Unverified third-party claims**: a claim research came back marked unverified cannot carry a step. Verify it, or design so nothing depends on it, before drafting
  - Unless the PR's Build E2E checks it, such as a new GitHub field read on the private test repositories. Then make the step that relies on it a checkpoint, done when the E2E log shows the claim holds. The implementation stops if it doesn't

## Past Plans Are Not Examples

- Never read a past plan in `docs/plans/` or `.local/plans/` for its format, structure, level of detail or wording. Past plans follow older, weaker rules. For how a plan looks, use only this skill and [AGENTS.md § Output Style](../../../AGENTS.md#output-style)
- Read a past plan only for its content: when the new plan builds on it, depends on it, or the user points to it. Even then, copy nothing of its shape
- Listing a plans directory for the next sequence number is fine

## Mandatory Plan Steps

1. Create the plan file in `.local/plans/` (gitignored), unless the user gives another path, e.g. `docs/plans/` (committed)
   - Name: `NNN_title-with-hyphens.md`, made of a 3-digit sequence number, an underscore, and the H1 title lowercased with hyphens for spaces (acronyms like `PR` stay uppercase), e.g. `001_PR-tracker-canvas.md`
   - Right after the H1, add: `date: YYYY-MM-DD` then `status: draft` (or `ready`); bump `date` on substantial revisions or status changes
   - A third status, `done`, means the plan is built. The implement skill sets it on a `PASS`, in the same change as the code
2. Consider a pre-refactor step: for bigger features, restructuring existing code first can make the real change smaller, safer, and more explicit. This often means renaming things so the new feature/concept lands as an explicit, self-evident diff. Propose it as a separate step before the main implementation when it earns its keep. Optional; skip for small changes. Assess test coverage of the touched code and close any gap found: the regression net for both the refactor and the feature work built on top of it
3. Draft the plan, following [§ Structure](#structure) and [§ Style](#style)
4. Iterate with the user: surface every open decision and ask instead of guessing, revise, repeat until nothing ambiguous or optional is left. Planning isn't done after one pass. Treat each round of feedback as new input, not a rubber stamp

## Style

- Apply [AGENTS.md § Output Style](../../../AGENTS.md#output-style). Reading it in full is mandatory
- A plan instructs, it doesn't argue for itself
- Justify a choice in one sentence, only where the other choice is reasonable. If it needs more,
  it goes in Justification and the step links to it
- Cite by symbol, not line: `isActiveEnoughForCanvas`, not `canvascontent.go:92-98`. Lines drift
- Steps are bullets, one claim each, sub-bullets for the detail under it. State a constraint once
- Fixing a claim doesn't earn a paragraph about the fix

## How Detailed a Plan Has To Be

A plan is not a diff. It fixes outcomes and what is costly to undo. What a review can cheaply change is the implementer's call.

- The plan fixes:
  - Behaviour the user sees in Slack, on the canvas or in the run's annotations
  - Which package owns the logic (roughly)
  - Data shapes that cross a package or are saved in state
  - Action inputs, GitHub API cost, token permissions and Slack scopes
  - Breaking changes and non-goals
- The implementer picks funcs, files and helpers, and any refactor near the change
- State what each step touches, how big it is, and what it risks
- Name the packages a step touches and what each must do. Name a symbol only when it exists already or crosses a package boundary
- Don't freeze internals. Instead of "`X` stays unchanged", state what behaviour stays unchanged, e.g. "only `post` marks the previous message stale"
- Don't enumerate call sites, test cases, or the edits inside a function. A step names the behaviours its tests pin, not the tests
- State the size instead: "rename across ~8 call sites", "new field, no behaviour change"
- Counts convey size, so keep them approximate (use "~N" format). An exact one invites a correction round

## Structure

1. Requirements/goals/non-goals: a short bullet list, or a reference to another document that already states them, incl. motivation for the change (what problem this solves and for whom), if not obvious from the requirements
   - Say in one line how the change serves [AGENTS.md § Purpose](../../../AGENTS.md#purpose), sized against [AGENTS.md § Reference Deployment](../../../AGENTS.md#reference-deployment).
2. The target shape: the resulting architecture/feature, if not already fully covered by the requirements. Always call out changes to action inputs (`action.yml`) here, and any new/changed required permissions (GitHub token permissions, third-party OAuth scopes) here too
   - Name each new concept once, here. Code, JSON keys and docs use exactly these names
   - For a change users see in Slack, sketch each affected message state as rendered text: posted, edited by `update`, marked stale. The user confirms the sketches. Offer the [slack-message-probe skill](../slack-message-probe/SKILL.md) for anything uncertain
3. Whether the change is breaking or non-breaking, per the [release skill § 1. Determine Semver Bump](../release/SKILL.md#1-determine-semver-bump) (patch/minor/major)
   - For persisted state or artifacts, say what the first run after upgrading does with what the previous version wrote. Mention a downgrade only if it breaks
4. A short summary listing the steps
5. The full steps, each naming the packages it touches, in that same order: the order they're written is the suggested implementation order, never a separate order/sequence table. The [implement skill](../implement/SKILL.md) runs all steps in one go and reviews the whole diff. Refactor steps (if any) are numbered `R1`, `R2`, ...; real implementation steps restart at `1`
   - Order by dependency. A step calling an external API the repo hasn't used goes early, before the code built on it
   - Mark a step `(checkpoint)` only when the rest builds on it and it earns its own review, such as that external API step
   - Reordering steps means renumbering the headings and remapping every `Step N` reference. References to another plan's steps stay as they are
   - Don't plan tests as their own step, unless the feature is complex enough to need its own test-suite shape/refactor planned up front. Writing tests is a natural, inherent part of implementing each step (see [AGENTS.md § Testing](../../../AGENTS.md#testing))
   - If a step isn't verified by tests (tooling, CI config, docs, live-API checks), state inline what verifying it done means
   - A live check names the exact dispatch or edit that sets it up. Check the workflow can actually take it
   - Before planning a live check, see whether the Build workflow's E2E runs already cover it ([AGENTS.md § Development Commands](../../../AGENTS.md#development-commands)). Plan one only for what they miss, such as `GITHUB_TOKEN`
     - A new GitHub or Slack API path gets an E2E scenario that executes it. When it runs only on a condition CI won't meet, such as a weekday, plan the input an E2E scenario sets to reach it
     - When a check needs a situation the E2E setup lacks, such as a PR in a given review state, ask the user whether they can add it to the test repositories or the E2E inputs. The E2E runs then cover it on every PR
6. Consequences, after the steps: subsections **Positive**, **Negative**, **Caveats**, **Neutral**, in that order, each a short bullet list. Always include all four, writing `None` under one that has nothing
   - **Negative** is for effects that leave the repo worse off than not implementing the plan at all
   - **Caveats** is for the costs of a change that is still worth making: a limit it doesn't lift, a rough edge it leaves, a thing it makes harder. Don't put these under **Negative**
     - Also a problem that existed before the change, which the change meant to fix but couldn't, or put off. Label it as existing
7. Justification, last, only for a choice whose reasoning needs more than one sentence. One `###` per choice; the step links to that heading and states the decision in one line
   - It exists so a settled choice survives review rounds without re-litigation, and so steps stay instructions. A reviewer treats a linked heading as settled unless the reasoning itself is wrong
   - Not a decision log, and not a home for reasoning nobody questioned. A choice nobody would make differently needs no entry
8. No other top-level sections: fold anything else into whichever of 1-7 it belongs to, stated as a plain fact, not narrated as a decision

## Definition of Done

- No open questions, "do this or that" branches, or unresolved alternatives remain
- Discarded options are omitted or mentioned in one line at most, never elaborated on
- Only set `status: ready` when the user explicitly says so; leave `status: draft` otherwise, even once the above two hold

If a task was given as an argument to this skill, work through the read sequence then draft the plan for it now.
