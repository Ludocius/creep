---
title: creep update
description: Replace the creep binary with the latest release, only after its signature verifies offline.
---

# `creep update`

```text
creep update [--from-untagged]
```

Replaces the running `creep` binary with the latest release from [GitHub Releases](https://github.com/Ludocius/creep/releases), and only when every check below passes. It runs only when you type it, or before a command when you opt in to [automatic updates](#automatic-updates). It never runs inside `creep mcp` or during a scan.

```output
creep updated v0.11.0 to v0.12.0 (signature, digest and version verified)
binary: /home/you/.local/bin/creep
previous: /home/you/.local/bin/creep.bak
egress log: /home/you/.cache/creep/update/egress.log
```

If you already run the latest release it says so and changes nothing.

## What it checks, in order

1. **How you installed it.** creep follows the binary's path through every link first. A Homebrew, Scoop (under any Scoop root, found by its `apps/creep/<version or current>` layout, where a version starts with a digit, or the `manifest.json` and `install.json` beside the binary) or `go install` copy is never overwritten; creep prints that manager's command instead: `brew upgrade --cask Ludocius/creep/creep`, `scoop update creep` or `go install github.com/Ludocius/creep/cmd/creep@latest`.
2. **Which version you run.** A build that is not a release tag (`dev`, a source build past a tag, `-dirty`) cannot rule out a downgrade, so it is refused unless you pass `--from-untagged`. The release still has to verify.
3. **Where the binary sits.** The binary and its folder must be yours and not writable by group or others, and no folder above it (up to your home folder) may be a link or writable by others. Otherwise another user on the machine could swap the file between the check and the replace. On Windows only links and junctions are checked, not folder permissions (ACLs): install `creep.exe` in a folder only you can write, such as one under your user profile, not a folder created at the root of a drive, which other users of the machine can usually modify.
4. **The latest release.** Only a final `vMAJOR.MINOR.PATCH` tag that is newer than yours: no draft, no prerelease, no downgrade.
5. **The signature.** `checksums.txt.sigstore.json` must prove, offline, that the release workflow `https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/<tag>` signed `checksums.txt` through `https://token.actions.githubusercontent.com`, in a job of the `release` environment, which the maintainer approves: the certificate chain, the transparency-log entry, its signed timestamp and its inclusion proof are checked against the Sigstore root built into creep. A missing or unverifiable bundle stops the update; there is no flag to skip it. This is the check of `cosign verify-blob` on the [install page](../install.md#release-archive-verified), plus the environment, done by creep itself with no cosign, no `gh` and no call to Sigstore.
6. **The archive.** Its SHA-256 must be the one `checksums.txt` lists, every name in `checksums.txt` must belong to that version, and the archive must hold one `creep` (`creep.exe`) at its root.
7. **The new binary.** It is written to a new file beside the old one and run with `version`; it must report the tag it was signed as.

Only one `creep update`, or automatic check, runs at a time: a second one exits 3 (the check just skips) while `update.lock` in the update folder is held; a lock left by a crash is taken over after 30 minutes, by one waiting creep only.

Then the old binary is renamed to `creep.bak` (`creep.exe.bak`) and the new one renamed into place. If the second rename fails, the old binary is put back. The command you typed keeps running the old version; the next one runs the new.

## What it sends

Only `GET` requests to `api.github.com` (the latest tag), `github.com` (the three files) and the hosts GitHub redirects downloads to (`release-assets.githubusercontent.com`, `objects.githubusercontent.com`). The hosts are fixed in the code: no config key can add one, and a redirect anywhere else is refused. Requests carry the User-Agent `creep-update` and nothing about you or your repository: no version, path, token or identifier. Each request and its outcome is a line in `egress.log` in `creep/update/` under your user cache folder.

## Automatic updates

Off by default. Set it in your own config file (`~/.creep/config.yaml`), `--config` or the organization policy; a repository's `creep.yaml` cannot set it and fails to load if it tries.

```yaml
update:
  mode: notify     # off (default), notify or auto
  every_days: 7    # 1 to 365
```

- `notify` asks GitHub for the latest tag and, when it is newer, prints one notice line on stderr:

```output
creep: notice: creep v0.12.0 is out (this is v0.11.0); run creep update
```

- `auto` also runs `creep update` with every check above, and says what it replaced.

In both modes the request for the latest tag waits at most 15 seconds, so a GitHub that does not answer delays your command by seconds. Only when `auto` has seen a newer tag does it download and verify the release, which may take up to 10 minutes on a slow connection.

The check runs before a command starts, at most once every `every_days` (a failed check waits for the next period too), never before `mcp`, `update`, `version` or `help`, and never in CI (`CI`, `GITHUB_ACTIONS` and the other CI variables). A failure prints a warning and never changes the command's exit code. `--log-level warn` hides the notices.

**Exit codes:** `0` when the binary was replaced or is already the latest release, `2` for bad arguments or `--from-untagged` on another command, `3` when anything above stopped the update; then nothing was replaced.
