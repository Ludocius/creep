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

On stderr, `version`, `scan` and `doctor` print one notice when this build may be out of date: it is not a release tag (a `dev` or source build), it carries no build date (`go install`), or it is more than 60 days old. The notice names the [releases page](https://github.com/Ludocius/creep/releases); creep never checks it over the network.

```output
creep version: notice: creep v0.9.0 is 120 days old; newer releases may exist: https://github.com/Ludocius/creep/releases
```

The notice never changes the exit code. `--log-level warn` or `error` hides it, as does `log.level: warn` in your own config file; a repository's `creep.yaml` cannot hide it. Scans run through [`creep mcp`](mcp.md) do not print it.

Compare the version with the release you [verified](../install.md#release-archive-verified).

**Exit codes:** `0`, or `2` when given arguments.
