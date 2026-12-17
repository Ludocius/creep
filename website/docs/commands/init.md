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

**Use it when** you want to commit project settings (a stricter gate, a lower budget) for everyone who scans this repository, and want to see every key a project file may hold.

## Example

```sh
creep init
```

```output
creep init: wrote creep.yaml; every setting in it is commented out, so it changes nothing until you edit it.
The model, egress.allow, sandbox, scanners.enabled, report.formats and output.format cannot be set in the project file.
Set them in ~/.creep/config.yaml, a --config file or the policy (CREEP_POLICY), for example:

model:
  preset: claude-code
```

Run it again and it refuses with exit `2`:

```output
creep init: project file "creep.yaml" already exists; it was left unchanged
```

The project file may only tighten: stricter gates, lower limits, a louder `log.level`. See [Configure a model](../models.md#where-the-model-setting-goes).

**Exit codes:** `0` written, `2` refused.
