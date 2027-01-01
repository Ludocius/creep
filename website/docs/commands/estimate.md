---
title: creep estimate
description: Estimate the calls, tokens, time and cost of a scan, without calling a model.
---

# `creep estimate`

```text
creep estimate [--changed <file>] [--stability <n>] [--price-in <n>] [--price-out <n>]
```

Builds every request a scan of the current directory would send and measures it, per tier S, M and L: calls, cached calls, tokens in and out, and time. With `--price-in` and `--price-out` (per 1M tokens) it also prints a cost; a command model spends your subscription quota, so no cost is computed for it. It also says how many whole files discovery would send and whether calibration is cached ([ADR 0011](https://github.com/Ludocius/creep/blob/main/docs/adr/0011-estimate-and-stats.md)).

- No model call and no network.
- `--changed` and `--stability` estimate the scan they would produce.
- It is bounded by `budget.max_seconds` like a scan; when cut it prints `PARTIAL ESTIMATE` and exits `4`.

**Use it when** you are about to scan a repository for the first time, switch models, or want to know what `--stability 3` would cost before you spend it.

## Example

The demo repository with a command model (no price flags, so no cost), output trimmed:

```sh
creep estimate
```

```output
estimate: no model was called and no connection was opened
walk: 2 files, up to 2 source files go to discovery whole and redacted; 0 paths listed without reading (an ignored, untracked tree counts once)
calibration: not cached: the scan calibrates first, at least 68 calls (~35888 tokens in, ~5m40s at 5s per call, ~12m28s on a local CPU model), included in every tier; the tier it measures is not known yet
tier    calls  cached  tokens in tokens out      time
S          73       0      38583       2920      6m5s
M          73       0      38935       2920      6m5s
L          73       0      39519       2920      6m5s
tier S: cost not computed: the command contract spends your subscription quota (see calls and tokens)
  discovery: 1 calls send 2 whole source files; the reader plans 3 candidates (tripwire only; the model may propose more)
  calls are a lower bound, not a worst case: the scan can make up to 73 retries of invalid replies (1 per uncached call) and a reader call per sink the model proposes in 1 uncached discovery calls; budget.max_calls stops the scan at 500 uncached calls
assumes ~4.5 bytes per token, ~40 output tokens per reply and ~5s per call (a hosted model; a local CPU model measured ~11s), one call at a time; cached calls are served from .creep/cache and cost nothing
a model CLI reports no usage, so the gateway charges budget.max_tokens a token per byte sent and received plus 12288 tokens per call, the tool canary included; the plan and the budget values above count that charge, the token columns do not (#488)
```

The calls include the tool canary a command-model scan sends before calibration. For a command model the token columns are at 4.5 bytes per token, but the budget checks and the `to finish` values use the gateway's charge: a token per byte sent and received plus 12,288 tokens per call for what the CLI adds unseen (its system prompt and reasoning).

The calls are what the scan makes when every reply is valid. Replies already in `.creep/cache` are read as the scan would read them, so the sinks the model proposed and the retries it needed in an earlier run are counted; once a scan has recorded every reply, the estimate matches it call for call. For uncached calls the scan can make more: a retry for each invalid reply, up to two more tries of a failed call, and a reader call for each sink the model proposes, up to `budget.max_calls`.

When a tier would end incomplete for its budget, the estimate prints `to finish, set at least` with each budget key over its limit and the least value that fits, then the alternative of scanning a subdirectory or with `--changed`. Sinks past the tier's step cap get their own line, since no budget reaches them. When tier L reads at tier M's prompt and slice to plan more sinks, its row prints that `reader:` line and, unless it already prints `to finish` advice (which then covers it), in the same form `to read every sink at tier L's own prompt and slice (#545), set at least` with only the keys that must rise for that. See [Sizing the budget for a large repository](../troubleshooting.md#sizing-the-budget-for-a-large-repository).

With an HTTP model, add your provider's prices per 1M tokens, for example `creep estimate --price-in 3 --price-out 15`.

**Exit codes:** `0` estimated, `2` usage or configuration, `4` partial estimate.
