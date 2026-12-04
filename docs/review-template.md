# Review template

Every agent in the loop (tester, pentester, auditor) posts exactly one PR comment in this shape ([ADR 0041](adr/0041-agent-definitions.md)). Keep it short: one line per criterion, one row per finding.

```markdown
## <Role> verdict: <PASS | FAIL | ALLOW | BLOCK>

Scope: PR #<n>, head <sha>, issue #<n>. Ran: <commands>.

| Criterion | Result | Evidence |
|---|---|---|
| <acceptance criterion or check> | pass / fail / not verified | <file:line, test name or command output> |

| ID | Severity | Where | Finding | Fix |
|---|---|---|---|---|
| T1 | Critical / High / Medium / Low / Info | `path:line` | <what is wrong and who can trigger it> | <smallest fix> |

Not verified: <what could not be checked and why, or "none">.
```

- **Heading:** `## Tester verdict: PASS|FAIL`, `## Pentester review` (no verdict word; findings decide), `## Auditor verdict: ALLOW|BLOCK`.
- **IDs:** `T` tester, `P` pentester, `A` auditor, numbered per PR.
- **Severity** is real impact: exploitability, who can trigger it, existing mitigations. A confirmed Critical or High blocks the merge.
- No findings: write `No findings.` instead of the second table.
