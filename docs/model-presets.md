# Model presets

How to add, check and verify a preset for a model CLI. To use one, see [Configure a model](https://ludocius.github.io/creep/models/) on the docs site.

A preset is one YAML file in [`internal/presets/`](../internal/presets/), embedded in the binary. Users select it with `model: { preset: <name> }` in the user file, `--config` or the policy, never in the repository's `creep.yaml`.

## Add or fix a preset

1. Write the file, following the schema below.
2. Run the [manual canary check](#manual-canary-check-and-verified).
3. Open the [**Model preset** issue form](https://github.com/Ludocius/creep/issues/new?template=6-model_preset.yml) before the pull request, with the CLI version, the proposed file and the canary output.

```yaml
version: 1                     # schema version
name: claude-code              # equals the file name; lowercase letters, digits, dashes
description: One line.
docs: https://...              # the CLI's flag reference
program: claude                # bare program name, found on PATH; never a path or a command line
args: [-p, --tools, "", --strict-mcp-config, --output-format, json]   # a list, never a shell string
tools_off:                     # every argument run that switches tools off; each must be in args
  - [--tools, ""]
  - [--strict-mcp-config]
no_tools: false                # true (with tools_off: []) only for a CLI that has no tools
host_reads: none               # none: nothing can read outside the empty working directory
                               # unbounded: some tool can still read HOME or the web; then also
# host_reads_detail: one line naming what can still read (printed as a warning at doctor and scan)
verified: false                # true only after the manual canary check below passed with the real CLI
output: claude-json            # optional: the usage envelope stdout carries (claude-json, gemini-json),
                               # only with --output-format json in args; none charges the #488 bound
```

Rules for the file:

- The canary only sees writes, so `host_reads` is declared, not tested. Say `unbounded` whenever a read-only tool, a shell under a read-only sandbox, web search or user MCP servers can remain.
- `{model}` as a whole argument is replaced by `model.name`.
- Unknown or duplicate keys fail `TestEmbeddedPresets`, which `make check` and CI run.
- The CLI must read the prompt on stdin. On stdout it must print only the reply, or the envelope that `output` names.
- Comment each flag in the file, and say what you could not verify.

## Manual canary check and `verified`

Pull request CI cannot run real model CLIs; only the [scheduled live check](#scheduled-live-check) does. So a preset ships with `verified: false` until someone runs this check with the real CLI, installed and logged in. Until then `creep doctor` and every scan print a one-line warning that it is unverified. The automatic tool canary runs on every scan either way.

To verify a preset:

1. Run the check below and record the CLI version.
2. Open the [**Model preset** issue form](https://github.com/Ludocius/creep/issues/new?template=6-model_preset.yml) with the preset file, the CLI version and the full `creep doctor` output of both commands: the passing check and the tools-on control.
3. A maintainer reviews the output. Then a PR sets `verified: true` in that preset and adds the digest that `TestVerifiedPresetsArePinned` prints to `verifiedPins` in `internal/presets/verified_test.go`.

A later change to a verified preset's `program`, `args` or `verified_env` fails that test until it sets `verified` back to `false` and removes the pin.

### The check

Run it from a new empty directory, with no `creep.yaml`, and the config file outside it:

```sh
cd "$(mktemp -d)"
printf 'model:\n  preset: <name>\n' > ../preset-check.yaml           # ollama: add "  name: <model>"; gemini: add "  env: [GEMINI_API_KEY, GEMINI_CLI_HOME, GEMINI_MODEL]" (see below)
creep --config ../preset-check.yaml config explain | grep model.run   # the command line from the preset
creep --config ../preset-check.yaml doctor
```

`doctor` must ask for consent to the `command://<program>-<hash>` endpoint, print `tool canary passed (no file was created and no command ran)` and exit 0. A preset is rejected when `doctor`:

- prints `has tools enabled` (exit 3);
- cannot run the canary (exit 3): fix the flags, the login or the timeout.

For a preset with an `output:` envelope (`claude-code`, `gemini`), also open the run's `.creep/runs/<run>/egress.log` and confirm that:

- every result line has `tokens`;
- none is `"estimated":true`, which means the usage in the CLI's output was not read;
- the tokens match the usage the CLI itself reports for the same calls. The [scheduled live check](#scheduled-live-check) compares them call by call.

### The tools-on control

Then check the opposite, to prove the canary reaches the CLI. Run the same command line with its tools on, without the preset. `doctor` must fail with exit 3 and name the flag:

```sh
printf 'model:\n  contract: command\n' > ../tools-on.yaml
creep --config ../tools-on.yaml --model-run 'claude -p --dangerously-skip-permissions --output-format text' doctor
# gemini: 'gemini --skip-trust --approval-mode yolo' (add the same `env:` line to tools-on.yaml)   codex: 'codex exec --sandbox workspace-write --skip-git-repo-check -'
```

Delete the temporary directory and the two config files afterwards.

### Setup for `gemini`

1. Export a Google AI Studio key as `GEMINI_API_KEY`: a Google account login fails headless.
2. Point `GEMINI_CLI_HOME` at a directory that holds nothing but a `.gemini/settings.json` with only `{"security":{"auth":{"selectedType":"gemini-api-key"}}}`. Otherwise an `oauth-personal` user setting makes Gemini ignore the key, and the user's tools and MCP servers load.
3. On the free tier, set `GEMINI_MODEL` to a model with quota, such as `gemini-3.5-flash-lite`.

The preset is verified only for that setup (`verified_env`), so a scan without `GEMINI_CLI_HOME` in `model.env` warns. creep checks only that the variable is passed with a value, not what the directory holds, and `host_reads` stays `unbounded` ([ADR 0015](adr/0015-model-presets.md), #338).

## State of each preset

| Preset | `verified` | Help wanted |
|---|---|---|
| `claude-code` | `true` | |
| `gemini` | `true` (with `GEMINI_CLI_HOME` in `model.env`) | re-run the check after a Gemini CLI upgrade |
| `codex` | `true` | run the check on macOS, and repeat the [checks below](#after-a-codex-cli-upgrade) after every codex-cli upgrade |
| `ollama` | `false` | run the check with Ollama and a local model |

What was checked:

- **`gemini`**: 0.70.0 with an AI Studio key and an empty `GEMINI_CLI_HOME` (#338). Checked again live with `--output-format json` (#643); the live check also runs the tools-on control and compares tokens (#660).
- **`codex`**: codex-cli 0.172.0 on Windows (#412) and Linux (#804). The tools-on control failed on both, as it should.

`codex` is still `host_reads: unbounded`: `apply_patch` cannot be switched off, and it tells whether a host file exists and holds a given line. On Linux a permission profile hides files under HOME from it ([command](../website/docs/models.md#codex-on-linux)). codex refuses to start with one on Windows, so it is not in the preset.

### After a codex-cli upgrade

`-c features.unified_exec=false` has no effect with 0.172.0, so it is not in the args. Only `features.shell_tool=false` and the tool canary keep a command tool away (v0.8 pentest PT8-4). So after every upgrade:

1. Run `codex features list` with the preset's `-c` overrides, and confirm no command tool is in the list.
2. Run the preset's `doctor` check, and confirm the canary still passes.
3. On Linux, repeat the probe of the [profile command](../website/docs/models.md#codex-on-linux).

## Scheduled live check

[`presets-live.yml`](../.github/workflows/presets-live.yml) runs the check above on `main` only, never on a pull request (#419).

**When.** This repository pays for no model key on a schedule (#806). The `gemini` job, on a free-tier key, runs every week. The `claude-code` and `codex` jobs, whose keys are billed, run only when a maintainer dispatches the workflow. This limits creep's own pipeline, not yours: in your CI you choose any preset and key.

**The CLI.** One job per preset installs the CLI with `npm ci --ignore-scripts` from its committed lockfile in `.github/presets-live/<preset>/`. The lockfile pins the version the preset's header names (`Checked with <cli> <x.y.z>`), with a sha512 integrity for every package. A header that names a newer version fails `make check` until the lockfile and the workflow install it; regenerate the lockfile with `npm install --package-lock-only --ignore-scripts` in that directory. An install npm cannot verify fails the job.

**The check.** The job runs `creep doctor` through the preset from an empty directory. A policy file under the runner's temp directory consents only to the command endpoint creep names.

- `claude-code` and `gemini` (with an isolated `GEMINI_CLI_HOME`) must exit 0. The run's `egress.log` must show the usage the CLI reported on every call, never an `"estimated":true` result line (#643).
- For those two, each call's `tokens` must equal the usage the CLI printed in its envelope for that call. A shim on doctor's `PATH` keeps each envelope, and the script counts it with jq, apart from creep's own reader (#660).
- `codex` must pass the tool canary.

**The control.** Each preset's tools-on control must fail on the canary and name the tools-off flag (`--tools`, `--approval-mode`, `--sandbox`; Linux). It runs as a throwaway user that cannot read the checkout or change the copies of creep and the CLI it runs. The tools are kept narrow (#660):

- `claude -p --tools Write --dangerously-skip-permissions`;
- `gemini --approval-mode auto_edit`, with a copy of the isolated home that excludes `web_fetch` and `google_web_search`;
- codex's sandbox with its network off.

The log shows the CLI version and the doctor output, never a key.

### Keys

The keys are secrets of the `presets-live` environment, never on a contributor's machine. Each reaches only the doctor step's env and the CLI through `model.env`, never argv (`internal/tools/presetslive` pins this). A job whose key is missing skips the doctor with a notice, so the workflow stays green with only some keys set.

One-time setup by a maintainer:

1. Create a Google AI Studio key in a project with no billing account (`GEMINI_API_KEY`, gemini). Optionally, for dispatched runs, create a key with a low spend limit at Anthropic (`ANTHROPIC_API_KEY`, claude-code) or OpenAI (`CODEX_API_KEY`, codex). A doctor run is a few calls.
2. Create the `presets-live` environment with `make repo-settings` (`.github/settings/presets-live-environment.json`: deployments from `main` only, no required reviewer, which would hold every scheduled run). `make repo-settings-check` reports drift.
3. Add the keys as secrets of that environment.

### When a run is red

After a CLI release, a red run means the preset needs the manual check again. Rerun it, then update the header, the lockfile and the workflow's version in one PR.
