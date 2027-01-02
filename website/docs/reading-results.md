---
sidebar_position: 5
title: Reading the report
description: The report files, finding statuses, coverage, what makes a run incomplete, and how to check one finding.
---

# Reading the report

`creep scan` prints a summary (on a terminal a [short one](first-scan.md), through a pipe the [full text](first-scan.md#the-full-text)) and writes its reports to `.creep/` in the scanned directory. Reports from earlier runs are removed first, so `.creep/` always holds the last run.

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
- `test file`, `build file` or `generated file` (`file_role` in JSON): the finding sits in test code, a build, CI or migration script, or generated code, judged by its path alone. When the budget cannot cover every sink, creep reads production code first, so a `budget` or `step_cap` finding with one of these labels was left for that reason.
- a suppression with its expiry and reason: a [baseline](commands/accept.md) entry matched it, so the gate skips it, but it is still listed.

## Libraries and command-line tools

In a web application the request handler shows what an attacker controls. A library or a command-line tool has none, so when creep sees no request handler in a file it tells the model whom to trust:

| The value comes from | creep treats it as |
|---|---|
| An option, argument or environment variable of the person who runs the program, or the program's own package and settings | trusted, when the code does only what that person asked, such as writing to the path they typed |
| A request, message, upload or network reply, the entry names and contents of an archive somebody else can supply, or files of a shared repository or folder | attacker-controlled |
| A function parameter whose caller is not shown | undecided (`inconclusive`) when the code only opens, fetches or runs it; a finding when it goes unchecked into a command, a query or code, or is joined under a folder |

This means creep can discard a path that is only safe because you run the tool yourself. Check the discarded sinks by hand when somebody else supplies the value: a service or wrapper that passes options on, a setuid or `sudo` program, a URL-scheme handler (a web page supplies the argument), a CGI program, or an environment variable another user can set. **Needs manual review** in the Markdown and HTML reports says how many sinks were discarded in code with no request handler, whatever the reason.

A library usually gets many `inconclusive` sinks, because whether an attacker controls a parameter depends on code outside it. The same section says how many there are. Check that callers pass only values they trust.

## Coverage and "not looked for"

For each of the eight classes the report says `covered`, `partial` or `not_evaluated`, with the reason. Below it, every report lists the classes **no scan looks for** (`coverage.not_looked_for` in JSON), so that a clean report is never read as a clean bill of health. The `calibration scope:` line reminds you that calibration measured the model on language-neutral pseudocode, not on your repository's languages.

## Optional scanners

Every report ends with one `scanner` line per optional scanner and the classes it would cover:

```output
scanner gitleaks: not_enabled; not evaluated: hardcoded_secret
scanner osv-scanner: not_enabled; not evaluated: vulnerable_dependency
scanner semgrep: not_enabled; not evaluated: xss, insecure_deserialization, weak_crypto
```

`not evaluated` means nothing in this run looked for those classes; it is not a finding. creep runs two scanners, offline, when you enable them:

| Scanner | Finds | Rated | Needs |
|---|---|---|---|
| [gitleaks](https://github.com/gitleaks/gitleaks) | `hardcoded_secret` | high | the `gitleaks` binary on your `PATH` |
| [osv-scanner](https://github.com/google/osv-scanner) | `vulnerable_dependency` | high | the `osv-scanner` binary on your `PATH`, and an offline database |
| semgrep | (never run) | | creep ships no semgrep rules, so it only detects the binary |

To turn them on:

1. Install the binary (for example `brew install gitleaks osv-scanner`, or a release from each project's GitHub page). It must be on your `PATH` and outside the repository and the current directory; a match there is refused. On Windows only an `.exe` runs.
2. List it in your user file, a `--config` file or the policy. The repository's `creep.yaml` cannot, since a repository must not choose what programs run on your machine:

   ```yaml title="~/.creep/config.yaml"
   scanners:
     enabled: [gitleaks, osv-scanner]
   ```

3. For osv-scanner, point `OSV_SCANNER_LOCAL_DB_CACHE_DIRECTORY` at a local database holding `osv-scanner/<ecosystem>/all.zip` for every lockfile ecosystem in the repository (see osv-scanner's [offline mode](https://google.github.io/osv-scanner/usage/offline-mode/)). Without the variable it is not run, because it would go online; with an ecosystem missing, it is `failed` and the run is incomplete (exit `4`).

gitleaks runs on files only, with creep's own rules: a `.gitleaksignore` in the repository is never honored, so the repository cannot hide a secret. An enabled scanner that fails makes the run incomplete rather than quietly clean.

So **cross-site scripting and weak cryptography are not looked for** by any scan, as the [introduction](intro.md#what-it-is-not) says: semgrep's line only names the classes it would cover if creep ran it. `insecure_deserialization` appears there too, but creep's own reader covers it.

## Files that were not read

Some files are listed without being read, by design:

- `not_code` and `binary`: known non-code formats (images, archives, Markdown, lockfiles, certificates...).
- `vendor`: a tree your `.gitignore` ignores and git does not track, such as `node_modules/`.
- `vendor_tree`: such a tree listed once by its directory, without walking it, when your git index agrees with the working tree; its files and bytes are not counted.
- `unchanged`: left out of an incremental scan (`--changed`). Only the JSON report lists these by path; the others count them.

The reports and the text output count these apart from the files that were cut short: `files not evaluated in full: 9, and 11867 files left out by design (unchanged 11867)` means 9 real gaps.

Others make the run **incomplete** (exit `4`): a file too large for one discovery call (`too_large`), a link or junction that could point outside the repository (`not_regular`), a scan past its deadline or budget (`budget`), a batch whose discovery canary the model missed. An incomplete run writes its reports and says what it did not evaluate; it never exits `0`.

## Check one finding

```sh
creep why sink-2
```

It prints the status, class, location, confidence and the evidence line ranges, and, when set, the stability, suppression or reason, with the reader's verdict, the sink line, the file role of a non-production file and, for a sink that was not evaluated, the cause in plain words. It reads `.creep/` and calls no model. For a `verified` finding, `creep reproduce sink-2` runs its proof of concept again in the sandbox, with no model.

When you fix a finding, scan again. When you decide to live with it for now, see [`creep accept`](commands/accept.md) and baselines in [CI and the GitHub Action](ci.md).
