# Install creep from a release archive, check it, and run creep version.
# make gifs renders it to static/gifs/install.gif.
Output static/gifs/install.gif
Source tapes/common.tape

Hide
Type "source tapes/setup.sh install && cd ~/Downloads && clear"
Enter
Sleep 1s
Show

Type "# You downloaded a release archive and checksums.txt from GitHub Releases."
Enter
Sleep 1.5s
Type "# (In this recording the archive is packed from a local build: nothing is downloaded.)"
Enter
Sleep 1.5s
Type "ls"
Enter
Sleep 2s

Type "# 1. Check the archive against checksums.txt. On a real release, first verify"
Enter
Type "#    checksums.txt with cosign, and the archive with gh attestation verify (Install page)."
Enter
Sleep 2s
Type "sha256sum --check --ignore-missing checksums.txt"
Enter
Wait
Sleep 2.5s

Type "# 2. Unpack it and put the binary on your PATH."
Enter
Sleep 1s
Type "tar -xzf creep_*_linux_*.tar.gz creep"
Enter
Wait
Type "install -m 0755 creep ~/.local/bin/creep"
Enter
Wait
Sleep 1s

Type "# 3. Check what you installed: version, commit and Go version."
Enter
Sleep 1s
Type "creep version"
Enter
Wait
Sleep 4s
Type "clear"
Enter

Type "# Every command (the global flags and the exit codes follow it):"
Enter
Sleep 1s
Type "creep help | head -n 22"
Enter
Wait
Sleep 6s
