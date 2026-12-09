---
title: creep bench
description: Run creep-bench, an embedded corpus of planted vulnerabilities and safe twins scored per class and tier.
---

# `creep bench`

```text
creep bench [--replay | --record] [--recalibrate] [--format json]
```

Runs creep-bench: 12 embedded cases, each a planted vulnerability and its safe twin in Go, Java, JavaScript, PHP, Python or Ruby, through discovery, the planner and the reader at tiers S, M and L. It prints recall, false positives and honesty (of the runs that claimed a class covered, how many found the planted vulnerability) per class, as Markdown or with `--format json` ([ADR 0030](https://github.com/Ludocius/creep/blob/main/docs/adr/0030-creep-bench.md)).

**Why run it.** Calibration tells you whether a model can follow data to a sink on pseudocode; bench tells you how creep as a whole does on real code in six languages, with the model you chose. Run it live before you trust a new model or provider with your CI gate, and compare its recall and false positives with the published numbers. `--replay` lets you check those published numbers yourself.

- `--replay` reproduces the [published numbers](https://github.com/Ludocius/creep/blob/main/docs/bench/results.md) from the embedded fixture, with no configuration, key or network.
- Without it, your model answers through the gateway like a scan (HTTP contracts only); `--record` also writes the run's fixture.
- `--recalibrate` (live only) also runs one calibration and reports its calls, tokens and time.

```sh
creep bench --replay
```

**Exit codes:** `0` ran, `2` usage or configuration, `3` model error, `4` incomplete run.
