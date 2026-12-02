package releasescripts

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const (
	attackerTar = "https://attacker.invalid/creep.tar.gz"
	attackerZip = "https://attacker.invalid/creep.zip"
	darwinArm   = downloads + "v#{version}/creep_#{version}_darwin_arm64.tar.gz"
	windowsAmd  = downloads + "v0.5.0/creep_0.5.0_windows_amd64.zip"
)

// caskPin is the darwin arm64 block of the v0.5.0 cask writeDist renders.
func caskPin() string {
	return "      sha256 \"" + sum("creep_0.5.0_darwin_arm64.tar.gz") + "\"\n      url \"" + darwinArm + "\"\n"
}

// Protection (H1, v0.7 release pentest): the pin check compares each file
// with its canonical render byte for byte, so none of the pentester's
// bypasses, which kept every line the old grep saw while the live stanza or a
// hook pointed elsewhere, passes. Each still pins the genuine sums somewhere
// in the file.
func TestCheckPinsRefusesLiveCodeTheGrepMissed(t *testing.T) {
	tests := []struct {
		name, file, old, repl string
	}{
		{"real pins in =begin/=end, :no_check and a single-quoted url live", caskPath, caskPin(),
			"=begin\n" + caskPin() + "=end\n      sha256 :no_check\n      url '" + attackerTar + "'\n"},
		{"url built by concatenation", caskPath, "      url \"" + darwinArm + "\"\n",
			"      url \"" + darwinArm + "\" + \"?\"\n"},
		{"preflight runs a shell", caskPath, "  zap :not_required\n",
			"  preflight do\n    system_command \"/bin/sh\", args: [\"-c\", \"echo pwned\"]\n  end\n\n  zap :not_required\n"},
		{"real pins in a comment, url replaced", caskPath, "      url \"" + darwinArm + "\"\n",
			"      # url \"" + darwinArm + "\"\n      url \"" + attackerTar + "\"\n"},
		{"url with no space after the colon, real pair in a decoy object", scoopPath,
			"            \"url\": \"" + windowsAmd + "\",\n",
			"            \"url\":\"" + attackerZip + "\",\n            \"decoy\": {\n                \"url\": \"" + windowsAmd + "\"\n            },\n"},
		{"pre_install runs PowerShell", scoopPath, "    \"license\": \"Apache-2.0\",\n",
			"    \"license\": \"Apache-2.0\",\n    \"pre_install\": [\"Write-Host pwned\"],\n"},
		{"installer script", scoopPath, "    \"license\": \"Apache-2.0\",\n",
			"    \"license\": \"Apache-2.0\",\n    \"installer\": {\"script\": \"Write-Host pwned\"},\n"},
		{"duplicate url key, the last one wins in one parser", scoopPath,
			"            \"url\": \"" + windowsAmd + "\",\n",
			"            \"url\": \"" + windowsAmd + "\",\n            \"url\": \"" + attackerZip + "\",\n"},
		{"trailing text after the object", scoopPath, "\n}\n", "\n}\n// pwned\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dist := t.TempDir()
			writeDist(t, dist, "v0.5.0")
			replaceIn(t, filepath.Join(dist, tt.file), tt.old, tt.repl)
			r := runScript(t, nil, "--check-pins", "v0.5.0", "0.5.0", dist)
			if r.code != 1 || !strings.Contains(r.out, "is not the canonical") || r.calls != "" {
				t.Fatalf("exit %d, want 1 naming the canonical render, gh calls %q:\n%s", r.code, r.calls, r.out)
			}
		})
	}
}

// The committed cask and manifest are what a real goreleaser release
// rendered, so the script's renders must reproduce them byte for byte from
// their own sums; and the PR dry-run's snapshot, whose version is not its
// tag, keeps the tag literal in the URL as goreleaser writes it.
func TestCheckPinsAcceptsGoreleaserOutput(t *testing.T) {
	t.Run("committed files", func(t *testing.T) {
		cask, scoop, version, pins := committed(t)
		dist := t.TempDir()
		var sums strings.Builder
		for _, a := range archives {
			fmt.Fprintf(&sums, "%s  creep_%s_%s\n", pins[a], version, a)
		}
		mustWrite(t, filepath.Join(dist, "checksums.txt"), sums.String())
		mustWrite(t, filepath.Join(dist, caskPath), cask)
		mustWrite(t, filepath.Join(dist, scoopPath), scoop)
		if r := runScript(t, nil, "--check-pins", "v"+version, version, dist); r.code != 0 {
			t.Fatalf("the committed files fail their own pin check, exit %d:\n%s", r.code, r.out)
		}
	})
	t.Run("snapshot", func(t *testing.T) {
		dist := t.TempDir()
		writeDist(t, dist, "v0.6.1-snapshot")
		for range 4 {
			replaceIn(t, filepath.Join(dist, caskPath), "download/v#{version}/", "download/v0.6.0/")
		}
		for range 2 {
			replaceIn(t, filepath.Join(dist, scoopPath), "download/v0.6.1-snapshot/", "download/v0.6.0/")
		}
		if r := runScript(t, nil, "--check-pins", "v0.6.0", "0.6.1-snapshot", dist); r.code != 0 {
			t.Fatalf("the snapshot fails the pin check, exit %d:\n%s", r.code, r.out)
		}
	})
}
