package bench

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// calibrationTemplates is where calibration's templates live; the bench
// reads them only here, in a test, so it imports nothing to do so.
const calibrationTemplates = "../calibrate/templates"

// minSharedLine is the shortest normalized line the disjointness check
// compares: shorter lines ("}", "end", "return nil") carry no case.
const minSharedLine = 16

func TestCorpusLoads(t *testing.T) {
	cases, err := Corpus()
	if err != nil {
		t.Fatal(err)
	}
	// #732: at least 30 cases, real-fix ones among them, a few safe-only.
	if len(cases) < 30 {
		t.Errorf("%d cases, want at least 30", len(cases))
	}
	perClass, sourced, safeOnly := map[string]int{}, 0, 0
	for _, c := range cases {
		perClass[c.Class]++
		if c.Source != nil {
			sourced++
		}
		s := c.Twin(Safe)
		if strings.Contains(string(s.Source), "vulnerab") {
			t.Errorf("%s: the code names its label", c.ID)
		}
		if c.SafeOnly() {
			safeOnly++
			continue
		}
		v := c.Twin(Vulnerable)
		if bytes.Equal(v.Source, s.Source) {
			t.Errorf("%s: the twins are the same code", c.ID)
		}
		if strings.Contains(string(v.Source), "vulnerab") {
			t.Errorf("%s: the code names its label", c.ID)
		}
	}
	if sourced < 8 || safeOnly < 3 {
		t.Errorf("%d cases from real fixes and %d safe-only, want at least 8 and 3", sourced, safeOnly)
	}
	for _, class := range classes {
		if class == "missing_auth" || class == "prototype_pollution" {
			continue // no class of the scan reads them yet (unmeasured on the page)
		}
		if perClass[class] < 2 {
			t.Errorf("%d cases for class %s, want at least 2", perClass[class], class)
		}
	}
}

// Acceptance (#35): the bench never measures what calibration tuned on. No
// corpus line of minSharedLine or more characters, whitespace collapsed,
// matches a line of any calibration template, its @@slot@@ placeholders
// read as any identifier. Whole files are disjoint a fortiori.
func TestCorpusDisjointFromCalibration(t *testing.T) {
	templates := templateLines(t)
	if len(templates) < 100 {
		t.Fatalf("read %d template lines from %s; the layout changed", len(templates), calibrationTemplates)
	}
	err := fs.WalkDir(corpusFS, "corpus", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".src") {
			return err
		}
		data, err := corpusFS.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(data), "\n") {
			if n := normalize(line); len(n) >= minSharedLine && matchesAny(templates, n) {
				t.Errorf("%s:%d is in a calibration template: %q", p, i+1, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func templateLines(t *testing.T) []*regexp.Regexp {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(calibrationTemplates, "*", "*.tmpl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no calibration templates under %s: %v", calibrationTemplates, err)
	}
	slot := regexp.MustCompile(`@@[a-z_]+@@`)
	var out []*regexp.Regexp
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			n := normalize(line)
			if n == "" {
				continue
			}
			parts := slot.Split(n, -1)
			for i := range parts {
				parts[i] = regexp.QuoteMeta(parts[i])
			}
			out = append(out, regexp.MustCompile(`^`+strings.Join(parts, `[A-Za-z0-9_]+`)+`$`))
		}
	}
	return out
}

func normalize(line string) string { return strings.Join(strings.Fields(line), " ") }

func matchesAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

// The check itself catches a copied line, with slots filled.
func TestDisjointnessCatchesCopiedLine(t *testing.T) {
	templates := templateLines(t)
	copied := `    found = store.first("accounts", {"email": name})`
	if !matchesAny(templates, normalize(copied)) {
		t.Fatal("a line copied from nosql-find-one with its slots filled was not caught")
	}
}

func TestLoadCaseRejects(t *testing.T) {
	good := `{"version": 2, "id": "x-case", "class": "sqli", "language": "go", "file": "a.go",
"vulnerable": {"entry": "func A(", "sink": "db.Query(q)"}, "safe": {"entry": "func A(", "sink": "db.Query(\"S"}}`
	src := "package a\n\nfunc A() {\n\tdb.Query(q)\n}\n"
	safe := "package a\n\nfunc A() {\n\tdb.Query(\"SELECT 1\")\n}\n"
	tests := []struct {
		name            string
		caseJSON, vulns string
	}{
		{"version 1, before #732", strings.Replace(good, `"version": 2`, `"version": 1`, 1), src},
		{"version 3", strings.Replace(good, `"version": 2`, `"version": 3`, 1), src},
		{"unknown field", strings.Replace(good, `"version": 2,`, `"version": 2, "extra": 1,`, 1), src},
		{"id is not the directory", strings.Replace(good, `"x-case"`, `"y-case"`, 1), src},
		{"unknown class", strings.Replace(good, `"sqli"`, `"xss"`, 1), src},
		{"unknown language", strings.Replace(good, `"go"`, `"cobol"`, 1), src},
		{"file with a path", strings.Replace(good, `"a.go"`, `"../a.go"`, 1), src},
		{"marker on no line", good, strings.Replace(src, "db.Query(q)", "db.Exec(q)", 1)},
		{"marker on two lines", good, src + "// db.Query(q)\n"},
		{"entry after sink", good, "package a\n\ndb.Query(q)\nfunc A() {}\n"},
		{"source too large", good, src + strings.Repeat("x", maxSourceBytes)},
		{"safe-only case that ships vulnerable.src", withSource(good, "", true), src},
		{"source with a short commit", withSource(good, `"repo": "o/r", "commit": "6f35776", "license": "MIT", "advisory": "GHSA-p6gw-4frg-j7jw"`, false), src},
		{"source with a copyleft license", withSource(good, `"repo": "o/r", "commit": "`+fortyHex+`", "license": "GPL-2.0", "advisory": "GHSA-p6gw-4frg-j7jw"`, false), src},
		{"source without a license", withSource(good, `"repo": "o/r", "commit": "`+fortyHex+`", "advisory": "GHSA-p6gw-4frg-j7jw"`, false), src},
		{"source repo is a URL", withSource(good, `"repo": "https://github.com/o/r", "commit": "`+fortyHex+`", "license": "MIT", "advisory": "GHSA-p6gw-4frg-j7jw"`, false), src},
		{"source advisory is not a GHSA", withSource(good, `"repo": "o/r", "commit": "`+fortyHex+`", "license": "MIT", "advisory": "CVE-2026-1"`, false), src},
		{"source with an unknown field", withSource(good, `"repo": "o/r", "commit": "`+fortyHex+`", "license": "MIT", "advisory": "GHSA-p6gw-4frg-j7jw", "url": "x"`, false), src},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{
				"c/x-case/case.json":      {Data: []byte(tc.caseJSON)},
				"c/x-case/vulnerable.src": {Data: []byte(tc.vulns)},
				"c/x-case/safe.src":       {Data: []byte(safe)},
			}
			if _, err := loadCorpus(fsys, "c"); err == nil {
				t.Fatal("loaded")
			}
		})
	}
	fsys := fstest.MapFS{
		"c/x-case/case.json":      {Data: []byte(good)},
		"c/x-case/vulnerable.src": {Data: []byte(src)},
		"c/x-case/safe.src":       {Data: []byte(safe)},
	}
	cases, err := loadCorpus(fsys, "c")
	if err != nil || cases[0].Twin(Vulnerable).Sink != 4 || cases[0].Twin(Safe).Entry != 3 {
		t.Fatalf("good case: %+v %v", cases, err)
	}
}

const fortyHex = "6f35776c9188f130ab044ce557015d51aaa83500"

// withSource adds a source block (when fields is set) to a case.json and,
// when safeOnly, drops its vulnerable markers.
func withSource(caseJSON, fields string, safeOnly bool) string {
	if fields != "" {
		caseJSON = strings.Replace(caseJSON, `"file": "a.go",`, `"file": "a.go", "source": {`+fields+`},`, 1)
	}
	if safeOnly {
		caseJSON = strings.Replace(caseJSON, `"vulnerable": {"entry": "func A(", "sink": "db.Query(q)"}, `, "", 1)
	}
	return caseJSON
}

// A safe-only case (#732) has only the safe twin, and a case from a real
// fix keeps its source; both load.
func TestLoadCaseSafeOnlyAndSource(t *testing.T) {
	good := `{"version": 2, "id": "x-case", "class": "sqli", "language": "go", "file": "a.go",
"vulnerable": {"entry": "func A(", "sink": "db.Query(q)"}, "safe": {"entry": "func A(", "sink": "db.Query(\"S"}}`
	safe := "package a\n\nfunc A() {\n\tdb.Query(\"SELECT 1\")\n}\n"
	fsys := fstest.MapFS{
		"c/x-case/case.json": {Data: []byte(withSource(good, `"repo": "o/r", "commit": "`+fortyHex+`", "license": "BSD-3-Clause", "advisory": "GHSA-p6gw-4frg-j7jw"`, true))},
		"c/x-case/safe.src":  {Data: []byte(safe)},
	}
	cases, err := loadCorpus(fsys, "c")
	if err != nil {
		t.Fatal(err)
	}
	c := cases[0]
	if !c.SafeOnly() || len(c.Variants()) != 1 || c.Variants()[0] != Safe || c.Twin(Safe).Sink != 4 {
		t.Fatalf("safe-only case: %+v, variants %v", c, c.Variants())
	}
	if c.Source == nil || c.Source.License != "BSD-3-Clause" || c.Source.Commit != fortyHex {
		t.Fatalf("source %+v", c.Source)
	}
}

func TestDigestIsStable(t *testing.T) {
	a, err := Digest()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Digest()
	if a != b || len(a) != 64 {
		t.Fatalf("digest %q then %q", a, b)
	}
}
