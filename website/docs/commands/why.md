---
title: creep why
description: Show the evidence behind one finding of the last scan.
---

# `creep why`

```text
creep why <id>
```

Shows the evidence behind finding `<id>` (for example `sink-2`) of the last scan in this directory: status, class, location, confidence, the evidence line ranges and, when set, its stability, suppression or reason. It also prints the reader's verdict, the sink line, the line the reader's slice was built from (reports written since #526), the file role of a test, build or generated file and, for a sink that was not evaluated, the cause in plain words (budget, step cap, inconclusive, invalid output). It reads `.creep/` only and calls no model.

```sh
creep why sink-2
```

See [Reading the report](../reading-results.md#check-one-finding).

**Exit codes:** `0` shown, `2` no such finding or no last scan.
