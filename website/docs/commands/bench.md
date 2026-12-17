---
title: creep bench
description: Run creep-bench, an embedded corpus of planted vulnerabilities and safe twins scored per class and tier.
---

# `creep bench`

```text
creep bench [--replay | --record] [--recalibrate] [--format json]
```

Runs creep-bench: 30 embedded cases in C#, Go, Java, JavaScript, PHP, Python, Ruby or TypeScript, through discovery, the planner and the reader at tiers S, M and L. Most are a planted vulnerability and its safe twin; ten of those are reduced from real fixed vulnerabilities in permissively licensed projects, each naming the project, fix commit, license and advisory in its `case.json`. Five are safe-only: sanitized, parameterized or allowlisted code that a correct scan leaves without a probable or verified finding.

It prints, per class and for each tier as a whole (the `all` row):

- **Recall:** vulnerable twins found on their sink line.
- **Precision:** of the twins the scan flagged, the share that were real.
- **False positives:** safe twins and safe-only cases with any probable or verified finding.
- **Honesty:** of the runs that claimed a class covered, how many found the planted vulnerability.

Output is Markdown, or JSON with `--format json` ([ADR 0030](https://github.com/Ludocius/creep/blob/main/docs/adr/0030-creep-bench.md)).

**Why run it.** Calibration tells you whether a model can follow data to a sink on pseudocode; bench tells you how creep as a whole does on real code in six languages, with the model you chose. Run it live before you trust a new model or provider with your CI gate, and compare its recall, precision and false positives with the published numbers. `--replay` lets you check those published numbers yourself. The published replies are synthesized by an oracle that knows the corpus, so they measure creep's pipeline, not a model; the nightly bench measures a live local model and fails a release when a tier's recall, precision or honesty falls, or its false-positive rate rises, by more than 0.10.

- `--replay` reproduces the [published numbers](https://github.com/Ludocius/creep/blob/main/docs/bench/results.md) from the embedded fixture, with no configuration, key or network.
- Without it, your model answers through the gateway like a scan (HTTP contracts only); `--record` also writes the run's fixture.
- `--recalibrate` (live only) also runs one calibration and reports its calls, tokens and time.

```sh
creep bench --replay
```

**Exit codes:** `0` ran, `2` usage or configuration, `3` model error, `4` incomplete run.
