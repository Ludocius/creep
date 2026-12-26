# ADR 0041: Versioned agent definitions and one review template

- **Status:** Accepted (maintainer, 2026-12-04)
- **Date:** 2026-12-04
- **Deciders:** @Ludocius
- **Amended by:** [ADR 0045](0045-release-prep-docs.md) (Accepted): the developer updates `website/docs` when a change affects it, and the auditor checks it; [ADR 0046](0046-severity-rubric.md) (Accepted): the tester and auditor rate by the template's severity rubric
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

## Amendment: the tester's container follows the go.mod toolchain (#471)

The tester's no-network container for external pull requests is `golang:<version>@sha256:<index digest>`, where `<version>` is go.mod's `toolchain` without the `go` prefix: a stale tag tested external code with another Go than CI. The budget package tests fail when a container image in `tester.md` is not that exact shape (wrong version, missing or malformed digest, another image), and when a `golang:` tag in `tester.md` or AGENTS.md drifts from the toolchain. They read a `docker` or `podman` run in either command form and a command split with `\` as a whole. A toolchain bump therefore moves the tag and the multi-arch index digest in the same pull request. Get the new digest with `docker buildx imagetools inspect golang:<version>` and use the index digest it prints, not a platform manifest.

## Amendment: the registry confirms the tester's digest (#582)

The offline check above cannot tell whether the digest belongs to the tag: a toolchain bump that moves the tag and keeps the old digest passes, and Docker runs the old Go. `weekly.yml` job `tester-digest` runs `.github/scripts/tester-digest.sh`, which resolves `golang:<go.mod toolchain>` with `docker buildx imagetools inspect` (preinstalled on the runner, no new dependency) and fails unless the answer is a multi-arch index whose digest is the one `tester.md` pins. It fails closed: an unreachable registry, an empty or malformed answer, a platform manifest, or a missing, duplicated or malformed pin fails the job, and a scheduled failure opens the weekly tracking issue. The registry read lives in CI, not in `make check`, because only `internal/gateway` may reach the network (invariant 1); the job holds only `contents: read` and uses no action but checkout. A tag Docker republishes for a base-image refresh also failed it; the #598 amendment below makes that, and a registry that keeps failing, a note instead.

## Amendment: only a Go version mismatch fails the registry check (#598)

- **Status:** Accepted (maintainer decision on [#598](https://github.com/Ludocius/creep/issues/598#issuecomment-7687644235), 2026-12-14)

The #582 job failed on every moved tag and on every registry error, so a routine base-image refresh of the same Go, or one Docker Hub rate limit (HTTP 429 on the anonymous lookup), opened the weekly tracking issue as a failure although nothing had drifted. The drift this check exists for is a different Go: a pin left at the old version after a toolchain bump. So `tester-digest.sh` fails only on a Go version mismatch or an answer it cannot trust, and notes the rest:

- **Fails (exit 1):** a missing, duplicated or malformed pin (the strict format check is unchanged); a pin naming another `golang:<v>` than go.mod's toolchain; when the tag moved, a pinned digest that is not a `golang:<v>` multi-arch index in `library/golang` (looked up by digest: every Linux image's `org.opencontainers.image.version` annotation must be `<v>` or `<v>-<variant>`, and at least one must carry it), or that lookup failing on every retry, so the pin cannot be verified; not found, unauthorized, an unknown host (no such host) or no docker; an empty, multi-line or malformed answer.
- **Notes (exit 0, a run warning and the job's `status` output):** `republished`, the tag moved to a new index digest and the pin is still an image of the same Go; `unavailable`, Docker Hub kept answering 429 or 5xx, reset the connection, or hit a DNS or connect timeout or the 30 s per-call timeout through three attempts 15 s and 45 s apart on the tag lookup, before anything is known. A moved tag never becomes a note unless the pinned digest is verified as the same Go (`republished`): a moved tag whose pin cannot be verified fails (tester T1 on #617). The `report` job also runs on a scheduled run with either status and adds one fixed sentence per word to the tracking issue; any other value adds nothing. The pin is then updated in a normal pull request.

No authenticated read: it would need a Docker Hub secret in a job that holds none today, for one lookup a week; the bounded retries and the `unavailable` note cover the rate limit. The job keeps `contents: read`, no action but checkout and no new network destination (the lookup by digest goes to the same Docker Hub); its timeout rises from 5 to 10 minutes to fit two retried lookups.

## Amendment: the auditor's ADR rule follows CONTRIBUTING.md item 2 (#650)

- **Status:** Accepted (maintainer, under the user's standing approval, 2026-12-14; recorded by Claude Code in [#650](https://github.com/Ludocius/creep/issues/650#issuecomment-7711242948))

#628 widened when an ADR is needed (CONTRIBUTING.md item 2, AGENTS.md Workflow), but `auditor.md` step 3 still named only a new dependency or a public contract change, so the auditor would not ask for an ADR on a layer, contract or invariant change, or on a change to a policy file, the policy guard or `.claude/`. Step 3 now names all four cases and points to CONTRIBUTING.md item 2. No other agent definition states the rule. The same wording now also holds in AGENTS.md Workflow, the pull request template and the feature-request issue template, which named fewer cases.

## Record: tester pin refreshes

A `republished` note (#598 amendment) is settled by moving the `tester.md` pin to the tag's current index digest, same Go; each refresh is listed here. The entry is the record the ADR rule asks for; the policy guard checks only that some ADR was added or modified, so review checks the entry's content.

- 2026-12-26, [#770](https://github.com/Ludocius/creep/issues/770): `golang:1.27.5` index digest `sha256:69a66737…` → `sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a` (`docker buildx imagetools inspect golang:1.27.5`).
