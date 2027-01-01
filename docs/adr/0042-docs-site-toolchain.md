# ADR 0042: Documentation site with Docusaurus, GIFs recorded with VHS

- **Status:** Accepted (maintainer, 2026-12-09)
- **Date:** 2026-12-09
- **Deciders:** @Ludocius
- **Fitness function:** [architecture.md §9](../architecture.md#9-fitness-functions), row "The site documents every command and flag"

## Context

A newcomer who finds creep while looking for a local vulnerability scanner has the README (capped at 160 lines), `docs/` (written for contributors and reviewers) and the wiki (dense pages that follow the ADRs). None shows, in one place, how to install creep, run a first scan, read the report and understand what leaves the machine, and text alone hides what the CLI looks like while it runs (#460).

Two tools are needed that are not Go modules, so `docs/adr/dependencies.txt`, which lists `go.mod` requires, does not cover them; invariant 6 still asks for an ADR:

- a static site generator, which brings a Node.js toolchain and its npm dependency tree;
- a terminal recorder that turns versioned scripts into GIFs, so a GIF can be re-recorded when the CLI changes instead of going stale.

Constraints: nothing of it may reach the creep binary, the Go module or `make check`'s required inputs; recording must need no model key and no network; the site must not add telemetry (invariant 5).

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Keep the wiki only | No new toolchain | No build, so no broken-link check and no test tying pages to `creep help`; no GIFs beside the text; edits bypass review |
| B. Hugo (single Go binary) | No Node.js | Themes are separate repositories pulled at build time; no built-in docs sidebar, versioning or broken-link failure without a theme's help |
| C. Docusaurus 3 in `website/`, exact versions, committed `package-lock.json` | Docs-first (sidebars, admonitions, edit links), `onBrokenLinks: 'throw'`, a common choice for CLI documentation | A Node.js toolchain and a large npm tree in CI |
| D. asciinema recordings | Text, not video | Needs a player script on the site and an account or self-hosted server to share; the recorder must be installed on the host |
| E. VHS from its official Docker image, pinned by digest | Versioned `.tape` scripts, deterministic re-recording, nothing installed on the host, runs with `--network none` | GIF files in the repository (a few hundred KB each); Docker needed to re-record |

## Decision

**C and E.** Docusaurus 3.10.2 lives in `website/` with every direct dependency at an exact version in `package.json` and the full tree locked in a committed `package-lock.json`; `make docs` and CI run `npm ci --ignore-scripts`, and `website/.npmrc` keeps `save-exact` and `ignore-scripts` on for anyone who installs there. VHS runs only from `ghcr.io/charmbracelet/vhs` pinned by its `sha256` digest in the Makefile (`VHS_IMAGE`, v2.0.0), one container per tape with `--network none`, through `make gifs`.

The GIFs show creep's real path through a **stub model**: `internal/tools/stubmodel`, a stdlib-only Go program creep runs as a `command` model through the gateway like any model CLI, answering each request from fixed rules (the tool canary by doing nothing, calibration by reading the pseudocode, discovery and the reader by matching sink calls). It is not a model and says so on every page that embeds a GIF. Recording happens in a disposable demo repository the tapes create inside the container (`website/tapes/setup.sh`), so no frame shows a key, a real repository or a path from the recording machine.

What decided it: Docusaurus fails the build on a broken link, and a recorder that replays versioned scripts in a pinned, network-less container is the only way to keep GIFs reproducible without installing anything on the host.

## Consequences

- **Nothing reaches the binary.** `website/` holds no Go code; `internal/tools/stubmodel` and `internal/tools/sitedocs` are build tooling (layer `-`). No new `go.mod` requirement, so `docs/adr/dependencies.txt` is unchanged; `go.mod` gains only `ignore ./website` (Go 1.25), so `go list`, `go vet` and `go test ./...` never walk `website/node_modules`.
- **Drift fails a test.** `internal/tools/sitedocs` runs `creep help` and fails when a command has no page in `website/docs/commands/`, a flag has no heading in `flags.md`, a page documents a command creep lacks, or a page's code shows a creep command line with an unknown command or flag (`TestSiteDocumentsEveryCommandAndFlag`, with `TestProblemsCatchDrift` proving each failure).
- **CI.** `.github/workflows/pages.yml` builds the site on pull requests that touch `website/` and deploys it to GitHub Pages from `main` only: `permissions: {}` at the top, `contents: read` on the build job, `pages: write` and `id-token: write` only on the deploy job, actions pinned by SHA, `persist-credentials: false`. It is not a required check. Threat model row S11 covers the deploy job.
- **Supply chain.** The npm tree runs only in the docs build job and on a contributor's machine, never in the release, and install scripts are off. Dependabot watches `website/` with the same 7-day cooldown as the other ecosystems, and the required `dependency-review` check fails a pull request that adds a package version with a known advisory (it does not scan the rest of the lockfile); a vulnerable transitive package is lifted by an exact `overrides` entry in `package.json` until Docusaurus ships the fix. At 3.10.2 these are `tinypool` 2.2.0 (GHSA-85c8-ppgw-ccpr, GHSA-5gmw-xhrv-c9v3), `serialize-javascript` 7.1.5 (build minifiers), `css-what` 8.1.0, `parse5` 8.1.1 (GHSA-wp8c-jm64-5g84, under the blog plugin's `cheerio`), and, for the dev server only, `websocket-driver` 0.8.3 and `uuid` 11.1.1; the build and dev server were checked with them. `domutils` 2.8.0 and 3.2.2 (GHSA-67qx-9g9r-35qr and five DoS advisories) stay: the fix, 4.1.0, drops the `isTag` export that `css-select` 4 and 5 use as their default adapter, so an override breaks `cheerio` selectors and `renderkid` (through `pretty-error`); `svgo` 3.3.5 passes its own adapter and is unaffected. Overriding `css-select` 7.0.0 and `htmlparser2` 12.0.0 as well, which accept `domutils` 4, fixes `renderkid`, but `cheerio-select` 2.1.0 (the latest) still breaks `cheerio` selectors. `domutils` never runs on the published site or in the release: `renderkid` uses it to format build errors in the dev server only, and `cheerio` only for the blog feed, and the blog is off. `website/osv-scanner.toml` lists those six advisories with this reason, so Scorecard and osv-scanner report only new ones (#798); the entries expire on 2027-03-29, to be reviewed or removed when the upstream packages accept `domutils` 4. `html-minifier-terser` 7.2.0 (Docusaurus' page minifier) and 6.1.0 (under `html-webpack-plugin`) have eight advisories of 2026-12-31 (GHSA-fqqw-8w82-9whr, GHSA-8hjf-fpv2-qp3w and six Medium) and no fixed version. Each needs untrusted text in the page before it is minified; the build minifies only pages made from this repository's reviewed content, where React already escapes `<` in text; of the affected options Docusaurus turns on only `minifyJS`; and no template engine reads the output. An unmerged pull request can at worst slow its own docs build job. The same file lists them, with the same expiry (#822). Licenses: Docusaurus, React, MDX, clsx and prism-react-renderer are `MIT`; VHS is `MIT`.
- **The site is published from `main`**, so it describes `main`, not the latest release; pages say so where it matters, and `creep version` tells a user which one they run.
- **README.** Install steps live on the site only; the README links there.
- **Re-recording** needs Docker; `make gifs` builds creep and the stub for Linux and re-records every tape (`TAPES=` for one).
