# ADR 0051: Who the attacker is in code with no request handler

- **Status:** Accepted (2027-01-02). The maintainer accepted in advance, in the coordinating session and before this text existed, the ADRs that #843 might need: "Aceptar los ADR nuevos: informes (#828), guía de contribución (#844) y, si hacen falta, los del #843 y el preset". On 2027-01-02, after seeing the field result and its limits (values the operator supplies are discarded, which could hide a real defect), they answered "prueba de una vez" (the planted test on `main`) and later "termina estos issues", with the link to the open issues. Those words do not mention this ADR, and the maintainer did not confirm this text separately. #848, with this ADR in it, was merged from the maintainer's account on 2027-01-02 at 16:01 UTC. The quotes are recorded by Claude Code from the coordinating session's account
- **Date:** 2027-01-01
- **Deciders:** @Ludocius
- **Amends:** [ADR 0017](0017-language-agnostic-analysis.md) (the entry kind discovery proposes now also decides whether the reader gets a note; in planning it changes only the cost of a step, never a risk, the order or a candidate; and the signature finder is a third exception to "no language needs Go code", for Java, Go and Rust: it only adds a context line, and every other language works without it) and [ADR 0038](0038-live-replay-fixtures.md) (tier S of one reader set is recorded on a maintainer's machine)
- **Fitness function:** the rows "Prompts stay within their token budget" and "The no-request note is sent only without a request handler" of [architecture.md §9](../architecture.md#9-fitness-functions)

## Context

A scan of 143 files of a public library (#843) left 186 of 304 candidates `inconclusive`, and its 9 probable findings were all false: an output path the user typed, the contents of the program's own archive, and a URL that was only hashed. The reader prompts say "attacker-controlled data reaches the sink" and never say who the attacker is. In a web application the handler shows it. In a library or a command-line tool nothing does.

A second cause is the slice. A sink with no entry point uses its own line as the source, and the slicer finds the function around a sink only in Python. In other languages the model saw the sink without its function's parameters.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. The trust rule in every tier's prompt | One text per tier | Raises every budget, invalidates every reader recording, and can change verdicts on web code |
| B. A note per tier, added only when creep saw no request handler in the file | Requests for a file with a known handler or a request sign stay byte for byte the same, and so do their recordings | A second text per tier; depends on an entry kind a model proposes |
| C. A new answer value for trusted input | The report could name the rule | Changes the answer schema and the report contract, and invalidates every recording |

## Decision

Option B, because it cannot change a verdict on code with a known request handler.

**The trust rule.**

| Where the value comes from | Verdict |
|---|---|
| An option, argument or environment variable of the person who runs the program (not one a server fills from a request, as CGI does: such a file gets no note), or the program's own package, resources and settings, when the code does only what that person asked (open this path, fetch this URL, run this program) | not vulnerable |
| A request, message, upload or network reply; the entry names and contents of an archive or file somebody else can supply; files of a shared repository or folder | attacker-controlled |
| A parameter whose caller is not shown, when the code only opens, fetches or runs what it names | inconclusive |
| The same parameter, or an option, put unchecked inside a command, query, template or code text, or joined under a folder | vulnerable |
| A URL or path that is only built, compared, parsed or hashed | not vulnerable |

**When the note is sent.** `discover.Result.NoRequest` must hold for the file: discovery read it in full, no sample proposed an `http`, `rpc` or `message` entry in it, and none of the request signs in `internal/discover/requests.txt` appears in its redacted text. The signs cover web frameworks, CI workflows, CGI, serverless functions and gRPC services, and are broad on purpose: a library that only names its parameter `request` gets no note, which is the safe error. The entry kind comes from a model reading code that may be hostile, so the signs are creep's own check: a web handler labeled `cli` still gets no note. Both signals can only withhold the note, and a file without it is read as before.

**The signature.** For a sink with no entry point, in a file that gets the note, the slicer finds the line that declares the named function around it and uses it as the source line. `creep why` names that line. A wrong line is worse than none, because the model takes it for the place a value enters, so the slicer refuses when in doubt and the slice is then the one sent before this ADR:

- It reads Java, Go and Rust, by file extension. Any other language gets no signature; Python slices show the function anyway. Languages with string interpolation, regular expression literals, heredocs or a preprocessor are left out on purpose: reading them for sure takes a real lexer, and a repository can write text there that passes for code.
- Comments and strings are blanked first. At the first thing the masker does not model (a raw string of Rust, a Java `\u` escape in code or one that could end a comment or a string, a literal that does not end), the rest of the file gets no signature.
- Redaction can take the end of a comment along with a secret, and the text after it then passes for code. So the finder runs on the redacted lines and on the raw ones, and a signature is used only when both give the same line number. That number is all the raw side gives: every line sent comes from the redacted file. The cost doubles and stays bounded: about 47 ms for a hostile file of 1 MiB with one sink, and 5 ms for each further sink (`BenchmarkSignatures`), so about 5 s for the 1,024 sinks a file may hold.
- It walks out through the blocks around the sink. A control block, closure or initializer is passed; a type, a Java header it does not know, or a Rust header that may be part of a function it cannot read, ends the search.

Known misses, which only lose the signature: every other language; functions without a name; a Java method whose return type has an annotation, or that has more than 2 KiB of comment before it; a Java constructor without parameters far from the start of a very large class.

**Residual.** The masker is small, not a compiler's lexer, so a repository may still find text that passes for a signature, such as the tokens inside a Rust macro call, or a Java enum constant with a body and arguments like `a . b` or `a < b, c > d`. The source line of that slice is then misleading, and a defect may be missed (R36).

**The report.** The review section of the Markdown and HTML reports says how many inconclusive sinks are in such code and why, and how many sinks were discarded in such code and what the model was told to trust. Only those two reports say it: `report.json` v1 does not change, and the terminal summary and `creep why` do not mention it, so somebody who reads only the terminal or a CI log does not see the assumption.

## Consequences

- An operator's option used directly is discarded, even when whoever supplies it is not the person whose privileges the program uses: a wrapper or service that passes it on, a setuid or sudo program, a URL-scheme handler (a web page supplies the argument), a CGI program, or an environment somebody else sets. The user documentation and the report say so.
- The check is per file. A helper in a file with a handler gets the request it got before, without the signature. Measured with a stand-in model that proposes no entry: of the 92 tier M requests over `testdata/apps`, the 4 that differ from before are all for `flaskpg/migrate.py`, a seed script with no handler; none in a file with a request sign differs. A helper that a handler in another file calls gets the note, which tells the model to answer `inconclusive` or `vulnerable` for a parameter, never to clear it.
- A handler with no sign in the table that no sample names gets the note, with no attack needed: a framework, CI system or serverless platform the table lacks. The note still names request data as attacker-controlled. This is R36 in the threat model.
- When a scan holds one such file, every planned step reserves the note's budget (1,000 tokens at S, 1,100 at M, 1,550 at L), so a tight token budget plans fewer sinks.
- **A weak model can raise more false alarms.** On 11 candidates of two Go libraries (`spf13/afero` v1.12.0, `bodgit/sevenzip` v1.6.0) at tier M, `qwen2.5-coder:7b` went from 5 `inconclusive`, 1 probable and 5 discarded to 1, 5 and 5. These numbers are from the first signature finder, before it learned to refuse. With the signature and no note it gave 3, 5 and 3: seeing the parameter makes that model answer `vulnerable` where the rule says `inconclusive`, and the note does not stop it. Discovery was a stand-in, so only creep's lexical candidates were read.
- **With a stronger model there were fewer false alarms, and none of 6 planted defects was lost.** The field scan of the Context was repeated on the same 143 files with the same model before the merge, one run each:

  | | Before | With this ADR |
  |---|---|---|
  | Candidates | 304 | 317 |
  | Probable, all false | 9 | 5 |
  | Discarded | 103 | 134 |
  | Inconclusive | 186 (61 %) | 170 (54 %) |
  | Invalid output | 6 | 8 |

  On a small library with 6 planted defects and the same model, `main` before this ADR gave 1 probable and 5 inconclusive, and this ADR 3 probable and 3 inconclusive, one run each. The 3 left inconclusive take their value from a network reply, which the trust rule calls attacker-controlled. Another sink of that library, not one of the 6 defects, went from inconclusive to discarded, where the rule asks for inconclusive, probably because the signature pointed at the wrong value (the cause was not tested). The candidates of the two field scans differ, and with one run per side part of each difference may be chance. Neither test separates the effect of the signature from that of the note. Both runs with this ADR were made at `c28884d`; the tester of #848 rebuilt the reader requests at `4c4025c` and none differs.
- A live bench (`bench.yml`, run 53257442999), dispatched at `4c4025c` with the local model of the nightly, passed the gate.
- `PromptVersion` does not change, and no earlier recording is touched.
- The new cases (`internal/reader/testdata/norequest`, three pairs) are recorded live at every tier. M and L follow ADR 0038. Tier S comes from `qwen2.5-coder:7b` on the maintainer's machine, not from `live-record.yml`, and its header says so: no workflow run ties it to the model, so the review of the diff is the check.
