package actionscripts

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// movedTagsLine is install.sh's list of tags signed before the move.
var movedTagsLine = regexp.MustCompile(`(?m)^moved_tags=\(([^)]*)\)$`)

// bundleFile is the part of a Sigstore bundle this test reads.
type bundleFile struct {
	MediaType    string `json:"mediaType"`
	DSSEEnvelope struct {
		Payload string `json:"payload"`
	} `json:"dsseEnvelope"`
}

// statement is the part of the in-toto statement this test reads.
type statement struct {
	PredicateType string `json:"predicateType"`
	Subject       []struct {
		Name string `json:"name"`
	} `json:"subject"`
	Predicate struct {
		BuildDefinition struct {
			ExternalParameters struct {
				Workflow struct {
					Ref, Repository, Path string
				} `json:"workflow"`
			} `json:"externalParameters"`
		} `json:"buildDefinition"`
	} `json:"predicate"`
}

// The old identity is trusted for a fixed list of tags; adding one would let
// a later tag verify against the old owner, so the list is pinned here.
func TestInstallMovedTagsPinned(t *testing.T) {
	want := []string{"v0.1.0-rc.1", "v0.1.0", "v0.2.0", "v0.3.0", "v0.4.0", "v0.5.0", "v0.5.1", "v0.6.0"}
	if got := movedTags(t); !slices.Equal(got, want) {
		t.Errorf("install.sh moved_tags = %v, want exactly %v", got, want)
	}
}

func movedTags(t *testing.T) []string {
	t.Helper()
	script := mustRead(t, filepath.Join(repoRoot, "action", "install.sh"))
	m := movedTagsLine.FindAllStringSubmatch(script, -1)
	if len(m) != 1 {
		t.Fatalf("install.sh sets moved_tags %d times, want once", len(m))
	}
	return strings.Fields(m[0][1])
}

// Each pinned tag ships one bundle: the release workflow's SLSA provenance
// for that tag, signed as sneakercreepers/creep and naming every archive the
// Action installs; attestations/ holds nothing else. gh checks the
// signature; this test catches a bundle filed under the wrong tag.
func TestMovedBundlesMatchTheirTags(t *testing.T) {
	tags := movedTags(t)
	entries, err := os.ReadDir(filepath.Join(repoRoot, "attestations"))
	if err != nil {
		t.Fatal(err)
	}
	var files, want []string
	for _, e := range entries {
		files = append(files, e.Name())
	}
	for _, tag := range tags {
		want = append(want, tag+".intoto.jsonl")
		checkMovedBundle(t, tag)
	}
	slices.Sort(want)
	if !slices.Equal(files, want) {
		t.Errorf("attestations/ holds %v, want %v", files, want)
	}
}

func checkMovedBundle(t *testing.T, tag string) {
	t.Helper()
	data := mustRead(t, filepath.Join(repoRoot, "attestations", tag+".intoto.jsonl"))
	var b bundleFile
	if strings.Count(data, "\n") != 1 || json.Unmarshal([]byte(data), &b) != nil ||
		!strings.HasPrefix(b.MediaType, "application/vnd.dev.sigstore.bundle") {
		t.Fatalf("%s: not one Sigstore bundle line", tag)
	}
	payload, err := base64.StdEncoding.DecodeString(b.DSSEEnvelope.Payload)
	var st statement
	if err != nil || json.Unmarshal(payload, &st) != nil {
		t.Fatalf("%s: unreadable in-toto statement", tag)
	}
	wf := st.Predicate.BuildDefinition.ExternalParameters.Workflow
	if st.PredicateType != "https://slsa.dev/provenance/v1" || wf.Ref != "refs/tags/"+tag ||
		wf.Repository != "https://github.com/sneakercreepers/creep" || wf.Path != ".github/workflows/release.yml" {
		t.Errorf("%s: provenance of %s at %s (%s), want release.yml of sneakercreepers/creep at the tag", tag, wf.Repository, wf.Ref, st.PredicateType)
	}
	var names []string
	for _, s := range st.Subject {
		names = append(names, s.Name)
	}
	for _, target := range []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"} {
		if archive := "creep_" + strings.TrimPrefix(tag, "v") + "_" + target + ".tar.gz"; !slices.Contains(names, archive) {
			t.Errorf("%s: bundle does not name %s", tag, archive)
		}
	}
}
