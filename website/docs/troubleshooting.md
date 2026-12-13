---
sidebar_position: 10
title: Troubleshooting and FAQ
description: Common errors, what each exit code asks of you, and answers to frequent questions.
---

# Troubleshooting and FAQ

## My scan exits 2 and nothing was sent

A usage, configuration or consent error. The message names the flag, the key or the file. Common causes:

- **Consent declined or missing.** Locally, answer `y` at a terminal; piped input always declines. In CI, add the endpoint printed by `creep doctor` to the policy's `consent` list.
- **The repository's `creep.yaml` tried to set the model, the endpoint, `egress.allow`, the sandbox, the scanners or the report formats, or to loosen a gate or raise a limit.** Move those settings to `~/.creep/config.yaml` or the policy.
- **A bad flag value**, such as `--stability 9` (1 to 5) or an unknown `--mode`.
- **A bad `--changed` list**: use `git diff --name-only -z`; creep refuses quoted names, absolute paths, `..` and backslashes.

## My scan exits 3

The model could not be used:

- `has tools enabled`: the tool canary saw the model CLI create a file or run a command. Turn its tools off, or use a preset.
- `model unfit`: calibration found the model no better than chance. Use a larger model; `--allow-unfit-model` scans anyway and labels every finding `unreliable_model`.
- The model could not be reached: check the endpoint, `egress.allow`, `CREEP_API_KEY` and, for a CLI, that it is installed and signed in. `creep doctor` checks all of it.

## My scan exits 4

The run finished and wrote its report, but did not evaluate everything. The report lists what and why, for example:

- `too_large`: a file did not fit one discovery call at the model's tier. Use a model with a larger tier, or accept the gap.
- `budget`: the token or call budget, or the `budget.max_seconds` deadline (default 7200 s), ran out. The scan prints the three keys and their values; see [Sizing the budget for a large repository](#sizing-the-budget-for-a-large-repository).
- `step_cap`: the tier plans at most 32 (S), 256 (M) or 1024 (L) sinks per run, and no budget raises that. Scan a subdirectory or with `--changed`, or use a model that calibrates to a larger tier.
- `not_regular`: a link or Windows junction that could point outside the repository. creep never follows links.
- A missed discovery canary or a model reply outside the schema: try `--stability`, a larger model, or a larger context for a local model.

## Sizing the budget for a large repository

The default budget (`budget.max_tokens` 2,000,000, `budget.max_calls` 500, `budget.max_seconds` 7200) fits a small or medium repository. It is fixed on purpose: it caps what a scan can spend, and a repository must never be able to raise it by holding more code. On a repository of a thousand files or more, a scan often needs more, and tier L most of all: each sink reserves about 12,000 tokens, so 2M tokens plan at most 167 sinks.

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

Other files are listed `unchanged`. A flow from a changed file into an unchanged one is not evaluated, so keep a full scan too.

## A scan was interrupted

`creep resume <run>`, where `<run>` is the folder name under `.creep/runs/`, continues with the same settings. Finished calls are served from `.creep/` and not sent again; any changed setting, file or model is refused with exit `2` before anything is sent.

## Which files does creep skip?

Known non-code formats (images, archives, Markdown, lockfiles...) are listed but not read, and so is a tree your `.gitignore` ignores and git does not track (`vendor`). Committed code, a committed `vendor/` included, is read like your own.

## Where do I report a bug or a false positive?

False positives and false negatives are welcome as [issues](https://github.com/Ludocius/creep/issues): they become test cases. A vulnerability in creep itself goes through [SECURITY.md](https://github.com/Ludocius/creep/blob/main/SECURITY.md), never a public issue.

More answers on the wiki: [FAQ](https://github.com/Ludocius/creep/wiki/FAQ).
