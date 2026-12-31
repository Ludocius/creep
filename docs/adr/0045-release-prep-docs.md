# ADR 0045: Release docs updated before the final tag, checked by the release run

- **Status:** Accepted (maintainer, 2026-12-15)
- **Date:** 2026-12-15
- **Deciders:** @Ludocius
- **Amends:** [ADR 0041](0041-agent-definitions.md) (the developer and auditor definitions name the docs site)
- **Amended by:** the [ADR 0048 #795 amendment](0048-release-train.md#amendment-the-two-checks-are-built-795) (Accepted): a GIF is re-recorded before the release reviews record their commit, not in the release-prep pull request
- **Amended by:** the [#808 amendment](#amendment-the-wikis-facts-are-checked-from-a-local-clone-808-2026-12-31) (Accepted): the wiki's facts are checked from a local clone
- **Fitness function:** the row "A final tag's README announces it" of [architecture.md §9](../architecture.md#9-fitness-functions) (`tools/releasescripts:TestReadmeReleaseNote`, `TestCommittedReadmeAnnouncesItsVersion`, `TestReleaseRunsReadmeGuard`)

## Context

After `v0.10.0-rc.1` published, the README still announced `v0.9.0` (#686): the README, AGENTS.md Current state, the wiki (Roadmap row, `vX.Y-Progress` page) and the project's claude.ai artifact were updated by hand after the release, so they lagged behind it. The docs site (`website/docs`, ADR 0042) drifts the same way when a change does not touch it. The maintainer asked, on 2026-12-15, for these to be updated before a release is launched. The README release badge is a dynamic shields `github/v/release` badge and needs no update; the release note under it does. The wiki is not writable with the release App's token and the artifact has no CI API, so neither can be written or checked from Actions.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. A release-prep pull request before the final tag, and a release-run guard on the README note | Fails the run before any approval, from the tagged commit alone; no token, no network; the text stays human-written | Checks only the README; the wiki and artifact rely on the documented step |
| B. Generate the README note in the release workflow and push it | No hand step | Needs a write token outside the release environment or a second approval (ADR 0044); writes to `main` from a tag run; the text loses the highlights |
| C. Documented step only | Nothing to maintain | The v0.10 lag shows a step alone is skipped |

## Decision

A. A final tag (no `-`) fails the release run unless its commit's README has a line starting with `` > **[`vX.Y.Z`](https://github.com/Ludocius/creep/releases/tag/vX.Y.Z) is released** `` for that tag. `.github/scripts/readme-release.sh` checks it in the `ancestry` job, which every `release` environment job needs, so it fails before the approval; an rc tag is not checked; a tag that is not a version fails without being printed. The job keeps no secret, variable or write permission (ADR 0044).

CONTRIBUTING.md's Releasing steps add the release-prep pull request (README release note, milestone badge and roadmap link to the next milestone, AGENTS.md Current state) and, in the same step, the wiki and artifact updates by the maintainer or agent. Every issue pull request updates `website/docs` when the change affects what it documents; the developer definition says so and the auditor checks it.

## Consequences

- A final tag on a commit without the release-prep pull request fails in `ancestry` with the line to write; the fix is that pull request and a tag on its merge commit (tags are immutable, so a new version only if the failed tag was pushed).
- The release-prep pull request merges before the release candidate is tagged, so the rc and the final tag keep sharing one commit (CONTRIBUTING.md Releasing step 5, #688); the rc skips the check, so the README briefly announces a version whose final tag is not pushed yet. If the rc needs a fix, the next rc's commit already carries the note, or a new release-prep pull request updates it.
- Changing the README note's shape means changing the script and its tests in the same pull request; `TestCommittedReadmeAnnouncesItsVersion` fails otherwise.
- The wiki and the artifact stay unchecked: the guard cannot reach them.

## Amendment (#736, 2026-12-17)

- **Status:** Accepted (maintainer, 2026-12-18)

Since #730 a build past a tag prints a staleness notice, so a GIF re-recorded in the release-prep pull request (a commit past the last tag) would show "creep v0.11.0-N-g<sha> is not a tagged release". The release-prep pull request re-records a GIF with `make gifs RELEASE_VERSION=vX.Y.Z`, the version being released: the build is stamped with that version and the commit's time, as the release build will be. Before any tape, `website/tapes/notice-check.sh` runs that build's `creep version` in the pinned VHS image, with the clock the tapes use, and `make gifs` stops if it prints the notice (an untagged version, no build date, or a commit over 60 days old), so no committed GIF shows it. Hiding the notice with `--log-level warn` in the tapes was rejected: it would record a flag a user does not type. Tested by `tools/releasescripts:TestGifNoticeCheck`, `TestGifNoticeCheckRealBuild` and `TestGifsRunNoticeCheck`.

## Amendment: the wiki's facts are checked from a local clone (#808, 2026-12-31)

- **Status:** Accepted (2026-12-31, maintainer: "Aceptar y mezclar", to Claude Code, after reading a summary of it)

The maintainer asked, on 2026-12-31, for evaluations of the README, the wiki and the artifact that validate their coherence, without paying for a model in this project's own pipeline. So the last consequence above no longer holds for the wiki. A first evaluation on 2026-12-31 found the README, the wiki and the artifact contradicting the code on presets, classes and the bench baseline.

| Option | Pros | Cons |
|---|---|---|
| **A. `tools/doclint` checks the README in `make budget`, and a wiki clone by path at release prep (chosen)** | No model, network or token; the facts come from the code, the preset YAML and `testdata/apps` | Reads only known sentence and table forms; the wiki run is a step by hand |
| B. A CI job clones the wiki | Runs by itself | A wiki edit would turn unrelated pull requests red; network in a required check |
| C. A model judges the prose | Reads any wording | Costs money on every run (#806) and can be wrong |

CONTRIBUTING.md's release-prep step and the train's printed checklist run `go run ./internal/tools/doclint -wiki <clone>` before the wiki is pushed. A fact, or a preset's state, that no page gives in a form the check reads is a problem; a reworded copy is not noticed while another remains. The bench baseline is not checked. Pages that record past versions, and Architecture, which the architecture review updates (ADR 0005), are skipped. The artifact stays unchecked. Tested by `tools/doclint:TestFactClaims`, `TestClaimExamples`, `TestRepoFactsDrift` and `TestCollectWiki`.
