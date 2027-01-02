---
title: creep doctor
description: Check the model with the tool canary and two synthetic probes, and report the sandbox runtime.
---

# `creep doctor`

```text
creep doctor [--config <path>] [--model-run <cmd>]
```

Checks that the configured model can be used, and what the optional sandbox would find. Run it after any change to your model configuration ([ADR 0035](https://github.com/Ludocius/creep/blob/main/docs/adr/0035-doctor-model-probes.md)).

1. **Tool canary** (command models): creep asks the model CLI to create a file and run a shell command. If either happens, the CLI has tools enabled: exit `3`, with what to switch off. If the CLI fails, or a preset with JSON output (`antigravity`, `claude-code`, `gemini`) reports an error instead of answering, the check proves nothing and also exits `3`. `codex`, `ollama` and your own command print plain text, so creep can tell an error from an answer only by a non-zero exit status. Nothing from the repository is sent.
2. **Consent key**: it prints the key to put in a CI policy's `consent` list.
3. **Two synthetic probes** through the gateway (consent, budget and `egress.log` apply), holding no repository text: a discovery batch of only creep's canary, and a context probe the size of the tier's largest discovery call. A reply that breaks the schema, misses the canary or shows too small a context is a **warning** (exit `0`); for Ollama, raise `num_ctx`.
4. **Sandbox**: the container runtime (Docker or Podman), rootless status, isolation level and the pinned images a nightly scan needs, with the pull command for each missing one.

**Use it when** you set up or change a model, before the first scan, and when a scan fails with exit `3`: it finds a CLI with tools left on, a key that does not work, or a local model whose context is too small, without sending any of your code.

## Example

A command model on a machine without Docker or Podman:

```sh
creep doctor
```

```output
model command "stubmodel": tool canary passed (no file was created and no command ran)
consent key for a CI policy: command://stubmodel-3234b28943005d88
model: reachable; a synthetic tier S discovery batch (no repository text) came back inside the schema with its canary found
model: usable context holds the 10 KiB a tier S discovery call needs (tier S until the first scan calibrates)
sandbox runtime docker: not usable (not_found)
sandbox runtime podman: not usable (not_found)
sandbox: unavailable: no usable docker or podman; scans still run and findings stay probable
```

A model that cannot be reached exits `3`. The first send to a new endpoint asks for your [consent](../privacy.md#consent).

**Exit codes:** `0` usable (warnings included), `2` configuration or consent, `3` model unreachable or tool canary failed.

See it run on [Configure a model](../models.md).
