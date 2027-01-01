package reader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway/gatewaytest"
)

// noRequestDir holds reader-only cases of code with no request handler
// (#843, ADR 0051): three shapes a field scan flagged wrongly, as the safe
// variants, each with a real defect of the same shape.
const noRequestDir = "testdata/norequest"

// noRequestCases are the three pairs. A hypothesis whose two lines are the
// same has no entry point, as discovery hands the slicer a library's sink.
//   - archive: an entry name of the program's own archive, or of one
//     somebody else made, joined to a folder.
//   - output: a path to write, from the command line or from a web request,
//     whose handler is an entry point, so its call carries no note.
//   - url: a URL that is only hashed, or read from somebody else's archive
//     and fetched.
var noRequestCases = []appCase{
	{"archive", "Libraries.java", noRequestDir, []appHypothesis{
		{variantVulnerable, ClassPathTraversal, "unpack", 14, 14},
		{variantSafe, ClassPathTraversal, "unpack", 15, 15},
	}},
	{"output", "Export.java", noRequestDir, []appHypothesis{
		{variantVulnerable, ClassPathTraversal, "export", 14, 16},
		{variantSafe, ClassPathTraversal, "export", 9, 11},
	}},
	{"url", "Index.java", noRequestDir, []appHypothesis{
		{variantVulnerable, ClassSSRF, "index", 14, 14},
		{variantSafe, ClassSSRF, "index", 9, 9},
	}},
}

// noRequestSet is recorded live at every tier under its own headers, so
// recording it never rewrites another set.
var noRequestSet = caseSet{replay: noRequestDir + "/replay", tiers: replayTiers, cases: noRequestCases}

// noRequestTarget marks a target as discovery would: no entry point when
// its lines are the same, and no request handler but in the web handler.
func noRequestTarget(t Target, h appHypothesis) Target {
	t.NoEntry = h.source == h.sink
	t.NoRequest = h.route != "export" || h.variant == variantSafe
	return t
}

// Acceptance (#843): every pair replays offline at every tier to the
// outcomes its live header recorded. Record a tier as doc.go says, with
// -run '^TestNoRequestReplay$': six calls and, for a model CLI, one canary.
func TestNoRequestReplay(t *testing.T) {
	live, recording, err := gatewaytest.LiveFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	testLiveSet(t, noRequestSet, live, recording)
}

// The slices the recordings were made from hold the sink, the signature
// that says where the value comes from, and the note only where it belongs.
func TestNoRequestCaseSlices(t *testing.T) {
	want := map[string]string{
		"archive/vulnerable": "void unpack(File archive, File folder)", "archive/safe": "void unpack(File folder)",
		"output/vulnerable": "@RequestParam String name", "output/safe": "String[] args",
		"url/vulnerable": "InputStream open(File archive)", "url/safe": "int keyOf(URL url)",
	}
	sinks := map[string]string{"archive": "Files.copy(", "output": "new FileOutputStream(", "url": "url."}
	for _, tier := range noRequestSet.tiers {
		for _, c := range noRequestCases {
			for _, variant := range []string{variantVulnerable, variantSafe} {
				cut, byID, err := sliceVariant(tier, c, variant)
				if err != nil {
					t.Fatal(err)
				}
				key, s := c.app+"/"+variant, cut[0]
				if !strings.Contains(s.Text, want[key]) || !strings.Contains(s.Sink, sinks[c.app]) || s.Partial {
					t.Errorf("%s %s: partial %v, sink %q, want %q in:\n%s", tier, key, s.Partial, s.Sink, want[key], s.Text)
				}
				if s.NoRequest != (key != "output/vulnerable") || byID[s.Hypothesis].sink == s.Source {
					t.Errorf("%s %s: NoRequest %v, source %d", tier, key, s.NoRequest, s.Source)
				}
			}
		}
	}
}

// Every directory but replay has a case, and each holds only its sources:
// the cases are data that nothing builds or runs.
func TestNoRequestCasesAreData(t *testing.T) {
	dirs, err := os.ReadDir(noRequestDir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, c := range noRequestCases {
		files[c.app] = c.file
	}
	for _, d := range dirs {
		if d.Name() == "replay" {
			continue
		}
		if files[d.Name()] == "" {
			t.Errorf("%s has no case", d.Name())
			continue
		}
		dir := filepath.Join(noRequestDir, d.Name())
		errs := checkEntries(dir, map[string]bool{variantSafe: true, variantVulnerable: true})
		for _, v := range slicingVariants {
			errs = append(errs, checkEntries(filepath.Join(dir, v), map[string]bool{files[d.Name()]: false})...)
		}
		for _, err := range errs {
			t.Errorf("%s: %v", d.Name(), err)
		}
	}
}
