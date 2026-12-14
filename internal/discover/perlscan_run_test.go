package discover

import (
	"slices"
	"strings"
	"testing"
)

// #613 through Run: in a file perl may load by do or require, each line
// below opens or closes a Perl construct the scanner must follow, and
// the line that calls tempfile stays a candidate. Every line is cited,
// and none of them is a declaration.
func TestPerlScannerNeverHidesSink(t *testing.T) {
	const list = "my @x = ('\nimport a, '.tempfile.'\n');\n"
	tests := []struct{ name, file string }{
		{"heredoc in interpolated block", "use File::Temp qw(tempfile);\nmy $x = \"@{[ <<EOF ]}\";\n'\nEOF\n" + list},
		{"heredoc in scalar reference", "my $x = \"${\\ <<EOF}\";\n'\nEOF\n" + list},
		{"escaped heredoc in interpolated block", "my $x = \"@{[ \\<<EOF ]}\";\n'\nEOF\n" + list},
		{"escaped heredoc in scalar reference", "my $x = \"${\\<<EOF}\";\n'\nEOF\n" + list},
		{"backtick heredoc", "print <<`EOF`;\n'\nEOF\n" + list},
		{"heredoc after filehandle", "my $fh = \\*STDOUT; print $fh <<EOF;\n'\nEOF\n" + list},
		{"quoted heredoc after filehandle", "my $fh = \\*STDOUT; printf $fh <<\"EOF\";\n'\nEOF\n" + list},
		{"regex after filehandle", "my $fh = \\*STDOUT; print $fh /x'/ ? 1 : 0;\n" + list},
		{"heredoc in qq quotes", "my $x = qq'@{[ <<EOF ]}';\n'\nEOF\n" + list},
		{"heredoc in qq", "my $x = qq{${\\ <<EOF}};\n'\nEOF\n" + list},
		{"heredoc in backticks", "my $x = `echo @{[ <<EOF ]}`;\n'\nEOF\n" + list},
		{"heredoc in s///e", "$_ = 'a'; s/z/<<EOF/e;\n'\nEOF\n" + list},
		{"heredoc in s{}{}e", "my $y = 'a';\n$y =~ s{a}{\n  <<EOF\n}e;\n'\nEOF\n" + list},
		{"heredoc in regex code", "'a' =~ /(?{ <<EOF })/;\n'\nEOF\n" + list},
		{"escaped heredoc name", "print <<\"E\\\"OF\";\nE\\\n\"\nE\"OF\nmy @x = (\"\nimport a, \".tempfile.\"\n\");\n"},
		{"form feed after key", "my %h; $h{s\f}\n'}}}; " + list},
		{"form feed before key", "my %h; $h{\fs}\n'}}}; " + list},
		{"vertical tab after key", "my %h; $h{s\v}\n'}}}; " + list},
		{"fat comma after comment", "my %h = (s # c\n=> 1, '\nimport a, '.tempfile.'\n');\n"},
		{"fat comma after comment, quote", "my %h = (s # c\n=> 1,\n('==);\nimport a, '.tempfile.'\n'));\n"},
		{"pod before second body", "s{a}\n=pod\n{\n=cut\n{'}'\nimport a, '.tempfile.'\n');\n"},
		{"pod before delimiter", "my $s = q\n=pod\n'\n=cut\n'; " + list},
		// #614, found by the differential test against perl 5.38.
		{"cut outside pod opens pod", "1;\n=cut\n'\n=cut\n" + list},
		{"substitution before colons", "$v =~ s::#:; my @x = ('\nimport a, '.tempfile.'\n');\n"},
		{"transliteration before colons", "$v =~ y::#:; my @x = ('\nimport a, '.tempfile.'\n');\n"},
		// #630 A1: perl drops a UTF-8 BOM, so "=pod;" opens POD.
		{"pod after a byte order mark", utf8BOM + "=pod;\n=cut\nmy @x = ('\n=cut\nimport a, '.tempfile.'\n');\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := fakeClient(t, answering(func(secs []promptSection) any {
				a := honest(secs)
				a.Sinks = append(a.Sinks, citeEveryLine(secs)...)
				return a
			}), nil)
			res, err := discoverFiles(t, TierM, map[string]string{"x.inc": tt.file}, model)
			if err != nil || !res.Complete() {
				t.Fatalf("run: %v, %+v", err, res.Files)
			}
			var got, want []uint32
			for _, s := range res.Sinks {
				if !slices.Contains(got, s.Line) {
					got = append(got, s.Line)
				}
			}
			for i := range strings.Count(tt.file, "\n") {
				want = append(want, uint32(i+1)) //nolint:gosec // G115: a few lines
			}
			if !slices.Equal(got, want) {
				t.Errorf("sink lines = %v, want %v", got, want)
			}
		})
	}
}

// FuzzPerlScanner: on any text the scanner stays within perlWorkBound,
// reports no line as code once it stops tracking, and declarationLines
// only returns lines it reports as code.
func FuzzPerlScanner(f *testing.F) {
	for _, s := range []string{
		perlOpenList, "my $x = \"@{[ <<EOF ]}\";\n'\nEOF\nimport a;\n", "s{a}\n{b}x;\nimport a;\n",
		"print <<~EOF;\n  x\n  EOF\nimport b;\n", "=pod\n\n=cut\nimport a;\n", "$h{s} = 1;\nimport a;\n",
		"foo / 2; # '\nimport a;\n", "don't\nimport a;\n", "sub f (')\nimport a;\n",
	} {
		f.Add(s)
	}
	table, err := loadDeclarations()
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, text string) {
		scan := newPerlScanner()
		var code []uint32
		lost := false
		for i, line := range strings.Split(text, "\n") {
			isCode := scan.next(line)
			if lost && isCode {
				t.Fatalf("line %d is code after the scanner stopped tracking", i+1)
			}
			lost = scan.unknown
			if isCode {
				code = append(code, uint32(i+1)) //nolint:gosec // G115: fuzz input is small
			}
		}
		if bound := perlWorkBound(text); scan.steps > bound {
			t.Fatalf("steps = %d, want at most %d", scan.steps, bound)
		}
		for _, n := range declarationLines(table, text, false) {
			if !slices.Contains(code, n) {
				t.Fatalf("declaration line %d is not code", n)
			}
		}
	})
}
