---
sidebar_position: 3
title: Your first scan
description: Configure a model, check it with creep doctor, scan a repository and read why a finding was reported.
---

# Your first scan

This page takes you from a fresh install to a report. You need creep [installed](install.md) and one model you can use: the Claude Code CLI signed in, a Gemini API key, an OpenAI-compatible or Anthropic API key, or a local model in Ollama. [Configure a model](models.md) covers each one.

## 1. Tell creep which model to use

The model goes in **your** configuration file, `~/.creep/config.yaml`, never in the repository you scan. The repository's own `creep.yaml` is untrusted (anyone who can open a pull request can edit it), so creep refuses to let it choose where your code is sent.

```yaml title="~/.creep/config.yaml"
model: { preset: claude-code }
```

`claude-code` runs your installed, signed-in Claude Code CLI with its tools switched off. Other choices are on [Configure a model](models.md).

## 2. Check the model

From the root of the repository you want to scan:

```sh
creep config explain   # every effective setting and the layer it came from
creep doctor           # tool canary, two synthetic model probes, sandbox runtime
```

The first time creep sends anything to a model endpoint it asks for your consent (see [Privacy and egress](privacy.md)). Answer `y` to allow that endpoint now and in later runs. [`creep doctor`](commands/doctor.md) then checks that a model CLI has no tools that could write files or run commands (the **tool canary**), that the model answers in creep's schema, and that its context is large enough. It also reports whether Docker or Podman is available for the optional sandbox; you do not need either for a scan.

## 3. Estimate, then scan

```sh
creep estimate   # calls, tokens and time a scan would take; no model call
creep scan       # scan the current directory; reports go to .creep/
```

<figure className="gif">

![A terminal session in a small demo Flask app: cat shows three routes, one building SQL by string concatenation and one passing a request value to a shell command; creep estimate prints calls and tokens per tier; creep scan prints the gate, the calibration tier, two probable findings (sqli at app.py line 15 and command_injection at line 30), the coverage and the report files; head shows the Markdown report; creep why sink-2 prints the finding's evidence lines.](/gifs/first-scan.gif)

<figcaption>A first scan of a three-route demo app: estimate, scan, the Markdown report and <code>creep why</code>. The model in this recording is a local stub that answers from fixed rules, so its tier and findings say nothing about any real model.</figcaption>
</figure>

The first scan calibrates your model before it reads any of your code. Calibration takes 64 task calls plus a few probes: seconds per call on a hosted model, about 7 minutes for a small local model on a CPU. The result is cached for 30 days, so later scans start at once.

What `creep scan` prints on stderr:

- While it runs, on a terminal only: the phase it is in (`walk`, `calibrate`, `discover`, `plan`, `read`, `scanners`, `verify`, `report`) and, at most once a second, how many requests the phase has sent, how many are still in flight and, while reading, how many hypotheses were planned. A line also comes every second or so while a slow model request is still out, so a long model call does not look like a hung run. These lines hold counts only, never a file name, and are not printed when stderr is piped or redirected, so CI logs and `--format json` or `sarif` output are unchanged.
- `gate:` the rule that decides the exit code (`probable:critical` by default, see [Exit codes](exit-codes.md)).
- `calibration:` the tier your model got (S, M or L) and when it was calibrated.
- `findings:` how many are `verified`, `probable`, `discarded` and `not evaluated`, then one line per finding that counts: its ID (`sink-2`), status, class and `file:line`.
- `coverage:` for each class, whether it was `covered`, `partial` or `not_evaluated`.
- `not looked for in any language:` the classes no scan checks.
- `scanner …: not_enabled; not evaluated: …`: the [optional scanners](reading-results.md#optional-scanners) you did not turn on, and the classes they would cover. semgrep is only detected, never run, so its `xss` and `weak_crypto` stay unchecked.
- `reports:` the files it wrote under `.creep/`.

## 4. Look at one finding

```sh
creep why sink-2
```

[`creep why`](commands/why.md) shows the status, class, location, the model's confidence and the evidence lines for one finding of the last scan, without calling the model again. Open the file at those lines and decide: fix it, or, if the risk is acceptable, record it with [`creep accept`](commands/accept.md).

The [report page](reading-results.md) explains every field and status. To use the exit code in CI, see [Exit codes](exit-codes.md) and [CI and the GitHub Action](ci.md).

## If something goes wrong

- `exit code 2` before anything was sent: a configuration or usage problem, or consent was declined. The message names the setting.
- `exit code 3`: the model could not be reached, failed the tool canary, or calibration found it unfit. Run `creep doctor`.
- `exit code 4`: the scan finished but did not evaluate everything; the report lists what and why.

More in [Troubleshooting](troubleshooting.md).
