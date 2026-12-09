---
title: creep init
description: Write ./creep.yaml with every project setting commented out at its default.
---

# `creep init`

```text
creep init
```

Writes `./creep.yaml` with every setting the project file may hold (gates, budget limits, calibration cache, log level), each commented out at its built-in default with a one-line reason, so the file changes nothing until you edit it. It then prints where the model and the other operator-only settings go: your user file or the policy, never the repository ([ADR 0031](https://github.com/Ludocius/creep/blob/main/docs/adr/0031-creep-init.md)).

- An existing `creep.yaml`, or a link, directory or FIFO at that path, is refused with exit `2` and never overwritten.
- No model call and no network.

The project file may only tighten: stricter gates, lower limits. See [Configure a model](../models.md#where-the-model-setting-goes).

**Exit codes:** `0` written, `2` refused.
