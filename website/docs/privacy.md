---
sidebar_position: 9
title: Privacy and egress
description: What leaves your machine, how creep redacts it first, how consent works, and how to audit every request in egress.log.
---

# Privacy and egress

A vulnerability scanner that uses a model has to send code somewhere. creep is built so that you decide where, it sends as little as it can, it masks secrets first, and you can audit every byte afterwards.

## What leaves your machine

- **Only model requests**, only to the model endpoint you configured, through one package (the gateway), which is the only code in creep allowed to open a network connection or start a model CLI.
- **Discovery sends whole source files**, redacted, to your model; the reader sends redacted slices. `creep scan` says on stderr how many files may go out before the first call (an upper bound: replies already in `.creep/cache` are not sent again), the report's Data handling section counts only the files this run sent (those `egress.log` records: a batch the gateway refused before sending, for consent, budget or a passed deadline, is not counted) and names those served from `.creep/cache` apart, and [`creep estimate`](commands/estimate.md) shows the volume without sending anything. For sensitive code, use a local model.
- **Calibration and `creep doctor` probes** send synthetic text only, never your repository.
- **No telemetry** and no other network calls, except to GitHub's release hosts when you run [`creep update`](commands/update.md) or set `update.mode` in your own config file; those requests carry nothing about you or your repository and are logged in `egress.log` under `creep/update/` in your user cache folder. An HTTP endpoint must also be listed in `egress.allow`.

## Redaction

Before any text reaches the gateway, creep replaces secrets and personal data (API keys and tokens, passwords, private keys, e-mail addresses and similar) with stable markers. It redacts the **whole file** before cutting it into slices, so a secret's context is never split away from it. The markers are counted per request in `egress.log`.

Redaction works by the shape and context of a value and has known gaps: a token built by concatenation (`"ghp_" + "..."`), a value on a later line than its key, look-alike characters and a few others. The full list is in [`internal/redact/limits.go`](https://github.com/Ludocius/creep/blob/main/internal/redact/limits.go).

## Consent

The first time creep would send code to an endpoint, it asks:

```output
creep will send redacted source code to <endpoint>.
Allow this endpoint now and in later runs? [y/N]
```

Only `y` or `yes` typed at a terminal allows it; piped input, a script or a closed stdin is a decline (exit `2`, nothing sent). The answer is stored in `consent.json` in creep's folder of your user configuration directory, so later runs do not ask again:

| OS | Path |
|---|---|
| Linux | `$XDG_CONFIG_HOME/creep/consent.json`, or `~/.config/creep/consent.json` when `XDG_CONFIG_HOME` is unset |
| macOS | `~/Library/Application Support/creep/consent.json` |
| Windows | `%APPDATA%\creep\consent.json` (usually `C:\Users\<you>\AppData\Roaming\creep\consent.json`) |

Delete the file to be asked again for every endpoint. This folder is not `~/.creep/`, which holds your config file; [Where does creep keep its files?](troubleshooting.md#where-does-creep-keep-its-files) lists every location. A changed command line for a model CLI is a new endpoint and asks again.

**In CI nothing prompts.** Consent comes only from the policy file named by `CREEP_POLICY`, key `consent`. `creep doctor` prints the key for your model.

<figure className="gif">

![A terminal session: sed shows line 8 of the demo app holding an e-mail address; creep scan asks for consent to send redacted source code to the stub model's endpoint and the user types y; the scan shows its progress line and ends with a summary: gate failed, exit 1, two open findings; ls lists egress.log, events.jsonl and payloads in the run folder; grep counts requests by purpose; one discovery request is shown field by field with its redaction counts and payload file; grep on the payloads shows the e-mail replaced by a marker.](/gifs/consent-egress.gif)

<figcaption>The consent prompt on the first send, then the run's <code>egress.log</code> and payloads: every request by purpose, one discovery request with its hash and redaction counts, and the e-mail address replaced by a marker in what the model received. Recorded with a local stub model.</figcaption>
</figure>

## egress.log

Every run writes `.creep/runs/<run>/egress.log`, one JSON line per event:

- a `request` line **written and fsynced before a byte is sent**: time, endpoint, model, purpose (`canary`, `calibrate-task`, `discover`, `reader`...), size, SHA-256, redaction counts and the name of its payload file;
- a `result` line after it: the outcome.

The payload files in `.creep/runs/<run>/payloads/` (mode `0600`) hold exactly what was sent. If creep is killed mid-call, the request line is already on disk.

## Presets that reach host files

Two presets reach files on your machine outside redaction and `egress.log` if the code they read steers them to. `gemini` can read files such as `~/.ssh` or `~/.aws`, through the tools and include directories your `~/.gemini/settings.json` allows, and send them to its provider. `codex` can tell whether a file exists and holds a given line, through its `apply_patch` tool, which cannot be switched off. creep warns at `creep doctor` and on every scan. For untrusted code use `claude-code`, or `ollama`, which has no tools but is unverified; see [Configure a model](models.md).

The `antigravity` preset keeps every prompt, with your redacted code, under `~/.gemini/antigravity-cli` until you delete it: [how to delete it](models.md#antigravity-cli).

## Model output is never executed

creep never runs what a model writes on your machine. The optional verification step renders a closed proof-of-concept template and sends it from a container to your app, built offline in a sandbox with no published port; it runs only in a nightly scan you enabled in your own configuration.

## Go deeper

- [Threat model](https://github.com/Ludocius/creep/blob/main/docs/threat-model.md): assets, trust boundaries, attackers and the test behind each mitigation.
- [Architecture](https://github.com/Ludocius/creep/blob/main/docs/architecture.md): layers and contracts, including the gateway.
- [SECURITY.md](https://github.com/Ludocius/creep/blob/main/SECURITY.md): reporting a vulnerability in creep.
