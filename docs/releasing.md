# Releasing and repository rules

For maintainers: how to release creep, and the rules GitHub enforces on the repository. Contributors need only [CONTRIBUTING.md](../CONTRIBUTING.md).

## Releasing

Versions follow [SemVer](https://semver.org/); pre-releases are `vX.Y.Z-rc.N`. Before 1.0 a minor release may break things and says so under ⚠️ Breaking changes.

Tags are immutable (ruleset) and so are published releases (immutable releases are enabled). A mistake means a new version, never a moved tag.

### The release train

The [release train](../.github/workflows/release-train.yml) ([ADR 0048](adr/0048-release-train.md)) checks each step below and prints the commands for the next one in the run's summary. It only reads and holds no secret: an admin opens the pull request and creates the tags.

Dispatch it on `main` with the final version before each step: Actions → Release train → Run workflow, or:

```sh
gh workflow run release-train.yml --ref main -f version=v0.15.0
```

1. The first run drafts the release-prep pull request (step 2).
2. The second gives the candidate's tag (step 3).
3. The third verifies the published candidate and gives the final tag (step 5).

When something is not ready the train says what it waits for, and every refusal says why. After a failed run, dispatch it again. Do not use "Re-run failed jobs": it can print the final tag from the old plan without checking the milestone, the reviews and CI again.

A release takes two approvals of the `release` environment, because the candidate and the final version are two release runs and each publishes. Before each approval, check that the run's tag is the one you expect and that its commit is the merge of the release-prep pull request.

### Step 1: close the milestone

1. Every issue is done or moved, and the next version has an open milestone.
2. Run the release pentest ([ADR 0004](adr/0004-pentester-per-release.md)) and the architecture review with its wiki diagram update ([ADR 0005](adr/0005-auditor-architecture-review.md)). A confirmed Critical or High blocks the release.
3. The architecture review records the `internal/redact` `Benchmark*` results (later others) for the release on the wiki Architecture page, so a regression shows as a trend. It also asks "Which findings of this version could become automated checks?" ([architecture.md §9](architecture.md#9-fitness-functions)).

The train wants two issues of a maintainer in the milestone, closed as completed:

- They are titled `v0.14 release pentest` and `v0.14 architecture review`. A patch uses the full version: `v0.14.1 release pentest`. Nothing else may be in the title but an optional `type(scope): ` prefix.
- Each needs a maintainer's comment with the line `Reviewed commit: <full commit ID>`, alone on its line: the commit of `main` the review covered. The newest such comment counts.
- Name a commit of `main`, not a pull request's head, which a squash merge leaves out of `main`. `git diff <head> <merge commit>` prints nothing when the merge has the reviewed content.
- After any later change except to README.md and AGENTS.md, the review's own fixes included, review that change and add a new comment, or the train refuses. The rule is the same for a tag made without the train.

If the version changed what a GIF shows, re-record it in its own pull request before the reviews record their commit: the train refuses a GIF changed after it. Use `make gifs RELEASE_VERSION=vX.Y.Z`, with the version being released (#736). Without it the build is past the last tag, and `make gifs` stops before recording when the build it would record prints the staleness notice (`website/tapes/notice-check.sh`), so no GIF shows "is not a tagged release".

### Step 2: release prep

This comes before any tag of the version ([ADR 0045](adr/0045-release-prep-docs.md), #686). Merging it before the release candidate keeps the rc and the final tag on one commit (step 5).

1. Dispatch the train. It checks step 1 and the `ci.yml` push run on `main`, then drafts README.md and prints the commands that open one pull request from the branch `release-prep/vX.Y.Z`.
2. Complete the draft of README.md:
   - the release note under the badges, which must start with ``> **[`vX.Y.Z`](https://github.com/Ludocius/creep/releases/tag/vX.Y.Z) is released**`` followed by the date and highlights;
   - the milestone progress badge and the roadmap link, which move to the next milestone. The release badge is dynamic and needs no edit.
3. Update AGENTS.md Current state in the same pull request.
4. You or an agent updates the wiki (the version's Roadmap row and its `vX.Y-Progress` page) and the project's claude.ai artifact: neither can be written from Actions. Before pushing the wiki, run `go run ./internal/tools/doclint -wiki <clone>` from the release-prep branch on its local clone. It names the file and line of each preset state, class, count or exit code that the code contradicts (#808). Nothing checks the rest of the wiki's prose or the artifact.
5. After an admin merges the pull request, wait for the `ci.yml` push run on the merge commit (since #494 a merged tree is first tested there). Then dispatch the train again: when that run is green it prints the commands for the release candidate `vX.Y.Z-rc.1` on that commit.

The release workflow's `ancestry` job, before any approval, fails a final tag (no `-`) whose commit's README does not start a line with that marker for the tag, and prints the line to write (`.github/scripts/readme-release.sh`). It does not check rc tags.

### Step 3: tag and approve

1. Create the tag with the printed commands.
2. Approve the `release` environment once per run ([ADR 0044](adr/0044-one-release-approval.md)). `package-token`, `release` and, for a tag without `-`, `package-repos` all wait for it at the same moment, and one approval starts them all. If a run ever asks a second time, stop and open an issue.

Before the run asks for approval, its `bench-gate` job compares the newest nightly [bench](../.github/workflows/bench.yml) on `main` with the committed baseline. It fails on a regression, or when there is no nightly result from the last 14 days ([ADR 0030](adr/0030-creep-bench.md)).

`release` builds nothing until the `package-token` preflight succeeded, and `package-repos` reads the App key only after `package-verify` succeeded.

The environment only accepts `v*` tags and needs the maintainer's approval (admins cannot bypass it). It is the only place release signing credentials are available: the OIDC token that signs with cosign and attests the build. (The Scorecard workflow also gets an OIDC token, only to publish its results.)

### Step 4: what the workflow does

The [release workflow](../.github/workflows/release.yml):

1. checks the tag's ancestry;
2. builds with goreleaser ([`.goreleaser.yaml`](../.goreleaser.yaml));
3. signs `checksums.txt` with cosign keyless, and adds an SBOM per archive and a build provenance attestation;
4. uploads a draft, runs the [verification commands](../SECURITY.md#verifying-a-release) and `creep update`'s own check against it, and only then publishes it;
5. last, for a tag without `-`, opens a pull request (branch `packages/creep-<tag>`) that moves the in-repo Homebrew cask `Casks/creep.rb` and Scoop manifest `bucket/creep.json` to the release.

The maintainer merges that last pull request once its checks, `package-check` included, pass ([ADR 0033](adr/0033-package-managers.md), [ADR 0040](adr/0040-personal-project-move.md)).

Notes are generated by category from [`.github/release.yml`](../.github/release.yml). Anything labelled `affects-results` must be called out, because users' results and baselines will shift.

### Step 5: the final tag

When the candidate's run succeeded, dispatch the train a third time. It checks the published release candidate with the verification commands the README points to (`.github/scripts/release-verify.sh`), and only then prints the commands for the final tag on the same commit. Repeat step 3.

### Without the train

The train knows only `-rc.1`. When it cannot go on (the candidate needs a fix and so an `-rc.2`, or Actions is unavailable), an admin does the same checks by hand:

1. step 1, a release-prep pull request and a green `ci.yml` push run on its merge commit;
2. `git tag -s v0.1.0-rc.2 -m v0.1.0-rc.2 <commit> && git push origin refs/tags/v0.1.0-rc.2`;
3. step 3, and the verification commands on the candidate;
4. the final tag on the same commit.

### A fault found in the candidate

Do not create the final tag: fix it on `main` and tag an `-rc.2` by hand. Once `vX.Y.Z` is tagged, rejecting its approval publishes nothing but uses up the number, because the tag never moves: fix on `main` and release the next patch.

### Try the build without releasing

Run the workflow by hand (Actions → Release → Run workflow) or open a PR touching the release files. It builds a snapshot twice, checks the binaries are reproducible, checks the cask and manifest pin the archives in `checksums.txt` and keep the quarantine hook, and tests the ancestry guard, with no secrets, no signature and nothing published.

### Hotfix

A hotfix is a patch without the unreleased work on `main`. It is not available yet: until then a patch is tagged on `main`.

Rulesets cannot enforce "a `v*` tag points to a commit on `main`". The release workflow ([#19](https://github.com/Ludocius/creep/issues/19)) checks ancestry before building and refuses a tag whose commit is not on `main`, the only branch a ruleset makes PR-only with required checks. Today's `release/*` rulesets only limit who writes such a branch. To enable hotfixes, a ruleset in `.github/rulesets/` must protect `release/*` like `main` (PR-only, required checks, no force push or deletion), the maintainer must apply it with `make rulesets`, and the guard must be extended to it.

Once it is enabled:

1. Fix on `main` first, through a normal PR.
2. Branch from the release tag: `git switch -c release/v0.1 v0.1.0` (reuse the branch if it exists) and push it.
3. Cherry-pick the squash commit: `git cherry-pick -x -s <sha>`, then push.
4. Tag the patch from that branch: `git tag -a v0.1.1 -m v0.1.1 && git push origin v0.1.1`, then follow steps 3 to 5. A final patch tag needs the release-prep commit (step 2) on that branch first, or the README guard fails the run.

## The release App

The maintainer's GitHub App opens the package pull request of step 4. It is installed on this repository only, with Contents and Pull requests read and write. Its App ID is the `release` environment variable `PACKAGE_APP_ID`, and its private key the environment secret `PACKAGE_APP_PRIVATE_KEY` (#429).

**The release App never creates `v*` tags.** Do not add it, or any App, to `release-tag-creation`. GitHub lets a token with Contents write put a branch or a tag on any commit already in the repository, even one whose `release.yml` differs from `main`'s and signs without the `release` approval (the probe of 2026-12-29, [#795](https://github.com/Ludocius/creep/issues/795), threat model S15). Never grant it the Workflows permission either.

**The key.** The App needs one key, `PACKAGE_APP_PRIVATE_KEY`: delete any other in the App's settings. Rotate it on any suspicion, and on any branch, `v*` tag or release nobody asked for:

1. Generate a new private key in the App settings.
2. Store it with `gh secret set PACKAGE_APP_PRIVATE_KEY --env release`.
3. Delete the old key in the App settings.

**The preflight.** `package-token` mints a one-hour installation token and fails the run before anything is built when the ID or key is missing, or the token is rejected, not an installation token, or without Contents or Pull requests write (#413, v0.8 release review). `package-repos` mints its own, in the `release` environment, after `package-verify` re-checked the published `checksums.txt`.

- To check a hand-minted installation token, run `make package-token`. Paste it at the prompt or pipe it on stdin; it never reaches argv or the output.
- Contents write is probed by asking for a branch `creep-token-preflight-never-created` at the all-zero object, which GitHub refuses with 422 "Object does not exist" after its permission check. Pull requests write is probed by asking for a pull request from `main` into `main`, which GitHub refuses with 422 "No commits between". Nothing is created; should GitHub ever create the branch or open the pull request, the script deletes or closes it and fails.
- Both probes rely on GitHub checking the permission before validating the request, which it does not document. After changing the App's permissions, run `make package-token` once with an installation token that lacks each permission and check that it fails.
- A rate limit is reported as such (re-run later), not as a bad token. The check uses no GNU-only tool, so it also runs on macOS.

## Repository rules

Rulesets live in [`.github/rulesets/`](../.github/rulesets/), and settings in [`.github/settings/`](../.github/settings/):

- Actions permissions: full-SHA pinning is required, and only GitHub-owned actions and the allowlist in `actions-selected.json` run. A new third-party action needs its entry there, or its workflow fails to start.
- Workflow permissions: a read-only default token that cannot approve pull requests.
- Immutable releases.
- The `release` environment: applying it refuses an environment that can deploy anything but a `v*` tag.

Change them by PR, never only in the UI. `make rulesets` applies both (it creates or updates by name). `make repo-settings-check` reports drift between these files and the live repository without changing anything; `make rulesets` runs it before and after applying.

The rulesets:

- `main`: PR required, squash only, linear history, signed commits, no force push or deletion, and all required CI checks green. A branch behind `main` is updated only when it conflicts (ADR 0006 amendment, #494). No bypass actors, not even admins.
- `release-tags`: `v*` tags can never be moved or deleted. `release-tag-creation`: only repository admins can create `v*` tags, never an App ([ADR 0048](adr/0048-release-train.md)).
- `release-branch-writes`: only repository admins can create, push to or delete `release/*` branches. `release-branches`: nobody can force-push them.

Single-maintainer phase: PRs need 0 approvals and code-owner review is off. With two or more maintainers, raise approvals and turn on `require_code_owner_review` (see [GOVERNANCE.md](../GOVERNANCE.md)).
