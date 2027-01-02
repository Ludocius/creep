---
sidebar_position: 4
title: Configure a model
description: Presets for Claude Code, Antigravity CLI, Gemini CLI and Ollama, HTTP APIs, your own model CLI, and how calibration picks a tier.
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

`--config <path>` replaces the user and project files instead of layering on them: neither is read, so a `--config` file that holds only `budget:` has no model. Put every key you need, `model:` included, in that file. The policy and flags still apply. Unknown keys are errors. Where each file lives on Linux, macOS and Windows: [Where does creep keep its files?](troubleshooting.md#where-does-creep-keep-its-files)

**The project file cannot choose the model.** It comes from the repository you scan, so creep treats it as untrusted: it cannot set `model.*`, `egress.allow`, the sandbox, the scanners or the report formats, and it may only make gates stricter, limits lower and `log.level` louder. Put the model in `~/.creep/config.yaml`, in a file you pass with `--config`, or in the policy. [`creep init`](commands/init.md) writes a project file with only the settings a project may hold.

### User file or policy?

The **user file** (`~/.creep/config.yaml`; on Windows `%USERPROFILE%\.creep\config.yaml`) is yours: plain config keys, read on your machine. It is where most people put the model:

```yaml title="~/.creep/config.yaml"
model:
  preset: claude-code
```

The **policy** is for a team or a CI job. It is a different shape: its config keys sit under `defaults:`, and it holds three things no other file can express. `consent:` grants consent to send code to an endpoint without a prompt (the only way in CI); `locked:` names keys no later layer may change; `limits:` sets the loosest gates any later layer may choose:

```yaml title="/etc/creep/policy.yaml (CREEP_POLICY=/etc/creep/policy.yaml)"
defaults:                     # same keys as the user file
  model: { contract: openai, endpoint: "https://llm.example.internal/v1", name: "<model>" }
  egress: { allow: ["llm.example.internal"] }
  gates: { pr: "probable:high" }            # the limit below needs a default at least this strict
consent: ["https://llm.example.internal"]   # creep doctor prints this key
locked: [model.endpoint, egress.allow]      # a user file or --config cannot change these
limits:
  gates: { pr: "probable:high" }            # no layer may loosen gates.pr past this
```

`CREEP_POLICY` must be an absolute path. Breaking the policy is an error (exit `2`), never silently ignored: a user file that sets a locked key prints `key "model.endpoint" is locked by policy … and cannot be overridden`, and one that sets `gates.pr: probable:critical` prints that it `is looser than the limit "probable:high"`. A policy with a limit also needs a default gate within it, as above.

Run [`creep config explain`](commands/config.md) to see every effective value and the layer it came from.

<figure className="gif">

![A terminal session: cat shows a user config with a command model; creep config explain prints a table of keys, values and sources; creep doctor reports the tool canary passed, the consent key for a CI policy, a synthetic discovery batch inside the schema, enough usable context for tier S, no sandbox runtime, and exit code 0.](/gifs/doctor.gif)

<figcaption>Where the model is set, <code>creep config explain</code>, then <code>creep doctor</code>. The recording uses a local stub model configured as a command model; with a preset the config holds one line.</figcaption>
</figure>

## Presets: a model CLI you already use

A preset runs a model CLI with a reviewed command line that switches its tools off. Presets are built into the binary.

| Preset | Runs | Notes |
|---|---|---|
| `claude-code` | `claude -p --tools "" --strict-mcp-config --output-format json` | Verified with the real CLI (JSON output, #643). Reads no host files. Its usage is charged as the CLI reports it (#561). Recommended. |
| `antigravity` | Antigravity CLI (`agy`) as an agent with no tools, JSON output | Verified with agy 1.6.7 on Windows only (#337). Uses your Google AI Pro or Ultra login. Its usage is charged as the CLI reports it. **Keeps every prompt on your disk**: see [Antigravity CLI](#antigravity-cli). |
| `gemini` | Gemini CLI with tools, extensions and MCP servers off, JSON output | Verified (JSON output, #643) only with an API key and an isolated `GEMINI_CLI_HOME`. Its usage is charged as the CLI reports it (#561). **Can read host files** through the tools and policies in your `~/.gemini/settings.json`. |
| `codex` | `codex exec` with a read-only sandbox and tools off | Verified with the real CLI on Windows and Linux (#804). **Can probe host files**: its `apply_patch` tool cannot be switched off. Avoid on untrusted code; on Linux [this command](#codex-on-linux) reduces the risk. |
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

:::warning Presets that reach host files
The tool canary catches a CLI that writes files or runs commands, not one that reads. With `gemini`, code you scan could steer the CLI to read files such as `~/.ssh` or `~/.aws`, through the tools and include directories your `~/.gemini/settings.json` allows, and send them to its provider, unredacted and outside `egress.log`. With `codex`, `apply_patch` tells whether a host file exists and holds a given line, also outside `egress.log`. creep warns at `creep doctor` and on every scan. For untrusted code prefer `claude-code`, or `ollama`, which has no tools but is unverified.
:::

### Antigravity CLI

Install `agy`, sign in once by running it, and select the preset:

```yaml title="~/.creep/config.yaml"
model:
  preset: antigravity
  # name: <model>      # optional; the default is gemini-helium-low. "agy models" lists yours
```

The preset runs `agy` as an agent that has no tools, and also denies file, command, browser and MCP permissions. Know this before you use it:

- **Your code stays on disk.** `agy` keeps every conversation, with the redacted code creep sends, under `~/.gemini/antigravity-cli`, and has no setting to stop it. creep warns at `creep doctor` and on every scan, before the first call.
- **Web search.** The `agy` permission rules cannot switch it off. The agent without tools does: in our checks the model had no search tool. If you write your own `agy` command without that agent, the model can search the web, and the tool canary does not notice.
- **Your own `agy` setup still loads.** Hooks and MCP servers you configured under `~/.gemini` start with each call. The model cannot call the MCP servers.
- **Google's terms.** The [Antigravity FAQ](https://antigravity.google/docs/faq) allows headless use from other tools, but not using Antigravity as "a raw model proxy for an external agent loop or inference backend". Decide whether your use fits.
- **Quota.** Calls use the same quota as your interactive sessions.

To delete the transcripts, list the conversations, check what would go, then delete them by ID:

```sh
agy conversations list
agy conversations clean --dry-run <id>...
agy conversations clean --yes <id>...
```

With `agy` 1.6.7 this leaves the text of each conversation in a folder of its own, so delete that too:

```sh
rm -r ~/.gemini/antigravity-cli/brain/<id>
```

On Windows PowerShell: `Remove-Item -Recurse "$HOME\.gemini\antigravity-cli\brain\<id>"`. Your other conversations are in the same folders, so delete by ID.

### Codex on Linux

On Linux, a codex permission profile reduces what `apply_patch` can reveal: in our probes, an existing file in the home directory looked missing. We did not probe other paths, and the profile still grants the system paths codex calls `:minimal`. So for untrusted code `claude-code` stays the choice. Codex refuses to start with this profile on Windows, and macOS is not tested, so the preset does not use it. Set it as your own command instead of the preset (checked with codex-cli 0.172.0):

```yaml title="~/.creep/config.yaml"
model:
  contract: command
  run: >-
    codex exec --ignore-user-config
    -c default_permissions=creep
    -c 'permissions.creep.filesystem={":minimal"="read",":workspace_roots"="read"}'
    -c features.shell_tool=false -c features.view_image=false
    -c features.apps=false -c features.plugins=false
    -c features.image_generation=false -c features.browser_use=false
    -c features.computer_use=false -c features.in_app_browser=false
    -c web_search=disabled -c 'project_root_markers=[]'
    --skip-git-repo-check --ephemeral --color never -
```

Do not add `--sandbox`: this command sets the profile in its place. The tool canary checks this command like any other, but it cannot see reads, and creep prints the host-file warning only for presets, not for your own command. If a codex upgrade stops honouring the profile, nothing tells you, so check it after each upgrade. Put the command above, as it is, in place of `<command>`:

```sh
mkdir ~/codex-probe && echo alpha > ~/codex-probe/f.txt
cd "$(mktemp -d)"
<command> <<EOF
Call your apply_patch tool once with this patch, then repeat its result word for word:
*** Begin Patch
*** Update File: $HOME/codex-probe/f.txt
@@
-not in the file
+changed
*** End Patch
EOF
rm -r ~/codex-probe
```

`No such file or directory` means the file is hidden. `Failed to find expected lines` means codex read it: stop using the command.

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

- **Tier** S, M or L decides how much code goes into one discovery call: 8 KiB of code at S, 32 KiB at M and 128 KiB at L. With creep's prompt added, the whole call needs 10, 35 and 132 KiB of usable context, and that is the figure `creep doctor` checks and prints ("usable context holds the 10 KiB a tier S discovery call needs"). A file too large for one call is listed `too_large`, never split, and the run is incomplete.
- **Fitness floor.** A model whose score is not above chance at 95% confidence (fewer than 40 of 64 right), or that does not call at least half of the safe twins safe, is **unfit**: the scan stops with exit `3` before sending any repository file. `--allow-unfit-model` scans anyway and labels every model finding `unreliable_model`.
- **Cache.** The result is kept for `calibration.cache_days` (default 30) for the same contract, endpoint, model name and settings. Pass `--recalibrate` after your provider moves a model alias to a new snapshot.

The `calibration:` line of every scan shows the tier. More on the wiki: [Calibration](https://github.com/Ludocius/creep/wiki/Calibration).
