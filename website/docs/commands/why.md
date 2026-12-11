---
title: creep why
description: Show the evidence behind one finding of the last scan.
---

# `creep why`

```text
creep why <id>
```

Shows the evidence behind finding `<id>` (for example `sink-2`) of the last scan in this directory: status, class, location, confidence, the evidence line ranges and, when set, its stability, suppression or reason. It reads `.creep/` only and calls no model.

```sh
creep why sink-2
```

See [Reading the report](../reading-results.md#check-one-finding).

**Exit codes:** `0` shown, `2` no such finding or no last scan.
