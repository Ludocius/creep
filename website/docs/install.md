---
sidebar_position: 2
title: Install
description: Install creep with Homebrew, Scoop, go install or a verified release archive.
---

# Install

creep is one binary with no runtime dependencies. Pick one way to install it, then check it with `creep version`.

| You have | Use | What gets checked |
|---|---|---|
| macOS or Linux with Homebrew | [Homebrew cask](#homebrew-macos-and-linux) | the archive's SHA-256 |
| Windows with Scoop | [Scoop](#scoop-windows) | the archive's SHA-256 |
| Go 1.25 or later | [`go install`](#go-install) | the Go module checksum database |
| Anything else, or you want the strongest check | [Release archive](#release-archive-verified) | signature, checksum and build provenance |

<figure className="gif">

![A terminal session: ls shows a creep release archive and checksums.txt; sha256sum --check prints OK; tar unpacks the binary; install copies it to ~/.local/bin; creep version prints the version, commit and Go version; creep help lists the commands.](/gifs/install.gif)

<figcaption>Checking a release archive, unpacking it and running <code>creep version</code>. For the recording the archive is packed from a local build in a throwaway container, so nothing is downloaded; with a real release, also run the cosign and <code>gh attestation verify</code> steps below.</figcaption>
</figure>

## Homebrew (macOS and Linux)

The cask lives in the creep repository itself ([`Casks/creep.rb`](https://github.com/Ludocius/creep/blob/main/Casks/creep.rb)), for amd64 and arm64:

```sh
brew tap Ludocius/creep https://github.com/Ludocius/creep
brew install --cask Ludocius/creep/creep
```

## Scoop (Windows)

The manifest lives in the creep repository too ([`bucket/creep.json`](https://github.com/Ludocius/creep/blob/main/bucket/creep.json)), for amd64 and arm64:

```powershell
scoop bucket add creep https://github.com/Ludocius/creep
scoop install creep/creep
```

Both commands clone the whole repository. On Windows a deep custom Scoop root can fail with "Filename too long": keep the default root or run `git config --global core.longpaths true` first.

Homebrew and Scoop install the same release archive as below and check only the SHA-256 that the release workflow pinned. They do not check the signature or the provenance themselves; for that, run the commands of the next sections on the archive they downloaded (`brew --cache --cask Ludocius/creep/creep`, or `scoop cache show creep`).

If you used the old `sneakercreepers/tap` or `sneakercreepers` bucket, they are retired: `brew untap sneakercreepers/tap` or `scoop bucket rm sneakercreepers`, then add the ones above.

## go install

Needs Go 1.25 or later:

```sh
go install github.com/Ludocius/creep/cmd/creep@latest
```

The module path has a capital `L`. The old path `github.com/sneakercreepers/creep` serves only v0.1.0 to v0.6.0. `go install` builds from source through the Go module proxy and checksum database, so there is no release signature to check; for a verified binary, use the release archive.

`go install` puts `creep` in `$(go env GOPATH)/bin`. A Homebrew or Scoop copy can sit earlier or later on your `PATH`, so one install can shadow the other: check which one runs with `which -a creep` (Windows: `where.exe creep`) and `creep version`, and remove the copy you do not use. A `go install` build prints `commit: not embedded (go install, module h1:…)`: the module proxy embeds no commit, so the module checksum identifies the build.

A `go install` build carries no build date either, so `scan`, `doctor` and `version` print `notice: creep vX.Y.Z carries no build date (go install embeds none), so it cannot tell its age; newer releases may exist` on every run. The release archive, Homebrew and Scoop builds carry the date and print it only when they are over 60 days old. To hide it, pass `--log-level warn` or set `log.level: warn` in `~/.creep/config.yaml`; that also hides creep's other info lines (see [Troubleshooting](troubleshooting.md#creep-says-it-may-be-out-of-date)).

## Release archive (verified)

Download, from [GitHub Releases](https://github.com/Ludocius/creep/releases/latest), the archive for your system (`linux`, `darwin` or `windows`, `amd64` or `arm64`), `checksums.txt` and `checksums.txt.sigstore.json`. Then verify before you run anything. You need [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) v3 or later and the [GitHub CLI](https://cli.github.com/). For release `vX.Y.Z` (v0.7.0 or later) on linux/amd64:

```sh
# 1. checksums.txt was signed by creep's release workflow for that tag
cosign verify-blob \
  --certificate-identity 'https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/vX.Y.Z' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --bundle checksums.txt.sigstore.json checksums.txt

# 2. your archive matches checksums.txt (macOS: shasum -a 256 --check --ignore-missing checksums.txt)
sha256sum --check --ignore-missing checksums.txt

# 3. the archive was built by that workflow for that tag (build provenance)
gh attestation verify creep_X.Y.Z_linux_amd64.tar.gz \
  --repo Ludocius/creep \
  --signer-workflow Ludocius/creep/.github/workflows/release.yml \
  --source-ref 'refs/tags/vX.Y.Z'
```

A certificate or attestation that names any other workflow, ref or repository means the file was not built by creep's release workflow: do not run it, and report it as [SECURITY.md](https://github.com/Ludocius/creep/blob/main/SECURITY.md) says. Each archive also ships an SPDX SBOM (`<archive>.sbom.json`).

Then unpack it and put `creep` on your `PATH`:

```sh
tar -xzf creep_X.Y.Z_linux_amd64.tar.gz creep
install -m 0755 creep ~/.local/bin/creep
```

### On Windows (PowerShell)

On Windows the archive is a `.zip` holding `creep.exe`. Step 1 (`cosign verify-blob`) and step 3 (`gh attestation verify`, with the `.zip` name) run unchanged in PowerShell, one line each (drop the `\`). Step 2 and the install differ:

```powershell
# 2. your archive matches checksums.txt
$zip = 'creep_X.Y.Z_windows_amd64.zip'
$want = (Select-String -Path checksums.txt -SimpleMatch $zip).Line.Split(' ')[0]
$got = (Get-FileHash -Algorithm SHA256 $zip).Hash.ToLower()
if ($got -ne $want) { throw "checksum mismatch: $zip" } else { "OK: $zip" }

# unpack it into a folder of your own and add that folder to your user PATH
$dir = "$env:LOCALAPPDATA\Programs\creep"
Expand-Archive -Path $zip -DestinationPath $dir -Force
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($userPath -split ';') -notcontains $dir) {
  [Environment]::SetEnvironmentVariable('Path', "$userPath;$dir", 'User')
}
```

Open a new terminal so it picks up the new `PATH`, then run `creep version`.

Releases v0.1.0 to v0.6.0 were signed while the repository belonged to the `sneakercreepers` organization; their commands differ. See [Verifying a release](https://github.com/Ludocius/creep/blob/main/SECURITY.md#verifying-a-release) in SECURITY.md.

## Update

`creep update` replaces a release-archive install with the latest release after steps 1 and 2 above: it verifies the signature of `checksums.txt` offline against the Sigstore root built into creep, the archive's SHA-256 and the new binary's version, and keeps the old binary as `creep.bak`. It does not check the build provenance (step 3); for that, run `gh attestation verify` on a downloaded archive. A Homebrew, Scoop or `go install` copy is left to its manager: `brew upgrade --cask Ludocius/creep/creep`, `scoop update creep` or `go install github.com/Ludocius/creep/cmd/creep@latest`. creep never checks for updates on its own unless you set `update.mode` in your own config file. See [`creep update`](commands/update.md).

## Check the install

```sh
creep version
```

It prints the version, the commit and the Go version it was built with. creep has no `--version` flag: `version` is a command. `creep help` lists every command.

## Next

[Run your first scan](first-scan.md).
