---
sidebar_position: 8
title: Use creep from a coding agent (MCP)
description: creep mcp serves read-only scan, findings and why tools over stdio for Claude Code, IDE agents and any MCP client.
---

# Use creep from a coding agent (MCP)

`creep mcp` lets a coding agent (Claude Code, an IDE agent, any Model Context Protocol client) call creep as a tool. It speaks MCP over **stdin and stdout only**: the agent starts `creep mcp` as a child process; creep opens no socket ([ADR 0027](https://github.com/Ludocius/creep/blob/main/docs/adr/0027-mcp-server.md)).

<figure className="gif">

![A terminal session: cat shows an MCP client config that starts creep mcp; the JSON-RPC requests initialize, a scan tool call with changed app.py and a why call for sink-1 are piped into creep mcp; the replies show the server info, a scan result with exit code 1, outcome gate_exceeded and three findings, and the evidence of sink-1.](/gifs/mcp.gif)

<figcaption>Playing the agent by hand: the JSON-RPC requests an MCP client sends, and the read-only replies of <code>creep mcp</code>. Recorded with a local stub model after a CLI scan granted consent and calibrated it.</figcaption>
</figure>

## 1. Prepare once, from the CLI

The MCP server never prompts and never calibrates, so first run, from the repository root and with the model the agent's scans will use:

```sh
creep doctor   # the model works, the tool canary passes
creep scan     # grants consent, calibrates the model, creates the state key
```

Until a CLI scan has done this, the MCP `scan` tool refuses.

## 2. Register the server

In an MCP client configuration:

```json
{
  "mcpServers": {
    "creep": { "command": "creep", "args": ["mcp"] }
  }
}
```

With Claude Code, from the repository root:

```sh
claude mcp add creep -- creep mcp                    # for you, in this project
claude mcp add --scope project creep -- creep mcp    # shared with the team in .mcp.json
```

The client starts the server in its working directory, and that is the repository creep scans. Keep `json` in `report.formats` (the default): `findings` and `why` read `.creep/report.json`. Global flags such as `--config <path>` go in `args` after `mcp`.

## 3. Tools

| Tool | Arguments | Returns |
|---|---|---|
| `scan` | `changed`: 1 to 1000 repository-relative paths | a pr-mode scan of only those files: exit code, outcome, report path, findings, how many files were not evaluated (`not_evaluated`, which includes those left out by design, such as every file you did not list), how many of them are real gaps (`not_evaluated_gaps`), and the log |
| `findings` | optional `status`; `offset` and `limit` (1 to 200) | the last report's findings, a page at a time |
| `why` | `id` of a finding | its evidence line ranges, stability and note |

Statuses and exit codes are the CLI's: an exit code `4` means incomplete, not clean. A refused call comes back as a tool error the agent can read.

## What the agent cannot do

The agent may itself be prompt-injected, so creep treats every argument as untrusted:

- **Read-only.** No tool edits source, writes outside `.creep/`, starts a container, runs a proof of concept or a scanner, or reaches the network on its own.
- **Bounded input.** Paths are checked like `--changed` (no absolute path, drive letter, backslash, `..` or NUL); a message is at most 1 MiB; one scan at a time.
- **No new authority.** The agent cannot choose the endpoint, grant consent, raise budget limits or change the gate. It can spend your model budget: each `scan` call is a pr-mode scan under your limits.
- **Refused flags.** `creep mcp` refuses `--mode nightly`, `--record`, `--recalibrate` and `--allow-unfit-model`, and the per-command rules refuse `--changed`, `--stability`, `--baseline` and `--baseline-write`.

To check the server by hand, run `creep mcp` in a terminal: it waits for JSON-RPC on stdin and exits when stdin closes.
