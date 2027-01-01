---
title: creep scan
description: Scan the repository in the current directory and write reports to .creep/.
---

# `creep scan`

```text
creep scan [--mode pr|nightly] [--changed <file>] [--baseline <file> [--baseline-write]]
           [--stability <n>] [--stats] [--allow-unfit-model] [--recalibrate]
           [--record | --replay] [--format <format>] [--config <path>]
```

Scans the repository in the current directory: calibrate the model (first run, or `--recalibrate`), discover entry points and sinks, plan, read, verify in a nightly scan with the sandbox enabled, then write the reports to `.creep/` and exit with a code the gate decides. Run it from the repository root. See [Your first scan](../first-scan.md) and [Reading the report](../reading-results.md).

| Flag | Effect on scan |
|---|---|
| [`--mode`](flags.md#--mode) | `pr` (default) or `nightly`: which gate judges the run; only `nightly` verifies |
| [`--changed`](flags.md#--changed) | evaluate only the listed files; the rest are `unchanged` |
| [`--baseline`](flags.md#--baseline) | the gate skips findings a live baseline entry matches |
| [`--baseline-write`](flags.md#--baseline-write) | rewrite the baseline from this complete run |
| [`--stability`](flags.md#--stability) | run discovery and every hypothesis `n` times (1 to 5) |
| [`--stats`](flags.md#--stats) | print phase times, calls, cache hits and tokens |
| [`--allow-unfit-model`](flags.md#--allow-unfit-model) | scan past a failed calibration; findings labeled `unreliable_model` |
| [`--recalibrate`](flags.md#--recalibrate) | calibrate again even if cached |
| [`--record`](flags.md#--record), [`--replay`](flags.md#--replay) | record model responses, or serve only recorded ones |

Before the first model call it prints how many whole files discovery will send. In a terminal, the first send to a new endpoint asks for [consent](../privacy.md#consent); in CI only the policy grants it.

In discovery and the reader, a call to the model that fails for a reason that may pass (the CLI exited with an error or timed out, the connection failed, HTTP `429` or `5xx`) is sent again up to two times, after 2 and 8 seconds. Each try counts against `budget.max_calls` and has its own lines in `egress.log`. When the last try fails too, discovery or the reader stops, stderr says why, and the scan ends incomplete with exit `4`; see [My scan stopped on a failed call](../troubleshooting.md#my-scan-stopped-on-a-failed-call).

**Exit codes:** `0` nothing blocking, `1` gate exceeded, `2` usage, configuration or consent, `3` model, tool canary, calibration or sandbox, `4` incomplete. See [Exit codes and the gate](../exit-codes.md).
