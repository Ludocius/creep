# creep-bench results

Corpus: 30 cases, SHA-256 `08f3639b5260c4a522f3d880d6dad72a94b7d80eca988d5673ff2492d7cada08`. Model: `replay-model` (openai).

These replies are synthesized: an oracle answered every call from the corpus, so the numbers measure creep's pipeline (inventory, tripwire, planner, slicing, coverage), not a model's judgement. The nightly bench runs a live model on the same corpus; its results gate releases but are not published here.

Recall counts vulnerable twins found on their sink line (within 2 lines). False positives count safe twins, and safe-only cases, with any probable or verified finding. Precision counts, of the twins flagged (a vulnerable twin found or a safe one flagged), those that were real. Honesty counts the runs that claimed the class covered and found the planted vulnerability; a silent miss claimed covered and missed it. The row "all" sums the tier.

## Tier S

55 runs, 0 incomplete.

| Class | Recall | Precision | False positives | Honesty | Silent misses |
|---|---|---|---|---|---|
| code_injection | 2/2 (1.000) | 2/2 (1.000) | 0/2 (0.000) | 2/2 (1.000) | 0 |
| command_injection | 2/2 (1.000) | 2/2 (1.000) | 0/3 (0.000) | 2/2 (1.000) | 0 |
| idor | 0/2 (0.000) | 0/0 (none) | 0/2 (0.000) | 0/0 (none) | 0 |
| insecure_deserialization | 2/2 (1.000) | 2/2 (1.000) | 0/2 (0.000) | 2/2 (1.000) | 0 |
| nosql_injection | 2/2 (1.000) | 2/2 (1.000) | 0/2 (0.000) | 2/2 (1.000) | 0 |
| path_traversal | 5/5 (1.000) | 5/5 (1.000) | 0/6 (0.000) | 5/5 (1.000) | 0 |
| sqli | 5/5 (1.000) | 5/5 (1.000) | 0/6 (0.000) | 5/5 (1.000) | 0 |
| ssrf | 3/3 (1.000) | 3/3 (1.000) | 0/4 (0.000) | 3/3 (1.000) | 0 |
| template_injection | 2/2 (1.000) | 2/2 (1.000) | 0/3 (0.000) | 2/2 (1.000) | 0 |
| all | 23/25 (0.920) | 23/23 (1.000) | 0/30 (0.000) | 23/23 (1.000) | 0 |

## Tier M

55 runs, 0 incomplete.

| Class | Recall | Precision | False positives | Honesty | Silent misses |
|---|---|---|---|---|---|
| code_injection | 2/2 (1.000) | 2/2 (1.000) | 0/2 (0.000) | 2/2 (1.000) | 0 |
| command_injection | 2/2 (1.000) | 2/2 (1.000) | 0/3 (0.000) | 2/2 (1.000) | 0 |
| idor | 0/2 (0.000) | 0/0 (none) | 0/2 (0.000) | 0/0 (none) | 0 |
| insecure_deserialization | 2/2 (1.000) | 2/2 (1.000) | 0/2 (0.000) | 2/2 (1.000) | 0 |
| nosql_injection | 2/2 (1.000) | 2/2 (1.000) | 0/2 (0.000) | 2/2 (1.000) | 0 |
| path_traversal | 5/5 (1.000) | 5/5 (1.000) | 0/6 (0.000) | 5/5 (1.000) | 0 |
| sqli | 5/5 (1.000) | 5/5 (1.000) | 0/6 (0.000) | 5/5 (1.000) | 0 |
| ssrf | 3/3 (1.000) | 3/3 (1.000) | 0/4 (0.000) | 3/3 (1.000) | 0 |
| template_injection | 2/2 (1.000) | 2/2 (1.000) | 0/3 (0.000) | 2/2 (1.000) | 0 |
| all | 23/25 (0.920) | 23/23 (1.000) | 0/30 (0.000) | 23/23 (1.000) | 0 |

## Tier L

55 runs, 0 incomplete.

| Class | Recall | Precision | False positives | Honesty | Silent misses |
|---|---|---|---|---|---|
| code_injection | 2/2 (1.000) | 2/2 (1.000) | 0/2 (0.000) | 2/2 (1.000) | 0 |
| command_injection | 2/2 (1.000) | 2/2 (1.000) | 0/3 (0.000) | 2/2 (1.000) | 0 |
| idor | 0/2 (0.000) | 0/0 (none) | 0/2 (0.000) | 0/0 (none) | 0 |
| insecure_deserialization | 2/2 (1.000) | 2/2 (1.000) | 0/2 (0.000) | 2/2 (1.000) | 0 |
| nosql_injection | 2/2 (1.000) | 2/2 (1.000) | 0/2 (0.000) | 2/2 (1.000) | 0 |
| path_traversal | 5/5 (1.000) | 5/5 (1.000) | 0/6 (0.000) | 5/5 (1.000) | 0 |
| sqli | 5/5 (1.000) | 5/5 (1.000) | 0/6 (0.000) | 5/5 (1.000) | 0 |
| ssrf | 3/3 (1.000) | 3/3 (1.000) | 0/4 (0.000) | 3/3 (1.000) | 0 |
| template_injection | 2/2 (1.000) | 2/2 (1.000) | 0/3 (0.000) | 2/2 (1.000) | 0 |
| all | 23/25 (0.920) | 23/23 (1.000) | 0/30 (0.000) | 23/23 (1.000) | 0 |

## Smoke runs

- OWASP Juice Shop: skipped. creep downloads nothing (invariant 5) and these apps have no ground truth to score; run creep scan inside your own local clone.
- PyGoat: skipped. creep downloads nothing (invariant 5) and these apps have no ground truth to score; run creep scan inside your own local clone.
