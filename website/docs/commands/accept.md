---
title: creep accept
description: Record a finding of the last scan as an accepted risk, with an expiry and a reason, in the baseline file.
---

# `creep accept`

```text
creep accept <id> --expires <n>d --reason "<text>" [--baseline <file>]
```

Records a `probable` or `verified` finding of the last scan as an **accepted risk** in the baseline file (`creep-baseline.json`, or `--baseline <file>`). Both `--expires` (`1d` to `365d`) and `--reason` (one printable line, at most 200 bytes) are required ([ADR 0022](https://github.com/Ludocius/creep/blob/main/docs/adr/0022-baseline-and-accepted-risks.md)).

```sh
creep accept sink-2 --expires 30d --reason "admin-only tool, fix tracked in #12"
creep scan --baseline creep-baseline.json
```

A scan with `--baseline` lists the finding as suppressed, with its expiry and reason, and the gate skips it. When the entry expires it stops suppressing. Editing the sink line, moving the file or a class change makes the finding new.

Commit the baseline file, and in a pull request read it from the base commit so a pull request cannot accept its own finding. See [baselines](../exit-codes.md#baselines-and-accepted-risks).

**Exit codes:** `0` recorded, `2` refused (unknown or not acceptable finding, bad expiry or reason, unsafe baseline file).
