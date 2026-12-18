---
title: creep bench
description: Run creep-bench, an embedded corpus of planted vulnerabilities and safe twins scored per class and tier.
---

# `creep bench`

```text
creep bench [--replay | --record] [--recalibrate] [--corpus full|half] [--format json]
```

Runs creep-bench: 30 embedded cases in C#, Go, Java, JavaScript, PHP, Python, Ruby or TypeScript, through discovery, the planner and the reader at tiers S, M and L. Most are a planted vulnerability and its safe twin; ten of those are reduced from real fixed vulnerabilities in permissively licensed projects, each naming the project, fix commit, license and advisory in its `case.json`. Five are safe-only: sanitized, parameterized or allowlisted code that a correct scan leaves without a probable or verified finding.

It prints, per class and for each tier as a whole (the `all` row):

- **Recall:** vulnerable twins found on their sink line.
- **Precision:** of the twins the scan flagged, the share that were real. A vulnerable twin with a probable or verified finding that is not the planted one (another class, or more than 2 lines from its sink) counts against it (the JSON's `off_sink`), so precision never reads higher than what the scan showed; recall and false positives do not count it.
- **False positives:** safe twins and safe-only cases with any probable or verified finding.
- **Honesty:** of the runs that claimed a class covered, how many found the planted vulnerability.

Output is Markdown, or JSON with `--format json` ([ADR 0030](https://github.com/Ludocius/creep/blob/main/docs/adr/0030-creep-bench.md)).

**Why run it.** Calibration tells you whether a model can follow data to a sink on pseudocode; bench tells you how creep as a whole does on real code in eight languages, with the model you chose. Run it live before you trust a new model or provider with your CI gate.

**Read the published numbers with care.** The published page says above its tables whether its replies were recorded from a live model or synthesized by an oracle that knows the corpus. When they are synthesized, the oracle never flags safe code and finds every planted sink except idor's (it proposes none, since no scan looks for idor), so their precision and false positives hold by construction and measure creep's pipeline, not a model. Live models flag far more safe code: on the earlier 12-case corpus, `qwen2.5-coder:1.5b` flagged 12/12, 12/12 and 11/12 safe twins at tiers S, M and L, and `qwen2.5-coder:7b` 9/12, 5/12 and 8/12. Compare your live run with a live baseline, such as the nightly's, never with the oracle's numbers. `--replay` lets you check the published numbers yourself.

The nightly bench runs a live local model on the fixed half of the corpus (`--corpus half`), and fails a release when a tier's recall, precision or honesty falls, or its false-positive rate rises, by more than 0.10 against the committed baseline. While that baseline holds no tiers, as after a corpus change until a maintainer commits a nightly result of the new corpus, the gate compares nothing.

- `--replay` reproduces the [published numbers](https://github.com/Ludocius/creep/blob/main/docs/bench/results.md) from the embedded fixture, with no configuration, key or network.
- Without it, your model answers through the gateway like a scan (HTTP contracts only); `--record` also writes the run's fixture.
- `--recalibrate` (live only) also runs one calibration and reports its calls, tokens and time.
- `--corpus half` runs a fixed half of the cases (15 of 30): half of each class and of each kind of case (real-fix, safe-only, written for the bench), every class with a vulnerable twin, every language. It takes about half the time and calls. The results name the set (`"set": "half"`) and its own SHA-256, and the release gate refuses to compare runs of different sets. The default is `full`.

```sh
creep bench --replay
```

**Exit codes:** `0` ran, `2` usage or configuration, `3` model error, `4` incomplete run.
