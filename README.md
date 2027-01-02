<div align="center">

# <img src="website/static/img/logo.svg" alt="creep" width="384">

**Find vulnerabilities in your own code with whatever model you have — small or large, local or cloud.**
`creep` measures what your model can actually do, plans around it, sends it only redacted code, and tells you plainly what it did *not* check.

[![Release](https://img.shields.io/github/v/release/Ludocius/creep?include_prereleases&sort=semver)](https://github.com/Ludocius/creep/releases)
[![v0.15 progress](https://img.shields.io/github/milestones/progress-percent/Ludocius/creep/18?label=v0.15)](https://github.com/Ludocius/creep/milestone/18)
[![Open issues](https://img.shields.io/github/issues/Ludocius/creep)](https://github.com/Ludocius/creep/issues)
[![CI](https://github.com/Ludocius/creep/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Ludocius/creep/actions/workflows/ci.yml)
[![CodeQL](https://github.com/Ludocius/creep/actions/workflows/codeql.yml/badge.svg?branch=main)](https://github.com/Ludocius/creep/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/Ludocius/creep/badge)](https://scorecard.dev/viewer/?uri=github.com/Ludocius/creep)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/17516/badge)](https://www.bestpractices.dev/projects/17516)
[![Go Reference](https://pkg.go.dev/badge/github.com/Ludocius/creep.svg)](https://pkg.go.dev/github.com/Ludocius/creep)
[![Go version](https://img.shields.io/github/go-mod/go-version/Ludocius/creep)](go.mod)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Latest stable](https://img.shields.io/github/v/release/Ludocius/creep?sort=semver&label=latest%20stable&color=green)](https://github.com/Ludocius/creep/releases/latest)

</div>

> [!NOTE]
> **[`v0.14.0`](https://github.com/Ludocius/creep/releases/tag/v0.14.0) is released** (2026-12-29). **Your scan results can change, mostly in Kotlin, Scala, Elixir and Ruby:** the lexical tripwire knows 36 more spellings of file, HTTP, shell and SQL calls, such as `File(dir, name).readText()`, `Source.fromFile(`, `File.read!` and `Repo.query!(` (#785), so creep can report sinks it missed before, and may ask your model about more lines, some of them harmless. The tripwire matches text in any language, so other code spelled the same way is affected too. Some spellings are still missed, such as a Kotlin read on a variable (`f.readText()`) or Scala's `cmd.!`; the model can still find them. Prompts and calibration do not change. **Tested on more languages:** the recall corpus grows to 14 small apps in 12 languages (#773), with recorded replies from real models for the ten new ones (#782). **Internal:** the nightly bench skips calibration on a runner too slow for it (#786); a release train that prepares, tags and verifies a release is written but not in use yet (#775). Every change: [v0.14 Progress](https://github.com/Ludocius/creep/wiki/v0.14-Progress).

### See it in two minutes

What creep does and how to use it: install, `doctor`, `estimate`, `scan`, the report, `why`, and what `egress.log` records.

https://github.com/user-attachments/assets/db3a7f26-b582-4652-8848-0f59b64d9989


---

## What it does

`creep scan` **calibrates** your model per vulnerability class and refuses one that is unfit, **discovers** entry points and sinks (a file inventory, a lexical tripwire of known sink calls, and the model reading whole redacted files), **plans** deterministically with no model call, has the model **read** redacted code slices in a closed schema, in a nightly scan with the sandbox **verifies** findings by running a PoC 5 times against the app built offline (only `sqli`, `path_traversal` and `template_injection` have a PoC template; other findings stay `probable`), and **reports** in `.creep/` (SARIF, JSON, Markdown, or HTML with `report.formats: [html]`). Details: [Guarantees and limits](https://github.com/Ludocius/creep/wiki/Guarantees-and-limits).

**Guarantees** (no config key turns them off; the `codex` and `gemini` presets are the exception, see [Models and presets](https://github.com/Ludocius/creep/wiki/Models-and-presets)):

- **Redaction through the gateway.** Every model call goes through one package that redacts secrets from the whole file, checks consent and the token budget, and only then sends.
- **`egress.log`.** Every request is written and fsynced before a byte is sent, then its result.
- **The planner never reads code**, so text in the scanned repository cannot steer it.
- **Honest incompleteness.** What creep could not evaluate is listed with its reason and the run exits `4`, never `0`. Files left out by design (vendor, generated, minified, non-code and binary files, or unchanged ones with `--changed`) are listed or counted with their reason and do not make the run incomplete.
- **Model output is never executed** on your machine. No telemetry; no network except the model endpoints you configure, and GitHub's release hosts when you run `creep update` or set `update.mode`.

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
- **Redaction has known gaps** (a token built by concatenation, a value on a later line than its key, look-alike characters, ...): [Guarantees and limits](https://github.com/Ludocius/creep/wiki/Guarantees-and-limits), [`internal/redact/limits.go`](internal/redact/limits.go).
- **Presets.** Verified with the real CLI: `claude-code`, `codex` (Windows and Linux) and `gemini` (only with an isolated `GEMINI_CLI_HOME`). Unverified: `ollama`. Two reach host files outside redaction, `egress.log` and `egress.allow`: the tools and include directories your `~/.gemini/settings.json` allows let `gemini` read them (`~/.ssh`, `~/.aws`) and send them to its provider, and `codex`'s `apply_patch`, which cannot be switched off, tells whether a host file exists and holds a given line. For untrusted code prefer `claude-code`, or `ollama`, which has no tools (unverified: no local model has passed end to end yet) ([Models and presets](https://github.com/Ludocius/creep/wiki/Models-and-presets#presets), [ADR 0015](docs/adr/0015-model-presets.md)).
- **Languages.** Any text file is read; the tripwire recall gate and replayed real-model answers (kept as given, misses included, so not a quality gate) cover 14 test apps in 12 languages: Python, JavaScript, TypeScript, Go, PHP, Java, Kotlin, Scala, C#, Ruby, Rust and Elixir. A gitignored, untracked tree is `vendor`, listed once as `vendor_tree` under an index that agrees with the working tree; links and junctions are never followed ([Languages](https://github.com/Ludocius/creep/wiki/Languages)).
- **Not read.** Known non-code formats, matched by lowercased name. Text formats, never opened and listed `not_code` by design: `.svg`, `.md`, `.markdown`, `.rst`, `.adoc`, `.lock`, `.lockb`, `.sum`, `.jsonl`, `.ndjson`, `.geojson`, `.csv`, `.tsv`, `.map`, `.log`, `.pem`, `.crt`, `.cer`, the names `license`, `licence`, `copying`, `notice`, `license.txt`, `licence.txt`, `copying.txt`, `notice.txt`, and the lockfile patterns `*-lock.json`, `*-lock.yaml`, `*.lock.json`. Binary formats, opened and listed `binary` when their first 8 KiB hold a NUL or are not UTF-8 (a text file named like an image is read): `.png`, `.jpg`, `.jpeg`, `.gif`, `.bmp`, `.ico`, `.icns`, `.webp`, `.avif`, `.heic`, `.tif`, `.tiff`, `.psd`, `.ttf`, `.otf`, `.woff`, `.woff2`, `.eot`, `.mp3`, `.mp4`, `.m4a`, `.wav`, `.ogg`, `.flac`, `.webm`, `.mov`, `.avi`, `.mkv`, `.zip`, `.tar`, `.gz`, `.tgz`, `.bz2`, `.xz`, `.zst`, `.7z`, `.rar`, `.o`, `.a`, `.so`, `.dll`, `.dylib`, `.exe`, `.obj`, `.lib`, `.wasm`, `.bin`, `.pdf`, `.doc`, `.docx`, `.xls`, `.xlsx`, `.ppt`, `.pptx`, `.odt`, `.ods`, `.epub`, `.sqlite`, `.sqlite3`, `.db`, `.parquet`, `.avro`, `.npy`, `.npz`. `.json` is config, which may hold a policy or settings a program loads: it is read like code and listed `not_code` only when it does not fit one discovery call. The list is data in [`internal/discover/formats.txt`](internal/discover/formats.txt) and names formats only, never a language; `TestDocsListFormats` keeps this list equal to it. Code in one of these files that a program runs or includes by path is not scanned.

## Install

Homebrew (macOS, Linux), Scoop (Windows), `go install`, or a release archive verified with cosign and `gh attestation verify`: every step is on the **[Install](https://ludocius.github.io/creep/install/)** page of the [documentation site](https://ludocius.github.io/creep/). Then check it with `creep version`; `scan`, `doctor` and `version` print a notice when the binary is a source build, has no build date (`go install`) or is over 60 days old, with no network call. `creep update` replaces a release-archive install only after it verifies the release's signature offline; automatic checks are off unless you set `update.mode`.

## Quick start

Put the model in **your** config (`~/.creep/config.yaml`, `--config` or the org policy), never in the repository's `creep.yaml`. A `--config` file replaces `~/.creep/config.yaml` rather than adding to it, so it needs its own `model:`. Where creep keeps its files on each OS: [Troubleshooting](https://ludocius.github.io/creep/troubleshooting/#where-does-creep-keep-its-files).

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

Exit codes: `0` nothing blocking, `1` gate exceeded, `2` usage, configuration or consent error, `3` model, tool canary, calibration or sandbox error, or a stopped `creep update`, `4` incomplete run ([Output and exit codes](https://github.com/Ludocius/creep/wiki/Output-and-exit-codes)).

## Documentation

- **Documentation site:** [ludocius.github.io/creep](https://ludocius.github.io/creep/): what creep is and is not, install, a first scan, models, the report, exit codes, CI, MCP, privacy and every command, with recorded terminal sessions. Built from [`website/`](website/) ([ADR 0042](docs/adr/0042-docs-site-toolchain.md)).
- **Wiki guides:** [Quickstart](https://github.com/Ludocius/creep/wiki/Quickstart) · [Install and verify](https://ludocius.github.io/creep/install/) (site) · [Commands and flags](https://github.com/Ludocius/creep/wiki/Commands-and-flags) · [Output and exit codes](https://github.com/Ludocius/creep/wiki/Output-and-exit-codes) · [Configuration](https://github.com/Ludocius/creep/wiki/Configuration) · [Models and presets](https://github.com/Ludocius/creep/wiki/Models-and-presets) · [Local models](https://github.com/Ludocius/creep/wiki/Local-models) · [Calibration](https://github.com/Ludocius/creep/wiki/Calibration) · [Languages](https://github.com/Ludocius/creep/wiki/Languages) · [Guarantees and limits](https://github.com/Ludocius/creep/wiki/Guarantees-and-limits) · [CI with the Action](https://github.com/Ludocius/creep/wiki/CI-with-the-Action) · [Nightly scan](https://github.com/Ludocius/creep/wiki/Nightly-scan) · [Sandbox](https://github.com/Ludocius/creep/wiki/Sandbox) · [Verification statuses](https://github.com/Ludocius/creep/wiki/Verification-statuses) · [Using creep from an agent (MCP)](https://github.com/Ludocius/creep/wiki/Using-creep-from-an-agent) · [Writing recipes](https://github.com/Ludocius/creep/wiki/Writing-recipes) · [Sharing model results](https://github.com/Ludocius/creep/wiki/Sharing-model-results) · [FAQ](https://github.com/Ludocius/creep/wiki/FAQ). Where a guide and the ADRs disagree, the ADRs win.
- **Design:** [docs/architecture.md](docs/architecture.md), [docs/design.md](docs/design.md), the [threat model](docs/threat-model.md) and the [ADRs](docs/adr/).
- **Roadmap:** the [Roadmap project](https://github.com/users/Ludocius/projects/5), the [v0.15 milestone](https://github.com/Ludocius/creep/milestone/18) and [every version so far](https://github.com/Ludocius/creep/wiki/Roadmap).
- **Contributing:** [CONTRIBUTING.md](CONTRIBUTING.md), the [Code of Conduct](CODE_OF_CONDUCT.md) and, for AI-assisted contributions, [AGENTS.md](AGENTS.md). False positive and false negative reports are especially welcome: they become test cases. Commits on `main` must be signed (SSH or GPG) and carry `Signed-off-by` (`git commit -s`; [ADR 0026](docs/adr/0026-signed-commits.md)). To add or fix a preset, use the *Model preset* issue form ([docs/model-presets.md](docs/model-presets.md)).
- **Security:** do not open public issues for vulnerabilities in `creep`; see [SECURITY.md](SECURITY.md).
- **License:** [Apache-2.0](LICENSE).

## Scope and responsible use

`creep` only analyses local source code. There is no `--url` option, and there will never be evasion, persistence, lateral movement or mass scanning. If you find a vulnerability in someone else's project, follow their disclosure policy.
