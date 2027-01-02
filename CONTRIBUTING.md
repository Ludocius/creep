# Contributing to creep

Thanks for helping. This page takes you from an idea to a merged pull request.

## Ways to help

The most valuable contributions are often not code:

- **False negative**: a vulnerability `creep` missed. Use the *False negative* issue form with a minimal vulnerable example. It becomes a test case.
- **False positive**: a finding that is wrong. Use the *False positive* issue form.
- **Model results**: calibration or `creep bench` results with your model. Post them in [Discussions → Show and tell](https://github.com/Ludocius/creep/discussions/categories/show-and-tell). The wiki guide [Sharing model results](https://github.com/Ludocius/creep/wiki/Sharing-model-results) says what to run and what is safe to share.
- **Recipes**: data, not code. Write and test one with the wiki guide [Writing recipes](https://github.com/Ludocius/creep/wiki/Writing-recipes), then use the *Recipe proposal* issue form.
- <a id="model-presets"></a>**Model presets**: also data. [docs/model-presets.md](docs/model-presets.md) says how to add, check and verify one.
- **Agent integrations**: the wiki guide [Using creep from an agent (MCP)](https://github.com/Ludocius/creep/wiki/Using-creep-from-an-agent) shows how a coding agent calls `creep mcp`.

Found a vulnerability in creep itself? Do not open an issue: follow [SECURITY.md](SECURITY.md).

## Before you start

1. Look for an existing issue. If none exists, open one before writing code that is larger than a typo fix.
2. Some changes need an [ADR](docs/adr/0000-template.md) (a short decision record) first:
   - a new dependency;
   - a change to a public contract: CLI flags, exit codes, JSON/SARIF output, config keys;
   - a change to the layers, contracts or invariants of [docs/architecture.md](docs/architecture.md);
   - a change to a policy file, the policy guard or `.claude/` (see [AI-assisted contributions](#ai-assisted-contributions)).
3. Some paths are security-sensitive: those between the `# Security-sensitive: start` and `end` lines of [.github/CODEOWNERS](.github/CODEOWNERS), the one list; the doc lint checks it against the trust-boundary packages of the threat model. A change there needs no ADR on its own. It needs:
   - the `security-sensitive` label, which a maintainer adds; the required `docs-only` check fails without it;
   - the threat-model checklist in the PR template: check the change against [docs/threat-model.md](docs/threat-model.md), and update that file when a trust boundary, threat or mitigation changes.
4. Read [docs/map.md](docs/map.md) (one line per package) and [docs/architecture.md](docs/architecture.md) before exploring the tree.

## Development setup

You need Go, make and git. The other dev tools are Go programs under `internal/tools`, which make runs with `go run`. `golangci-lint` is optional: `make check` uses it when it is installed, and CI always runs it.

```sh
make check                          # the PR checks; run it before you push
make test PKG=./internal/redact     # one package
make budget                         # only the dependency, import, layer, size and doc rules
make map                            # after adding, removing or renaming a package, or changing the first sentence of a doc.go
make notices                        # after a dependency or Go toolchain change that moves a linked license
```

Every package needs a `doc.go` whose first sentence says why it exists. `make map` copies that sentence into the map and fails without it, and `make check` fails when the committed map is stale.

### Tests

Tests never call a real model, so they need no key and no network. They use fakes and recorded replies:

```sh
go test ./...                                           # replays recorded replies
go test ./internal/reader -run TestAppsReplay -update   # regenerates reader fixtures after changing a prompt, the schema, slicing or an app
```

`creep scan --record` records a live run under `.creep/`, and `creep scan --replay` serves it back with no network.

## Pull requests

1. Fork the repository, clone your fork (`gh repo fork Ludocius/creep --clone` does both) and branch from `main`. Keep one logical change per PR: small PRs get reviewed faster.
2. Add tests, and run `make check`.
3. If the change affects what the [docs site](website/docs) documents (a command, flag, config key, output, exit code, install or verify step), update its page in the same PR ([ADR 0045](docs/adr/0045-release-prep-docs.md)).
4. Commit with `git commit -s`, [signed](#sign-your-commits). `-s` adds `Signed-off-by`, which every commit needs: with it you certify the [Developer Certificate of Origin](https://developercertificate.org/) (DCO). We do not use a CLA.
5. Give the PR a [Conventional Commits](https://www.conventionalcommits.org/) title: `feat(redact): detect JWTs`.
6. Push to your fork, open the PR against `main` here and fill in the template. A maintainer adds the labels, such as the [release-note label](#release-note-labels); outside contributors cannot.

PRs are squash-merged, so `main` has linear history.

### Sign your commits

`main` accepts only signed commits, SSH or GPG ([ADR 0026](docs/adr/0026-signed-commits.md)): a PR with an unsigned or unverified commit cannot merge. To sign with SSH:

```sh
git config --global gpg.format ssh
git config --global user.signingkey ~/.ssh/id_ed25519.pub
git config --global commit.gpgsign true
```

Then add the public key on GitHub (Settings → SSH and GPG keys → New SSH key) with key type **Signing key**; an authentication key does not verify signatures. GitHub marks a correctly signed commit **Verified** after you push. More in the [GitHub docs](https://docs.github.com/authentication/managing-commit-signature-verification).

### Release-note labels

| Label | Section in release notes |
|---|---|
| `breaking` | ⚠️ Breaking changes |
| `security` | 🔒 Security |
| `affects-results` | 🎯 Changes that affect results |
| `type/feature` | ✨ New |
| `type/bug`, `type/false-positive`, `type/false-negative` | 🐛 Fixes |
| `type/docs` | 📚 Documentation |
| `type/chore` | 🧰 Maintenance |
| `skip-changelog` | hidden |

Use `affects-results` whenever prompts, rules or calibration change: users' results and CI baselines can shift.

## AI-assisted contributions

Welcome. Declare it in the PR template. You are responsible for every line you sign off. Agents should read [AGENTS.md](AGENTS.md).

Model-assisted changes go through the agent loop **developer → tester → pentester → auditor** ([details](AGENTS.md#workflow-spec-driven), [why](docs/adr/0002-agent-loop-scope.md)):

- Developer, tester and auditor share context. The pentester gets no shared context.
- The pentester runs once per version, over the whole version diff before the release is tagged, and on every pull request from an external contributor ([ADR 0004](docs/adr/0004-pentester-per-release.md)).
- Link the tester verdict, the security review (when the pentester ran) and the auditor decision in the PR.
- A confirmed Critical or High finding blocks the merge. A confirmed Critical or High from the release pentest blocks the release.
- The auditor triages every open finding and adds the follow-up issues to the project board.
- The `security-sensitive` label, which only maintainers apply (and, on its own package pull request only, the release App, ADR 0040), marks what the release pentest must cover first. If the auditor sees security impact in an unlabeled change, it asks a maintainer to add the label so the release pentest covers it.
- Documentation-only changes run only the auditor. AGENTS.md lists what counts as documentation ([ADR 0018](docs/adr/0018-docs-only-exclusions.md)). When the Documentation-only box is ticked, the required `docs-only` check fails on any other changed path.
- Changing or removing this loop needs an ADR and maintainer approval. The `docs-only` check also fails a PR that changes a policy file, the policy guard or AGENTS.md outside its Current state and adds or modifies no ADR.

## Code of Conduct

This project follows the [Contributor Covenant](CODE_OF_CONDUCT.md).

## For maintainers

<a id="releasing"></a><a id="repository-rules"></a>[docs/releasing.md](docs/releasing.md) holds the release steps and the repository rules.
