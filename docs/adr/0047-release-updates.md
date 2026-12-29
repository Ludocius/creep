# ADR 0047: Tell the user when creep may be out of date, and how creep updates itself

- **Status:** Accepted (2026-12-17, maintainer: "acepto el ADR 0047, sigue" in the session that coordinated #730)
- **Date:** 2026-12-17
- **Deciders:** @Ludocius
- **Amended by:** the #750 amendment below (text and checks brought in step with the code) and the [#795 amendment](#amendment-795-2026-12-29-the-release-environment) (Accepted: the signing job's environment)
- **Amends:** AGENTS.md invariant 5 and [architecture.md](../architecture.md) (only once Accepted, and only parts 2 and 3 below)
- **Fitness function:** part 1: `cli/stalenotice_test.go:TestStaleNotice`, `TestStaleNoticeOnVersion`, `TestStaleNoticeOnScan`, `TestStaleNoticeOnDoctor`, `TestForMCPDropsStaleNotice`, `buildinfo/date_test.go:TestBuiltAt`, `buildinfo/tag_test.go:TestTagged`, and the existing `TestNetImportFailsBudget` and reach checks; parts 2 and 3: the row "creep update installs only a verified newer release" of [architecture.md §9](../architecture.md#9-fitness-functions) (threat model U1 to U5)

## Context

On 2026-12-17 a scan of an open-source repository ran with `creep` v0.9.0 from `~/go/bin` while v0.11.0 was out (#730). The results looked current but came from a binary two releases old, and nothing said so. The maintainer asked for a notice, and for creep to update itself, manually or automatically.

Invariant 5 says creep makes no network call except to configured model endpoints, and invariant 1 says only `internal/gateway` opens connections. A silent version check would break both: it is the "phone home" the invariants exist to forbid. An update also crosses the supply-chain boundary: a binary that replaces itself runs whatever it downloaded on the next command.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Offline notice only: the binary compares its own build date with the clock | No network, no new trust boundary, works on air-gapped hosts | Says "may be out of date", never "v0.12.0 is out"; a `go install` build carries no date |
| B. A + `creep update`, run only when the user types it, verified before it replaces anything | The user asks for every connection; verification matches the documented install steps | New network path to GitHub Releases; needs an invariant 5 amendment and supply-chain rows |
| C. B + opt-in automatic update (user-level, off by default) | Users who opt in stay current | A connection the user did not type at that moment; needs the strictest scoping |
| D. Automatic check on every run, on by default | Always current | Telemetry-shaped traffic by default; breaks invariant 5's intent; refused |

## Decision

All three parts in this order; part 1 ships now, parts 2 and 3 only after this ADR is Accepted by the maintainer.

**1. Offline staleness notice (no network; ships with this ADR as Proposed, since it changes no invariant).** The release and `make build` link the commit time into `internal/buildinfo` (`-X .../buildinfo.date=<Unix seconds>`: GoReleaser's `CommitTimestamp`, `git log -1 --format=%ct`), falling back to the toolchain's `vcs.time`. `scan`, `doctor` and `version` print one escaped stderr line, `<command>: notice: ...`, with `https://github.com/Ludocius/creep/releases`, when the build is not a release tag (`dev`, `git describe` past a tag, `-dirty`, a pseudo-version), carries no date (`go install` from the module proxy), or is more than 60 days older than the clock. It is an info line: `--log-level warn` or `error`, or `log.level` in the user file, `--config` or the policy, hides it; a repository's `creep.yaml` cannot, since it may only make `log.level` louder (ADR 0001, #714). `doctor` prints it before any config error, so a first run with no model sees it; `version` reads the config only for `log.level` and ignores a load error; scans run through `creep mcp` omit it, since the client reads the scan's log, not advice about the server's binary. It never changes an exit code and opens nothing. A commit time, not the build time, keeps release builds reproducible.

**2. `creep update` (manual; needs Accepted).** Only when the user types it, and never from `creep mcp`. Every request goes through `internal/gateway` with a fixed allowlist of the GitHub release hosts (`api.github.com` for the latest release tag, `github.com` and its release download host for assets) and nothing else; a redirect is followed only to a host on that list, any other is refused. Every request is recorded in a user-level `egress.log`, with no repository text, path, user name or identifier in any request beyond a fixed User-Agent. It:

- resolves `os.Executable` through every symlink (and on Windows junction) first, and works on that real path only: Homebrew links `bin/creep` into its `Caskroom`, so detection on the link alone would miss it;
- refuses, and prints the manager's own command instead, when that real path was installed by a package manager: a Homebrew `Caskroom` or `Cellar` path, a Scoop `apps\\creep` path, or `go install` (`buildinfo` from the module proxy, or a binary under `GOBIN`/`GOPATH/bin`); it never overwrites them;
- refuses, with exit 3 and nothing replaced, when the binary or its directory is not owned by the user running creep, or is writable by group or others, or when any directory from it up to the home directory (or the volume root) is a link or writable by others: the same checks the gateway makes on the model CLI's working directory (threat model C2), so another local user cannot swap the file between verification and replace;
- refuses when the running build is not a release tag (`dev`, `git describe` past a tag, `-dirty`, a pseudo-version): its version cannot be compared, so no downgrade check is possible. An explicit flag (`--from-untagged`) lets a developer replace such a build, and still verifies everything below;
- refuses a release that is not newer than the running version (no downgrade, no same-version reinstall) and any tag that is not `vMAJOR.MINOR.PATCH`; release candidates only with an explicit flag;
- downloads the archive for `GOOS/GOARCH`, `checksums.txt` and the release's Sigstore bundle for `checksums.txt`, each with a size cap, and verifies, before anything is written beside the binary: the archive's SHA-256 against `checksums.txt`; the bundle's signature over `checksums.txt`, its certificate chain and its Rekor inclusion proof, **offline**, against a Sigstore trusted root pinned in the binary (refreshed by a creep release, never fetched at run time), with the certificate identity `https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/<tag>` and issuer `https://token.actions.githubusercontent.com`; and the SLSA provenance attestation from the release assets, verified the same offline way, where the release has one. *Corrected (#745): the SLSA provenance attestation is not a release asset, so `creep update` does not check it; it verifies the Sigstore bundle over `checksums.txt` and the archive's digest, as threat model U1 records. This corrects the text to match the code; it is not a new decision.* **It fails closed:** unless the signature is actually verified, it replaces nothing and exits 3. A digest match alone is never enough, a missing bundle is a failure, and there is no "skip verification" flag. Any other failure, a truncated or oversized download, or a tag mismatch between the API answer, the certificate's ref and the asset names also stops the update with exit 3 and changes nothing;
- extracts only the `creep` binary to a temporary file in the same directory (same filesystem), checks it runs `version` and reports the expected tag, then replaces the old binary atomically, keeping it as `creep.bak` (`creep.exe.bak`): on Unix a `rename`, on Windows rename the running `.exe` aside, then rename the new one into place, rolling back on error.

Verification needs no host beyond the allowlist above: no Sigstore TUF, Rekor or Fulcio request and no GitHub attestations API call, because the bundle carries the inclusion proof and the trusted root is pinned. creep never runs a host `cosign` or `gh` for it. If offline bundle verification needs a new direct dependency, that is its own ADR (invariant 6), and `creep update` does not ship until that ADR is accepted: there is no digest-only interim.

**3. Automatic update (opt-in; needs Accepted).** A user-level key `update.mode: off | notify | auto`, default `off`; the project `creep.yaml` cannot set it (ADR 0001), nor raise it. `notify` checks for a newer tag at most once every `update.every_days` (default 7, minimum 1) through the same gateway path and prints one line; `auto` also runs part 2's verified update. Neither runs when `CI` or `GITHUB_ACTIONS` is set, inside `creep mcp`, or during a scan: the check runs before the command starts, never in the middle of a run, and a failure is a warning, never an exit code. Every check is in `egress.log`.

**Invariant 5, amended on acceptance:** "No telemetry. No network calls except to configured model endpoints, and to the GitHub release hosts when the user runs `creep update` or has set `update.mode` in their user config, a `--config` file or policy, never a project `creep.yaml` (ADR 0047); these send nothing about the user or the repository." Invariant 1 is unchanged: those calls go through `internal/gateway`.

**Threat-model rows, added by the pull request that implements parts 2 and 3:**

| ID | Threat | Mitigation |
|---|---|---|
| U1 | A compromised or substituted release (stolen token, poisoned asset, a look-alike repository) | Digest from `checksums.txt`; Sigstore bundle verified offline against a pinned trusted root, bound to the release workflow identity and tag; SLSA attestation (*Corrected (#745):* not checked, see threat model U1); fail closed (exit 3, nothing replaced) unless the signature verifies, never digest-only; host allowlist pinned in the gateway, redirects only within it; immutable releases (#705) |
| U2 | Downgrade or replay: an attacker serves an older, vulnerable but validly signed release | Refuse a tag not newer than the running version; refuse an untagged running build unless `--from-untagged`; the tag must match the signed identity's ref and the asset names |
| U3 | TOCTOU on replace: the downloaded file is swapped between verification and replace, or the target path is a link | Resolve `os.Executable` through links first; refuse a binary or directory not owned by the user or writable by others, and a linked or others-writable ancestor (as C2); verify and extract in a temporary file creep created in that directory with exclusive create; rename (atomic) rather than copy; keep `.bak` and roll back |
| U4 | The update path leaks who runs creep on what | Fixed requests with no repository text, path or identifier; logged in `egress.log`; off by default; skipped in CI |
| U5 | A repository turns on auto-update or points it elsewhere | User-level key only; the project file refuses `update.*`; the hosts are code, not config |

## Consequences

- Part 1 adds no network path, so `TestNetImportFailsBudget` and the reach checks hold; the threat model's "no update check exists" stays true until part 2 merges.
- A `go install` user sees a "no build date" notice on every `scan`, `doctor` and `version`; `--log-level warn` or `log.level: warn` in the user file hides it. Release archives, Homebrew and Scoop carry the date.
- Developers see the notice on their own `make build` binaries (`git describe` past a tag); that is intended.
- Parts 2 and 3 wait for the maintainer to mark this ADR Accepted (only the maintainer can), then amend AGENTS.md invariant 5, architecture.md and threat-model.md in the pull request that implements them, with table tests against a fake release server through the gateway's test transport (tampered checksum, wrong signer identity, missing or unverifiable bundle, truncated download, downgrade, untagged running build, redirect off the allowlist, package-manager install behind a symlink, a binary or directory writable by others).
- If part 2 or 3 is rejected, #730 records it as rejected and part 1 stands alone.

## Amendment (#750, #746, 2026-12-20): what is verified, exit 3 and the verifier's network rule

- **Status:** Accepted (maintainer, 2026-12-20; recorded by Claude Code in #763) for dropping the SLSA claim. The other two points record existing behavior and a stricter check, not decisions.

The v0.12 architecture review found this text, the exit-code contract and the network rule behind the code. None of the three changes what `creep update` does.

- **No SLSA check.** The claim that `creep update` verifies the SLSA provenance attestation is dropped, as the #745 corrections above already say: it is not a release asset, and it would add nothing the update relies on. The Sigstore bundle over `checksums.txt` already binds the release workflow's identity and the tag, and `checksums.txt` binds each archive's digest. `SECURITY.md` still shows how to verify the attestation by hand.
- **Exit 3 names the update.** Part 2 stops an update with exit 3. The exit-code contract (`internal/exitcode`, its golden, `--help`, architecture §3) now says so: "model or sandbox error, or a creep update that was stopped". No value and no behavior changes.
- **The verifier is not exempt from invariant 1.** `gateway/sigstore` sits under `internal/gateway` because `crypto/x509` reaches package `net`. The budget's network, syscall and exec exemption now covers the package `internal/gateway` exactly; a subpackage gets only the imports `netExceptions` (`internal/tools/budget/imports.go`) names: `crypto/x509` for `sigstore`, plus `net/url` for its test forge `sigstoretest`, and the loopback server's four `net` packages for `gatewaytest`. Fitness function: `TestNetImportFailsBudget`, `TestGatewaySubpackagesNetReach`.

## Amendment (#795, 2026-12-29): the release environment

- **Status:** Accepted (maintainer, 2026-12-29, "si" to accepting the #795 amendments of ADR 0047 and ADR 0048, answered to Claude Code; recorded by Claude Code)

Part 2 accepts any bundle whose certificate names `release.yml` at the tag. A tag runs its own commit's copy of that workflow, so a copy without `environment: release` could sign as that identity with no approval ([ADR 0048](0048-release-train.md), threat model S15).

- **`creep update` also requires the certificate's deployment environment to be `release`** (Fulcio extension [1.3.6.1.4.1.57264.1.23](https://github.com/sigstore/fulcio/blob/main/docs/oid-info.md)). A certificate with no such extension, another value or a malformed one is refused like another signer: exit 3, nothing replaced. A job gets that value only by running in the environment, which the maintainer approves.
- `releaseverify` reads the same identity (`selfupdate.Signer`), so a release `creep update` would refuse is not published.
- No published release is newly refused: the certificates of all 21 releases with a bundle, v0.1.0 to v0.14.0, name `release`.
- **Not covered:** binaries up to v0.14.0, and the documented `cosign verify-blob` command, which has no option for this extension.

Fitness function: `gateway/sigstore/verify_test.go:TestVerifyRefuses`, `release_test.go:TestVerifyLaterRelease`; `selfupdate/run_test.go:TestRun`; `tools/releaseverify:TestRunEnvironment`.
