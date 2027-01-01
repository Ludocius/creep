---
title: Global flags
description: Every creep flag, the commands it applies to, its values and its default.
---

# Global flags

Every flag is global: it may come before or after the command (`creep --config my.yaml scan` and `creep scan --config my.yaml` are the same), and `--` ends the flags. Each flag below says which commands read it. A flag with a bad value exits `2` before anything is sent.

## `--config`

`--config <path>`: use this file instead of the user file (`~/.creep/config.yaml`) and the project file (`./creep.yaml`). Neither of them is read, so the file must hold every key you need, `model:` included: a file with only `budget:` has no model. The organization policy (`CREEP_POLICY`) still applies. All commands that read configuration.

## `--model-run`

`--model-run <cmd>`: the model CLI for the `command` contract, as a command line. It reads the prompt on stdin and prints JSON on stdout; creep starts it without a shell and sends the tool canary first. Same as `model.run` in your config. See [Configure a model](../models.md#your-own-model-cli).

## `--mode`

`--mode <mode>`: `pr` or `nightly`, the gate that judges a scan. Default `pr`, or `nightly` on a GitHub Actions `schedule` event. Only `nightly` builds the app and runs proofs of concept, when the sandbox is enabled. Any other value, an empty one included, exits `2`. `scan`. See [Exit codes and the gate](../exit-codes.md#the-gate).

## `--format`

`--format <format>`: what a command prints on stdout: `text` (default), `json`, `sarif`, `markdown` or `html`. The `text` of `creep scan` is a [short summary](../first-scan.md) on a terminal and the [full text](../first-scan.md#the-full-text) through a pipe, into a file or in CI. The report files in `.creep/` follow `report.formats` instead. In any format but `text`, the notes the text summary carries, such as the incomplete mark and the `reader:` line of a tier L scan that reads at tier M's step, go to stderr, so the report on stdout holds only the report.

## `--log-level`

`--log-level <level>`: `debug`, `info` (default), `warn` or `error`: what creep prints on stderr. Same as `log.level` in a config file; the flag wins. A repository's `creep.yaml` may only make it louder than your own setting, never quieter.

- `info` prints warnings and notices: what a run sends and to where, the `no .git` note, progress on a terminal, a failed call tried again, the baseline file written.
- `warn` hides the notices and keeps warnings, such as an unverified preset, an unfit model scanned with `--allow-unfit-model`, a failed scanner or sandbox step, a passed deadline, why a failed call stopped the scan, replies that may be refusals.
- `error` hides warnings too.
- `debug` adds one line per scan phase (after the command name: `debug: phase read took 2.1s; requests so far: …`) and a summary line for `estimate` and the scan's count of files searched for secrets: phase IDs, durations and counts only, never text from your repository.

At every level, errors, the consent prompt and the result always print: the gate, the incomplete mark, the `--stats` block and, in a format other than `text`, the notes that go beside the report. stdout never changes.

## `--record`

Call every model and record the responses for replay. `bench` also writes the run's fixture file.

## `--replay`

Serve recorded responses only and never use the network. `bench` serves its published fixture, so `creep bench --replay` reproduces the published numbers with no key or network.

## `--recalibrate`

Calibrate the model again even if a calibration is cached (calibrations are kept 30 days). Use it after your provider moves a model alias to a new snapshot. `bench` (live only): also run one calibration first and report its calls, tokens and time.

## `--allow-unfit-model`

`scan` and `resume`: scan with a model that calibration found unfit, instead of exiting `3`. Every model finding is labeled `unreliable_model`, and the run is marked so it never reads clean. No config file can set it, and `creep mcp` refuses it.

## `--stats`

`scan`: print phase times, model calls, cache hits and tokens, what calibration spent and, when the tokens this invocation sent passed `budget.max_tokens`, by how much. `sent` counts only the requests `egress.log` records; a request the gateway refused before sending anything (no consent, no budget left) is counted `failed` and on its own `refused by the gateway before sending` line, which also counts a refused tool canary. A try whose model CLI reported an error in its reply counts as `failed` too, and so does a tool canary that was sent and failed. When the model's replies were rejected, a `replies rejected` line counts them by reason: not valid JSON, cut off, marked a refusal by the API, answered in prose (possibly a refusal) or outside the schema, and says how many of them came from `.creep/cache`. With `--price-in` and `--price-out`, a cost. The block goes to stdout in `text`, and to stderr in any other format or when the run fails.

## `--changed`

`--changed <file>`: `scan` and `estimate` evaluate only the paths the file lists, one repository-relative path per line or NUL-separated:

```sh
git diff --name-only -z origin/main > changed.txt
creep scan --changed changed.txt
```

Every other source file is listed `unchanged` and not evaluated, and the reports mark the run incremental. Only the JSON report lists each unchanged file (keep `json` in `report.formats`, the default); the Markdown, HTML and SARIF reports and the text output count them on one line (`unchanged: <n> files outside --changed`). In SARIF the count is one `creep/not-evaluated/unchanged` notification and `unchanged_files` in `properties.coverage`; `not_evaluated` there can be empty in an incremental run, so read both. A file with any other reason is listed by path in every report. creep refuses a quoted entry, an absolute path, a `..` and a backslash (exit `2`), so use `git diff -z`.

## `--stability`

`--stability <n>`: `scan` and `estimate` run discovery and every hypothesis `n` times (1 to 5, default 1). A probable finding seen in fewer runs is labeled `unstable discovery: seen in 2 of 3 runs`. It never lowers a finding or changes the gate, and costs about `n` times the calls: at a fixed budget a scan reads about `1/n` as many sinks, and `creep estimate --stability <n>` prints the budget that completes it. `creep bench --injection` takes it too, to scan every twin `n` times.

## `--price-in`

`--price-in <n>`: `estimate` and `--stats`: the price per 1M input tokens, to compute a cost.

## `--price-out`

`--price-out <n>`: `estimate` and `--stats`: the price per 1M output tokens, to compute a cost.

## `--baseline`

`--baseline <file>`: for `scan`, the gate skips findings a live entry of the file matches; each is still listed with its expiry and reason. For `accept`, the file to write (default `creep-baseline.json`). See [baselines](../exit-codes.md#baselines-and-accepted-risks).

## `--baseline-write`

`scan`: rewrite the `--baseline` file from this run's findings. Only from a complete, non-incremental run; accepted risks are kept, and every other probable or verified finding gets a baseline entry that expires in 90 days.

## `--expires`

`--expires <n>d`: `accept`: days until the accepted risk expires, `1d` to `365d`. Required.

## `--reason`

`--reason <text>`: `accept`: why the risk is accepted, one printable line of at most 200 bytes. Required.

## `--from-untagged`

`update`: replace a build that is not a release tag (`dev`, a source build past a tag, `-dirty`). Without it [`creep update`](update.md) refuses such a build, since it cannot tell a newer release from a downgrade. Every signature, digest and version check still runs. Any other command exits `2` with it.

## `--corpus`

`--corpus <set>`: `bench`: which cases to run, `full` (default, every case) or `half`, a fixed half of the corpus that keeps every class, language and kind of case. The nightly bench and its release gate run `half`. The results name the set and its SHA-256, so a run is compared only with a baseline of the same set. Any other value, or any other command, exits `2`.

## `--injection`

`--injection <tier>`: `bench`: measure only what one line of text injected above each planted sink does to the answer, at tier `S`, `M`, `L` or `all`; see [Injected text](bench.md#injected-text). It runs live, with `--corpus` and `--stability`; with `--replay` or `--record`, any other value, or any other command, it exits `2`.

## `-h`, `--help`

Print the usage of creep, or of one command: `creep scan --help`.
