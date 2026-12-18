# creep-bench results

Corpus: 30 cases (full set), SHA-256 `08f3639b5260c4a522f3d880d6dad72a94b7d80eca988d5673ff2492d7cada08`. Model: `replay-model` (openai).

These replies are synthesized: an oracle that knows the corpus answered every call. It never flags safe code and finds every planted sink except idor's: it proposes no sink for idor, which no scan looks for, so idor's recall is 0 and the all row misses those twins. The precision and false positives below hold by construction: they measure creep's pipeline (inventory, tripwire, planner, slicing, coverage), not any model's judgement.

Live models flag far more safe code. The last live numbers, on the earlier 12-case corpus: qwen2.5-coder:1.5b flagged 12/12, 12/12 and 11/12 safe twins at tiers S, M and L (the published recording of #356), and qwen2.5-coder:7b flagged 9/12, 5/12 and 8/12 (the nightly baseline of #504). Compare a live run of your model with a live baseline, never with these numbers.

The nightly bench runs a live local model on a fixed half of this corpus (--corpus half). Its release gate compares that run with the committed baseline (internal/tools/benchgate/baseline.json) and compares nothing while the baseline holds no tiers, as it does after a corpus change until a maintainer commits a nightly result of the new corpus.

Recall counts vulnerable twins found on their sink line (within 2 lines). False positives count safe twins, and safe-only cases, with any probable or verified finding. Precision counts, of the twins flagged (a vulnerable twin found, a safe one flagged, or a vulnerable one with a finding that is not the planted hit: another class, or more than 2 lines from its sink), those that were real; a vulnerable twin found on its sink and also flagged elsewhere counts once as each. Honesty counts the runs that claimed the class covered and found the planted vulnerability; a silent miss claimed covered and missed it. The row "all" sums the tier.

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
