package releasescripts

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// commitDate is the only mtime that keeps an archive reproducible: the file
// times come from the commit, not the build host's clock.
const commitDate = `"{{ .CommitDate }}"`

// archiveFiles are the files every release archive must hold beside the
// binary. NOTICE carries the MIT notice of the embedded gitleaks rules
// (internal/redact/rules/gitleaks.toml, #636) and THIRD_PARTY_NOTICES the
// licenses of the linked Go code (#639); the cask and the Scoop manifest
// unpack these archives, so they reach them too.
var archiveFiles = []string{"LICENSE", "NOTICE", "THIRD_PARTY_NOTICES", "README.md"}

var (
	// archiveEntry matches one file of archives.files with its mtime.
	archiveEntry = regexp.MustCompile(`(?m)^      - src: (\S+)\n        info:\n          mtime: (.+)$`)
	// archiveID matches each archive of the archives list.
	archiveID = regexp.MustCompile(`(?m)^  - id: `)
)

// archivesSection returns the top-level archives: block of a goreleaser
// config with comment lines dropped, so a commented-out entry does not count.
func archivesSection(config string) string {
	var out []string
	inside := false
	for _, line := range strings.Split(config, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		top := line != "" && !strings.HasPrefix(line, " ")
		if top {
			inside = line == "archives:"
			continue
		}
		if inside {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// archiveFilesProblem says why config would ship an archive without one of
// archiveFiles, or with one whose mtime is not the commit's; "" if none.
func archiveFilesProblem(config string) string {
	section := archivesSection(config)
	if n := len(archiveID.FindAllString(section, -1)); n != 1 {
		return fmt.Sprintf("archives lists %d archives, want 1; update this test", n)
	}
	mtimes := map[string]string{}
	for _, m := range archiveEntry.FindAllStringSubmatch(section, -1) {
		mtimes[m[1]] = strings.TrimSpace(m[2])
	}
	for _, name := range archiveFiles {
		mtime, ok := mtimes[name]
		if !ok {
			return "archives.files does not ship " + name
		}
		if mtime != commitDate {
			return fmt.Sprintf("archives.files ships %s with mtime %s, want %s", name, mtime, commitDate)
		}
	}
	return ""
}

// Protection (#636, #639): the MIT license of the embedded gitleaks rules
// and the licenses of the linked Go code need their notices in every copy of
// the binary, so dropping NOTICE, THIRD_PARTY_NOTICES (or LICENSE)
// from the archives, hiding it in a comment or another section, or giving it
// a build-time mtime that breaks reproducible archives fails.
func TestArchivesShipNotice(t *testing.T) {
	config := readRepo(t, ".goreleaser.yaml")
	notice := "      - src: NOTICE\n        info:\n          mtime: " + commitDate + "\n"
	if !strings.Contains(config, notice) {
		t.Fatalf(".goreleaser.yaml has no %q; update this test with the config", notice)
	}
	dropped := strings.Replace(config, notice, "", 1)
	tests := []struct {
		name, config, want string
	}{
		{"committed config", config, ""},
		// The comment filter in archivesSection decides these two (#638 T1):
		// a column-0 comment would end the section, an indented one would
		// split the entry, and either would fail a config that ships NOTICE.
		{"column-0 comment inside archives", strings.Replace(config, notice, "# a note\n"+notice, 1), ""},
		{"comment inside the NOTICE entry", strings.Replace(config, notice,
			"      - src: NOTICE\n        # why\n        info:\n          mtime: "+commitDate+"\n", 1), ""},
		{"NOTICE dropped", dropped, "does not ship NOTICE"},
		{"NOTICE commented out", strings.Replace(config, notice,
			"      # - src: NOTICE\n      #   info:\n      #     mtime: "+commitDate+"\n", 1), "does not ship NOTICE"},
		{"NOTICE only in another section", dropped + "\nextra:\n  files:\n" + notice, "does not ship NOTICE"},
		{"NOTICE with the build time", strings.Replace(config, notice,
			"      - src: NOTICE\n        info:\n          mtime: \"{{ .Now }}\"\n", 1), "ships NOTICE with mtime"},
		{"THIRD_PARTY_NOTICES dropped", strings.Replace(config, "      - src: THIRD_PARTY_NOTICES\n",
			"      - src: THIRD_PARTY_NOTICES.txt\n", 1), "does not ship THIRD_PARTY_NOTICES"},
		{"THIRD_PARTY_NOTICES with the build time", strings.Replace(config,
			"      - src: THIRD_PARTY_NOTICES\n        info:\n          mtime: "+commitDate+"\n",
			"      - src: THIRD_PARTY_NOTICES\n        info:\n          mtime: \"{{ .Now }}\"\n", 1), "ships THIRD_PARTY_NOTICES with mtime"},
		{"LICENSE dropped", strings.Replace(config, "      - src: LICENSE\n", "      - src: LICENSE.txt\n", 1), "does not ship LICENSE"},
		{"second archive without NOTICE", strings.Replace(config, "    builds_info:",
			"  - id: bare\n    formats: [binary]\n    builds_info:", 1), "want 1"},
		{"no archives", strings.Replace(config, "archives:\n", "unused:\n", 1), "want 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := archiveFilesProblem(tt.config)
			if tt.want == "" && got != "" || tt.want != "" && !strings.Contains(got, tt.want) {
				t.Fatalf("archiveFilesProblem = %q, want %q", got, tt.want)
			}
		})
	}
}

// NOTICE must keep the gitleaks copyright and the MIT text the archives
// ship it for (#636), and point at THIRD_PARTY_NOTICES (#639).
func TestNoticeHoldsGitleaksLicense(t *testing.T) {
	notice := readRepo(t, "NOTICE")
	for _, want := range []string{
		"internal/redact/rules/gitleaks.toml",
		"are in THIRD_PARTY_NOTICES,\nshipped beside this file in each release archive",
		"MIT License",
		"Copyright (c) 2019 Zachary Rice",
		"The above copyright notice and this permission notice shall be included in all\ncopies or substantial portions of the Software.",
	} {
		if !strings.Contains(notice, want) {
			t.Errorf("NOTICE lacks %q", want)
		}
	}
}
