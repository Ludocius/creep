# ADR 0040: Personal project: module path and repository move

- **Status:** Proposed
- **Date:** 2026-12-02
- **Deciders:** @Ludocius
- **Supersedes:** [ADR 0003](0003-architecture-layers.md), the module path decision only (layers, contracts and maintainability decisions stand)
- **Amends:** [ADR 0033](0033-package-managers.md) (the cask and the manifest live in this repository; the release workflow opens a pull request instead of pushing to two other repositories)
- **Changes:** the Go module path (a breaking change for `go install` and importers), the release signing identity from v0.7.0 on, the Homebrew and Scoop install commands, the GitHub Action's `uses:` path, the `PACKAGE_REPOS_TOKEN` owner and scope, and the Roadmap board. No Go dependency, flag, exit code, report field or network path.
- **Fitness function:** the row "The tap and bucket token reaches only the push step" of [architecture.md §9](../architecture.md#9-fitness-functions) (`internal/tools/budget/package_token_test.go`, `package_check_test.go`, `internal/tools/releasescripts`)
- **Threat model:** TB12, P1, P2, P3 and P5 ([threat-model.md](../threat-model.md))

## Context

On 2026-12-02 the maintainer transferred `sneakercreepers/creep`, `sneakercreepers/homebrew-tap` and `sneakercreepers/scoop-bucket` to the personal account `Ludocius`. The `sneakercreepers` organization will be deleted; creep is now a personal project. ADR 0003 had moved the module to `github.com/sneakercreepers/creep` (2026-11-13), so every import, the ldflags, goreleaser, the Action, the workflows, the docs and the release identity still name the old owner.

GitHub redirects a transferred repository's URLs only while nobody claims the old name. Once the organization is deleted, anyone can register `sneakercreepers` and create `creep`, `homebrew-tap` or `scoop-bucket`: every link, `go get` path, tap or bucket still naming them would then fetch that stranger's content.

What was checked on 2026-12-02:

- The v0.6.0 archives download from `github.com/Ludocius/creep/releases/download/v0.6.0/` (redirect) with the same SHA-256 values the v0.6.0 tap and bucket pin.
- `gh attestation verify --repo Ludocius/creep` and `--repo sneakercreepers/creep` both find no attestation for v0.6.0: attestations did not move with the repository. `--owner sneakercreepers` still finds them, and an offline `--bundle` (from `gh attestation download --owner sneakercreepers`) verifies with `--repo sneakercreepers/creep`.
- Go accepts upper-case module paths; the module cache and proxy escape them (`github.com/!ludocius/creep`). The path is case-sensitive: `github.com/ludocius/creep` fails with "module declares its path as".

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Keep the module path `github.com/sneakercreepers/creep` (vanity path or redirect) | `go install` users change nothing | The path names an owner that will not exist; a stranger who registers it controls what new `go get` calls resolve. No vanity domain exists |
| B. Move everything to `github.com/Ludocius/creep`, tap and bucket stay separate repositories | Small release-workflow change | Three repositories to keep, a token that writes two of them, two more names to squat |
| C. Move everything to `github.com/Ludocius/creep`, the cask and the manifest move into the creep repository, updated by a release pull request | One repository; manifest changes pass `main`'s ruleset and required checks; the install check runs before users see a manifest | `brew tap` and `scoop bucket add` clone the whole creep repository; the token can open pull requests on creep itself |

## Decision

Option C: no name of the deleted organization stays load-bearing, and manifest changes get the same review gate as code.

1. **Module path.** `github.com/Ludocius/creep`, with the capital `L`. Every import, the ldflags in `.goreleaser.yaml` and the Makefile, and the tools move in one PR.
2. **Signing identity.** From v0.7.0 on, `checksums.txt` is signed by `https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/vX.Y.Z` and the attestations name `Ludocius/creep`. v0.1.0 to v0.6.0 keep `https://github.com/sneakercreepers/creep/.github/workflows/release.yml@refs/tags/vX.Y.Z`; their attestations verify with `--owner sneakercreepers` while it exists, then only from saved bundles. README and SECURITY.md list both identities. The release workflow derives its identity from `GITHUB_REPOSITORY` and the package script binds every URL to `https://github.com/Ludocius/creep/releases/download/<tag>/`, so a manifest naming the old organization, or any other repository, is refused.
3. **Homebrew and Scoop.** `Casks/creep.rb` and `bucket/creep.json` sit at the root of this repository (Homebrew reads a tap's `Casks/`, Scoop a bucket's `bucket/`), seeded from the published v0.6.0 files with the URLs moved to `Ludocius/creep`; the SHA-256 values are unchanged and were checked against the downloads and the v0.6.0 `checksums.txt`. Users run `brew tap Ludocius/creep https://github.com/Ludocius/creep` and `brew install --cask Ludocius/creep/creep`, or `scoop bucket add creep https://github.com/Ludocius/creep` and `scoop install creep/creep`. The old `sneakercreepers/tap` and `sneakercreepers` bucket are retired.
4. **Release pull request.** After the release is public, the `package-repos` job re-verifies `checksums.txt` with cosign as before, the script checks every pin against it and refuses a downgrade as before, then creates the branch `packages/creep-<tag>` off `main`, writes the changed files in one commit through the GraphQL `createCommitOnBranch` mutation (GitHub signs it, which `main`'s signed-commit rule needs) and opens a pull request. It never writes `main`. `package-check` runs on that pull request (paths `Casks/creep.rb`, `bucket/creep.json`), installs from the checked-out files on arm64 and Intel macOS and on Windows, and checks the version both files pin. The maintainer merges the pull request after each release. The branch prefix stays out of the `release/*` rulesets.
5. **Token.** `PACKAGE_REPOS_TOKEN` becomes a fine-grained personal access token owned by `Ludocius`, scoped to `Ludocius/creep` only, with Contents and Pull requests read and write, stored in the `release` environment. `GITHUB_TOKEN` cannot do this job: a pull request it opens triggers no workflow, so the required checks never run and it could never be merged. The old token was owned by the organization and is deleted.
6. **Roadmap.** The board moves to the user project [Ludocius project 5](https://github.com/users/Ludocius/projects/5).
7. **What stays.** The sandbox labels `io.github.sneakercreepers.creep.*` stay: they are opaque keys that `creep clean` matches on containers that earlier versions created, nothing resolves them, and renaming them would leave those containers behind. Committed live replay fixtures (ADR 0038) keep the old run URL in their provenance: they record where they were made and are never edited by hand. Accepted ADRs keep their history; ADR 0003 and ADR 0033 gain header pointers to this record.

## Consequences

- **Breaking for `go install` and importers.** `go install github.com/sneakercreepers/creep/cmd/creep@v0.6.0` and earlier keep working from the module proxy and checksum database. New versions exist only under `github.com/Ludocius/creep`; `@latest` on the old path stops at v0.6.0 or fails with "module declares its path as". The v0.7.0 release notes say so under ⚠️ Breaking changes.
- **GitHub Action.** Users change `uses: sneakercreepers/creep@<sha>` to `uses: Ludocius/creep@<sha>`. The Action verifies provenance with `--repo Ludocius/creep`, so it installs only releases from v0.7.0 on; an older `version` input fails closed. Actions pinned to a v0.6 commit already fail closed, since their `--repo sneakercreepers/creep` finds no attestation after the transfer.
- **Homebrew and Scoop users** re-add the tap or bucket once. `brew tap` and `scoop bucket add` clone the creep repository, which is larger than the old package repositories.
- **Token reach grows.** The new token can push branches and open pull requests on creep, where the old one reached only the two package repositories; it still cannot write `main` (ruleset), tags (tag rulesets) or release assets (immutable releases). Threat model P2 records the residual.
- **Maintainer, by hand:** create the new token in the `release` environment, delete the old organization token, export the v0.1.0 to v0.6.0 attestation bundles (`gh attestation download <archive> --owner sneakercreepers`) before deleting the organization, merge the manifest pull request after each release, delete `Ludocius/homebrew-tap` and `Ludocius/scoop-bucket` once v0.7.0 installs from this repository, update the wiki links and re-apply the rulesets and settings (`make rulesets`, `make repo-settings`).
- **Old names.** Deleting the organization frees `sneakercreepers`; keeping it as an empty placeholder would stop anyone from re-creating `sneakercreepers/creep` under the old module path, links and tap. The decision to delete is the maintainer's; this record notes the risk.
