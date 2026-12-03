---
name: implement
description: "Run an implementer and reviewer sub-agent loop over a whole plan, up to four rounds, until the reviewing agents return PASS. Use when: implementing a plan file or a task, or the user runs /implement."
argument-hint: "The plan file, e.g. .local/plans/001_GraphQL-migration.md, or a task with no plan"
---

# Implement and Review Loop

You orchestrate. You do not write the code or review it. Verifying is yours: the
acceptance criteria before you hand back, and any check an interrupted round left
unfinished. Verifying re-runs a check someone already specified. Reviewing forms new
findings.

## Scope

- Check what of the plan is already implemented, and continue from there
- One whole plan per run. Its steps are the suggested implementation order, not review gates
- Review mid-way only at a step the plan marks `(checkpoint)`. That review skips the whole-diff checks: dead code, the comment list, spec and plan consistency
- The final review covers the whole diff against the base branch, with every check
  - A follow-up run on a branch whose earlier commits were already reviewed too: the base is
    the branch's base, such as `main`, never `HEAD`. The new change can make earlier prose false
- Don't ask about the scope: the run covers the whole plan, unless the user names a narrower one
- Branch per [AGENTS.md § Git](../../../AGENTS.md#git), a mandatory read, unless the plan says otherwise. If it is silent and the user
  has not said:
  - Cloud session (`CLAUDE_CODE_REMOTE=true`): work on the session's branch, then commit, push and open a PR once the run passes. Don't ask
  - Otherwise ask, before round 1, never once the work is under way
- `git status` before round 1. Name any unrelated work to every agent as off-limits: do
  not stage it, revert it, or fold it into the change
- Fetch the base branch before round 1 and note how far behind the working branch is. If
  behind, bring the base in first, so the plan's claims and the review run against current code

## No Plan File

Write a requirements file. The rest of this skill reads it as the plan.

- Draft it to `.local/implement-<slug>.md`, already gitignored
- It says what must hold, never how to build it:
  - Motivation: what is the problem that needs solving
  - The acceptance criteria and rough test cases, as behaviours: "a merged PR leaves the open section on the next update run", not "add a test to `main_test.go`"
  - What it must not do
- Verify its claims against the tree before showing it, per [§ Acceptance Criteria](#acceptance-criteria), below
- Leave code and architecture design decisions out (unless discussed/specified with the user). The implementer makes them, and the reviewer reviews them against AGENTS.md and the specs
- Confirm it with the user before round 1
- Ask the user about each open requirement or edge case that drafting turns up

## Acceptance Criteria

Before round 1, read the plan and pull out what must hold when it is done. Pass it to
the implementer and the reviewer, and check it yourself before handing back.

A step often ends in an `Acceptance:` line, but steps state criteria in passing too, so read
the whole plan:

- A regression net the plan must leave untouched, snapshots and golden files above all
- Wording the plan says is preserved verbatim
- What the plan must **not** do: its non-goals
- Test cases the plan lists are a minimum. A guard they don't cover needs one too

The names, files and helpers the plan picks are suggestions, not criteria. [AGENTS.md § Code Style](../../../AGENTS.md#code-style)
outranks them, and the implementer may depart from them with a note in its report. Say so
to the implementer and the reviewer.

Name the trap alongside an "unchanged" criterion. An unchanged snapshot means diagnose
the diff, never re-record it.

Work out where the regression net is blind before round 1 and give it to the implementer and the reviewer:
the implementer tests those spots, the reviewer mutates them.

One criterion holds on every run, stated or not: prose describing behaviour the change
alters stays true, specs and AGENTS.md above all.

If the plan states no other criteria, say so and carry on. Do not invent them.

A criterion a checkpoint cannot satisfy on its own is a briefing bug, not a finding: a lint
target an uncalled function fails by construction. Check each is reachable before passing it on.

Check the plan's claims about the tree yourself: paths, call sites, what is already
landed, and whether wording the plan quotes verbatim still matches the tree. Tell the
implementer where the plan has gone stale.

## Rounds

1. Spawn the `implementer` agent. Brief it with:
   - The plan file path, the checkpoints, and the acceptance criteria
   - What is already landed, by file and symbol
   - Findings carried forward from a checkpoint review
2. At the final review only, and only when the diff adds or edits Markdown or `action.yml`:
   when the implementer reports, spawn `prose-clarity-checker` and give it the base. Send its medium findings to the implementer and wait for the fixes.
   Its nits wait for [§ Nits On a Pass](#nits-on-a-pass). This does not spend a round
3. Spawn the reviewing agents in parallel, in one message:
   - At a checkpoint, the `reviewer` only
   - At the final review, the `reviewer`, a new `prose-truth-checker`, and, when step 2
     spawned it, the `prose-clarity-checker`, continued with `SendMessage`. The truth checker
     always runs: a code-only change can still make prose stale
   - At the final review, also a new `security-checker`, unless [§ When the Security Checker Runs](#when-the-security-checker-runs)
     lets the diff skip it
   - Brief the `reviewer` with the plan, the implementer's report, the blind spots above,
     and whether this is a checkpoint or the final review. Its mutation cap depends on it,
     see the [reviewer agent § Verify, Don't Trust](../../agents/reviewer.md#verify-dont-trust).
     Tell it to check the report's claims against the tree. A mock renders
     whatever the code asks it for, so a wrong query shape or page size passes it
   - Brief `prose-truth-checker` with the base, the behaviours the change alters, and the
     plan file being implemented. Never name a plan with `status: done` in that brief: the plan
     records what it built, so a later change never makes it stale. Brief `prose-clarity-checker` with the
     base again
   - Brief `security-checker` with the base, the plan, and the [§ Security Checker Brief](#security-checker-brief)
     items the diff touches
4. Merge the reports into one verdict. It is `CHANGES NEEDED` when any report holds a high
   or medium Fix, or a Document finding, else `PASS`. Every report's nits go to
   [§ Nits On a Pass](#nits-on-a-pass). Each claim `prose-truth-checker` marks `unverifiable` goes to the hand-back
   - `PASS`: clear any open nits as below. Then set the plan file's `status:` line to `done`
     and bump its `date:`, in the same change as the code. A requirements file has neither
     line. Then stop
   - `CHANGES NEEDED`: send every high and medium Fix and Document finding to the
     implementer in one batch. Nits wait for [§ Nits On a Pass](#nits-on-a-pass). Then ask each agent of
     step 3 to re-review. The reviewer re-checks the fixes and re-runs only the mutants
     that survived. Give each agent the implementer's answers, including any finding
     the implementer rejected and why. Otherwise nothing surfaces a deadlock. That is one
     more round
5. Four rounds maximum. At the cap, hand back with the open findings named and the code
   as it stands

When the implementer reports a requirement or edge case question, put it to the user and
send the answer back. The question and the answer don't count as a round.

The prose agents are `prose-truth-checker` and `prose-clarity-checker`. Spawn every agent
with `run_in_background: false`.

### When the Security Checker Runs

The `security-checker` runs at every final review. Skip it only when every changed file is
one of these:

- Tests, snapshots, golden files and fixtures
- Docs, specs and plans, except a security rule in `.agents/`

A refactor still runs it: a refactor is where a guard quietly goes.

### Security Checker Brief

Name each of these the diff touches:

- A Slack call: post, update, delete, a canvas edit, or a new Slack scope
- PR content in the message, the canvas, an annotation or a log
- A token: reading, holding or sending one, or a new GitHub token permission
- The state artifact: what is saved, or what a loaded value decides
- A comment command, such as `/snooze`
- A retry, or a query whose cost grows with PR content
- A new or bumped dependency: Go module, GitHub Action
- A workflow, `action.yml`, `invoke-binary.js`, a hook, `check-style`, or a security rule in `.agents/`

### An Agent Not Registered Yet

Agent definitions load at session start. If an agent this skill names is not registered
yet, spawn `general-purpose`, paste the agent file's body into the prompt, and tell it to
invoke each skill its `skills:` line lists first. `general-purpose` gets neither the body
nor the `skills:` preload, so the TDD, spec-sync, mutation and writing rules arrive no other
way.

### Nits On a Pass

Send the nits to the implementer in one batch. `nit` is a severity, not a size: a rename
worth doing can touch many files.

On a wording nit, name what is wrong and add no wording of your own. Replacement phrasing
you write outranks the style rules the implementer already carries, so a nit answered
literally can breach them. A prose agent's sketches are the exception: forward every one
unchanged, with its label. The implementer chooses among them, and applies
[AGENTS.md § Output Style](../../../AGENTS.md#output-style) to the sentence it writes.

The size of the fix decides what follows, not whether to make it.

- A line or two: stop when the implementer reports, with no re-review. Check `make test`
  and the acceptance criteria yourself, since a nit fix still edits the code
- Larger: the reviewer reviews the fix, and so do the prose agents when the fix changes
  prose. That does not spend a round, since the verdict was
  already `PASS`. Never land a real change that no reviewer sees. If that review returns
  `CHANGES NEEDED`, hand back instead of starting another cycle

## Continue Agents, Never Respawn

- After round 1, always continue the existing `implementer`, `reviewer`, prose agents and
  `security-checker` with `SendMessage`
- A fresh spawn starts cold. The implementer re-derives the plan and often redoes work.
  The reviewer re-raises findings it already got fixed
- One exception, an agent that cannot resume at all. See [§ Interruptions](#interruptions)

## Interruptions

An agent can stop early on a session limit or an API error, leaving its round unfinished
and its last report stale.

Continue it with `SendMessage`, per above. First read the state off the tree rather than
off the report:

- `git status` and `git diff`, for what landed
- `make test`, and the acceptance criteria

A half-done change often compiles and passes, so a green suite is one input, not the
round's verdict.

Then tell the agent where the round stopped: what it had already fixed, and what was left
unverified.

An implementer that cannot resume is replaced. Spawn a fresh one over the same diff,
telling it which findings landed and which are left. Writing the code is not yours to take
over, not even for a nit.

Finishing its verification is yours. Re-run it and say so in the hand-back. Never report
`PASS` on a verification nobody finished.

A reviewer that cannot resume is replaced the same way, handing the fresh one any earlier
findings and the implementer's answers to them.

Check the tree before you do. A reviewer that stopped mid-mutation never reached the
restore step, so a file it mutated in place is still mutated.

An interruption never spends a round.

Before ending a turn with an agent still running, schedule a check-in about an hour out with
`send_later`, where available. A session limit otherwise stalls the run until the user writes.
Cancel it once the run is done.

## Stop Early

Stop and hand back to the user when:

- The implementer rejects a finding and the agent that raised it repeats it. That is a deadlock, and
  a further round will not break it
- The plan turns out to be wrong or blocked
- Tests fail for a reason outside the plan

These are about the work being wrong or blocked. An agent that stops while the work is
still sound is an interruption, above.

## Hand Back

Report to the user:

- The verdict and how many rounds it took
- Each acceptance criterion, and whether it holds. Check them yourself, do not relay
  any agent's word for it
- What changed, by file
- Each deviation from the plan, and how the plan now reads
- Nits, cleared or left, and why any was left
- Any finding the implementer rejected, any the reviewer labelled `unverified`, and any claim `prose-truth-checker` marked
  `unverifiable`
- The Outside this change items of the reviewer and the `security-checker`, for the user to
  fold into this change or queue as a separate task

Leave the changes uncommitted, unless the user asked for commits or [§ Scope](#scope) makes them the default. Once the changes are pushed
to a branch with an open PR, update the PR description with the [pr skill](../pr/SKILL.md), if
the change affects it.

## What the Run Taught

Last, two lists. Evidence from this run only.

- Both lists empty is the normal outcome. Most agent slop has no fix
- Report a lesson only if it cost this run something, or you have seen it more than
  once

**Lessons.** What this run showed about the loop. One line each, three at most. Examples:

- A round spent on something the brief could have prevented
- A finding a reviewing agent has raised more than once
- An agent asking you for context it should have been briefed with
- Work an agent redid after a handover
- A rule any agent ignored, or that made the work worse

**Proposed changes.** Only where a file edit would have prevented a lesson above.

- Read the file first. These rules are mostly already written, and a duplicate proposal
  is worse than none
- Name the file: this skill, or the definition of an agent this run spawned. The
  Gaps items in the `security-checker`'s report are input to this list
- Say what to add, cut or reword. A cut counts as much as an addition
- Small is fine: one sentence made explicit or less confusing is a real fix
- A lesson with no proposed change is a complete entry
- Never edit this skill or an agent definition mid-loop
