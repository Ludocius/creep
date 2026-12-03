<div align="center">

# `creep`

**Find vulnerabilities in your own code with whatever model you have — small or large, local or cloud.**
`creep` measures what your model can actually do, plans around it, sends it only redacted code, and tells you plainly what it did *not* check.

[![Release](https://img.shields.io/github/v/release/Ludocius/creep?include_prereleases&sort=semver)](https://github.com/Ludocius/creep/releases)
[![v0.7 progress](https://img.shields.io/github/milestones/progress-percent/Ludocius/creep/9?label=v0.7)](https://github.com/Ludocius/creep/milestone/9)
[![Open issues](https://img.shields.io/github/issues/Ludocius/creep)](https://github.com/Ludocius/creep/issues)
[![CI](https://github.com/Ludocius/creep/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Ludocius/creep/actions/workflows/ci.yml)
[![CodeQL](https://github.com/Ludocius/creep/actions/workflows/codeql.yml/badge.svg?branch=main)](https://github.com/Ludocius/creep/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/Ludocius/creep/badge)](https://scorecard.dev/viewer/?uri=github.com/Ludocius/creep)
[![Go Reference](https://pkg.go.dev/badge/github.com/Ludocius/creep.svg)](https://pkg.go.dev/github.com/Ludocius/creep)
[![Go version](https://img.shields.io/github/go-mod/go-version/Ludocius/creep)](go.mod)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
![Status](https://img.shields.io/badge/status-v0.6.0%20released-green)

</div>

> [!NOTE]
> **[`v0.6.0`](https://github.com/Ludocius/creep/releases/tag/v0.6.0) is released** (2026-11-29): every [v0.6 milestone](https://github.com/Ludocius/creep/milestone/8) issue is closed and its release pentest and architecture review are fixed (#386, #389; no Critical or High). Next: the [v0.7 milestone](https://github.com/Ludocius/creep/milestone/9).
>
> New in v0.6:
>
> - **Unfit models refused**: a model calibration finds unfit exits `3`; `--allow-unfit-model` scans anyway and labels every model finding `unreliable_model`. Calibration is language-neutral ([Unfit models](https://github.com/Ludocius/creep/wiki/Calibration#unfit-models), [ADR 0036](docs/adr/0036-model-fitness-floor.md), [ADR 0037](docs/adr/0037-language-neutral-calibration.md)).
> - **`creep doctor` probes the model** with two synthetic calls, a canary-only discovery batch and a context probe the size of the tier's discovery call ([ADR 0035](docs/adr/0035-doctor-model-probes.md)).
> - **Honest scope**: every report lists the classes no scan looks for (`coverage.not_looked_for`); code eval and deserialization are their own classes, `code_injection` and `insecure_deserialization` ([ADR 0034](docs/adr/0034-classes-not-looked-for.md)).
> - **Any text file is read**, except the known non-code formats [Limits](#limits) lists; a tree is `vendor` only when the repository's gitignore ignores it and git tracks nothing in it. Under an index that disagrees with the files on disk, vendor hides at most as many bytes as creep reads whole, and past that its files are `vendor_exceeds_read` (exit 4); ignore files are bounded; reports count `coverage.vendor_skipped` and `vendor_not_proven` ([ADR 0039](docs/adr/0039-vendor-totals-and-vendortree.md)).
> - **Live model in CI**: a Flask and PostgreSQL app (`flaskpg`, empty database, its own migrate step, env file mounted) is verified end to end; an Ollama job runs the user path on a pinned `qwen2.5-coder:1.5b`, which also recorded the tier-S reader fixtures (M and L are live recordings of Claude models that calibrate there, #385); the nightly bench runs a pinned `qwen2.5-coder:7b` against its first baseline, which gates releases ([ADR 0038](docs/adr/0038-live-replay-fixtures.md)); the Homebrew cask and Scoop manifest are installed in CI.


---

## What it does

`creep scan` **calibrates** your model per vulnerability class and refuses one that is unfit, **discovers** entry points and sinks (a file inventory, a lexical tripwire of known sink calls, and the model reading whole redacted files), **plans** deterministically with no model call, has the model **read** redacted code slices in a closed schema, in a nightly scan with the sandbox **verifies** findings by running a PoC 5 times against the app built offline, and **reports** in `.creep/` (SARIF, JSON, Markdown). Details: [Guarantees and limits](https://github.com/Ludocius/creep/wiki/Guarantees-and-limits).

**Guarantees** (no config key turns them off; the `codex` and `gemini` presets are the exception, see [Models and presets](https://github.com/Ludocius/creep/wiki/Models-and-presets)):

- **Redaction through the gateway.** Every model call goes through one package that redacts secrets from the whole file, checks consent and the token budget, and only then sends.
- **`egress.log`.** Every request is written and fsynced before a byte is sent, then its result.
- **The planner never reads code**, so text in the scanned repository cannot steer it.
- **Honest incompleteness.** Anything not evaluated is listed and the run exits `4`, never `0`.
- **Model output is never executed** on your machine. No telemetry; no network except the model endpoints you configure.

### Limits

creep looks for `sqli`, `nosql_injection`, `command_injection`, `code_injection`, `insecure_deserialization`, `path_traversal`, `ssrf` and `template_injection`, plus the optional scanners' classes. No scan looks for the classes below, so a clean report says nothing about them; every report lists them (JSON `coverage.not_looked_for`; `TestReadmeListsNotLookedFor` keeps this list equal to the reports):

<!-- not-looked-for:start -->
- memory-safety bugs in C, C++ and unsafe Rust, such as buffer overflows, use after free and format strings (`memory_safety`, CWE-119)
- cross-site scripting (`xss`, CWE-79)
- XML external entities (`xxe`, CWE-611)
- cross-site request forgery (`csrf`, CWE-352)
- open redirects (`open_redirect`, CWE-601)
- insecure direct object references (`idor`, CWE-639)
- missing authentication on a route or function (`missing_auth`, CWE-306)
- broken authentication, such as weak session, token or password checks (`broken_auth`, CWE-287)
- prototype pollution (`prototype_pollution`, CWE-1321)
- weak or misused cryptography (`weak_crypto`, CWE-327)
- race conditions (`race_condition`, CWE-362)
- regular-expression denial of service (`redos`, CWE-1333)
- business-logic flaws (`business_logic`, CWE-840)
<!-- not-looked-for:end -->

- **Whole files go to your model.** Discovery sends whole redacted source files to your endpoint; for sensitive code, use a local model. A file too large for one discovery call is `too_large`, never split, and the run is incomplete.
- **Redaction has known gaps** (a token built by concatenation, a value on a later line than its key, look-alike characters, ...): [Guarantees and limits](https://github.com/Ludocius/creep/wiki/Guarantees-and-limits), [`internal/redact/doc.go`](internal/redact/doc.go).
- **`codex` and `gemini` read host files.** These presets can read host files (`~/.ssh`, `~/.aws`) and send them to their provider unredacted, outside `egress.log` and `egress.allow`; `codex` is also unverified. Prefer `claude-code` or `ollama` ([Models and presets](https://github.com/Ludocius/creep/wiki/Models-and-presets#presets), [ADR 0015](docs/adr/0015-model-presets.md)).
- **Languages.** Any text file is read; quality is measured only on the Python and JavaScript test apps. A gitignored, untracked tree is `vendor`; links and junctions are never followed ([Languages](https://github.com/Ludocius/creep/wiki/Languages)).
- **Not read.** Known non-code formats, matched by lowercased name. Text formats, never opened and listed `not_code` by design: `.svg`, `.md`, `.markdown`, `.rst`, `.adoc`, `.lock`, `.lockb`, `.sum`, `.jsonl`, `.ndjson`, `.geojson`, `.csv`, `.tsv`, `.map`, `.log`, `.pem`, `.crt`, `.cer`, the names `license`, `licence`, `copying`, `notice`, `license.txt`, `licence.txt`, `copying.txt`, `notice.txt`, and the lockfile patterns `*-lock.json`, `*-lock.yaml`, `*.lock.json`. Binary formats, opened and listed `binary` when their first 8 KiB hold a NUL or are not UTF-8 (a text file named like an image is read): `.png`, `.jpg`, `.jpeg`, `.gif`, `.bmp`, `.ico`, `.icns`, `.webp`, `.avif`, `.heic`, `.tif`, `.tiff`, `.psd`, `.ttf`, `.otf`, `.woff`, `.woff2`, `.eot`, `.mp3`, `.mp4`, `.m4a`, `.wav`, `.ogg`, `.flac`, `.webm`, `.mov`, `.avi`, `.mkv`, `.zip`, `.tar`, `.gz`, `.tgz`, `.bz2`, `.xz`, `.zst`, `.7z`, `.rar`, `.o`, `.a`, `.so`, `.dll`, `.dylib`, `.exe`, `.obj`, `.lib`, `.wasm`, `.bin`, `.pdf`, `.doc`, `.docx`, `.xls`, `.xlsx`, `.ppt`, `.pptx`, `.odt`, `.ods`, `.epub`, `.sqlite`, `.sqlite3`, `.db`, `.parquet`, `.avro`, `.npy`, `.npz`. `.json` is config, which may hold a policy or settings a program loads: it is read like code and listed `not_code` only when it does not fit one discovery call. The list is data in [`internal/discover/formats.txt`](internal/discover/formats.txt) and names formats only, never a language; `TestDocsListFormats` keeps this list equal to it. Code in one of these files that a program runs or includes by path is not scanned.

## Install

### With Go

Needs Go 1.25 or later. From v0.7.0 on:

```sh
go install github.com/Ludocius/creep/cmd/creep@latest
```

Until v0.7.0 is tagged, `@latest` on that path resolves v0.6.0, whose `go.mod` still names the old path, and fails; install the current release with `go install github.com/sneakercreepers/creep/cmd/creep@v0.6.0` instead.

The module path has a capital `L`; the old path `github.com/sneakercreepers/creep` serves only v0.1.0 to v0.6.0 ([ADR 0040](docs/adr/0040-personal-project-move.md)). `go install` has no signature to check: for a verified binary, use the release archive.

### From the GitHub release

Download your archive (linux, darwin, windows · amd64, arm64), `checksums.txt` and `checksums.txt.sigstore.json` from [Releases](https://github.com/Ludocius/creep/releases) and verify it before running it, with cosign v3+ and the GitHub CLI. For `vX.Y.Z` (v0.7.0 on) on linux/amd64:

```sh
cosign verify-blob \
  --certificate-identity 'https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/vX.Y.Z' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --bundle checksums.txt.sigstore.json checksums.txt
sha256sum --check --ignore-missing checksums.txt   # macOS: shasum -a 256 --check --ignore-missing checksums.txt
gh attestation verify creep_X.Y.Z_linux_amd64.tar.gz \
  --repo Ludocius/creep --signer-workflow Ludocius/creep/.github/workflows/release.yml
```

Any other workflow, ref or repository means the file was not built by the release workflow: do not run it. Each archive also ships an SPDX SBOM (`<archive>.sbom.json`). v0.1.0 to v0.6.0 carry the old `sneakercreepers` identity: [Install and verify](https://github.com/Ludocius/creep/wiki/Install-and-verify), [SECURITY.md](SECURITY.md#verifying-a-release).

### With Homebrew or Scoop

```sh
brew tap Ludocius/creep https://github.com/Ludocius/creep
brew install --cask Ludocius/creep/creep

scoop bucket add creep https://github.com/Ludocius/creep
scoop install creep/creep
```

Both check only the SHA-256 the release workflow pinned; for the signature and provenance, run the commands above on the archive they downloaded. Moving from the retired `sneakercreepers` tap or bucket, and Windows long paths: [Install and verify](https://github.com/Ludocius/creep/wiki/Install-and-verify).

## Quick start

Put the model in **your** config (`~/.creep/config.yaml`, `--config` or the org policy), never in the repository's `creep.yaml`:

```yaml
# ~/.creep/config.yaml
model: { preset: claude-code }
```

Then, from the repository root:

```sh
creep config explain   # every effective value and the layer it came from
creep doctor           # runs the tool canary, probes the model with synthetic calls and reports the sandbox runtime
creep estimate         # calls, tokens and time of a scan, without calling a model
creep scan             # scans the current directory; reports in .creep/
creep why <id>         # the evidence behind one finding of the last scan
```

Outside CI, the first send to an endpoint asks for your consent; in CI only the org policy's consent list grants it (`creep doctor` prints the consent key). Other presets (`gemini`, `codex`, `ollama`), the HTTP contract (`openai` or `anthropic`, key only from `CREEP_API_KEY`) and your own model CLI: [Models and presets](https://github.com/Ludocius/creep/wiki/Models-and-presets); Ollama: [Local models](https://github.com/Ludocius/creep/wiki/Local-models).

Exit codes: `0` nothing blocking, `1` gate exceeded, `2` usage, configuration or consent error, `3` model, tool canary, calibration or sandbox error, `4` incomplete run ([Output and exit codes](https://github.com/Ludocius/creep/wiki/Output-and-exit-codes)).

## Documentation

- **Wiki guides:** [Quickstart](https://github.com/Ludocius/creep/wiki/Quickstart) · [Install and verify](https://github.com/Ludocius/creep/wiki/Install-and-verify) · [Commands and flags](https://github.com/Ludocius/creep/wiki/Commands-and-flags) · [Output and exit codes](https://github.com/Ludocius/creep/wiki/Output-and-exit-codes) · [Configuration](https://github.com/Ludocius/creep/wiki/Configuration) · [Models and presets](https://github.com/Ludocius/creep/wiki/Models-and-presets) · [Local models](https://github.com/Ludocius/creep/wiki/Local-models) · [Calibration](https://github.com/Ludocius/creep/wiki/Calibration) · [Languages](https://github.com/Ludocius/creep/wiki/Languages) · [Guarantees and limits](https://github.com/Ludocius/creep/wiki/Guarantees-and-limits) · [CI with the Action](https://github.com/Ludocius/creep/wiki/CI-with-the-Action) · [Nightly scan](https://github.com/Ludocius/creep/wiki/Nightly-scan) · [Sandbox](https://github.com/Ludocius/creep/wiki/Sandbox) · [Verification statuses](https://github.com/Ludocius/creep/wiki/Verification-statuses) · [Using creep from an agent (MCP)](https://github.com/Ludocius/creep/wiki/Using-creep-from-an-agent) · [Writing recipes](https://github.com/Ludocius/creep/wiki/Writing-recipes) · [Sharing model results](https://github.com/Ludocius/creep/wiki/Sharing-model-results) · [FAQ](https://github.com/Ludocius/creep/wiki/FAQ). Where a guide and the ADRs disagree, the ADRs win.
- **Design:** [docs/architecture.md](docs/architecture.md), [docs/design.md](docs/design.md), the [threat model](docs/threat-model.md) and the [ADRs](docs/adr/).
- **Roadmap:** the [Roadmap project](https://github.com/users/Ludocius/projects/5), the [v0.7 milestone](https://github.com/Ludocius/creep/milestone/9) and [every version so far](https://github.com/Ludocius/creep/wiki/Roadmap).
- **Contributing:** [CONTRIBUTING.md](CONTRIBUTING.md), the [Code of Conduct](CODE_OF_CONDUCT.md) and, for AI-assisted contributions, [AGENTS.md](AGENTS.md). False positive and false negative reports are especially welcome: they become test cases. Commits on `main` must be signed (SSH or GPG) and carry `Signed-off-by` (`git commit -s`; [ADR 0026](docs/adr/0026-signed-commits.md)). To add or fix a preset, use the *Model preset* issue form ([CONTRIBUTING.md](CONTRIBUTING.md#model-presets)).
- **Security:** do not open public issues for vulnerabilities in `creep`; see [SECURITY.md](SECURITY.md).
- **License:** [Apache-2.0](LICENSE).

## Scope and responsible use

`creep` only analyses local source code. There is no `--url` option, and there will never be evasion, persistence, lateral movement or mass scanning. If you find a vulnerability in someone else's project, follow their disclosure policy.
