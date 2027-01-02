---
slug: /
sidebar_position: 1
title: What creep is
description: creep is a command-line scanner that finds vulnerabilities in your own source code with the model you choose, on your machine.
---

# What creep is

`creep` is a command-line tool that looks for security vulnerabilities in **source code on your own machine**. It uses a language model that **you** choose: a hosted one (through Claude Code, Gemini CLI or an HTTP API) or a local one (for example in Ollama). It is a single binary, Apache-2.0 licensed, and sends nothing anywhere except to the model endpoint you configure.

If you were looking for a local vulnerability scanner, this page tells you whether creep fits, and the next pages take you from installing it to reading your first report.

## What it does

`creep scan`, run at the root of a repository, goes through these steps:

1. **Calibrate.** It first measures your model on 64 short synthetic tasks (no code from your repository), decides how much code the model can handle at once (tier S, M or L) and refuses a model that does no better than chance (exit code `3`). The result is cached for 30 days.
2. **Discover.** It lists the files, runs a lexical tripwire of known dangerous calls, and has the model read whole files, **with secrets and personal data replaced by markers first**, to find entry points (routes, handlers) and sinks (SQL queries, shell commands, file reads...).
3. **Plan.** A deterministic planner, which never sees your code, decides which entry-to-sink paths to check.
4. **Read.** The model reads redacted slices of code and answers, in a fixed schema, whether each path is vulnerable.
5. **Verify (optional).** In a nightly scan with the sandbox turned on, creep builds your app offline in a container and runs a proof of concept against it.
6. **Report.** It writes reports to `.creep/` (JSON, Markdown, SARIF, optionally HTML) and exits with a code a CI job can act on.

It looks for eight classes: `sqli`, `nosql_injection`, `command_injection`, `code_injection`, `insecure_deserialization`, `path_traversal`, `ssrf` and `template_injection`, plus hard-coded secrets and known-vulnerable dependencies when you [enable the optional `gitleaks` and `osv-scanner`](reading-results.md#optional-scanners).

## What it is not

- **Not a complete audit.** No scan looks for cross-site scripting, XXE, CSRF, open redirects, IDOR, missing or broken authentication, prototype pollution, weak cryptography, race conditions, ReDoS, business-logic flaws or memory-safety bugs in C, C++ and unsafe Rust. Every report lists these as "not looked for", so a clean report never reads as "no vulnerabilities".
- **Not a remote scanner.** creep only analyses local source code. It has no URL option and never attacks a running service you did not build from that code.
- **Not an auto-fixer.** It reports findings with evidence; it never edits your code.
- **Not a model.** You bring the model. creep measures it, plans around its limits and tells you plainly what it did not check.

## What it guarantees

These hold whatever the configuration says (the `codex` and `gemini` presets are the exception, see [Configure a model](models.md)):

- **Redaction first.** Every model call goes through one gateway that redacts secrets from the whole file, checks your consent and the budget, and only then sends.
- **`egress.log`.** Every request is written to disk before a byte leaves, then its result.
- **The planner never reads code**, so text in the scanned repository cannot steer what gets checked.
- **Honest incompleteness.** What creep could not evaluate is listed with its reason and the run exits `4`, never `0`. Files left out by design (vendor, generated, minified, non-code and binary files, or unchanged ones with `--changed`) are listed or counted with their reason and do not make the run incomplete.
- **Model output is never executed** on your machine. No telemetry.

Read more in [Privacy and egress](privacy.md). The design is documented in the repository: [architecture](https://github.com/Ludocius/creep/blob/main/docs/architecture.md), [threat model](https://github.com/Ludocius/creep/blob/main/docs/threat-model.md) and the [decision records](https://github.com/Ludocius/creep/tree/main/docs/adr).

## Next

[Install creep](install.md), then run [your first scan](first-scan.md).

:::note
This site is built from the `main` branch, so it can describe a change that is not released yet. `creep version` tells you which release you run, and each release's notes are on [GitHub Releases](https://github.com/Ludocius/creep/releases).
:::
