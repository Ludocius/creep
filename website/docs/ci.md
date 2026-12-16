---
sidebar_position: 7
title: CI and the GitHub Action
description: Run creep on every pull request with the creep GitHub Action, or in any CI system with the exit code.
---

# CI and the GitHub Action

creep works in any CI system: install a verified release, write the policy, run `creep scan` and fail the job on a non-zero [exit code](exit-codes.md). On GitHub, the repository root is a composite Action ([`action.yml`](https://github.com/Ludocius/creep/blob/main/action.yml), [ADR 0023](https://github.com/Ludocius/creep/blob/main/docs/adr/0023-github-action.md)) that does all of it.

## Consent and configuration in CI

Nothing prompts in CI. Consent to send code to an endpoint comes only from the **policy** file named by `CREEP_POLICY`, which the workflow writes outside the repository. `creep doctor` prints the consent key to put there. The model key is the only secret.

```yaml title="policy written by the workflow"
defaults:
  model: { contract: openai, endpoint: "https://<host>/v1", name: "<model>" }
  egress: { allow: ["<host>"] }
consent: ["https://<host>"]
```

## A pull request and main workflow

Copy [`docs/examples/creep-action.yml`](https://github.com/Ludocius/creep/blob/main/docs/examples/creep-action.yml) to `.github/workflows/creep.yml` and replace the placeholders:

```yaml
name: creep
on:
  pull_request: # never pull_request_target: it runs a fork's code with this repository's secrets
  push:
    branches: [main]
permissions: {}
jobs:
  scan:
    if: github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name == github.repository
    runs-on: ubuntu-latest
    timeout-minutes: 150
    permissions:
      contents: read
      security-events: write # upload SARIF to code scanning
      pull-requests: write   # the pull request comment; drop it with comment: "false"
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          fetch-depth: 2 # the merge commit and the base commit, for --changed and the baseline
          persist-credentials: false
      - name: Policy, outside the repository
        run: |
          cat >"$RUNNER_TEMP/creep-policy.yaml" <<'EOF'
          defaults:
            model: { contract: openai, endpoint: "https://<host>/v1", name: "<model>" }
            egress: { allow: ["<host>"] }
          consent: ["https://<host>"]
          EOF
      - uses: Ludocius/creep@<commit SHA of the release tag> # <release tag>
        env:
          CREEP_POLICY: ${{ runner.temp }}/creep-policy.yaml
        with:
          version: <release tag>
          api-key: ${{ secrets.CREEP_API_KEY }}
          baseline: creep-baseline.json # optional; read from the base commit on a pull request
```

Pin the Action by the commit SHA of a release tag and name that tag in `version`; there is no moving `v0` tag.

## What the Action does

1. **Checks the event.** It runs on `pull_request`, `push`, `schedule`, `workflow_dispatch` and `merge_group` and fails on any other. On a pull request from a fork it fails if a model key is present, and otherwise runs without the comment.
2. **Installs a verified creep.** It downloads the release archive for the runner (Linux or macOS, X64 or ARM64; Windows runners are refused) and runs it only after its SHA-256 matches `checksums.txt` and `gh attestation verify` accepts its provenance.
3. **Scans.** On a pull request it scans only the changed files (`--changed`, with `incremental: true`, the default) and reads the baseline from the base commit.
4. **Uploads SARIF** to code scanning and **keeps one pull request comment** with the Markdown report, updated in place.
5. **Decides.** The job fails on every exit code but `0`. Exit `4` fails exactly like `1`, so a pull request that lowers its own budget cannot pass. A file listed `redact_failed` because its redaction would cost too much work was never read: no setting, retry or larger runner admits it, so a person must review that file before the pull request is merged; see [My scan exits 4](troubleshooting.md#my-scan-exits-4).

| Input | Default | Meaning |
|---|---|---|
| `version` | the tag the Action is used at | creep release to install; required when pinned by SHA |
| `api-key` | `""` | passed as `CREEP_API_KEY` to the scan step only |
| `config` | `""` | `--config`; empty reads `CREEP_POLICY`, the user file and `creep.yaml` |
| `mode` | `""` | `pr`, `nightly`, or empty to let creep pick from the event |
| `baseline` | `""` | `--baseline`, relative to `working-directory` |
| `incremental` | `true` | scan only the files a pull request changes |
| `working-directory` | `.` | directory to scan; keep the root when uploading SARIF |
| `upload-sarif` | `true` | needs `security-events: write` |
| `comment` | `true` | needs `pull-requests: write` |
| `github-token` | `${{ github.token }}` | download, attestation, upload and comment |

Outputs: `exit-code`, and `sarif`, `report`, `markdown` when creep wrote them. The input `creep-path` exists only for the Action's own self-test; never set it.

Permissions: `contents: read` always; `security-events: write` for SARIF (and `actions: read` on a private repository); `pull-requests: write` for the comment. Nothing else.

## Other CI systems

```sh
git diff --name-only -z "$BASE_SHA"...HEAD > changed.txt
git show "$BASE_SHA:creep-baseline.json" > "$RUNNER_TEMP/baseline.json"
creep scan --changed changed.txt --baseline "$RUNNER_TEMP/baseline.json"
```

An incremental scan's exit `0` means the listed files are clean, not the repository: keep a full scheduled scan too, with `--mode nightly` in that job, as below.

## Nightly scan with the sandbox

A nightly scan reads the whole repository, and with the sandbox on it also **verifies**: it builds your app offline in a container and runs each proof of concept against it, so a confirmed finding becomes `verified`. Its gate is `gates.nightly` (`verified:high`) and `gates.pr`. A pull request scan never builds or runs anything, even with the sandbox on.

What the sandbox needs:

- **Docker, or rootless Podman**, on the machine or runner. `ubuntu-latest` has Docker.
- **A root `Dockerfile` or compose file** in your repository. creep builds only from it, never from a generated one, with no network (`--network=none`), no build arguments and no secrets.
- **Every image present locally**: your Dockerfile's base images and the few pinned images creep runs itself (a BusyBox runner, and Postgres for apps that need a database). creep never pulls; `creep doctor` lists each missing pinned image with the `docker pull` command for it.
- **`sandbox.enabled: true` in your own config or the policy.** The repository's `creep.yaml` cannot turn it on.

```yaml title=".github/workflows/creep-nightly.yml"
name: creep nightly
on:
  schedule:
    - cron: "17 3 * * *" # every night; creep picks --mode nightly on a schedule event
  workflow_dispatch:
permissions: {}
jobs:
  scan:
    runs-on: ubuntu-latest
    timeout-minutes: 240
    permissions:
      contents: read
      security-events: write
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: false
      - name: Policy, outside the repository
        run: |
          cat >"$RUNNER_TEMP/creep-policy.yaml" <<'EOF'
          defaults:
            model: { contract: openai, endpoint: "https://<host>/v1", name: "<model>" }
            egress: { allow: ["<host>"] }
            sandbox: { enabled: true, runtime: docker }
          consent: ["https://<host>"]
          EOF
      - name: Images the offline build needs, pulled before creep runs
        run: |
          docker pull <each FROM image of your Dockerfile, by digest>
          docker pull <each pinned image that creep doctor lists as missing>
      - uses: Ludocius/creep@<commit SHA of the release tag> # <release tag>
        env:
          CREEP_POLICY: ${{ runner.temp }}/creep-policy.yaml
        with:
          version: <release tag>
          api-key: ${{ secrets.CREEP_API_KEY }}
          mode: nightly # also for workflow_dispatch, which would otherwise be a pr scan
          comment: "false"
```

On your own machine the same settings go in `~/.creep/config.yaml`:

```yaml title="~/.creep/config.yaml"
model:
  preset: claude-code
sandbox:
  enabled: true
  runtime: docker # or podman (rootless)
```

then `creep scan --mode nightly`. If the build cannot run (no runtime, a missing base image, a Dockerfile that would fetch something), the scan still finishes: the report gives the reason, findings stay `probable`, and the nightly gate is read at `probable`, so nothing slips through. A verified finding can be run again with [`creep reproduce`](commands/reproduce.md), and [`creep clean`](commands/clean.md) removes what a killed run left behind.
