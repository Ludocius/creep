---
sidebar_position: 10
title: Troubleshooting and FAQ
description: Common errors, what each exit code asks of you, and answers to frequent questions.
---

# Troubleshooting and FAQ

## My scan exits 2 and nothing was sent

A usage, configuration or consent error. The message names the flag, the key or the file. Common causes:

- **Consent declined or missing.** Locally, answer `y` at a terminal; piped input always declines. In CI, add the endpoint printed by `creep doctor` to the policy's `consent` list.
- **The repository's `creep.yaml` tried to set the model, the endpoint, `egress.allow`, the sandbox, the scanners, the report formats or an `update` key, or to loosen a gate, raise a limit or make `log.level` quieter.** Move those settings to `~/.creep/config.yaml` or the policy.
- **`no model is set` while your user file sets one: you passed `--config`.** A `--config` file replaces `~/.creep/config.yaml` and `./creep.yaml`; it is not layered on them, so a file with only `budget:` has no model. The hint after the error names that `--config` file. Copy the `model:` block into it (see [Where does creep keep its files?](#where-does-creep-keep-its-files)).
- **A bad flag value**, such as `--stability 9` (1 to 5) or an unknown `--mode`.
- **A bad `--changed` list**: use `git diff --name-only -z`; creep refuses quoted names, absolute paths, `..` and backslashes.

## `program "…" not found` for a model CLI

creep looks up `model.run` only in absolute `PATH` entries, never in the current directory, and skips network shares (`\\host\share`) and links to them. A CLI that sits only in the current directory or on a share is reported as not found: install it locally and put its folder on `PATH`, or set `model.run` to its absolute path.

## My scan exits 3

The model could not be used:

- `has tools enabled`: the tool canary saw the model CLI create a file or run a command. Turn its tools off, or use a preset.
- `model unfit`: calibration found the model no better than chance. Use a larger model; `--allow-unfit-model` scans anyway and labels every finding `unreliable_model`.
- The model could not be reached: check the endpoint, `egress.allow`, `CREEP_API_KEY` and, for a CLI, that it is installed and signed in. `creep doctor` checks all of it.

## My scan exits 4

The run finished and wrote its report, but did not evaluate everything. The report lists what and why, for example:

- `too_large`: a file did not fit one discovery call at the model's tier. Use a model with a larger tier, or accept the gap.
- `budget`: the token or call budget, or the `budget.max_seconds` deadline (default 7200 s), ran out. The scan prints the three keys and their values; see [Sizing the budget for a large repository](#sizing-the-budget-for-a-large-repository).
- `send_failed`: a model call failed and stopped discovery or the reader; see [My scan stopped on a failed call](#my-scan-stopped-on-a-failed-call).
- `redact_failed`: creep could not redact a file, so it never sent it. One case is a file whose redaction would cost too much work, counted before it starts: a large file that wakes most secret rules, such as code crafted to stall the scan or a big list of credential names. The same file is refused on every machine, and no setting raises the limit. Files under the limit can still take minutes each, so many of them can use up `budget.max_seconds`; the scan then fails closed with exit 4 and lists the files it did not read. Look at the file yourself: in the Action's pull request mode the job fails, and only a person's review of that file can clear it, since a retry is refused the same way.
- `step_cap`: the tier plans at most 32 (S), 256 (M) or 1024 (L) sinks per run, and no budget raises that. Scan a subdirectory or with `--changed`, or use a model that calibrates to a larger tier.
- `not_regular`: a link or Windows junction that could point outside the repository. creep never follows links.
- A missed discovery canary or a model reply outside the schema: try `--stability`, a larger model, or a larger context for a local model.

## My scan stopped on a failed call

In discovery and the reader, creep sends a call that may work on another try up to three times in all, waiting 2 and then 8 seconds, and says so once per phase (`a model call failed; trying it again`). The tool canary, calibration and PoC calls are sent once; when the canary or calibration fails, the scan exits `3`. If the model CLI failed or timed out, or the endpoint answered `401`, `403` or `429`, that error line also says what to check, and so does `creep doctor`'s. If it still fails, or the failure is one that no retry fixes, discovery or the reader stops, everything left is listed `send_failed`, and stderr says why once per phase:

```output
creep scan: the reader stopped: the model command exited with status 1; creep never shows the CLI's own output, so run the CLI by hand to see why: a usage limit or an expired login are common causes. Once that is fixed, scan again: the finished calls are served from .creep/cache and not sent again
```

- **A model CLI** (`the model command exited with status …`): run the CLI yourself with a short prompt. A usage limit says when it resets, and an expired login asks you to sign in. creep discards the CLI's output because it may repeat your code. `the model command reported an error in its reply` has the same causes: the CLI exited normally but marked its own answer as an error.
- **`the model command ran past model.timeout_seconds`**: the CLI gave no answer in time, and every try may take that long. Raise `model.timeout_seconds` in your user config for a slow model, or run the CLI yourself to see whether it hangs.
- **`the endpoint answered 429`**: a rate or usage limit at the provider. **`401` or `403`**: check `CREEP_API_KEY` and that the account may use the model. **Another status, or a failed connection**: `creep doctor` checks the endpoint.
- **`a model call failed`**: creep refused the call or could not write its log. Run `creep doctor`, and check that the disk is not full and `.creep/` can be written. When another cause is named with `, and egress.log could not be written`, fix both.
- Then run the same `creep scan` again. Calls that finished are served from `.creep/cache`, so only the rest is sent and counted against the budget. A reply that was an error, or not in the model's format, is never served from there: creep asks again. With `--record` every call is sent again, so the line leaves that part out.

## creep says model replies were refusals

```output
creep scan: model replies that were a refusal, or prose that may be one: 4; check that the provider allows security review with this model and account, or choose another model
```

The model declined some requests, or answered in sentences where creep asked for JSON. creep asks once more, as for any invalid reply, and never rewords a request to get past a refusal. A model that refuses part of your code gives uneven coverage: check the provider's usage policy for your account, or use another model. `--stats` counts every rejected reply by reason.

Replies are cached, refusals included, so a second scan gets the same ones without asking. The line then ends with `Served from .creep/cache and not asked again: 4; creep scan --record sends every call again`. Once the provider or the account is fixed, scan with `--record`; it pays for every call again.

## Sizing the budget for a large repository

The default budget (`budget.max_tokens` 2,000,000, `budget.max_calls` 500, `budget.max_seconds` 7200) fits a small or medium repository. It is fixed on purpose: it caps what a scan can spend, and a repository must never be able to raise it by holding more code. On a repository of a thousand files or more, a scan often needs more. The planner counts each sink at what a reader call settles to (about 1,900 tokens at tier S, 2,400 at M and 3,450 at L), so 2M tokens plan up to 580 sinks at tier L, and `budget.max_calls` (500) stops a large, fresh, one-sample tier L scan first. With `--stability`, or after a costly discovery, tier L's tokens can run out before its calls; when its own step would then plan fewer sinks than tier M, tier L reads at tier M's step cost (a smaller prompt and slice) so it plans at least as many sinks as M, and prints a `reader:` line saying so, in the text summary (and in `--stats`), or on stderr beside the report with any `--format` but `text`, and the JSON, SARIF, Markdown and HTML reports record it as the run's `read_tier` (`M`); `creep estimate` prints, as its `to finish` advice does, each budget key that must rise for tier L to read every sink at its own step, with its value now, `budget.max_seconds` included when the deadline would cut those calls. A model CLI such as the `claude-code` preset reports no usage, so the gateway charges each call a token per byte sent and received plus 12,288 tokens for the CLI's own prompt and reasoning: a step costs about 19,600 tokens at tier M and 24,400 at L, so 2M tokens plan 102 sinks at M, and tier L reads at M's step cost to plan as many. Raising `budget.max_tokens` for such a scan is your choice; `creep estimate` prints the value that completes it. The gateway still refuses any call past `budget.max_tokens`.

1. Run `creep estimate` first. When a tier would not finish, it prints the least values that would, for example:

   ```output
   over budget, the scan stops early (budget, exit 4); to finish, set at least budget.max_calls: 1310 (now 500), budget.max_tokens: 12500000 (now 2000000) in your user file (~/.creep/config.yaml) or the policy; the repository's creep.yaml can only lower them. These are lower bounds: leave room for retries
   or scan less: run creep from a subdirectory (its own creep.yaml applies), or scan with --changed
   ```

2. Put those values, with some headroom, in your user file (or the organization policy), never in the repository's `creep.yaml`, which can only lower them:

   ```yaml title="~/.creep/config.yaml"
   budget:
     max_calls: 1600
     max_tokens: 15000000
     max_seconds: 14400
   ```

   `--config <file>` replaces both the user file and the repository's `creep.yaml` (the organization policy still applies), so a separate budget file must hold the model settings too. `creep config explain` shows which file each value came from. If the repository's `creep.yaml` lowered a key, neither your user file nor the policy's `defaults` can raise it, since both apply before `creep.yaml`: the estimate and the scan say so, and you raise it in that `creep.yaml` or pass `--config`.

3. The estimated calls are a lower bound: a retry per invalid reply, and a reader call per sink the model proposes in an uncached discovery call, come on top. After a first scan, `creep estimate` reads the recorded replies in `.creep/cache` and its figures come close to the real run.

4. If the numbers are too large to pay for, scan less instead: run creep from a subdirectory (a service or module; that directory's own `creep.yaml` applies), or scan only what changed with `--changed`. Sinks past the tier's step cap (`step_cap`) need this too: no budget reaches them.

## creep says it may be out of date

`creep scan`, `doctor` and `version` print `notice: ... newer releases may exist` when the binary is not a release (a `dev` or source build), carries no build date (installed with `go install`), or is more than 60 days old. creep makes no network call to find out: it compares its own build date with your clock. Check the [releases page](https://github.com/Ludocius/creep/releases) and update the way you [installed](install.md) it, for example `brew upgrade --cask Ludocius/creep/creep`, `scoop update creep` or `go install github.com/Ludocius/creep/cmd/creep@latest`. The notice never changes the exit code; `--log-level warn` or `log.level: warn` in `~/.creep/config.yaml` hides it. Results from an old binary miss the fixes and checks of newer releases.

A release-archive install can run [`creep update`](commands/update.md), which verifies the new release before it replaces anything. To be told when a release is out, set `update.mode: notify` in `~/.creep/config.yaml`; that check goes to GitHub at most once a week and never in CI.

## `creep update` exits 3

Nothing was replaced; the line before `nothing was replaced` says why, and `egress.log` in `creep/update/` under your user cache folder lists each request.

- **installed by Homebrew, Scoop or go install**: run the command it prints.
- **not a release tag**: a `dev` or source build; pass `--from-untagged` if you mean to replace it.
- **not private to this user**: the binary, its folder or a folder above it is a link, someone else's, or writable by others (`chmod go-w`, or reinstall in a folder you own, such as `~/.local/bin`).
- **signature not verified** or **release refused**: the download did not match what the release workflow signed. Do not install it by hand; report it as in [SECURITY.md](https://github.com/Ludocius/creep/blob/main/SECURITY.md).
- **older than this build**: the latest release is older than yours; creep never downgrades.
- A network error: creep reaches only `api.github.com`, `github.com` and GitHub's download hosts, with no proxy.

## Do I need Docker?

No. Docker or rootless Podman is needed only to **verify** findings in a nightly scan (`sandbox: { enabled: true }` in your config) and for `creep reproduce`. Without it, every finding the model confirms is `probable`. `creep clean` removes anything a killed run left behind. Setup, a scheduled workflow and the sandbox config: [Nightly scan with the sandbox](ci.md#nightly-scan-with-the-sandbox).

## Does creep run my code?

Only in the sandbox, only in a nightly scan, and only when you enabled it in your own configuration: the repository's `creep.yaml` cannot. The app is built offline and runs on an internal network with no published port. Model output is never executed.

## Two scans of the same code found different things

A live model can propose different paths on each run. `--stability 3` sends every discovery batch and hypothesis three times and labels a finding seen in fewer runs. `--record` and `--replay` make repeated runs identical.

## Calibration takes long

The first scan with a model runs 64 task calls plus probes. On a small local model on a CPU that is several minutes; on a hosted model, seconds per call. It is cached for 30 days (`calibration.cache_days`); `creep estimate` shows the expected calls first.

## How do I scan only what changed?

```sh
git diff --name-only -z origin/main > changed.txt
creep scan --changed changed.txt
```

Other files are `unchanged`: the JSON report lists them, and the other reports and the text output count them on one line. A flow from a changed file into an unchanged one is not evaluated, so keep a full scan too.

## A scan was interrupted

`creep resume <run>`, where `<run>` is the folder name under `.creep/runs/`, continues with the same settings. Finished calls are served from `.creep/` and not sent again; any changed setting, file or model is refused with exit `2` before anything is sent.

## Which files does creep skip?

Known non-code formats (images, archives, Markdown, lockfiles...) are listed but not read, and so is a tree your `.gitignore` ignores and git does not track (`vendor`; under a git index that agrees with the working tree it is listed once by its directory as `vendor_tree`, without being walked). Committed code, a committed `vendor/` included, is read like your own.

## Where does creep keep its files?

In three folders outside the repository, and they are not the same folder. Your config file and installed recipes sit in `.creep/` under your **home directory** (Go's `os.UserHomeDir`). Consent answers and the key that signs creep's state sit in `creep/` under your **user configuration directory** (`os.UserConfigDir`), and calibrations in `creep/` under your **user cache directory** (`os.UserCacheDir`). Everything about one repository goes to `.creep/` in that repository.

| What | Linux | macOS | Windows |
|---|---|---|---|
| User config file (read only, never created) | `~/.creep/config.yaml` | `~/.creep/config.yaml` | `%USERPROFILE%\.creep\config.yaml` |
| Recipe store and its `creep.lock` ([`creep recipe add`](commands/recipe.md)) | `~/.creep/recipes/` | `~/.creep/recipes/` | `%USERPROFILE%\.creep\recipes\` |
| Consent answers, `consent.json` ([Privacy](privacy.md#consent)) | `$XDG_CONFIG_HOME/creep/`, else `~/.config/creep/` | `~/Library/Application Support/creep/` | `%APPDATA%\creep\` |
| State key, `state.key` (mode `0600`, created on first use) | same folder as `consent.json` | same folder as `consent.json` | same folder as `consent.json` |
| First-use marker, `welcome` (empty; the banner shows again only without this file, `consent.json` and a config file) | same folder as `consent.json` | same folder as `consent.json` | same folder as `consent.json` |
| Calibrations and stability records | `$XDG_CACHE_HOME/creep/`, else `~/.cache/creep/` | `~/Library/Caches/creep/` | `%LOCALAPPDATA%\creep\` |
| Working folder of each model CLI call (presets, `contract: command`), removed after the call | `model/run-*` in the cache folder above | same | same |
| [`creep update`](commands/update.md): its `egress.log` and the time of the last update check | `update/` in the cache folder above | same | same |
| Organization policy | the absolute path in `CREEP_POLICY` | same | same |
| Project file | `./creep.yaml` in the scanned repository | same | same |
| Reports, runs (`egress.log`, payloads), call cache, reproduction bundles | `./.creep/` in the scanned repository | same | same |
| Baseline of accepted risks ([`creep accept`](commands/accept.md)) | `./creep-baseline.json`, or `--baseline <file>` | same | same |

`~` is `$HOME`. On Windows `%USERPROFILE%` is usually `C:\Users\<you>`, `%APPDATA%` is `C:\Users\<you>\AppData\Roaming` and `%LOCALAPPDATA%` is `C:\Users\<you>\AppData\Local`. The user config file does not follow `XDG_CONFIG_HOME`: it is always `.creep/config.yaml` under the home directory. `creep config explain` ends with a `user file:` line that names the full path it looked for and whether it was read, absent or not read (`--config`, or no home directory).

- **No home directory** (some CI containers): no user config file is read and no recipe is read or installed; pass `--config` or set `CREEP_POLICY`.
- **No user configuration directory**: consent answers are kept for that run only, and `creep scan` stops because it cannot create its state key.
- **`--config <file>` replaces the user file and the project file; it does not layer on them.** Neither `~/.creep/config.yaml` nor `./creep.yaml` is read, and every key the `--config` file leaves out takes the policy's `defaults` or the built-in default, `model` included. This is deliberate: a CI job pins one reviewed file and ignores whatever the runner's home directory or the checked-out repository holds. The policy (`CREEP_POLICY`) and flags still apply: the file sits between the policy's `defaults` and the flags, and the policy's `locked` and `limits` still bind. `creep config explain --config <file>` shows the result.

## Where do I report a bug or a false positive?

False positives and false negatives are welcome as [issues](https://github.com/Ludocius/creep/issues): they become test cases. A vulnerability in creep itself goes through [SECURITY.md](https://github.com/Ludocius/creep/blob/main/SECURITY.md), never a public issue.

More answers on the wiki: [FAQ](https://github.com/Ludocius/creep/wiki/FAQ).
