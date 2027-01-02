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

![A terminal session in a small demo Flask app: cat shows three routes, one building SQL by string concatenation and one passing a request value to a shell command; creep estimate prints calls and tokens per tier; creep scan shows its progress line (walk, calibrate, discover, read, report, done) and then a summary: the scan is complete, the gate failed with exit 1, two open findings (sqli at app.py line 15 and command_injection at line 30), the next command, creep why sink-1, and the report files; head shows the Markdown report; creep why sink-1 prints the finding's evidence lines.](/gifs/first-scan.gif)

<figcaption>A first scan of a three-route demo app: estimate, scan, the Markdown report and <code>creep why</code>. The model in this recording is a local stub that answers from fixed rules, so its tier and findings say nothing about any real model.</figcaption>
</figure>

The first scan calibrates your model before it reads any of your code. Calibration takes 64 task calls plus a few probes: seconds per call on a hosted model, about 7 minutes for a small local model on a CPU. The result is cached for 30 days, so later scans start at once.

On a terminal, one line on stderr shows where the scan is while it runs, then a short summary prints. Notices, such as how many source files discovery sends, come before it and are left out here:

```text
walk ━━━ calibrate ━━━ discover ━━━ read ━━━ report ●●   done · 2m14s

Scan      complete: 12 files, every kind of flaw creep looks for
Gate      FAILED, exit 1: 1 open finding at probable:critical
Findings  1 open

Open findings (probable: the model traced input to a sink; nothing was run to prove it)
  app/orders.py:42    sqli  sink-2

Next      creep why sink-2

No scan proves code safe. Outside creep's scope: XSS, CSRF, missing authentication and others,
listed in the report. Optional scanners are off: secrets, vulnerable dependencies.
Details   .creep/report.json  .creep/report.md  .creep/report.sarif
```

- The progress line names the phases this scan has (`walk`, `calibrate`, `discover`, `read`, `scanners` and `verify` when they are on, `report`; planning counts as `read`), with the requests sent so far, or the questions answered while reading, and the time. It holds counts only, never a file name. If the scan stops early it says why, as in `stopped: budget ran out`. In a window under 90 columns only the current phase prints; widen it and the whole line comes back.
- `Scan` says `complete` only when creep evaluated everything except files left out by design; otherwise `INCOMPLETE` and the reason.
- `Gate` is the rule and the exit code creep returns (see [Exit codes](exit-codes.md)).
- `Findings` counts what is open, and apart from it accepted risks and baseline entries. Each open finding has its `file:line`, class and ID; a space in a file name prints as `\x20`.
- `Skipped`, `Scanner`, `Sandbox`, `Model` and `Note` lines print only when they have something to say, such as files left out by design, or a model that failed calibration (`UNRELIABLE`).
- `Next` is the command or step to take now.

Color only repeats what the words say. [`NO_COLOR`](https://no-color.org) turns it off. With `TERM=dumb`, with `CI` set, or on a Windows console without ANSI support there is no color and no moving line: plain phase lines with counts print instead, at most one a second. With `--log-level warn` no progress prints. The first time you use creep on a terminal, if you have no `~/.creep/config.yaml` and no stored consent yet, it also prints its name once; an empty file, `welcome`, in [creep's user folder](troubleshooting.md) records that.

### The full text

When stdout is a pipe or a file (`creep scan | more`), or in CI (`CI` or your provider's variable is set) even on a terminal, the text is longer and never changes with the terminal:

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
