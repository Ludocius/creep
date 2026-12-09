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

**Exit codes:** `0` estimated, `2` usage or configuration, `4` partial estimate.
