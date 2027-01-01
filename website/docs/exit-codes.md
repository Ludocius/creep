---
sidebar_position: 6
title: Exit codes and the gate
description: What each creep exit code means, how the gate decides, and how baselines and accepted risks change it.
---

# Exit codes and the gate

Every creep command ends with one of five exit codes. A CI job needs nothing else to decide pass or fail ([ADR 0007](https://github.com/Ludocius/creep/blob/main/docs/adr/0007-exit-code-incomplete.md)).

| Code | Meaning | What to do |
|---|---|---|
| `0` | Nothing blocking. | Nothing. |
| `1` | Gate exceeded: a finding reached the gate of the scan's mode. | Read the findings; fix them or accept them. |
| `2` | Usage, configuration or consent error. Nothing was scanned, or nothing was sent. | Fix the flag, the config key or grant consent; the message names it. |
| `3` | Model, tool canary, calibration or sandbox error, including a model calibration found unfit, or a model budget that ran out before the scan reached the repository (during the canary, calibration or a recipe's fixture checks). From `creep update`: the update was stopped and nothing was replaced. | Run `creep doctor`; for a budget, run `creep estimate` and raise the value it prints; for an update, see [`creep update` exits 3](troubleshooting.md#creep-update-exits-3). |
| `4` | Incomplete run: the report is written, but not everything was evaluated. | Read the report's not-evaluated list and its reason. For `send_failed`, stderr names the failure: see [My scan stopped on a failed call](troubleshooting.md#my-scan-stopped-on-a-failed-call). |

An incomplete run never exits `0`, even when the gate also trips: a verdict over partial coverage is not trustworthy, so `4` wins over `1`.

<figure className="gif">

![A terminal session: creep scan prints its gate line and two probable critical findings and exits 1; creep scan --stability 9 is refused with exit 2; creep accept records both findings as accepted risks for 30 days; creep scan --baseline creep-baseline.json lists both findings as suppressed and exits 0; cat shows a GitHub Actions workflow that uses the creep Action.](/gifs/exit-codes.gif)

The recording shows the output of an earlier version: on a terminal, `creep scan` now ends with a [shorter summary](first-scan.md).

<figcaption>Exit <code>1</code> on a blocking finding, <code>2</code> on a bad flag, <code>0</code> once the reviewed findings are accepted risks in a baseline, and the workflow that turns these codes into a CI check. Recorded with a local stub model.</figcaption>
</figure>

## The gate

A gate is `<status>:<severity>`: the scan fails on any finding with at least that status and severity. `probable` includes `verified`, and a lower severity is stricter. Severities are `critical`, `high`, `medium`, `low` and `info`.

A finding's severity comes from its class, never from the model ([ADR 0009](https://github.com/Ludocius/creep/blob/main/docs/adr/0009-scan-and-why-contract.md)):

| Severity | Classes |
|---|---|
| `critical` | `sqli`, `command_injection`, `code_injection`, `insecure_deserialization`, `nosql_injection` |
| `high` | `path_traversal`, `ssrf`, `template_injection`, and the optional scanners' `hardcoded_secret` and `vulnerable_dependency` |

No class is rated `medium`, `low` or `info` today. Those levels exist so a gate can say "this severity or worse": `probable:medium` fails on every critical and high finding, exactly like `probable:high`.

| Mode | Gate (default) | Chosen by |
|---|---|---|
| `pr` | `gates.pr`: `probable:critical` | the default |
| `nightly` | `gates.nightly`: `verified:high`, **and** `gates.pr` | `--mode nightly`, or a GitHub Actions `schedule` event |

- Only a nightly scan with the sandbox enabled builds the app and runs proofs of concept. When it could not verify, it reads `gates.nightly` at probable (`verified:high` becomes `probable:high`), so an unverified finding cannot slip through.
- The mode is never a config key: only `--mode` or the CI event picks it.
- The scanned repository's `creep.yaml` may only make a gate **stricter**.
- Every scan prints one `gate:` line saying which rule applied.

## Baselines and accepted risks

To fail only on **new** findings, take a baseline from a complete scan, commit it, and pass it to every scan:

```sh
creep scan --baseline creep-baseline.json --baseline-write   # once, from a complete run
creep accept sink-3 --expires 90d --reason "admin-only tool, fix in #12"
creep scan --baseline creep-baseline.json                    # every later scan
```

A finding matches an entry by fingerprint (class, path and redacted sink line), so moving lines keeps the match; editing the sink line makes it new. Every entry expires: baseline entries after 90 days, accepted risks when you say, at most 365 days. A suppressed finding is still listed in every report with its expiry and reason; only the gate skips it. A `not_evaluated` finding is never suppressed, and an incomplete run still exits `4`.

- **A missing file is created.** With `--baseline-write`, a `--baseline` file that does not exist yet starts empty and is written after the run; without `--baseline-write`, a missing file is an error. `creep accept` also creates `creep-baseline.json` (or the `--baseline` file) when it is missing.
- **Only a complete run writes.** An incomplete run, or one that left files not evaluated (beyond vendor, generated, minified, non-code and binary files), writes nothing: a baseline from it would drop what it did not read.
- **Entries expire, and CI fails again.** 90 days after `--baseline-write`, its entries stop suppressing: the same findings count again and the job exits `1`. That is on purpose, so old findings get a fresh look.
- **To renew**, review the findings, then run `--baseline-write` again from a complete scan and commit the file. It rewrites every baseline entry from today's findings with a new 90-day expiry, drops the expired ones and the ones whose finding is gone, and keeps each unexpired accepted risk as it is. An expired accepted risk is renewed only by a new `creep accept`.

In a pull request, read the baseline from the **base** commit so the pull request cannot suppress its own finding. The [GitHub Action](ci.md) does this for you.
