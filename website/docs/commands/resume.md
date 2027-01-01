---
title: creep resume
description: Continue an interrupted scan with the same settings; finished steps are never sent again.
---

# `creep resume`

```text
creep resume <run> [--allow-unfit-model] [--baseline <file> [--baseline-write]]
```

Continues a scan that stopped before writing its report (killed, or a calibration failure), with the same configuration and flags. `<run>` is the run's folder name in `.creep/runs/` ([ADR 0032](https://github.com/Ludocius/creep/blob/main/docs/adr/0032-resume.md)).

- Finished calls are served from `.creep/cache` and never sent again; the call that was cut is sent again, and `egress.log` lists both attempts.
- A changed config, model, `model.env` value, contract, endpoint, tier, mode, creep version, prompt, file, baseline, `--changed` list, `--stability`, `--recalibrate` or installed recipe is refused with exit `2` before anything is sent.
- Live, `--record` or `--replay` comes from the run.
- The budget and `budget.max_seconds` keep counting what the run already spent.

**Use it when** a long scan was killed (a closed laptop, a CI timeout, Ctrl+C) and you do not want to pay again for the calls it already made. A run that wrote its report has ended and cannot be resumed (exit `2`, "run already ended"): start a new scan.

## Example

A scan killed during calibration, then resumed with its output piped, which prints plain lines instead of the terminal summary (trimmed):

```sh
ls .creep/runs/
creep resume 20261209T152923Z-1ec37171 2>&1 | cat
```

```output
20261209T152923Z-1ec37171
creep resume: run 20261209T152923Z-1ec37171: 20 finished steps are served from .creep; what did not finish is sent again
gate: pr mode (default): gates.pr "probable:critical" (default)
calibration: model "command" · tier L · calibrated 2026-12-09 (seed 1, task set 924ab0b4c353, prompts v2)
findings: 0 verified, 2 probable, 1 discarded, 0 not evaluated
  sink-1  probable  sqli  app.py:15
  sink-3  probable  command_injection  app.py:30
reports: .creep/report.json .creep/report.md .creep/report.sarif
```

**Exit codes:** those of [`creep scan`](scan.md).
