---
title: creep version
description: Print the version, commit and Go version of the creep binary.
---

# `creep version`

```text
creep version
```

Prints three lines: the creep version, the commit it was built from and the Go version. There is no `--version` flag; `version` is a command.

```output
creep v0.9.0
commit: <commit>
go: go1.27.4
```

Compare the version with the release you [verified](../install.md#release-archive-verified).

**Exit codes:** `0`, or `2` when given arguments.
