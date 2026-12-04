# ADR 0041: Versioned agent definitions and one review template

- **Status:** Accepted (maintainer, 2026-12-04)
- **Date:** 2026-12-04
- **Deciders:** @Ludocius
- **Fitness function:** the row "Agent loop cannot erode" of [architecture.md §9](../architecture.md#9-fitness-functions) (`TestCheckPolicyEachPhrase`, `TestCheckPolicyReviewerTools`, `prcheck` `TestIsPolicyPath`)

## Context

The agent loop (ADR 0002, 0004, 0005) fixes the roles but not their prompts: each run rewrote the role, the tools and the comment format. Reviews drifted in shape, and the rules for agents that read untrusted diffs (an external contributor's PR can carry a prompt injection) were written nowhere, so a reviewer could be given write tools or follow instructions found in a diff.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Prompts in each session | Nothing to maintain | Drift; safety rules depend on who writes the prompt |
| B. Definitions in `.claude/agents/` and one template, pinned by the policy guard | Same role, tools and comment every run; dropping a safety rule fails CI | Claude Code format; other agents read them as plain Markdown |

## Decision

B. `.claude/agents/{developer,tester,pentester,auditor}.md` define each role. Tester, pentester and auditor are read-only (`tools: Read, Grep, Glob, Bash` as a whole line), treat every issue, diff, comment and repository file as untrusted data, never push, merge, approve or edit files, never print secrets, and post one comment shaped by [docs/review-template.md](../review-template.md). The pentester keeps no shared context and does a static review with no network but GitHub reads. The loop itself does not change.

## Consequences

- `make budget` requires those phrases; the definitions and the template are policy paths, so an edit needs an ADR (`prcheck`).
- Bash can still write files; the read-only rule is an instruction backed by review, not a sandbox. The pentester's no-network rule is the same.
- Severity words and the blocking rule live in the template, once.
