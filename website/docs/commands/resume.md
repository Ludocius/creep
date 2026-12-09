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

**Exit codes:** those of [`creep scan`](scan.md).
