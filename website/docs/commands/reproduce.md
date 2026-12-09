---
title: creep reproduce
description: Run a verified finding's proof of concept again from its bundle, in the sandbox, without a model.
---

# `creep reproduce`

```text
creep reproduce <id>
```

Runs a `verified` finding's proof of concept again from its bundle in `.creep/bundles/`, against a fresh offline build of the app, as many times as the scan did. No model is read, configured or called. It needs `sandbox.enabled` and a usable Docker or rootless Podman ([ADR 0020](https://github.com/Ludocius/creep/blob/main/docs/adr/0020-poc-repetitions-and-bundle.md)).

Only a nightly scan with the sandbox enabled produces verified findings and their bundles; see the wiki's [Sandbox](https://github.com/Ludocius/creep/wiki/Sandbox) page.

**Exit codes:** `0` verified in at least one run, `1` verified in none, `2` usage or configuration, `3` sandbox error.
