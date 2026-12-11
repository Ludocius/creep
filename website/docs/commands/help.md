---
title: creep help
description: Show creep's usage, its commands, the global flags and the exit codes.
---

# `creep help`

```text
creep help [<command>]
creep <command> --help
```

With no argument it prints the usage, every command with a one-line summary, the global flags and the exit codes. With a command name it prints that command's usage. `-h` and `--help` work anywhere on the command line.

The [command reference](index.md) is the same information with more detail, and a test keeps them in step.

**Exit codes:** `0`, or `2` for an unknown command.
