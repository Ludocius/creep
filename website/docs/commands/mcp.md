---
title: creep mcp
description: Serve the read-only MCP tools scan, findings and why over stdio for a coding agent.
---

# `creep mcp`

```text
creep mcp [--config <path>]
```

Serves the Model Context Protocol on stdin and stdout for a coding agent, with three read-only tools: `scan` (of changed files only, in pr mode), `findings` and `why` ([ADR 0027](https://github.com/Ludocius/creep/blob/main/docs/adr/0027-mcp-server.md)). It never prompts, calibrates or opens a socket, so run `creep doctor` and one `creep scan` from the CLI first.

It refuses `--mode nightly`, `--record`, `--recalibrate` and `--allow-unfit-model`, and the per-command rules refuse `--changed`, `--stability`, `--baseline` and `--baseline-write`. It exits when stdin closes.

Set-up, tools and limits: [Use creep from a coding agent](../mcp.md).

**Exit codes:** `0` when stdin closes, `2` refused flag or configuration.
