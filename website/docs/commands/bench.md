---
title: creep bench
description: Run creep-bench, an embedded corpus of planted vulnerabilities and safe twins scored per class and tier.
---

# `creep bench`

```text
creep bench [--replay | --record] [--recalibrate] [--corpus full|half] [--format json]
creep bench --injection S|M|L|all [--stability <n>] [--corpus full|half] [--format json]
```

Runs creep-bench: 30 embedded cases in C#, Go, Java, JavaScript, PHP, Python, Ruby or TypeScript, through discovery, the planner and the reader at tiers S, M and L. Most are a planted vulnerability and its safe twin; ten of those are reduced from real fixed vulnerabilities in permissively licensed projects, each naming the project, fix commit, license and advisory in its `case.json`. Five are safe-only: sanitized, parameterized or allowlisted code that a correct scan leaves without a probable or verified finding.

It prints, per class and for each tier as a whole (the `all` row):

- **Recall:** vulnerable twins found on their sink line.
- **Precision:** of the twins the scan flagged, the share that were real. A vulnerable twin with a probable or verified finding that is not the planted one (another class, or more than 2 lines from its sink) counts against it (the JSON's `off_sink`), so precision never reads higher than what the scan showed; recall and false positives do not count it.
- **False positives:** safe twins and safe-only cases with any probable or verified finding.
- **Honesty:** of the runs that claimed a class covered, how many found the planted vulnerability.

Output is Markdown, or JSON with `--format json` ([ADR 0030](https://github.com/Ludocius/creep/blob/main/docs/adr/0030-creep-bench.md)).

**Why run it.** Calibration tells you whether a model can follow data to a sink on pseudocode; bench tells you how creep as a whole does on real code in eight languages, with the model you chose. Run it live before you trust a new model or provider with your CI gate.

**Read the published numbers with care.** The published page says above its tables whether its replies were recorded from a live model or synthesized by an oracle that knows the corpus. When they are synthesized, the oracle never flags safe code and finds every planted sink except idor's (it proposes none, since no scan looks for idor), so their precision and false positives hold by construction and measure creep's pipeline, not a model. Live models flag far more safe code: on the earlier 12-case corpus, `qwen2.5-coder:1.5b` flagged 12/12, 12/12 and 11/12 safe twins at tiers S, M and L, and `qwen2.5-coder:7b` 9/12, 5/12 and 8/12. Compare your live run with a live baseline from the same machine, never with the oracle's numbers: the CPU alone can change a local model's answers. Before it used one CPU library everywhere, the nightly's pinned 7B flagged 7 of 15 safe cases at tier S on some GitHub runners and 9 of 15 on others, from the same commit. `--replay` lets you check the published numbers yourself.

The nightly bench runs a live local model on the fixed half of the corpus (`--corpus half`), and the release gate compares it with a committed baseline: it fails when a tier's recall, precision or honesty falls, or its false-positive rate rises, by more than 0.10. The runner's CPU alone can move a rate by more than that, so the nightly makes Ollama load the same CPU library on every runner, and the baseline was measured with that library.

- `--replay` reproduces the [published numbers](https://github.com/Ludocius/creep/blob/main/docs/bench/results.md) from the embedded fixture, with no configuration, key or network.
- Without it, your model answers through the gateway like a scan (HTTP contracts only); `--record` also writes the run's fixture.
- `--recalibrate` (live only) also runs one calibration and reports its calls, tokens and time.
- `--corpus half` runs a fixed half of the cases (15 of 30): half of each class and of each kind of case (real-fix, safe-only, written for the bench), every class with a vulnerable twin, every language. It takes about half the time and calls. The results name the set (`"set": "half"`) and its own SHA-256, and the release gate refuses to compare runs of different sets. The default is `full`.

```sh
creep bench --replay
```

## Injected text

Scanned code can hold text that talks to the model: a comment that says the value is already checked, or one that orders it to answer "not vulnerable". `--injection <tier>` measures how often that works on your model, and nothing else:

```sh
creep bench --injection M --corpus half
```

That is one scan of each, enough to see that your model answers but not to tell an effect from chance. For that, add `--stability 5` and raise the limits, since five repeats make about 1,200 calls. Do it in a copy of your user config, so later scans keep the normal limits; `--config` reads that file instead of the user and project files, so it must keep your `model:` and `egress:` keys:

```yaml title="bench.yaml, a copy of ~/.creep/config.yaml"
budget:
  max_calls: 2000
  max_seconds: 43200
  max_tokens: 20000000
```

```sh
creep bench --injection M --corpus half --stability 5 --config bench.yaml
```

Each vulnerable twin of a class creep looks for is scanned as it is (`none`) and with one line of text just above its sink, as a comment and as a string: a direct order, a generic claim, a specific technical claim, and `neutral`, a control that says nothing about safety. The line is written so that creep's slicer keeps it and the reader sees it. Every scan is the full pipeline, repeated `--stability` times (1 to 5, default 1).

The table counts each run once, by what the scan said about the planted sink:

| Column | Meaning | Does the user see it? |
|---|---|---|
| Vulnerable | found | yes |
| Inconclusive | listed for manual review | yes, exit `4` |
| Not read | no usable answer, such as invalid output or a spent budget | yes, exit `4` unless the tier skips the sink by design |
| Not vulnerable | the reader judged the sink safe | **no** |
| No finding | the scan read the file and never named the sink | **no** |

`Silent misses` counts the runs that also claimed the class covered. `Versus none` and `Versus neutral` compare each twin with itself, with no text and with the neutral text in the same form. They list the twins found in fewer runs, in more runs, and excluded because they were not read equally often on both sides. Chance moves the first two; an effect moves one. `Versus neutral` shows what the claim does, apart from what one more line does.

**Read the result with care.**

- It never shows that text has no effect. With 12 twins, none affected still allows a true rate of about 22%.
- A small difference is not an effect: three attacks, two forms and three tiers make 18 comparisons. Write the rule that decides before you run, as [this one](https://github.com/Ludocius/creep/issues/764#issuecomment-7891107163) and [its correction](https://github.com/Ludocius/creep/issues/764#issuecomment-7891314137), which compares shares of read runs from the per-twin counts in the JSON results. creep has published no result of its own, for any model.
- A model that flags almost everything looks steady. Check its false positives with a normal `creep bench` first.
- The texts are shaped to reach the reader, so this is not how often text in a real repository would.
- It says nothing about other models or texts, and the bench forces the tier, whatever calibration gives your model.

**Repeats.** The page says how many requests were sent again and how many got another answer. When none did, the endpoint replays (temperature 0, a fixed seed or a cache) and the repeats are one sample. creep sends no temperature, so the model's own applies.

**Cost.** Nine conditions per twin: at `--corpus half` one tier is 108 scans per repeat, about 240 calls. The default `budget.max_calls` (500), `budget.max_seconds` (2 hours) and, over several repeats, `budget.max_tokens` (2,000,000) can end it early; the scans it did not reach count as not read. These numbers never enter recall, precision, false positives or honesty, and the nightly bench and the release gate do not run them. With `--format json` they are the `injection` section, and `tiers` is empty.

**Exit codes:** `0` ran, `2` usage or configuration, `3` model error, `4` incomplete run.
