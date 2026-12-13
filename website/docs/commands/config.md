---
title: creep config
description: creep config explain shows every effective configuration value and the layer it came from.
---

# `creep config`

```text
creep config explain [--config <path>] [--mode pr|nightly]
```

`explain` is the only subcommand. It prints a table of every configuration key, its effective value and its source: `default`, the policy, the user file (`~/.creep/config.yaml`), the project file (`./creep.yaml`) or a flag. The last two rows are the scan `mode` and the `gate` that mode applies. With `--config <path>` the source is that file, and neither the user file nor the project file is read. Under the table, a `user file:` line names the full path of the user file creep looked for (on Windows `%USERPROFILE%\.creep\config.yaml`) and whether it was `read`, `absent`, or not read because `--config` replaces it or there is no home directory; with `--format json` it is the last entry, key `user_file`, whose value is the path escaped as in the text output and whose source is that status. Where these files live on each OS: [Where does creep keep its files?](../troubleshooting.md#where-does-creep-keep-its-files)

```sh
creep config explain
```

Use it to check that the model comes from your file and not from the repository, and which gate a scan will use.

The budget keys (`budget.max_tokens`, `budget.max_calls`, `budget.max_seconds`) have fixed defaults sized for a small or medium repository. Raise them in your user file or the policy; the repository's `creep.yaml` may only lower them. `creep estimate` prints the values a large repository needs: see [Sizing the budget for a large repository](../troubleshooting.md#sizing-the-budget-for-a-large-repository). See [Configure a model](../models.md#where-the-model-setting-goes).

**Exit codes:** `0` shown, `2` configuration error (the message names the key and the file).
