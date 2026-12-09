---
sidebar_position: 5
title: Reading the report
description: The report files, finding statuses, coverage, what makes a run incomplete, and how to check one finding.
---

# Reading the report

`creep scan` prints a summary on stderr and writes its reports to `.creep/` in the scanned directory. Reports from earlier runs are removed first, so `.creep/` always holds the last run.

| File | For | Written when |
|---|---|---|
| `.creep/report.json` | tools and scripts; [schema v1](https://github.com/Ludocius/creep/blob/main/docs/schemas/report-v1.json), which only grows | `json` in `report.formats` (default) |
| `.creep/report.md` | people, pull request comments | `markdown` in `report.formats` (default) |
| `.creep/report.sarif` | GitHub code scanning and other SARIF 2.1.0 viewers | `sarif` in `report.formats` (default) |
| `.creep/report.html` | a browser | `html` in `report.formats` (off by default) |

`report.formats` is set in your user file or the policy, never by the scanned repository. `--format` chooses what `creep scan` prints to stdout (`text`, `json`, `sarif`, `markdown` or `html`).

Each run also keeps its own folder, `.creep/runs/<run>/`, with `egress.log` and the payload of every request sent (see [Privacy and egress](privacy.md)). The run ID is what [`creep resume`](commands/resume.md) takes.

## Finding statuses

Every finding has exactly one status, strongest first:

| Status | Meaning | Decided by |
|---|---|---|
| `verified` | A proof of concept, run in the sandbox against the app built from the repository, proved it. Only a nightly scan with the sandbox enabled verifies. `verified in 3/5 runs, intermittent` means it proved it in some runs only. | creep's own check, never the model |
| `probable` | The model, reading the code, judged the path vulnerable, and no PoC proved it (pr mode, no sandbox, or no PoC template for the class). | the model, through the reader |
| `discarded` | The model judged the path not vulnerable. Listed in JSON and Markdown, not in SARIF. | the model, through the reader |
| `not_evaluated` | Nobody decided, with a reason such as `budget`, `inconclusive`, `invalid_output` or `partial_slice`. | creep |

A finding's ID (`sink-2`) is what [`creep why`](commands/why.md), [`creep accept`](commands/accept.md) and [`creep reproduce`](commands/reproduce.md) take. Classes are rated for the gate: `sqli`, `command_injection`, `code_injection`, `insecure_deserialization` and `nosql_injection` are critical; `path_traversal`, `ssrf` and `template_injection` are high.

Extra labels can appear on a finding:

- `unstable discovery: seen in 2 of 3 runs`: with `--stability n`, a probable finding the model did not find every time.
- `unreliable_model`: the scan ran with `--allow-unfit-model` past a failed calibration.
- a suppression with its expiry and reason: a [baseline](commands/accept.md) entry matched it, so the gate skips it, but it is still listed.

## Coverage and "not looked for"

For each of the eight classes the report says `covered`, `partial` or `not_evaluated`, with the reason. Below it, every report lists the classes **no scan looks for** (`coverage.not_looked_for` in JSON), so that a clean report is never read as a clean bill of health. The `calibration scope:` line reminds you that calibration measured the model on language-neutral pseudocode, not on your repository's languages.

## Files that were not read

Some files are listed without being read, by design:

- `not_code` and `binary`: known non-code formats (images, archives, Markdown, lockfiles, certificates...).
- `vendor`: a tree your `.gitignore` ignores and git does not track, such as `node_modules/`.
- `unchanged`: left out of an incremental scan (`--changed`).

Others make the run **incomplete** (exit `4`): a file too large for one discovery call (`too_large`), a link or junction that could point outside the repository (`not_regular`), a scan past its deadline or budget (`budget`), a batch whose discovery canary the model missed. An incomplete run writes its reports and says what it did not evaluate; it never exits `0`.

## Check one finding

```sh
creep why sink-2
```

It prints the status, class, location, confidence and the evidence line ranges, and, when set, the stability, suppression or reason. It reads `.creep/` and calls no model. For a `verified` finding, `creep reproduce sink-2` runs its proof of concept again in the sandbox, with no model.

When you fix a finding, scan again. When you decide to live with it for now, see [`creep accept`](commands/accept.md) and baselines in [CI and the GitHub Action](ci.md).
