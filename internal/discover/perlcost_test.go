package discover

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// benchCorpus returns the source files of the creep-bench corpus
// (internal/bench/corpus), the corpus #675 measures the scanner on.
func benchCorpus(tb testing.TB) map[string]string {
	tb.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "bench", "corpus", "*", "*.src"))
	if err != nil || len(paths) == 0 {
		tb.Fatalf("bench corpus: %d files, %v", len(paths), err)
	}
	files := map[string]string{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			tb.Fatal(err)
		}
		files[filepath.ToSlash(p)] = string(b)
	}
	return files
}

// unscannedDeclarations is declarationLines with no Perl line scanner:
// every line of a file not read as Perl starts in code.
func unscannedDeclarations(t *declarationTable, text string) []uint32 {
	var out []uint32
	for i, line := range strings.Split(text, "\n") {
		if isDeclaration(t, line) {
			out = append(out, uint32(i+1)) //nolint:gosec // G115: test inputs are small
		}
	}
	return out
}

// declarationCost counts, over files, the declaration lines with and
// without the scanner and the tripwire hits each set would hide.
func declarationCost(tb testing.TB, files map[string]string) (scanned, unscanned, hidScanned, hidUnscanned int) {
	tb.Helper()
	table, err := loadDeclarations()
	if err != nil {
		tb.Fatal(err)
	}
	rows, err := loadTripwire()
	if err != nil {
		tb.Fatal(err)
	}
	for _, text := range files {
		hits, _ := tripwire(rows, []byte(text))
		hit := func(l uint32) bool { return slices.ContainsFunc(hits, func(h hit) bool { return h.line == l }) }
		with, without := declarationLines(table, text, false), unscannedDeclarations(table, text)
		scanned, unscanned = scanned+len(with), unscanned+len(without)
		for _, l := range with {
			if hit(l) {
				hidScanned++
			}
		}
		for _, l := range without {
			if hit(l) {
				hidUnscanned++
			}
		}
	}
	return scanned, unscanned, hidScanned, hidUnscanned
}

// fullScanDeclarations is declarationLines before #675: the scanner
// reads every line of the file.
func fullScanDeclarations(t *declarationTable, text string) []uint32 {
	var out []uint32
	scan := newPerlScanner()
	for i, line := range strings.Split(text, "\n") {
		if scan.next(line) && isDeclaration(t, line) {
			out = append(out, uint32(i+1)) //nolint:gosec // G115: test inputs are small
		}
	}
	return out
}

// #675: declarationLines stops the scanner after the last line that is a
// declaration on its own, and still finds what a scan of every line
// finds; the scanner only ever keeps a line a candidate, so every
// declaration it allows is one the line alone allows.
func TestPerlScannerStopsAfterLastDeclaration(t *testing.T) {
	table, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	inputs := benchCorpus(t)
	for name, text := range map[string]string{
		"#594 string across lines":     "my @x = ('\nimport a, ', unlink, '\n');\n",
		"#613 regex past imports":      "// Package bufio implements buffered I/O.\npackage bufio\n\nimport \"io\"\n",
		"no declaration":               "x = 1\nprint(x)\n",
		"empty":                        "",
		"declaration first line only":  "import os\nq{\n",
		"declaration last line no EOL": "x = 1\nimport os",
		"heredoc before declaration":   "print <<EOF;\nimport os\nEOF\nimport sys\n",
		"POD before declaration":       "=pod\nimport os\n=cut\nimport sys\n",
		"scanner loses track":          "format STDOUT =\nimport os\n.\nimport sys\n",
		"string open to the end":       "import os\nx = q{\nimport sys\n",
		"BOM first line":               utf8BOM + "import os\n",
	} {
		inputs[name] = text
	}
	for name, text := range inputs {
		t.Run(name, func(t *testing.T) {
			got, want := declarationLines(table, text, false), fullScanDeclarations(table, text)
			if !slices.Equal(got, want) {
				t.Errorf("declarationLines = %v, a full scan finds %v", got, want)
			}
			alone := unscannedDeclarations(table, text)
			for _, l := range got {
				if !slices.Contains(alone, l) {
					t.Errorf("line %d: the scanner made a declaration the line alone does not", l)
				}
			}
		})
	}
}

// #675: past the last declaration-shaped line the scanner does no work,
// so the code after a file's imports, or a file with no import at all,
// costs it nothing.
func TestPerlScannerSkipsTail(t *testing.T) {
	table, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	tail := strings.Repeat("my $x = f($y) / 2; # ok\n", 1<<14)
	limit := perlWorkBound("import os\nimport sys\n")
	if _, full := codeLines(tail); full.unknown || full.steps <= limit {
		t.Fatalf("a full scan of the tail: steps = %d, unknown = %v; want over %d and tracked", full.steps, full.unknown, limit)
	}
	tests := []struct {
		name, text string
		want       []uint32
	}{
		{"no declaration", tail, nil},
		{"code after the imports", "import os\nimport sys\n" + tail, []uint32{1, 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scan := newPerlScanner()
			if got := scannedDeclarations(table, tt.text, scan); !slices.Equal(got, tt.want) {
				t.Errorf("declarations = %v, want %v", got, tt.want)
			}
			if scan.steps > limit {
				t.Errorf("scanner steps = %d, want at most %d", scan.steps, limit)
			}
		})
	}
}

// BenchmarkPerlScannerCost runs declaration finding over the bench
// corpus with and without the scanner (#675) and reports, per run, the
// declaration lines found and those holding a tripwire hit: the
// precision the scanner trades for #594's protection.
func BenchmarkPerlScannerCost(b *testing.B) {
	files := benchCorpus(b)
	table, err := loadDeclarations()
	if err != nil {
		b.Fatal(err)
	}
	var size int
	for _, text := range files {
		size += len(text)
	}
	scanned, unscanned, hidScanned, hidUnscanned := declarationCost(b, files)
	runs := []struct {
		name         string
		find         func(*declarationTable, string) []uint32
		decls, hides int
	}{
		{"scanner", func(t *declarationTable, s string) []uint32 { return declarationLines(t, s, false) }, scanned, hidScanned},
		{"no scanner", unscannedDeclarations, unscanned, hidUnscanned},
	}
	for _, r := range runs {
		b.Run(r.name, func(b *testing.B) {
			b.SetBytes(int64(size))
			for b.Loop() {
				for _, text := range files {
					r.find(table, text)
				}
			}
			b.ReportMetric(float64(r.decls), "decls")
			b.ReportMetric(float64(r.hides), "hit-decls")
		})
	}
	// The tripwire reads every file too: the scale the scanner's cost is
	// set against.
	rows, err := loadTripwire()
	if err != nil {
		b.Fatal(err)
	}
	b.Run("tripwire", func(b *testing.B) {
		b.SetBytes(int64(size))
		for b.Loop() {
			for _, text := range files {
				tripwire(rows, []byte(text))
			}
		}
	})
}
