# ADR 0048: One dispatched workflow prepares, tags and verifies a release

- **Status:** Accepted (2026-12-28, maintainer: "Aceptar y mergear" for ADR 0048 with its residual risks, answered to Claude Code; recorded after #790 merged). Amended on 2026-12-28 ([below](#amendment-the-app-joins-the-ruleset-last-792-793)): the App is not in `release-tag-creation` yet. The [#795 amendment](#amendment-the-two-checks-are-built-795) is Accepted. The [keyless amendment](#amendment-the-train-holds-no-key-795) is Accepted and replaces Decision 2 to 5 and 7 and the four conditions
- **Date:** 2026-12-27
- **Deciders:** @Ludocius
- **Amends:** [ADR 0040](0040-personal-project-move.md) (the release App was to create `v*` tags) and [ADR 0044](0044-one-release-approval.md) (a second environment, `release-tag`, was to hold a key of that App); the keyless amendment drops both
- **Fitness function:** the row "Only checked commits get a release tag" of [architecture.md §9](../architecture.md#9-fitness-functions) (`tools/budget:TestReleaseTrainWorkflow`, `TestReleaseTagCreators`; `tools/releasetrain:TestTrainRefuses`; `tools/releasescripts:TestReleaseNextScript`)
- **Threat model:** A9, S7, S15 and P2 ([threat-model.md](../threat-model.md))

## Context

A release was a list of steps by hand (CONTRIBUTING.md, Releasing): a release-prep pull request, a look at the `ci.yml` push run, a signed tag for the candidate, an approval, the verification commands on the candidate, a second tag, a second approval, the packages pull request. Each is easy to forget or to do out of order (#775). Only admins could create `v*` tags (ruleset `release-tag-creation`).

The maintainer decided in [#775](https://github.com/Ludocius/creep/issues/775) (comment of 2026-12-27): the release App may create the `v*` tags, from a workflow that a maintainer dispatches with the version, and the `release` environment approval before publishing stays.

Facts about GitHub that shape it: a tag pushed with `GITHUB_TOKEN` starts no workflow, a tag created with an App's token does; an environment lets in only the refs its policy names, and `release` names only `v*` tags; a run with a job that waits for an approval is not finished until someone reviews it; a ruleset's bypass list names an App, not one of its keys or tokens.

## Options

Where the key that creates tags lives:

| Option | Pros | Cons |
|---|---|---|
| A. The `release` environment also deploys `main` | One key | Code on `main` could then reach the signing identity's environment; one more approval for the pull request and for each tag (five a release) |
| B. A new environment for `main` only, with the maintainer as reviewer | A person sees each use of the key | The same five approvals, three of them for steps the maintainer already decided (the dispatch, the merge) |
| C. A new environment for `main` only, without a reviewer | Two approvals a release, the two that publish | Any workflow merged to `main` can reach the key without an approval |
| D. C, with a second App that has Contents only | A leaked tag key opens no pull request | One more App to install, rotate and watch; Contents write already lets it push branches and merge green pull requests; the maintainer named the release App |

How the release goes on after a person acts:

| Option | Pros | Cons |
|---|---|---|
| E. One run that waits | One place to look | A runner held for hours; a job ends after six |
| F. A second and a third dispatch | No trigger to reason about | The maintainer runs three workflows, not one |
| G. `workflow_run` on CI and Release, and any dispatch resumes | One dispatch; the event also proves that the CI or Release run ended; a lost event costs one more dispatch | Every CI run on GitHub starts a run of the train, nearly always skipped; `workflow_run` runs with access to secrets, so its input must be one commit ID |

## Decision

C and G: `.github/workflows/release-train.yml`. The comment on #775 decides who creates the tags, not whether `release-tag` has a reviewer: C over B, and the residuals below, were accepted with this ADR.

1. **State.** The train stores none. `internal/tools/releasetrain`, in the `plan` job with read permissions only, works the next step out from GitHub on every run: `prep`, `rc`, `final`, `wait` or `none`. It refuses, before any job with the key starts, unless the version is a final tag of the shared grammar (#749), an admin dispatched it from `main`, the milestone `vX.Y` is closed with nothing open, every maintainer-opened issue in it titled exactly `<version> release pentest` or `<version> architecture review`, after at most a `type(scope): ` prefix, is closed as completed and there is at least one of each, the newest `ci.yml` push run on the commit is green, and the tag does not exist.
2. **Prep.** The App opens `release-prep/vX.Y.Z` from the checked head of `main`. It changes only README.md: the release note, drafted from the milestone's merged pull requests by release-note label, and the links to the next milestone. The maintainer edits it, adds AGENTS.md Current state and merges. Nothing merges by itself.
3. **Tags.** A green `ci.yml` push run on a commit starts the train again. It goes on only when that commit is the merge of the App's release-prep pull request and an admin merged it. It tags `vX.Y.Z-rc.1` on that commit; when the candidate's Release run succeeded and its release is published and immutable, `verify-rc` runs the documented verification commands on it, and then the train tags `vX.Y.Z` on the same commit. The commit is fixed by the merge, so `main` moving on changes nothing. Creating a ref is atomic: an existing tag is an error, never moved.
4. **The token.** `prepare`, `tag-rc` and `tag-final` run in the environment `release-tag` (deploys only `main`, no reviewer, admins cannot bypass). Each mints a one-hour token for this repository, Contents write, and Pull requests write only in `prepare`. Each job runs GitHub's own pinned actions and one script; Go, cosign and creep run in jobs without a secret. The environment holds its own private key of the App (`RELEASE_APP_PRIVATE_KEY`, ID in the variable `RELEASE_APP_ID`), so either key can be revoked alone.
5. **Who may create tags.** `release-tag-creation` lets the App bypass it next to the admin role, from the pull request that adds the App ([amendment](#amendment-the-app-joins-the-ruleset-last-792-793)); until then only the admin role does. `release-tags` still has no bypass: nobody moves or deletes a tag. An admin can still finish a release by hand.
6. **Approvals.** `release.yml` does not change: one approval per run (ADR 0044). A release is two runs, the candidate and the final version, so it takes **two** approvals. One would publish the final version without anyone deciding after the candidate, or need the candidate published without an approval.
7. **Unsigned tags.** The maintainer's tags were annotated and signed. The App's are annotated, name the run that made them and carry no signature of ours: a signing key for the bot would be one more secret, and whether GitHub signs a tag object an App creates is not something the release relies on. Nothing verifies tag signatures (ADR 0026): users verify the cosign signature and the provenance, which name `release.yml` at the tag.

## Consequences

- The maintainer dispatches the version, merges the release-prep pull request, approves `release` twice and merges the packages pull request.
- Once the App is added, **ADR 0040's "the App token has no tag-creation bypass" no longer holds**, also for the package token of `release.yml`: a leaked key or token of the App can create a `v*` tag, and an unsigned release on it, on any commit whose workflow files match `main`'s. It cannot move a tag or change `main` without a green pull request. On such a commit it cannot sign without the `release` approval, which the maintainer gives only when the run's commit is the release-prep merge; `creep update`, `package-check` and the documented commands refuse an unsigned release.
- **That holds only while the App has no Workflows permission.** A tag push runs the tagged commit's own `release.yml`. A copy without `environment: release` could take an OIDC token without an approval and sign as `release.yml@refs/tags/vX.Y.Z`, the identity `creep update` and the documented commands accept. The commit needs no push by the App: the head of a fork's pull request is already in the repository. **The permission does not cover a malicious `release.yml` merged to `main`:** it matches `main`, so the App can tag it, with the key that same merge can read, and it signs without an approval. Before this ADR that also needed an admin's tag.
  - *Documented:* [creating a release](https://docs.github.com/en/rest/releases/releases#create-a-release) on a commit that adds or modifies a workflow file relative to the default branch needs Workflows write.
  - *Not verified:* [creating a reference](https://docs.github.com/en/rest/git/refs#create-a-reference) lists "Contents" or "Contents and Workflows" without saying when the second applies, nor whether a commit already in the repository counts; the same goes for a tag pushed with git. The App's live permissions are readable only by its owner. No check watches them: the maintainer confirms them before the App is added and never grants Workflows.
  - *Follow-up, built in #795 ([amendment](#amendment-the-two-checks-are-built-795)):* a control that depends on neither the permission nor `main`. Fulcio writes the job's environment into the certificate (extension [1.3.6.1.4.1.57264.1.23](https://github.com/sigstore/fulcio/blob/main/docs/oid-info.md)), and those of v0.12.0, v0.13.0-rc.1 and v0.13.0 say `release`. `creep update` and `releaseverify` require it: a job gets that value only through the environment's approval, so both cases above are refused. It changes what `creep update` accepts, so it amends ADR 0047. Binaries already installed and the documented `cosign` command do not check it, so the other conditions stay.
- **Merging this ADR's pull request opens nothing; the later pull request that adds the App to `release-tag-creation.json` does, once `make rulesets` applies it.** It gives the bypass to the App, so to the existing package key too, not only to the new one. Four conditions come first (CONTRIBUTING.md, Releasing): the App's exact permissions, the environment check merged, the check of what the reviews covered merged, and a probe that GitHub refuses the App a branch and a tag on a commit with another workflow file. Until all hold, releases are tagged by hand.
- **ADR 0044's Option B was refused** because `v*` tags would have reached a key without an approval, from any commit. `release-tag` takes only `main`, where every change passed the required checks, but a malicious workflow merged there reads the key without an approval. Adding the maintainer as reviewer of `release-tag` is a settings change (Option B) and needs no code.
- Each review needs its issue in the milestone from now on; v0.13 had neither.
- A second candidate and a release without the train's pull request stay by hand (CONTRIBUTING.md, Releasing); hotfix branches stay unavailable.
- GitHub may refuse the train its own tag on a commit whose workflow files differ from `main`'s. If a workflow changed on `main` between the candidate and the final version, the job then fails with nothing tagged and the maintainer tags the commit by hand.
- The final tag follows a verified candidate with no human pause. Rejecting the final approval therefore uses up `vX.Y.Z`: the tag exists and never moves, so the fix ships as the next patch.
- What only a real release proves: the App's bypass on a personal repository, the tag push starting `release.yml`, and `workflow_run` for a run on a tag.

## Amendment: the App joins the ruleset last (#792, #793)

- **Status:** Accepted (maintainer, 2026-12-28, in the coordinating Claude Code session; recorded by Claude Code)

The v0.14 release pentest (#792, P1 and P2) and architecture review (#793, A1) found that the committed ruleset already held the App's bypass while its conditions were only prose: one routine `make rulesets` would have opened tag creation to every key of the App, and `make repo-settings-check` reported the safe state as drift.

1. **The App is out of `release-tag-creation.json`** (P1). Only the admin role bypasses the ruleset, so `make rulesets` is safe to run and the drift check wants the safe state. A later pull request adds the App back, once the four conditions hold. `TestReleaseTagCreators` fails while the App or any other actor is listed. Rejected: a confirmation prompt in `make rulesets`, which an admin or an agent can pass and which keeps the safe state as drift (the reason is from the auditor's [re-rating](https://github.com/Ludocius/creep/issues/792#issuecomment-8157555066); the choice is the maintainer's).
2. **The certificate environment check is built in v0.15** (A1, [#795](https://github.com/Ludocius/creep/issues/795)). v0.14 is released by hand.
3. **A fourth condition: the train checks which commit the reviews covered** (P2, #795). Decision 1 proves that the pentest and architecture issues were closed, not what they covered, so a change merged after the reviewed commit would be tagged without the release review. Before the App is added, the train must refuse when anything other than README.md and AGENTS.md changed after the commit the reviews covered. It is not built here; until then the train cannot tag.

**Order of the steps (the pentester's fix for [P4 of #792](https://github.com/Ludocius/creep/issues/792#issuecomment-8159861735), not a maintainer decision).** The train's key is stored in `release-tag` only after the four conditions hold, just before the pull request that adds the App. The environment has no reviewer, so a key stored earlier would be readable by a malicious workflow merged to `main` while nothing uses it. The probe does not need it there: its token is minted on the maintainer's machine from a key that is in no environment.

## Amendment: the two checks are built (#795)

- **Status:** Accepted (maintainer, 2026-12-29, "si" to accepting the #795 amendments of ADR 0047 and ADR 0048, the GIF step included, answered to Claude Code; recorded by Claude Code)

Two of the four conditions are now code. The other two, the App's permissions and the probe, are the maintainer's, so the App stays out of `release-tag-creation.json` and the train is still not live.

1. **Certificate environment.** `creep update` and `releaseverify` require it to be `release` ([ADR 0047, #795 amendment](0047-release-updates.md#amendment-795-2026-12-29-the-release-environment)).
2. **Review coverage.** Each review issue records the commit of `main` it covered in a maintainer's comment, on a line of its own: `Reviewed commit: <full commit ID>`. The newest comment with such a line counts, so a review is extended by a new comment; if that line is malformed, or only looks like one (bold, quoted, in a list, in lower case), the train refuses instead of using an older one. Spotting a line that only looks like a record is best effort: "Commit reviewed: ..." or a commit ID on the next line is not seen. Before `prep`, `rc` and `final`, the train compares the recorded commit with the one it would prepare from or tag. It refuses unless the recorded commit is that commit or an ancestor, and the only differences are edits of README.md and AGENTS.md.

| Where the commit is recorded | Pros | Cons |
|---|---|---|
| **A comment line on the review issue (chosen)** | The history shows who recorded what and when; extending a review is one more comment | A person or agent must write the exact line |
| The issue body | One place | An edit replaces the record |
| A file in the repository | Reviewed like code | Recording a commit makes a new one, which the record does not cover |

**Limits.** The train proves which commit was recorded, not that the review was good or that it read every change: a maintainer's word is trusted, as it is for closing the issue. The comparison is of the two trees, so a change merged and reverted after the review does not count. Fixes merged after a review need a new record even when they come from it. So does a GIF: one that shows the new version is now re-recorded in its own pull request before the reviews record their commit, not in the release-prep pull request as [ADR 0045](0045-release-prep-docs.md) said.

Fitness function: `tools/releasetrain:TestTrainRequiresReviewedCommit`, `TestTrainChecksEveryReview`, `TestTrainUsesNewestRecord`.

## Amendment: the train holds no key (#795)

- **Status:** Accepted (2026-12-29, maintainer: "sí, añade la etiqueta, acepta la enmienda y mézclalo en verde", answered to Claude Code before #802 merged)

The fourth condition, the probe, failed on 2026-12-29 ([result](https://github.com/Ludocius/creep/issues/795#issuecomment-8190884771)). With exactly Contents write, Pull requests write and Metadata read, the App created a branch and a tag on a commit whose workflow files differ from `main`'s. So the missing Workflows permission does not stop a leaked key from tagging a commit whose `release.yml` signs without the `release` approval. `creep update` refuses that signature since #801; binaries up to v0.14.0 and the documented `cosign` command do not.

The maintainer decided on 2026-12-29 to keep creating the `v*` tags. How the rest of the train works then:

| Option | Pros | Cons |
|---|---|---|
| **H. No key: the train reads, checks and prints the commands (chosen)** | Nothing to leak or rotate; nothing can tag, push or open a pull request; no `workflow_run` trigger with its skipped run after every CI | Three dispatches a release, and the maintainer opens the release-prep pull request |
| I. Keep the App key only to open the release-prep pull request | That pull request opens by itself | A key any workflow merged to `main` can read, without a reviewer, to save one command |
| J. `GITHUB_TOKEN` opens it | No App key | Its pull requests start no CI, so the required checks never run |
| K. Add the App and accept the risk | As first planned | One leaked key signs a release that older binaries and the `cosign` command accept |

1. **The workflow only reads.** It starts by a dispatch, has no secret, environment or write permission, and prints what the maintainer runs (`.github/scripts/release-next.sh`): the release-prep branch from the drafted README.md, the candidate's tag, and, only after `verify-rc` passed, the final tag.
2. **The checks stay** (Decision 1, and the #795 amendment above). The release-prep pull request may come from anyone who can push the branch; what counts is that an admin merged it.
3. **No App in `release-tag-creation`, ever.** `TestReleaseTagCreators` fails on one. The environment `release-tag` leaves the settings; it holds no secret, and the maintainer deletes it on GitHub.
4. **Approvals** stay as in Decision 6. The final tag now has a human pause before it, so a fault found in the candidate no longer uses up `vX.Y.Z`.

**Limits.** The printed commands are not bound to the checks: a merge, a reopened issue or an edited command between the run and the tag is not seen again. `release.yml` still checks the ancestry and the README, and nothing is signed without the approval. The package key keeps the power the probe showed, on branches: see threat model S15.
