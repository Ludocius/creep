# creep report

creep `v0.0.0-test` (commit `0000000`) · report schema 1

Model: `m-large`, contract `openai`, tier `M`, calibration measured in this run.

**Run complete.** Every planned step and file was evaluated, except the files listed or counted under Not evaluated.

> **Incremental scan.** incremental scan (--changed): 1 listed file scanned, 1 listed path is no file creep reads (deleted, a directory, a link, or never walked); 2 unchanged files not evaluated (reason unchanged), and code they hold that a changed file reaches is not evaluated either.

## Findings

| ID | Class | Status | Location | Notes |
|---|---|---|---|---|
| `f1` | `sqli` | `verified` | `app/db.py:12` | `stable discovery: seen in 3 of 3 runs` |
| `f2` | `path_traversal` | `probable` | ``app/`tick`\|pipe.py:7`` | `unstable discovery: seen in 2 of 3 runs` |
| `f5` | `command_injection` | `probable` | `bad\xffutf8 #?%.py` |  |
| `f3` | `sqli` | `discarded` | `app/db.py:40` | `partial slice` |
| `f4` | `ssrf` | `not evaluated` | `svc/fetch.js:9` | `step cap` |

Run `creep why <id>` for the evidence behind a finding.

## Coverage by class

| Class | Status | Calibration detected / tasks | Recall 95% CI |
|---|---|---|---|
| `sqli` | `covered` | 9 / 10 | 0.596 – 0.982 |
| `path_traversal` | `partial` | 3 / 6 | 0.188 – 0.812 |
| `ssrf` | `not evaluated` | 0 / 0 | 0.000 – 1.000 |

The calibration measures following data from an input to a sink on language-neutral pseudocode tasks, not knowledge of the repository's languages.

## Not looked for

creep does not look for these classes in any language, so this report says nothing about them:

- memory-safety bugs in C, C++ and unsafe Rust, such as buffer overflows, use after free and format strings (`memory_safety`, CWE-119)
- cross-site scripting (`xss`, CWE-79)
- XML external entities (`xxe`, CWE-611)
- cross-site request forgery (`csrf`, CWE-352)
- open redirects (`open_redirect`, CWE-601)
- insecure direct object references (`idor`, CWE-639)
- missing authentication on a route or function (`missing_auth`, CWE-306)
- broken authentication, such as weak session, token or password checks (`broken_auth`, CWE-287)
- prototype pollution (`prototype_pollution`, CWE-1321)
- weak or misused cryptography (`weak_crypto`, CWE-327)
- race conditions (`race_condition`, CWE-362)
- regular-expression denial of service (`redos`, CWE-1333)
- business-logic flaws (`business_logic`, CWE-840)

**No class covers the 3 files left out by design (vendor 1, unchanged 2)**, listed or counted under Not evaluated.

vendor: 1 file, 48213 bytes listed without being read (ignored, untracked trees); each is listed under Not evaluated.

## Not evaluated

3 files left out by design (vendor 1, unchanged 2); do not read this report as covering them.

| File | Reason |
|---|---|
| `node_modules/pkg/index.js` | `vendor` |

unchanged: 2 files outside --changed; only the JSON report lists their paths.

## Data handling

3 requests, 2050 bytes after redaction, sent to 2 endpoints (from `egress.log`; each payload is in `payloads/`).

| Endpoint | Models | Requests | Bytes | Tokens in / out | Outcomes |
|---|---|---|---|---|---|
| `http://127.0.0.1:8080/v1/chat/completions` | `local\|model` | 1 | 50 | 0 / 0 | `http_error` 1 |
| `https://api.example.com/v1/messages` | `m-large`, `m-small` | 2 | 2000 | 300 / 40 | `no_result` 1, `ok` 1 |

Redacted before sending: `AWS_KEY` 3, `EMAIL` 1.
