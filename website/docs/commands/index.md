---
title: Command reference
description: Every creep command, with its arguments, the flags that apply to it and its exit codes.
---

# Command reference

```text
creep [global flags] <command> [flags] [args]
```

All flags are global: they may come before or after the command, and `--` ends them. Each flag applies to the commands its description names; the [flags page](flags.md) lists every one. `creep help <command>` prints one command's usage.

| Command | What it does |
|---|---|
| [`creep init`](init.md) | Write `./creep.yaml`, the project settings, each commented out at its default. |
| [`creep doctor`](doctor.md) | Check the model (tool canary, two synthetic probes) and the sandbox runtime. |
| [`creep scan`](scan.md) | Scan the repository in the current directory; reports go to `.creep/`. |
| [`creep estimate`](estimate.md) | Estimate the calls, tokens, time and cost of a scan, without calling a model. |
| [`creep why`](why.md) | Show the evidence behind a finding of the last scan. |
| [`creep accept`](accept.md) | Record a finding of the last scan as an accepted risk in the baseline file. |
| [`creep reproduce`](reproduce.md) | Run a verified finding's proof of concept again, in the sandbox, without a model. |
| [`creep clean`](clean.md) | Remove the containers, app images and networks creep left on Docker or Podman. |
| [`creep resume`](resume.md) | Continue an interrupted scan with the same settings. |
| [`creep version`](version.md) | Print the version, commit and Go version. |
| [`creep update`](update.md) | Replace the binary with the latest release, only after its signature verifies offline. |
| [`creep config`](config.md) | `explain`: show each effective config value and the layer it came from. |
| [`creep bench`](bench.md) | Run creep-bench, the embedded corpus of vulnerable code and safe twins. |
| [`creep mcp`](mcp.md) | Serve the read-only MCP tools `scan`, `findings` and `why` over stdio. |
| [`creep recipe`](recipe.md) | Write, check, test or install recipes: data that adds sources, sinks and hints. |
| [`creep help`](help.md) | Show the help. |

Every command exits with one of the [five exit codes](../exit-codes.md): `0` nothing blocking, `1` gate exceeded, `2` usage or configuration error, `3` model or sandbox error (or a `creep update` that was stopped), `4` incomplete run.

A test in the repository (`internal/tools/sitedocs`) fails when `creep help` lists a command or flag that has no page here, or when a page shows a flag creep does not have.
