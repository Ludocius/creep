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
5. **Decides.** The job fails on every exit code but `0`. Exit `4` fails exactly like `1`, so a pull request that lowers its own budget cannot pass.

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

An incremental scan's exit `0` means the listed files are clean, not the repository: keep a full scheduled scan too, with `--mode nightly` in that job. More: [Nightly scan](https://github.com/Ludocius/creep/wiki/Nightly-scan) and [Sandbox](https://github.com/Ludocius/creep/wiki/Sandbox) on the wiki.
