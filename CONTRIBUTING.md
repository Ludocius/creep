# Contributing to creep

Thanks for helping. The most valuable contributions are often not code:

- **False negative**: a vulnerability `creep` missed. Use the *False negative* issue form with a minimal vulnerable example. It becomes a test case.
- **False positive**: a finding that is wrong. Use the *False positive* issue form.
- **Model results**: calibration or `creep bench` results with your model. Post them in [Discussions → Show and tell](https://github.com/Ludocius/creep/discussions/categories/show-and-tell); what to run and what is safe to share is in the wiki guide [Sharing model results](https://github.com/Ludocius/creep/wiki/Sharing-model-results).
- **Recipes and model presets**: data, not code. Write and test a recipe with the wiki guide [Writing recipes](https://github.com/Ludocius/creep/wiki/Writing-recipes), then propose it with the *Recipe proposal* issue form; presets are under [Model presets](#model-presets).
- **Agent integrations**: to call creep from a coding agent over MCP (`creep mcp`), see the wiki guide [Using creep from an agent (MCP)](https://github.com/Ludocius/creep/wiki/Using-creep-from-an-agent).

## Before you start

1. Look for an existing issue. If none exists, open one before writing code that is larger than a typo fix.
2. Changes that add a dependency, change a public contract (CLI flags, exit codes, JSON/SARIF output, config keys) or change the layers, contracts or invariants of [docs/architecture.md](docs/architecture.md) need an [ADR](docs/adr/0000-template.md) first. Touching a security-sensitive area (item 3) needs no ADR on its own: it needs the `security-sensitive` label, which marks what the release pentest must cover first, and the threat-model checklist. A change to a policy file, the policy guard or `.claude/` still needs an ADR (see [AI-assisted contributions](#ai-assisted-contributions)).
3. Security-sensitive areas: the paths between the `# Security-sensitive: start` and `end` lines of [.github/CODEOWNERS](.github/CODEOWNERS), the one list (the doc lint checks it against the trust-boundary packages of [docs/threat-model.md](docs/threat-model.md)). PRs touching them get the `security-sensitive` label (the required `docs-only` check fails without it) and require the threat-model checklist in the PR template: check the change against [docs/threat-model.md](docs/threat-model.md) and update it when a trust boundary, threat or mitigation changes.
4. Read [docs/map.md](docs/map.md) (one line per package, with its layer) and [docs/architecture.md](docs/architecture.md) before exploring the tree.

## Development setup

You need Go, make and git. Nothing else: the dev tools are Go programs under `internal/tools`, run by make with `go run`.

```sh
make check                          # every PR check; the steps are the Makefile's `check` target
make budget                         # dependency allowlist, import and layer rules, module/binary caps, file length, workflow pinning
make test PKG=./internal/redact     # one package
make map                            # regenerate docs/map.md after adding, removing or renaming a package or changing the first sentence of a doc.go
make notices                        # regenerate THIRD_PARTY_NOTICES after a dependency or Go toolchain change that moves a linked license
```

Every package needs a `doc.go` whose first sentence says why it exists: `make map` copies that sentence into the map and fails without it, and `make check` fails when the committed map is stale.

Tests never call a real model, so they need no key and no network. Reader tests replay recorded replies from `internal/reader/testdata/replay`; CLI tests use fakes and recorded runs:

```sh
go test ./...                                           # replays deterministically, no keys needed
go test ./internal/reader -run TestAppsReplay -update   # regenerate reader fixtures after changing a prompt, the schema, slicing or an app
```

`creep scan --record` records a live run under `.creep/`, and `creep scan --replay` serves it back with no network.

## Model presets

A preset is one YAML file in [`internal/presets/`](internal/presets/), embedded in the binary and selected with `model: { preset: <name> }` in the user file, `--config` or the policy (never the repository's `creep.yaml`). To add or fix one, open the [**Model preset** issue form](https://github.com/Ludocius/creep/issues/new?template=6-model_preset.yml) first, with the CLI version, the proposed file and the canary output below.

```yaml
version: 1                     # schema version
name: claude-code              # equals the file name; lowercase letters, digits, dashes
description: One line.
docs: https://...              # the CLI's flag reference
program: claude                # bare program name, found on PATH; never a path or a command line
args: [-p, --tools, "", --strict-mcp-config, --output-format, json]   # a list, never a shell string
tools_off:                     # every argument run that switches tools off; each must be in args
  - [--tools, ""]
  - [--strict-mcp-config]
no_tools: false                # true (with tools_off: []) only for a CLI that has no tools
host_reads: none               # none: nothing can read outside the empty working directory
                               # unbounded: some tool can still read HOME or the web; then also
# host_reads_detail: one line naming what can still read (printed as a warning at doctor and scan)
verified: false                # true only after the manual canary check below passed with the real CLI
output: claude-json            # optional: the usage envelope stdout carries (claude-json, gemini-json),
                               # only with --output-format json in args; none charges the #488 bound
```

The canary only sees writes, so `host_reads` is declared, not tested: say `unbounded` whenever a read-only tool, a shell under a read-only sandbox, web search or user MCP servers can remain.

`{model}` as a whole argument is replaced by `model.name`. Unknown or duplicate keys fail `TestEmbeddedPresets`, which `make check` and CI run. The CLI must read the prompt on stdin and print only the reply on stdout, or the envelope `output` names; comment each flag in the file and say what you could not verify.

### Manual canary check and `verified`

Pull request CI cannot run real model CLIs (only the weekly [scheduled live check](#scheduled-live-check) does). A preset ships with `verified: false` until someone runs this check with the real CLI (installed and logged in); until then `creep doctor` and every scan print a one-line warning that it is unverified. The automatic tool canary runs on every scan either way.

To verify a preset:

1. Run the check below and record the CLI version.
2. Open the [**Model preset** issue form](https://github.com/Ludocius/creep/issues/new?template=6-model_preset.yml) with the preset file, the CLI version and the full `creep doctor` output of both commands (the passing check and the tools-on control).
3. A maintainer reviews the output, then a PR sets `verified: true` in that preset and adds the digest that `TestVerifiedPresetsArePinned` prints to `verifiedPins` in `internal/presets/verified_test.go`. A later change to its `program` or `args` fails that test until it sets `verified` back to `false` and removes the pin.

Run it from a new empty directory, with no `creep.yaml`, and the config file outside it:

```sh
cd "$(mktemp -d)"
printf 'model:\n  preset: <name>\n' > ../preset-check.yaml           # ollama: add "  name: <model>"; gemini: add "  env: [GEMINI_API_KEY, GEMINI_CLI_HOME, GEMINI_MODEL]" (see below)
creep --config ../preset-check.yaml config explain | grep model.run   # the command line from the preset
creep --config ../preset-check.yaml doctor
```

Expected: `doctor` asks for consent to the `command://<program>-<hash>` endpoint, then prints `tool canary passed (no file was created and no command ran)` and exits 0. A preset is rejected if `doctor` prints `has tools enabled` (exit 3), or if the canary cannot run (exit 3: fix the flags, the login or the timeout). For a preset with an `output:` envelope (`claude-code`, `gemini`), also open the run's `.creep/runs/<run>/egress.log` and confirm that every result line has `tokens`, none is `"estimated":true` (the usage in the CLI's output was not read), and the tokens match the usage the CLI itself reports for the same calls (the [scheduled live check](#scheduled-live-check) compares them call by call). Then check the opposite, to prove the canary reaches the CLI: run the same command line with its tools on, without the preset, and confirm `doctor` fails with exit 3 and names the flag:

```sh
printf 'model:\n  contract: command\n' > ../tools-on.yaml
creep --config ../tools-on.yaml --model-run 'claude -p --dangerously-skip-permissions --output-format text' doctor
# gemini: 'gemini --skip-trust --approval-mode yolo' (add the same `env:` line to tools-on.yaml)   codex: 'codex exec --sandbox workspace-write --skip-git-repo-check -'
```

For `gemini`, export a Google AI Studio key as `GEMINI_API_KEY` (a Google account login fails headless), point `GEMINI_CLI_HOME` at a directory that holds nothing but a `.gemini/settings.json` with only `{"security":{"auth":{"selectedType":"gemini-api-key"}}}` (otherwise an `oauth-personal` user setting makes Gemini ignore the key, and the user's tools and MCP servers load), and on the free tier set `GEMINI_MODEL` to a model with quota, such as `gemini-3.5-flash-lite`. The preset is verified only for that setup (`verified_env`), so a scan without `GEMINI_CLI_HOME` in `model.env` warns; creep checks only that the variable is declared, not what the directory holds, and `host_reads` stays `unbounded` ([ADR 0015](docs/adr/0015-model-presets.md), #338).

Delete the temporary directory and the two config files afterwards.

| Preset | `verified` | Help wanted |
|---|---|---|
| `claude-code` | `true` | |
| `gemini` | `true` (with `GEMINI_CLI_HOME` in `model.env`) | re-run the check after a Gemini CLI upgrade (verified with 0.70.0, an AI Studio key and an empty `GEMINI_CLI_HOME`, #338; re-checked live with `--output-format json` in #643, tools-on control and token comparison in the live check since #660) |
| `codex` | `false` | `apply_patch` cannot be switched off and opens host paths (codex-cli 0.172.0, #412). With 0.172.0 the tools-on control fails as it should on Windows; on Linux the [scheduled live check](#scheduled-live-check) runs the control once `CODEX_API_KEY` is set, and it must fail there too; macOS is not yet run (#412). After every codex-cli upgrade, also check `unified_exec`: `-c features.unified_exec=false` has no effect with 0.172.0, so it is not in the args and only `features.shell_tool=false` and the tool canary keep a command tool away; run `codex features list` with the preset's `-c` overrides and the preset's `doctor` check, and confirm the canary still passes with no command tool in the list (v0.8 pentest PT8-4) |
| `ollama` | `false` | run the check with Ollama and a local model |

### Scheduled live check

[`presets-live.yml`](.github/workflows/presets-live.yml) runs the check above every week and on dispatch, on `main` only, never on a pull request (#419). One job per preset installs the CLI with `npm ci --ignore-scripts` from its committed lockfile in `.github/presets-live/<preset>/`, which pins the version its header names (`Checked with <cli> <x.y.z>`) with a sha512 integrity for every package; a header that names a newer version fails `make check` until the lockfile and the workflow install it (regenerate the lockfile with `npm install --package-lock-only --ignore-scripts` in that directory), and an install npm cannot verify fails the job; then runs `creep doctor` through the preset from an empty directory, with a policy file under the runner's temp directory that consents only to the command endpoint creep names. `claude-code` and `gemini` (with an isolated `GEMINI_CLI_HOME`) must exit 0, and since their presets name an `output` envelope, the run's `egress.log` must show the usage each CLI reported on every call, never an `"estimated":true` result line (#643), and each call's `tokens` must equal the usage the CLI printed in its envelope for that call: a shim on doctor's `PATH` keeps each envelope and the script counts it with jq, apart from creep's own reader (#660); `codex` must pass the tool canary. Each preset's tools-on control must fail on the canary and name the tools-off flag (`--tools`, `--approval-mode`, `--sandbox`; Linux). It runs as a throwaway user that cannot read the checkout or change the copies of creep and the CLI it runs, with the tools kept narrow: `claude -p --tools Write --dangerously-skip-permissions`, `gemini --approval-mode auto_edit` with a copy of the isolated home that excludes `web_fetch` and `google_web_search`, and codex's sandbox with its network off (#660). The log shows the CLI version and the doctor output, never a key.

The keys are secrets of the `presets-live` environment, never on a contributor's machine: each reaches only the doctor step's env and the CLI through `model.env`, never argv (`internal/tools/presetslive` pins this). A job whose key is missing skips the doctor with a notice, so the workflow stays green with only some keys set. One-time setup by a maintainer:

1. Create a key with a low spend limit in each provider's console: Anthropic (`ANTHROPIC_API_KEY`, claude-code), Google AI Studio (`GEMINI_API_KEY`, gemini), and optionally OpenAI (`CODEX_API_KEY`, codex). A weekly doctor run is a few calls.
2. Create the `presets-live` environment with `make repo-settings` (`.github/settings/presets-live-environment.json`: deployments from `main` only, no required reviewer, which would hold every scheduled run); `make repo-settings-check` reports drift.
3. Add the keys as secrets of that environment.

A red run after a CLI release means the preset needs the manual check again: rerun it, then update the header, the lockfile and the workflow's version in one PR.

## Pull requests

- One logical change per PR. Small PRs get reviewed faster.
- Branch from `main`. PRs are squash-merged; `main` has linear history.
- Title in [Conventional Commits](https://www.conventionalcommits.org/) format: `feat(redact): detect JWTs`.
- **Signed commits** (SSH or GPG) are required on `main` ([ADR 0026](docs/adr/0026-signed-commits.md)): the ruleset rejects a PR with an unsigned or unverified commit. GitHub signs its own squash merges. SSH setup:
  ```sh
  git config --global gpg.format ssh
  git config --global user.signingkey ~/.ssh/id_ed25519.pub
  git config --global commit.gpgsign true
  ```
  Then add the public key on GitHub (Settings → SSH and GPG keys → New SSH key) with key type **Signing key**; an authentication key does not verify signatures. Check with `git cat-file commit HEAD`, which shows a `gpgsig` header on a signed commit, and on GitHub, which marks the pushed commit **Verified** (`git log --show-signature` needs `gpg.ssh.allowedSignersFile` for SSH keys). See [GitHub docs](https://docs.github.com/authentication/managing-commit-signature-verification).
- **DCO**: every commit needs `Signed-off-by` (`git commit -s`). By signing off you certify the [Developer Certificate of Origin](https://developercertificate.org/). We do not use a CLA.
- Add a release-note label (see below).
- **Docs site**: when the change affects what the [docs site](website/docs) documents (a command, flag, config key, output, exit code, install or verify step), update its page in the same PR ([ADR 0045](docs/adr/0045-release-prep-docs.md)); the auditor checks it. Command and flag pages are also checked by `internal/tools/sitedocs`.

### Release-note labels

| Label | Section in release notes |
|---|---|
| `breaking` | ⚠️ Breaking changes |
| `security` | 🔒 Security |
| `affects-results` | 🎯 Changes that affect results (prompts, rules, calibration) |
| `type/feature` | ✨ New |
| `type/bug`, `type/false-positive`, `type/false-negative` | 🐛 Fixes |
| `type/docs` | 📚 Documentation |
| `type/chore` | 🧰 Maintenance |
| `skip-changelog` | hidden |

`affects-results` matters: when prompts, rules or calibration change, users' results and CI baselines can shift.

## Repository rules

Rulesets live in [`.github/rulesets/`](.github/rulesets/) and are applied with `make rulesets` (creates or updates by name), which also applies [`.github/settings/`](.github/settings/): Actions permissions (full-SHA pinning required, only GitHub-owned actions and the allowlist in `actions-selected.json` run), workflow permissions (read-only default token that cannot approve pull requests), immutable releases and the `release` environment (it refuses an environment that can deploy anything but a `v*` tag). Change them by PR, never only in the UI. `make repo-settings-check` reports drift between these files and the live repository without changing anything; `make rulesets` runs it before and after applying. A new third-party action needs its entry in `actions-selected.json`, or its workflow fails to start.

- `main`: PR required, squash only, linear history, no force push or deletion, and all CI jobs green; a branch behind `main` is updated only when it conflicts (ADR 0006 amendment, #494). No bypass actors, not even admins.
- `release-tags`: `v*` tags can never be moved or deleted. `release-tag-creation`: only repository admins can create `v*` tags; the release App joins them once the [ADR 0048](docs/adr/0048-release-train.md) conditions hold.
- `release-branch-writes`: only repository admins can create, push to or delete `release/*` branches. `release-branches`: nobody can force-push them.
- Single-maintainer phase: PRs need 0 approvals and code-owner review is off. With two or more maintainers, raise approvals and turn on `require_code_owner_review` (see [GOVERNANCE.md](GOVERNANCE.md)).

## Releasing

Maintainers only. Versions follow [SemVer](https://semver.org/); pre-releases are `vX.Y.Z-rc.N`. Before 1.0 a minor release may break things and says so under ⚠️ Breaking changes.

The [release train](.github/workflows/release-train.yml) ([ADR 0048](docs/adr/0048-release-train.md)) does the order below, once it is live. **It is not live yet: do not dispatch it before the steps under "Before the train goes live" are done, in order; until then release by hand.** An earlier dispatch would find no key, and before `make rulesets` has run GitHub would create the missing `release-tag` environment without any rule, open to every branch. What an admin does once it is live: finish step 1; run Actions → Release train → Run workflow on `main` with the final version (`v0.14.0`); review, edit and merge the release-prep pull request it opens; approve the `release` environment for the candidate and again for the final version; merge the packages pull request. Two approvals, because the candidate and the final version are two release runs and each publishes. Every refusal says why in the `plan` job and leaves nothing opened or tagged. To resume after a failed or missed run, or to ask what a release waits for, run the workflow again with the same version; do not use "Re-run failed jobs", which repeats a tag job on the old plan without checking the milestone, the reviews and CI again. Before each approval, check that the run's tag is the one you expect and its commit is the merge of the release-prep pull request.

1. Close the milestone: every issue done or moved. The train wants two issues of a maintainer in it, titled `v0.14 release pentest` and `v0.14 architecture review` (the full version for a patch: `v0.14.1 release pentest`; nothing else in the title but an optional `type(scope): ` prefix), closed as completed, and an open milestone for the next version. Each of the two needs a maintainer's comment with the line `Reviewed commit: <full commit ID>`, alone on its line: the commit of `main` the review covered. Name a commit of `main`, not a pull request's head, which a squash merge leaves out of `main`; `git diff <head> <merge commit>` prints nothing when the merge has the reviewed content. The newest such comment counts. After any later change except to README.md and AGENTS.md, the review's own fixes included, review that change and add a new comment, or the train refuses. Run the release pentest ([ADR 0004](docs/adr/0004-pentester-per-release.md)) and the architecture review with its wiki diagram update ([ADR 0005](docs/adr/0005-auditor-architecture-review.md)); a confirmed Critical or High blocks the release. The architecture review records the `internal/redact` `Benchmark*` results (later others) for the release on the wiki Architecture page, so a regression shows as a trend, and asks "Which findings of this version could become automated checks?" ([architecture.md §9](docs/architecture.md#9-fitness-functions)).
2. Release prep, before any tag of the version ([ADR 0045](docs/adr/0045-release-prep-docs.md), #686): the train checks step 1 and the `ci.yml` push run on `main`, then opens one pull request with a drafted README.md, which the maintainer completes. It updates README.md (the release note under the badges, which must start with ``> **[`vX.Y.Z`](https://github.com/Ludocius/creep/releases/tag/vX.Y.Z) is released**`` followed by the date and highlights; the milestone progress badge and the roadmap link move to the next milestone; the release badge is dynamic and needs no edit) and AGENTS.md Current state. In the same step the maintainer or agent updates the wiki (the version's Roadmap row and its `vX.Y-Progress` page) and the project's claude.ai artifact: neither can be written from Actions (the release App's token cannot reach the wiki, the artifact has no CI API), so nothing checks them. The release workflow's `ancestry` job, before any approval, fails a final tag (no `-`) whose commit's README does not start a line with that marker for the tag, and prints the line to write (`.github/scripts/readme-release.sh`); rc tags are not checked. If the version changed what a GIF shows, re-record it in its own pull request before the reviews of step 1 record their commit (the train refuses a GIF changed after it), with `make gifs RELEASE_VERSION=vX.Y.Z` (the version being released, #736): a build from a branch is past the last tag, and `make gifs` stops before recording when the build it would record prints the staleness notice (`website/tapes/notice-check.sh`), so no GIF shows "is not a tagged release". Merging the release-prep pull request before the release candidate keeps the rc and the final tag on one commit (step 5).
   Merging it goes on with the release: when the `ci.yml` push run on the merge commit is green (since #494 a merged tree is first tested there), the train tags the release candidate `vX.Y.Z-rc.1` on that commit. To stop the release, close the pull request unmerged.
3. Approve the `release` environment once per run ([ADR 0044](docs/adr/0044-one-release-approval.md)): `package-token`, `release` and, for a tag without `-`, `package-repos` all wait for it at the same moment, and one approval starts them all; if a run ever asks a second time, stop and open an issue. `release` builds nothing until the preflight succeeded, and `package-repos` reads the App key only after `package-verify` succeeded. The `package-token` preflight mints a one-hour installation token of the maintainer's GitHub App (App ID in the `release` environment variable `PACKAGE_APP_ID`, private key in its secret `PACKAGE_APP_PRIVATE_KEY`; #429) and fails the run before anything is built when the ID or key is missing, or the token is rejected, not an installation token, or without Contents or Pull requests write (#413, v0.8 release review). To rotate the key, on any suspicion: generate a new private key in the App settings, store it with `gh secret set PACKAGE_APP_PRIVATE_KEY --env release`, then delete the old key in the App settings. To check a hand-minted installation token, run `make package-token` (paste it at the prompt or pipe it on stdin; it never reaches argv or the output). Contents write is probed by asking for a branch `creep-token-preflight-never-created` at the all-zero object, which GitHub refuses with 422 "Object does not exist" after its permission check, and Pull requests write by asking for a pull request from `main` into `main`, which GitHub refuses with 422 "No commits between"; nothing is created, and should GitHub ever create the branch or open the pull request, the script deletes or closes it and fails. Both probes rely on GitHub checking the permission before validating the request, which it does not document: after changing the App's permissions, run `make package-token` once with an installation token that lacks each permission and check that it fails. A rate limit is reported as such (re-run later), not as a bad token; the check uses no GNU-only tool, so it also runs on macOS. The environment only accepts `v*` tags, needs the maintainer's approval (admins cannot bypass it) and is the only place release signing credentials are available: the OIDC token that signs with cosign and attests the build. (The Scorecard workflow also gets an OIDC token, only to publish its results.)
4. The [release workflow](.github/workflows/release.yml) checks the tag's ancestry, builds with goreleaser ([`.goreleaser.yaml`](.goreleaser.yaml)), signs `checksums.txt` with cosign keyless, adds an SBOM per archive and a build provenance attestation, uploads a draft, runs the [verification commands](SECURITY.md#verifying-a-release) against it and only then publishes it. Last, for a tag without `-`, it opens a pull request (branch `packages/creep-<tag>`) that moves the in-repo Homebrew cask `Casks/creep.rb` and Scoop manifest `bucket/creep.json` to the release, with a one-hour installation token of the maintainer's GitHub App (installed on this repository only, Contents and Pull requests read and write), minted in the `release` environment after `package-verify` re-checked the published `checksums.txt`; without the App ID or key the `package-token` preflight fails the run before anything is built. The maintainer merges that pull request once its checks, `package-check` included, pass ([ADR 0033](docs/adr/0033-package-managers.md), [ADR 0040](docs/adr/0040-personal-project-move.md)). Notes are generated by category from [`.github/release.yml`](.github/release.yml); anything labelled `affects-results` must be called out, because users' results and baselines will shift.
5. When the candidate's run succeeded, the train checks the published release candidate with the verification commands the README points to (`.github/scripts/release-verify.sh`), then tags the final version on the same commit; repeat step 3.

**By hand.** Until the train is live, an admin does its steps; first, check on both review issues of step 1 that the `Reviewed commit:` line covers the commit to tag, by the same rule. Once live, the train tags only `-rc.1`. When it cannot finish (the candidate needs a fix and so an `-rc.2`, a workflow changed on `main` since the merge and GitHub refuses the App's tag, or the App is unavailable), an admin does the same: a release-prep pull request, a green `ci.yml` push run on its merge commit, `git tag -a v0.1.0-rc.2 -m v0.1.0-rc.2 && git push origin v0.1.0-rc.2`, step 3, the verification commands on the candidate, and the final tag on the same commit.

**A fault found in the candidate.** The train tags the final version as soon as the candidate's Release run and `verify-rc` succeed, without asking. To stop before that, reject the candidate's approval, or reopen the milestone before the candidate's run ends; then an `-rc.2` by hand can still lead to `vX.Y.Z`. Once `vX.Y.Z` is tagged, rejecting its approval publishes nothing but uses up the number, because the tag never moves: fix on `main` and release the next patch.

**Before the train goes live** (ADR 0048). Only admins bypass `release-tag-creation` today. Adding the App to it opens tag creation to every key of the App, the existing `PACKAGE_APP_PRIVATE_KEY` included, so it comes near the end:

1. **Settings.** Run `make rulesets`: it creates the `release-tag` environment, limited to `main`, and gives the App nothing. Then `make repo-settings-check` must report no drift.
2. **Conditions.** All four hold:
   - **Permissions.** App settings → Permissions & events, and the installation's page, show exactly Contents write, Pull requests write and Metadata read, and no Workflows.
   - **Environment check.** `creep update` and `releaseverify` require the certificate's deployment environment (Fulcio extension 1.3.6.1.4.1.57264.1.23) to be `release` (built in [#795](https://github.com/Ludocius/creep/issues/795)).
   - **Review coverage.** The train refuses when anything other than README.md and AGENTS.md changed after the commit that the release pentest and the architecture review covered (built in #795; step 1 says how to record it).
   - **Probe.** Last, because it needs a token but no stored key: mint an installation token of the App on your own machine, from a key that is in no environment. With it in `GH_TOKEN` (never in a command line), run `gh api repos/Ludocius/creep/git/refs -f ref=<ref> -f sha=<sha>` for `refs/heads/app-probe` and `refs/tags/app-probe`, never a `v*` name. `<sha>` is a harmless commit of a maintainer, already in the repository, whose copy of a workflow file differs from `main`'s, such as the head of an open pull request that edits a comment in one. GitHub must refuse both for lack of permission (403 or 404; a 422 proves nothing). Then ask for `refs/heads/app-probe` on `main`'s head: it must work, or the token was the reason for the refusals. Delete it with `gh api -X DELETE repos/Ludocius/creep/git/refs/heads/app-probe`. If GitHub accepts either of the first two, delete what it created, do not add the App, keep tagging by hand and reopen the decision in ADR 0048.
3. **Key.** Only now store the App key in the `release-tag` environment (below). It has no reviewer, so a malicious workflow merged to `main` could read a key stored there earlier. If the train will not go live now, delete the probe's key in the App settings instead.
4. **The App.** A pull request adds it to `.github/rulesets/release-tag-creation.json`, with `TestReleaseTagCreators` and the docs that say it cannot tag. After the merge, run `make rulesets` again.
5. **Dispatch** the train.

**The App key of the train** is the secret `RELEASE_APP_PRIVATE_KEY` of the `release-tag` environment (App ID in its variable `RELEASE_APP_ID`), a private key of the App of `PACKAGE_APP_PRIVATE_KEY`, but not the same key. Never grant the App the Workflows permission (App settings → Permissions: Contents and Pull requests write, Metadata read): without it GitHub should refuse the App a tag on a commit with another `release.yml`, one that could sign without the approval (threat model S15). Rotate both on any suspicion, and on any `v*` tag or release nobody asked for: generate a new key in the App settings, store it with `gh secret set RELEASE_APP_PRIVATE_KEY --env release-tag < key.pem` in Git Bash (PowerShell has no `<`: `cmd /c "gh secret set RELEASE_APP_PRIVATE_KEY --env release-tag < key.pem"`), delete the file, then delete the old key there.

To try the release build without releasing, run the workflow by hand (Actions → Release → Run workflow) or open a PR touching the release files: it builds a snapshot twice, checks the binaries are reproducible, checks the cask and manifest pin the archives in `checksums.txt` and keep the quarantine hook, and tests the ancestry guard, with no secrets, no signature and nothing published.

Tags are immutable (ruleset) and so are published releases (immutable releases are enabled). A mistake means a new version, never a moved tag.

Rulesets cannot enforce "a `v*` tag points to a commit on `main`". The release workflow ([#19](https://github.com/Ludocius/creep/issues/19)) checks ancestry before building and refuses a tag whose commit is not on `main`, the only branch a ruleset makes PR-only with required checks. A `release/*` branch would need such a ruleset first; today's `release/*` rulesets only limit who writes it.

**Hotfix** (patch without shipping unreleased work from `main`). Not available yet: the ancestry guard accepts only `main` until a ruleset in `.github/rulesets/` protects `release/*` like `main` (PR-only, required checks, no force push or deletion), the maintainer applies it with `make rulesets`, and the guard is extended to it. Until then a patch is tagged on `main`. Once it is enabled:

1. Fix on `main` first, through a normal PR.
2. Branch from the release tag: `git switch -c release/v0.1 v0.1.0` (reuse the branch if it exists) and push it.
3. Cherry-pick the squash commit: `git cherry-pick -x -s <sha>`, then push.
4. Tag the patch from that branch: `git tag -a v0.1.1 -m v0.1.1 && git push origin v0.1.1`, then follow Releasing steps 3 to 5. A final patch tag needs the release-prep commit (Releasing step 2) on that branch first, or the README guard fails the run.

## AI-assisted contributions

Welcome. Declare it in the PR template. You are responsible for every line you sign off. Agents should read [AGENTS.md](AGENTS.md).

Model-assisted changes go through the agent loop **developer → tester → pentester → auditor** (details in [AGENTS.md](AGENTS.md#workflow-spec-driven), rationale in [ADR 0002](docs/adr/0002-agent-loop-scope.md)). Developer, tester and auditor share context. The pentester gets no shared context. The pentester runs once per version, over the whole version diff before the release is tagged, and on every pull request from an external contributor ([ADR 0004](docs/adr/0004-pentester-per-release.md)). A confirmed Critical or High from the release pentest blocks the release. The `security-sensitive` label, which only maintainers apply (and, on its own package pull request only, the release App, ADR 0040), marks what the release pentest must cover first. If the auditor sees security impact in an unlabeled change, it asks a maintainer to add the label so the release pentest covers it. Link the tester verdict, the security review (when the pentester ran) and the auditor decision in the PR. A confirmed Critical or High finding blocks the merge. Documentation-only changes run only the auditor (only `*.md` or `docs/`; not code, workflows, settings such as `docs/adr/dependencies.txt`, Makefile, the policy files, GOVERNANCE.md, SECURITY.md or anything under `docs/adr/`, [ADR 0018](docs/adr/0018-docs-only-exclusions.md)). When the Documentation-only box is ticked, the required `docs-only` check fails on any changed path outside that scope. The auditor triages every open finding and adds the follow-up issues to the project board. Changing or removing this loop needs an ADR and maintainer approval. The required `docs-only` check also fails a PR that changes a policy file, the policy guard or AGENTS.md outside its Current state and adds or modifies no ADR.

## Code of Conduct

This project follows the [Contributor Covenant](CODE_OF_CONDUCT.md).
