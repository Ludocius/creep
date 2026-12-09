---
sidebar_position: 4
title: Configure a model
description: Presets for Claude Code, Gemini CLI and Ollama, HTTP APIs, your own model CLI, and how calibration picks a tier.
---

# Configure a model

creep does not ship a model. You tell it which one to use, in **your** configuration, and creep measures what that model can do before it trusts it with your code.

## Where the model setting goes

Configuration is read in layers, later overriding earlier:

1. built-in defaults;
2. the organization policy, a file named by the `CREEP_POLICY` environment variable (absolute path), which can also lock keys and set limits;
3. your user file, `~/.creep/config.yaml`;
4. the project file, `./creep.yaml` in the scanned repository;
5. command-line flags.

`--config <path>` replaces the user and project files (the policy still applies). Unknown keys are errors.

**The project file cannot choose the model.** It comes from the repository you scan, so creep treats it as untrusted: it cannot set `model.*`, `egress.allow`, the sandbox, the scanners or the report formats, and it may only make gates stricter and limits lower. Put the model in `~/.creep/config.yaml`, in a file you pass with `--config`, or in the policy. [`creep init`](commands/init.md) writes a project file with only the settings a project may hold.

Run [`creep config explain`](commands/config.md) to see every effective value and the layer it came from.

<figure className="gif">

![A terminal session: cat shows a user config with a command model; creep config explain prints a table of keys, values and sources; creep doctor reports the tool canary passed, the consent key for a CI policy, a synthetic discovery batch inside the schema, enough usable context for tier S, no sandbox runtime, and exit code 0.](/gifs/doctor.gif)

<figcaption>Where the model is set, <code>creep config explain</code>, then <code>creep doctor</code>. The recording uses a local stub model configured as a command model; with a preset the config holds one line.</figcaption>
</figure>

## Presets: a model CLI you already use

A preset runs a model CLI with a reviewed command line that switches its tools off. Presets are built into the binary.

| Preset | Runs | Notes |
|---|---|---|
| `claude-code` | `claude -p --tools "" --strict-mcp-config --output-format text` | Verified with the real CLI. Reads no host files. Recommended. |
| `gemini` | Gemini CLI with tools, extensions and MCP servers off | Verified only with an API key and an isolated `GEMINI_CLI_HOME`. **Can read host files** through the tools and policies in your `~/.gemini/settings.json`. |
| `codex` | `codex exec` with a read-only sandbox and tools off | **Unverified**: its `apply_patch` tool cannot be switched off and can probe host files. Avoid on untrusted code. |
| `ollama` | `ollama run <model.name> --format json` | Local; needs `name`. Unverified until a local model passes end to end. |

```yaml title="~/.creep/config.yaml"
model: { preset: claude-code }
```

For Gemini, creep passes the CLI only a minimal environment plus the variables you list in `model.env`:

```yaml title="~/.creep/config.yaml"
model:
  preset: gemini
  env: [GEMINI_API_KEY, GEMINI_CLI_HOME]
```

Behind a corporate proxy, list the proxy variables too (`env: [HTTPS_PROXY, NO_PROXY]`): creep never passes them on its own.

:::warning Presets that read host files
The tool canary catches a CLI that writes files or runs commands, not one that reads. With `gemini` or `codex`, code you scan could steer the CLI to read files such as `~/.ssh` or `~/.aws` and send them to its provider, unredacted and outside `egress.log`. creep warns at `creep doctor` and on every scan. Prefer `claude-code` or `ollama` for untrusted code.
:::

## An HTTP API

Any OpenAI-compatible endpoint (OpenAI, Ollama, vLLM, LM Studio, Groq, OpenRouter) or the Anthropic Messages API. The key comes only from the `CREEP_API_KEY` environment variable, never from a file, and the host must be in `egress.allow`:

```yaml title="~/.creep/config.yaml"
model:
  contract: openai          # or anthropic
  endpoint: https://api.example.com/v1
  name: <model>
egress:
  allow: [api.example.com]
```

## A local model

Point the `openai` contract at Ollama (`endpoint: http://127.0.0.1:11434/v1`) or use the `ollama` preset. Give the model a context window large enough for creep's calls: Ollama's default is far smaller and it cuts longer input silently. Create the model with `num_ctx` 16384 or more:

```sh
printf 'FROM qwen2.5-coder:7b\nPARAMETER num_ctx 16384\nPARAMETER temperature 0\n' > Modelfile
ollama create creep-qwen -f Modelfile   # then model.name: creep-qwen
```

`creep doctor` warns when the usable context is too small. Be realistic about size: a 1 to 3B model is refused as unfit by calibration (exit `3`), and calibration of a small model on a CPU takes about 7 minutes. Measured results are on the wiki page [Local models](https://github.com/Ludocius/creep/wiki/Local-models).

## Your own model CLI

Any program that reads the prompt on stdin and prints JSON on stdout works as a command model:

```yaml title="~/.creep/config.yaml"
model:
  contract: command
  run: /path/to/your-model-cli --flag
```

or `--model-run <cmd>` on the command line. creep starts it without a shell, in an empty private directory, with a minimal environment, a timeout and an output cap, and sends the tool canary first.

## Tiers and calibration

Before the first scan with a model, creep **calibrates** it: 64 short pseudocode tasks (two templates per class, each vulnerable task with a safe twin), plus tool and context probes. No code from your repository is used, so a model gets the same tier on every repository.

- **Tier** S, M or L decides how much code goes into one discovery call: about 8 KiB at S, 32 KiB at M and 128 KiB at L. A file too large for one call is listed `too_large`, never split, and the run is incomplete.
- **Fitness floor.** A model whose score is not above chance at 95% confidence (fewer than 40 of 64 right), or that does not call at least half of the safe twins safe, is **unfit**: the scan stops with exit `3` before sending any repository file. `--allow-unfit-model` scans anyway and labels every model finding `unreliable_model`.
- **Cache.** The result is kept for `calibration.cache_days` (default 30) for the same contract, endpoint, model name and settings. Pass `--recalibrate` after your provider moves a model alias to a new snapshot.

The `calibration:` line of every scan shows the tier. More on the wiki: [Calibration](https://github.com/Ludocius/creep/wiki/Calibration).
