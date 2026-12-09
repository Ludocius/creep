---
title: creep config
description: creep config explain shows every effective configuration value and the layer it came from.
---

# `creep config`

```text
creep config explain [--config <path>] [--mode pr|nightly]
```

`explain` is the only subcommand. It prints a table of every configuration key, its effective value and its source: `default`, the policy, the user file (`~/.creep/config.yaml`), the project file (`./creep.yaml`) or a flag. The last two rows are the scan `mode` and the `gate` that mode applies.

```sh
creep config explain
```

Use it to check that the model comes from your file and not from the repository, and which gate a scan will use. See [Configure a model](../models.md#where-the-model-setting-goes).

**Exit codes:** `0` shown, `2` configuration error (the message names the key and the file).
