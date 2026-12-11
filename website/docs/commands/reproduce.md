---
title: creep reproduce
description: Run a verified finding's proof of concept again from its bundle, in the sandbox, without a model.
---

# `creep reproduce`

```text
creep reproduce <id>
```

Runs a `verified` finding's proof of concept again from its bundle in `.creep/bundles/`, against a fresh offline build of the app, as many times as the scan did. No model is read, configured or called. It needs `sandbox.enabled` and a usable Docker or rootless Podman ([ADR 0020](https://github.com/Ludocius/creep/blob/main/docs/adr/0020-poc-repetitions-and-bundle.md)).

Only a nightly scan with the sandbox enabled produces verified findings and their bundles; see [Nightly scan with the sandbox](../ci.md#nightly-scan-with-the-sandbox).

**Use it when** you want to see a verified finding fire again with your own eyes, or check that a fix stopped it: before the fix it exits `0` (verified), after a fix that works it exits `1` (verified in none), since the app is built fresh from the code in front of it.

## Example

After a nightly scan reported `sink-2` as `verified`:

```sh
creep reproduce sink-2
```

Without the sandbox turned on in your own configuration it refuses before building anything:

```output
creep reproduce: needs sandbox.enabled: true (user config, --config or CREEP_POLICY), since it builds and runs the app
```

**Exit codes:** `0` verified in at least one run, `1` verified in none, `2` usage or configuration, `3` sandbox error.
