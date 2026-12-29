# ADR 0044: One maintainer approval per release run

- **Status:** Accepted (maintainer, 2026-12-15)
- **Date:** 2026-12-15
- **Deciders:** @Ludocius
- **Amends:** [ADR 0040](0040-personal-project-move.md) (where the package token jobs wait for the approval) and [ADR 0033](0033-package-managers.md) (how the push job gets the verified `checksums.txt`).
- **Amended by:** [ADR 0048](0048-release-train.md) (Accepted): it planned a second key of the App in an environment `release-tag`; its [keyless amendment](0048-release-train.md#amendment-the-train-holds-no-key-795) (Accepted) drops both. *Corrected (#795):* the signer identity bullet below said the certificate does not name the environment; it does, and `creep update` requires it ([ADR 0047](0047-release-updates.md#amendment-795-2026-12-29-the-release-environment), Accepted).
- **Fitness function:** the row "One approval per release run, nothing credentialed before it" of [architecture.md §9](../architecture.md#9-fitness-functions) (`tools/budget/release_approval_test.go:TestReleaseOneApproval`, `TestOnlyReleaseWorkflowUsesReleaseEnvironment`; `tools/releasescripts:TestWaitJobPassesOnlyOnSuccess`).

## Context

A `v*` tag asked the maintainer to approve the `release` environment three times (#685): `package-token` (the App token preflight, #413, #429), `release` (goreleaser, cosign keyless, SBOM, provenance, draft, verify, publish) and `package-repos` (the cask and manifest pull request). GitHub asks for a review when a job that names an environment with required reviewers becomes ready, and the three became ready at different moments: `release` needed `package-token`, and `package-repos` needed `package-verify`, which needs `release`. The maintainer decided to keep a human approval, once per run.

The constraints that stay: the App key (`PACKAGE_APP_PRIVATE_KEY`), the minted token and the release job's OIDC and write grants are reachable only after the approval; the preflight fails the run before anything is built (#413, #429); the App key never shares a runner with goreleaser, syft, the Go toolchain or cosign (v0.8.1 release pentest P5); and the cosign identity and provenance signer users verify (`release.yml@refs/tags/<tag>`, SECURITY.md, README, the site's install page) do not change.

GitHub approves an environment for every job of the run that is waiting for it when the reviewer approves, in one review; a job that becomes ready later waits again.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. One job in the environment does preflight, build, sign, publish and the package pull request | One approval, no waiting logic | goreleaser, syft, cosign and the App key on one runner: undoes P5 (third-party code can write `$GITHUB_ENV`/`$GITHUB_PATH` or leave a process that reads the key or the token) |
| B. One gated job; the App key moves to a second environment with no reviewer, `v*` tags only, used by `package-repos` | One approval, `needs` keep the order | The second environment's key is reachable without any approval by any workflow file at any commit a `v*` tag points to: a stolen admin SSH key pushes a tag on a new commit whose workflow reads the key; today that workflow still waits for the approval. A leaked App key is persistent write access until rotated |
| C. Every job in the environment needs exactly `[ancestry, bench-gate]`, so they wait together and one approval starts them; each keeps its order by waiting, inside the job, for the job it used to need | One approval; the key stays only in the approved environment; P5 kept (separate runners); the release job keeps its environment, so a re-run of it still asks for an approval | Order is kept by a step (`wait-job.sh`) reading the run's job states rather than by `needs`; `package-repos` occupies a runner while the release builds; it cannot read `package-verify`'s outputs, so it takes `checksums.txt` from the published release |

## Decision

C. It is the only option that gives one approval without making the App key reachable outside an approved run (B) or next to third-party build code (A).

- `package-token`, `release` and `package-repos` each `needs: [ancestry, bench-gate]`, name `environment: release` and run only on a tag push; `package-repos` also skips a tag with `-`, so an rc asks for one approval of two jobs and a final tag of three.
- `release`'s first step after its checkout runs `.github/scripts/wait-job.sh package-token 1800`: it reads the latest attempt of this run's jobs with `gh` (GitHub's own CLI, `actions: read`) and passes only on `completed success` of exactly one job of that name. Failure, skipped, cancelled, two jobs with the name or no success in time fail before setup-go, goreleaser or cosign run, so a bad token still stops the run before anything is built.
- `package-repos` waits the same way for `package-verify` (up to three hours) before it downloads anything or reads the App key, then takes `checksums.txt` from the published release instead of an artifact plus a sha256 job output (#447 T1), which it can no longer read. Published releases are immutable, so it is the file `package-verify` verified with cosign; the push script still checks every pin against it, and the required `package-check` re-verifies its signature on the pull request.
- No job outside the environment holds a secret, a variable, a write permission or an OIDC token, and no other workflow names the `release` environment.
- The signer identity is unchanged: the certificate and the provenance name the workflow file and the tag ref, so existing and new releases verify with the same commands.

## Consequences

- A release run asks for one review. If it ever asks twice, a job of the environment no longer shares the others' `needs`; `TestReleaseOneApproval` fails on that before merge.
- Re-running a failed `release` or `package-repos` job asks for one approval again (both name the environment); their waits accept the earlier attempt's successful `package-token` or `package-verify`, as `needs` did.
- `package-repos` holds a runner idle for the length of the build; GitHub may hand the job's secrets, the App key included, to that runner when the job starts, so the key can sit there through the wait; only checkout and `wait-job.sh` run there before the wait passes, so the key still never shares a runner with goreleaser, syft or cosign (v0.8.1 release pentest P5).
- The wait relies on the jobs API listing each job by its key (no `name:` on these jobs) and on `filter=latest`; a guard test pins the query and the job names.
- The maintainer no longer gets a checkpoint between the public release and the package pull request: `package-repos` opens it as soon as `package-verify` succeeds. The pull request still needs the maintainer's merge after `package-check`.
- CONTRIBUTING.md release step 3, the threat model (S7, P1, P6) and architecture.md §9 describe the new order.
