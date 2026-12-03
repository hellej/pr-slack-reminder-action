---
name: coding
description: "Force the mandatory AGENTS.md rules (TDD, git, spec sync, code style) into context before starting a code change (implementation). Use when: about to add, change or fix code in this repo, or the user runs /coding."
argument-hint: "Optional: what you're about to implement, change or fix"
---

# Mandatory Pre-Coding Read Sequence

Before writing or editing any `.go` file, re-read these sections in full. Each read is mandatory, and their rules are too:

- [AGENTS.md § Package Specs](../../../AGENTS.md#package-specs), then the touched package's `<package>.spec.md`
- [AGENTS.md § Git](../../../AGENTS.md#git)
- [AGENTS.md § Code Style](../../../AGENTS.md#code-style)
- [AGENTS.md § Testing](../../../AGENTS.md#testing)
- When the change touches a GitHub query, a retry or a workflow trigger: [AGENTS.md § GitHub API Budget](../../../AGENTS.md#github-api-budget)

## Mandatory Implementation Steps

Implement only what was asked, plus the small refactors in scope under [AGENTS.md § Code Style](../../../AGENTS.md#code-style).

1. Bring the branch up to date with `origin/main`, per [AGENTS.md § Git](../../../AGENTS.md#git)
2. Write a failing test for the change, per [AGENTS.md § Testing](../../../AGENTS.md#testing) (TDD, and the snapshot exception)
3. Implement the minimal code to make it pass
4. Run `make test`, then refactor: re-read each function you added or grew against [AGENTS.md § Code Style](../../../AGENTS.md#code-style), refactor any that takes decoding to follow, and run `make test` again
5. Update the package's `.spec.md` in the same change if behaviour changed, Oddities included, per [AGENTS.md § Package Specs](../../../AGENTS.md#package-specs) (use [spec-writer skill](../spec-writer/SKILL.md))
6. For each comment you added, name the fact it states, per the comment rule in [AGENTS.md § Code Style](../../../AGENTS.md#code-style). If there is none, rename or refactor the code and delete the comment
7. Last, re-read the prose you wrote: `git diff -- '*.md'` and the remaining comments. Apply [AGENTS.md § Output Style](../../../AGENTS.md#output-style), then see if anything can be clearer or cut

## Implementing a Plan

- Small adjustments to the plan are fine if you find a better way, but do not change its intent or scope without explicit approval
- When the code deviates from a plan step, update that step's own text in the plan file, not only your report. A stale file list, call-site count or line number counts
  - Rewrite the step to describe what you built, keeping the reasoning: a plan reads as one piece written at once, never as text plus a note contradicting it
  - Keep each edit inside the step it describes
