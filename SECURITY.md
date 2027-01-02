# Security Policy

`creep` reads untrusted code and talks to language models, so we expect it to be a target. Thank you for helping keep it safe.

## Reporting a vulnerability

**Do not open a public issue.** Use GitHub's private reporting:
[Report a vulnerability](https://github.com/Ludocius/creep/security/advisories/new)

Please include the version, the configuration (`creep config explain`, with secrets and your home path removed), steps to reproduce and the impact you expect.

## Response targets

These are targets, not guarantees: one maintainer runs the project. If we will miss one, we tell you.

| Step | Target |
|---|---|
| Acknowledge the report | 3 business days |
| Initial assessment | 7 days |
| Fix released — critical | ≤ 7 days |
| Fix released — high | ≤ 30 days |
| Fix released — medium/low | Next minor release |

We publish a GitHub Security Advisory and request a CVE for confirmed vulnerabilities, and credit reporters who want it.

## Supported versions

| Version | Supported |
|---|---|
| Latest minor | ✅ |
| Older | ❌ |

Only the latest minor release is supported: releases are tagged only from `main`, and the Homebrew cask and Scoop manifest hold only the latest version.

## Verifying a release

Releases are built by [`.github/workflows/release.yml`](.github/workflows/release.yml) from a `v*` tag, only in the `release` environment (maintainer approval) and only when the tagged commit is on `main` (a `release/*` branch needs its own ruleset first; see [docs/releasing.md](docs/releasing.md#hotfix)). No signing key exists: the workflow signs with its short-lived GitHub OIDC identity (Sigstore keyless).

Step-by-step install and verification for Linux, macOS and Windows (PowerShell) is on the documentation site's [Install](https://ludocius.github.io/creep/install/) page; this section is the reference it follows.

Each release has:

- `checksums.txt`: the SHA-256 of every archive and SBOM.
- `checksums.txt.sigstore.json`: the cosign bundle (signature, certificate, transparency-log entry) for `checksums.txt`.
- A build provenance attestation (`actions/attest-build-provenance`) for every file listed in `checksums.txt`.
- `<archive>.sbom.json`: an SPDX SBOM per archive.

The workflow runs these commands, and the check `creep update` makes, against its own output and publishes the release only when they pass. For release `vX.Y.Z`, with cosign v3+ and the GitHub CLI:

```sh
cosign verify-blob \
  --certificate-identity 'https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/vX.Y.Z' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --bundle checksums.txt.sigstore.json checksums.txt
sha256sum --check --ignore-missing checksums.txt
gh attestation verify creep_X.Y.Z_linux_amd64.tar.gz \
  --repo Ludocius/creep \
  --signer-workflow Ludocius/creep/.github/workflows/release.yml \
  --source-ref 'refs/tags/vX.Y.Z'
```

### What `creep update` checks

`creep update` ([ADR 0047](docs/adr/0047-release-updates.md)) makes the first two checks itself, offline, against the Sigstore root built into creep. It also requires two things the commands above do not:

- The certificate names the `release` environment, which a job gets only with the maintainer's approval.
- The release is newer than the running one, and the new binary reports the tag it was signed as.

If you already run the latest release, it changes nothing and exits 0. A build that is not a release tag, such as a source build, cannot be compared, so it is refused unless you pass `--from-untagged`; the release still has to verify. If any check fails, it replaces nothing and exits 3; no flag skips the signature. It does not check the build provenance: for that, run `gh attestation verify` on a downloaded archive. It leaves a Homebrew, Scoop or `go install` copy to its own manager. creep contacts GitHub only when you run `creep update` or set `update.mode` in your own configuration; a repository's `creep.yaml` cannot set it. Details: [`creep update`](https://ludocius.github.io/creep/commands/update/).

### Releases before v0.7.0

The commands above are for releases from v0.7.0 on. v0.1.0 to v0.6.0 were built while the repository belonged to the `sneakercreepers` organization, so their certificates and attestations name that owner ([ADR 0040](docs/adr/0040-personal-project-move.md)):

```sh
cosign verify-blob \
  --certificate-identity 'https://github.com/sneakercreepers/creep/.github/workflows/release.yml@refs/tags/vX.Y.Z' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --bundle checksums.txt.sigstore.json checksums.txt
sha256sum --check --ignore-missing checksums.txt
gh attestation verify creep_X.Y.Z_linux_amd64.tar.gz \
  --bundle vX.Y.Z.intoto.jsonl \
  --repo sneakercreepers/creep \
  --signer-workflow sneakercreepers/creep/.github/workflows/release.yml \
  --source-ref 'refs/tags/vX.Y.Z'
```

Their attestations stayed with the old organization, where `gh` does not find them, so this command reads them from a file: download `vX.Y.Z.intoto.jsonl` from [`attestations/`](attestations/) in this repository first. The cosign check needs only the release's own `checksums.txt.sigstore.json`. The organization is kept as an empty placeholder so nobody else can take the name.

### If a check fails

A certificate or attestation naming any other workflow, ref or repository means the file was not built by our release workflow: do not run it, and [report it](#reporting-a-vulnerability).

### Homebrew and Scoop

The Homebrew cask (`Casks/creep.rb`) and the Scoop manifest (`bucket/creep.json`) live in this repository. After a release passes these checks, the release workflow opens a pull request that moves both to it, pinning each archive's SHA-256, and the maintainer merges it once the required `package-check` passes, which re-verifies that release's `checksums.txt` with cosign, binds every URL and SHA-256 in both files to it and installs from them; brew and scoop install what `main` holds. They check only that SHA-256, not the signature or the attestation, so run the commands above on the archive they downloaded if you need that assurance ([ADR 0033](docs/adr/0033-package-managers.md), [ADR 0040](docs/adr/0040-personal-project-move.md)). Each change to those two files on `main` should come from such a pull request for a published tag, with that tag in its title; one that does not is worth reporting.

## Threat model

[docs/threat-model.md](docs/threat-model.md) lists what creep protects, its trust boundaries, the attackers it expects (malicious repository, malicious model, network attacker, malicious recipe or preset, prompt-injected coding agent, local user, malicious contributor or dependency) and the control and test behind each mitigation, with the risks that remain. A report that breaks one of those mitigations is in scope.

## In scope

- Secrets or code leaving the machine despite redaction, or to an address the user did not configure
- A model call, a further try after a failure included, that skips redaction, consent, the token budget or `egress.log`
- Model output or repository text that runs a command on the host, or text from either that reaches the planner
- A key, token or secret printed in a log, an error or a report
- A command model that acts on the host with tools the tool canary should have caught
- Sandbox escape or network egress from the sandbox
- A scan that missed work but exits 0 or reads as complete, or a repository's `creep.yaml` that loosens the user's gates or limits
- A `creep mcp` tool that changes source, writes outside `.creep/`, reads outside the repository or runs a program it should not
- The GitHub Action exposing the user's model key or token, running repository code outside the sandbox, or installing a binary it did not verify
- `creep update` installing a binary our release workflow did not sign, or an older one
- Supply-chain issues in our releases (signatures, provenance, SBOM, the Homebrew cask, the Scoop manifest)

The threat model also lists residual risks: limits we already know and accept. One of those is in scope only when you show an impact worse than the one listed.

## Out of scope

- Vulnerabilities `creep` fails to detect in *your* code — open a *False negative* issue instead
- Findings in third-party scanners (semgrep, osv-scanner, gitleaks) — report them upstream
