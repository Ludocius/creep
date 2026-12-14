package discover

import (
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/redact"
)

// codeLines returns the 1-based lines that the scanner says every
// reading starts in code.
func codeLines(text string) ([]int, *perlScanner) {
	scan := newPerlScanner()
	var out []int
	for i, line := range strings.Split(text, "\n") {
		if scan.next(line) {
			out = append(out, i+1)
		}
	}
	return out, scan
}

// #594: a line counts as code only when no Perl string, quote-like body,
// heredoc or POD opened above is still open at its start.
func TestPerlScannerCarriesState(t *testing.T) {
	tests := []struct {
		name, text string
		want       []int
	}{
		{"plain lines", "import a;\nimport b;", []int{1, 2}},
		{"issue #594 open list", "my @x = ('\nimport a, ', unlink, '\n');\nimport b;", []int{1, 4}},
		{"single quote closed", "my $s = 'a';\nimport a;", []int{1, 2}},
		{"double quote across lines", "my $s = \"\nimport a;\n\";\nimport b;", []int{1, 4}},
		{"backtick across lines", "my $s = `\nimport a;\n`;\nimport b;", []int{1, 4}},
		{"escaped quote stays open", "my $s = 'a\\';\nimport a;\n';\nimport b;", []int{1, 4}},
		{"q braces", "my $s = q{\nimport a;\n};\nimport b;", []int{1, 4}},
		{"qq nested parens", "qq(a (b\nimport a;\n) c\nimport b;\n) ;\nimport c;", []int{1, 6}},
		{"qw brackets", "my @a = qw[\nimport a\n];\nimport b;", []int{1, 4}},
		{"q bang", "q!\nimport a;\n!;\nimport b;", []int{1, 4}},
		{"q delimiter after blank on next line", "my $s = q\n{\nimport a;\n};\nimport b;", []int{1, 5}},
		{"q comment then delimiter", "q #{\n{\nimport a;\n};\nimport b;", []int{1, 5}},
		{"q hash delimiter", "q#x#; import a;\nimport b;", []int{1, 2}},
		{"q letter delimiter", "my $s = q X\nuse Xunlink;\nimport b;", []int{1, 3}},
		{"s braces across lines", "s{a\n}\n{b\nimport a;\n}x;\nimport b;", []int{1, 6}},
		{"s slashes across lines", "s/a\n/b\n/g;\nimport a;", []int{1, 4}},
		{"tr brackets", "tr[a\n] [b\nimport a;\n];\nimport b;", []int{1, 5}},
		{"y modifiers", "y/a/b/s; import a;\nimport b;", []int{1, 2}},
		{"regex modifier s is no op", "m/x/s;\nimport a;", []int{1, 2}},
		{"regex at term", "my $r = /a\nimport a;\n/;\nimport b;", []int{1, 4}},
		{"division after value", "$a/2; # '\nimport a;", []int{1, 2}},
		// #613 T8: a variable before a blank may be a filehandle, so a
		// term may follow it.
		{"slash after spaced variable may be regex", "$a / 2; # '\nimport a;", []int{1}},
		{"heredoc after filehandle", "my $fh = \\*STDOUT; print $fh <<EOF;\n'\nEOF\nimport a;", []int{1}},
		{"quoted heredoc after filehandle", "printf $fh <<\"EOF\";\n'\nEOF\nimport a;", []int{1}},
		{"regex after filehandle", "my $fh = \\*STDOUT; print $fh /x'/ ? 1 : 0;\nimport a;", []int{1}},
		{"slash after bareword may be regex", "foo / 2; # '\nimport a;", []int{1}},
		{"heredoc double quoted", "print <<\"EOF\";\nimport a, ', unlink, ';\nEOF\nimport b;", []int{1, 4}},
		{"heredoc indented", "print <<~EOF;\n  import a;\n  EOF\nimport b;", []int{1, 4}},
		{"heredoc single quoted then string", "print <<'EOF' . '\nimport a;\nEOF\nimport b;\n';\nimport c;", []int{1, 6}},
		{"heredoc blank before quote", "print << \"EOF\";\nimport a;\nEOF\nimport b;", []int{1, 4}},
		{"heredoc backslash", "print <<\\EOF;\nimport a;\nEOF\nimport b;", []int{1, 4}},
		{"two heredocs", "f(<<A, <<B);\na\nA\nb\nB\nimport a;", []int{1, 6}},
		{"heredoc terminator with CR", "print <<EOF;\nx\nEOF\r\nimport a;", []int{1}},
		{"heredoc not indented ends only at column 0", "print <<EOF;\n  EOF\nimport a;\nEOF\nimport b;", []int{1, 5}},
		{"shift after value", "$a<<'EOF';\nimport a;", []int{1, 2}},
		{"pod", "=head1 NAME\n\nimport a;\n\n=cut\nimport b;", []int{1, 6}},
		{"pod hides a quote", "=pod\n'\n=cut\nimport a;", []int{1, 4}},
		// #614: where a statement starts, any "=word" line opens POD,
		// "=cut" too, and only POD; after a term it may be "=".
		{"cut outside pod opens pod", "1;\n=cut\n'\n=cut\nimport a;", []int{1, 2, 5}},
		{"pod after a term may be an assignment", "my $p = $v\n=pod\n'\n=cut\nimport a;", []int{1, 2}},
		{"quote word before colons", "$v =~ s::#:;\nimport a;", []int{1, 2}},
		{"q before colons is an empty string", "my $s = q::'\nimport a;", []int{1}},
		{"qw before colons across lines", "my @s = qw:\nimport a;\n:;\nimport b;", []int{1, 4}},
		{"package name is not a quote word", "foo::bar('); # '\nimport a;", []int{1, 2}},
		// #630 A1: where the statement-start rule could disagree with perl.
		{"pod after a byte order mark", utf8BOM + "=pod;\n=cut\nmy @x = ('\n=cut\nimport a;", []int{1, 3}},
		{"byte order mark only on line 1", "1;\n" + utf8BOM + "=pod\n'\nimport a;", []int{1, 2, 3}},
		{"line directive keeps the statement start", "1;\n# line 7 \"x\"\n=pod\n'\n=cut\nimport a;", []int{1, 2, 3, 6}},
		{"end of code stops the scan", "1;\n__END__\n=pod\nimport a;", []int{1, 2}},
		{"data stops the scan", "__DATA__\nimport a;", []int{1}},
		{"carriage return is not a line end", "1;\r=cut\r'\nimport a;", []int{1}},
		{"form feed before equals is no pod", "1;\n\f=pod\n'\nimport a;", []int{1, 2, 3}},
		{"punctuation variable is no statement end", "my $x = $;\n=pod\n'\n=cut\nimport a;", []int{1, 2}},
		{"glob at term", "my @f = <'>;\nimport a;", []int{1, 2}},
		{"less than after value", "$a<'>';\nimport a;", []int{1, 2}},
		{"fat comma", "%h = (s => 1, y => 2, q => 3);\nimport a;", []int{1, 2}},
		{"subscript key", "$h{s} = $h{ y };\nimport a;", []int{1, 2}},
		{"method", "$x->s(1); $x->y;\nimport a;", []int{1, 2}},
		{"sub named s", "sub s { 1 }\nimport a;", []int{1, 2}},
		{"special variables", "$' . $\" . $` . 'x';\nimport a;", []int{1, 2}},
		{"array last index", "$#s; $#{x};\nimport a;", []int{1, 2}},
		{"braced variable", "${s} . ${^WARNING_BITS};\nimport a;", []int{1, 2}},
		{"glob of a punctuation variable", "*/;\nimport a;", []int{1, 2}},
		{"comment hides quote", "# don't\nimport a;", []int{1, 2}},
		{"unterminated string at EOF", "'abc\nimport a;\nimport b;", []int{1}},
		// Where perl's reading depends on its version or on what it
		// expects next, every reading must agree.
		{"old package separator", "don't\nimport a;", []int{1}},
		{"file test or substitution", "-s $file;\nimport a;", []int{1}},
		{"prototype quote", "sub f (')\nimport a;", []int{1}},
		{"prototype plain", "sub f ($) { 1 }\nimport a;", []int{1, 2}},
		{"attribute argument", "sub f :Foo(') { 1 }\nimport a;", []int{1}},
		{"heredoc after bareword", "print <<'EOF';\nimport a;\nEOF\nimport b;", []int{1, 4}},
		{"CORE prefix", "CORE::q{\nimport a;\n}", []int{1}},
		{"word at end of line", "q\n=x=;\nimport a;", []int{1}},
		// Constructs the scanner does not follow end the tracking.
		{"__END__", "__END__\nimport a;", []int{1}},
		{"__DATA__", "1;\n__DATA__\nimport a;", []int{1, 2}},
		{"format", "format STDOUT =\nimport a;\n.\nimport b;", []int{1}},
		{"control D", "1;\x04\nimport a;", []int{1}},
		{"UTF-8 delimiter", "q\xc2\xabx\xc2\xbb;\nimport a;", []int{1}},
		// #613 A1, T1: a heredoc in a body perl runs code from reads its
		// body from the lines below; the scanner stops tracking.
		{"heredoc in interpolated block", "my $x = \"@{[ <<EOF ]}\";\n'\nEOF\nimport a;", []int{1}},
		{"heredoc in scalar reference", "my $x = \"${\\ <<EOF}\";\n'\nEOF\nimport a;", []int{1}},
		{"escaped heredoc in interpolated block", "my $x = \"@{[ \\<<EOF ]}\";\n'\nEOF\nimport a;", []int{1}},
		{"escaped heredoc in scalar reference", "my $x = \"${\\<<EOF}\";\n'\nEOF\nimport a;", []int{1}},
		{"heredoc in backtick heredoc", "print <<`EOF`;\n@{[ <<X ]}\nEOF\nimport a;", []int{1}},
		{"backtick heredoc", "my $x = <<`EOF`;\n'\nEOF\nimport a;", []int{1, 4}},
		{"heredoc in qq quotes", "my $x = qq'@{[ <<EOF ]}';\n'\nEOF\nimport a;", []int{1}},
		{"heredoc in qq braces", "my $x = qq{@{[ <<EOF ]}};\n'\nEOF\nimport a;", []int{1}},
		{"heredoc in qq scalar reference", "my $x = qq{${\\ <<EOF}};\n'\nEOF\nimport a;", []int{1}},
		{"heredoc in backticks", "my $x = `echo @{[ <<EOF ]}`;\n'\nEOF\nimport a;", []int{1}},
		{"heredoc in s///e", "$_ = 'a'; s/z/<<EOF/e;\n'\nEOF\nimport a;", []int{1}},
		{"heredoc in s{}{}e on next line", "s{a}{\n  <<EOF\n}e;\n'\nEOF\nimport a;", []int{1}},
		{"heredoc in regex code block", "'a' =~ /(?{ <<EOF })/;\n'\nEOF\nimport a;", []int{1}},
		{"heredoc in heredoc body", "print <<A;\n@{[ <<B ]}\nA\nB\nimport a;", []int{1}},
		{"no heredoc in single quotes", "my $s = '<<EOF';\nmy $t = q{<<EOF};\nimport a;", []int{1, 2, 3}},
		{"escaped heredoc name", "print <<\"E\\\"OF\";\nE\\\n\"\nE\"OF\nimport a;", []int{1}},
		{"heredoc tilde blank quote", "print <<~ \"EOF\";\n  x\n  EOF\nmy @x = ('\nimport a;", []int{1, 4}},
		// #613 T2: perl takes {word} as a key only across spaces and tabs.
		{"form feed after key", "my %h; $h{s\f}\n'}}}; my @x = ('\nimport a, '.tempfile.'\n');", []int{1}},
		{"form feed before key", "my %h; $h{\fs}\n'}}}; my @x = ('\nimport a, '.tempfile.'\n');", []int{1}},
		{"vertical tab after key", "my %h; $h{s\v}\n'}}}; my @x = ('\nimport a, '.tempfile.'\n');", []int{1}},
		// #613 T3: "=>" may follow after a comment and a newline; perl
		// skips POD before a delimiter too.
		{"fat comma after comment", "my %h = (s # c\n=> 1, '\nimport a, '.tempfile.'\n');", []int{1}},
		{"fat comma after comment, quote", "my %h = (s # c\n=> 1,\n('==);\nimport a, '.tempfile.'\n'));", []int{1}},
		{"pod before second body", "s{a}\n=pod\n{\n=cut\n{'}'\nimport a, '.tempfile.'\n');", []int{1}},
		{"pod before delimiter", "my $s = q\n=pod\n'\n=cut\n'; my @x = ('\nimport a, '.tempfile.'\n');", []int{1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := codeLines(tt.text); !slices.Equal(got, tt.want) {
				t.Errorf("code lines of %q = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

// The scanner must not cost declarations in the files #481 was for:
// license headers, docstrings, comments and preprocessor lines leave
// every import line a declaration.
func TestPerlScannerKeepsImports(t *testing.T) {
	table, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	apache := "/*\n * Copyright 2026 The Authors.\n *\n * Licensed under the Apache License, Version 2.0 (the \"License\");\n" +
		" * you may not use this file except in compliance with the License.\n * You may obtain a copy of the License at\n *\n" +
		" *      http://www.apache.org/licenses/LICENSE-2.0\n *\n * Unless required by applicable law or agreed to in writing, software\n" +
		" * distributed under the License is distributed on an \"AS IS\" BASIS.\n */\n"
	tests := []struct {
		name, text string
		want       []uint32
	}{
		{"java apache header", apache + "package com.example;\n\nimport java.util.List;\nimport org.a.B;\n", []uint32{13, 15, 16}},
		{"kotlin", "package com.example.config\n\nimport org.springframework.web.client.RestTemplate\n", []uint32{1, 3}},
		{"python docstring", "\"\"\"Tools.\n\nIt's here.\n\"\"\"\n# don't\nimport os\nfrom a import b\n", []uint32{6, 7}},
		{"go comments", "// Copyright 2026 The Go Authors. All rights reserved.\n// Use of this source code is governed by a license.\n\npackage main\n\nimport \"net/http\"\n", []uint32{4, 6}},
		{"php", "<?php\n\nnamespace App;\n\nuse App\\Models\\User;\n", []uint32{5}},
		{"c includes", "/* main.c */\n#include <stdio.h>\n#include \"a.h\"\n", []uint32{2, 3}},
		{"js", "// @ts-check\n'use strict';\nimport axios from \"./axios\";\n", []uint32{3}},
		{"rust", "//! Crate docs.\nuse std::io;\nuse crate::a::B;\n", []uint32{2, 3}},
		// Noise (#613 A3): perl may read "I/O." as opening a regex that
		// runs past the package and import lines, so they stay candidates.
		{"go package doc with a slash", "// Package bufio implements buffered I/O.\npackage bufio\n\nimport \"io\"\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := declarationLines(table, tt.text, false); !slices.Equal(got, tt.want) {
				t.Errorf("declarationLines = %v, want %v", got, tt.want)
			}
		})
	}
}

// perlWorkBound is the most work the scanner may do on text: the budget
// of every line, and one last step past it, which ends the tracking.
func perlWorkBound(text string) int {
	lastStep := len(text) + maxPerlFork*(1+maxPerlHeredocs*(maxPerlDocBytes+2))
	return perlStepsPerByte*len(text) + perlStepsPerLine*(strings.Count(text, "\n")+1) + lastStep
}

// Hostile inputs cost at most perlWorkBound, and the scanner never
// claims code after losing track.
func TestPerlScannerLinear(t *testing.T) {
	const n = 1 << 16
	var delims strings.Builder
	for c := 'A'; c < 'A'+maxPerlStates+4; c++ {
		delims.WriteString("w q " + string(c) + " ")
	}
	tests := []struct {
		name, text string
		unknown    bool // the scanner stops tracking the file
		code       bool // "import a;", the last line, starts in code
	}{
		{"deep nesting", "q" + strings.Repeat("{", n) + "\nimport a;\n", false, false},
		{"deep nesting closed", "q" + strings.Repeat("{", n) + strings.Repeat("}", n) + ";\nimport a;\n", false, true},
		{"many slashes after words", strings.Repeat("a/", n) + "\nimport a;\n", false, false},
		{"many package separators", strings.Repeat("a'", n) + "a\nimport a;\n", true, false},
		{"many unclosed reads", strings.Repeat("(<\\>", n) + "\nimport a;\n", false, true},
		{"unclosed heredoc name", "print <<'" + strings.Repeat("x", n) + "\nimport a;\n", true, false},
		{"many short heredoc names", strings.Repeat("$a<<'x' ", n) + "\nimport a;\n", false, true},
		{"many heredocs", strings.Repeat("<<A.", maxPerlHeredocs+1) + "1;\nimport a;\n", true, false},
		{"long heredoc name", "<<" + strings.Repeat("A", maxPerlDocBytes+1) + ";\nimport a;\n", true, false},
		{"huge line", strings.Repeat("x", n) + "\nimport a;\n", false, true},
		{"many lines", strings.Repeat("'\n", n) + "import a;\n", false, true},
		{"many readings", delims.String() + "\nimport a;\n", true, false},
		{"many file tests", strings.Repeat("-s ", n) + "\nimport a;\n", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines, scan := codeLines(tt.text)
			limit := perlWorkBound(tt.text)
			if scan.steps > limit {
				t.Errorf("steps = %d, want at most %d", scan.steps, limit)
			}
			if scan.unknown != tt.unknown {
				t.Errorf("unknown = %v, want %v", scan.unknown, tt.unknown)
			}
			if got := slices.Contains(lines, strings.Count(tt.text, "\n")); got != tt.code {
				t.Errorf("last line in code = %v, want %v", got, tt.code)
			}
		})
	}
}

// perlWorstInputs returns 1 MiB files: ordinary code, and the shapes that
// cost the scanner most (#613 A2): a line of ambiguous slashes that
// forks a reading at each one, the same after 16 long heredoc names,
// and short forking lines under the most readings carried across lines.
func perlWorstInputs() map[string]string {
	fill := func(head, unit string) string {
		return head + strings.Repeat(unit, (redact.MaxFileBytes-len(head))/len(unit))
	}
	var docs, readings strings.Builder
	docs.WriteString("f(")
	for c := 'A'; c < 'A'+maxPerlHeredocs; c++ {
		docs.WriteString("<<'" + strings.Repeat("Z", maxPerlDocBytes-1) + string(c) + "', ")
	}
	for c := 'A'; c < 'A'+maxPerlStates/2-1; c++ {
		readings.WriteString("w q " + string(c) + " ")
	}
	return map[string]string{
		"code":      fill("", "import a.b.C;\nfunc f(a, b int) int { return a / b } // ok\nmy $s = q{x {y} z}; print <<EOF;\nbody\nEOF\n"),
		"forks":     fill("", "foo / bar / "),
		"filetests": fill("", "-s "),
		"heredocs":  fill(docs.String(), "foo / bar / "),
		"readings":  fill(readings.String()+"\n", "a / b / c;\n"),
	}
}

// BenchmarkPerlScanner runs perlWorstInputs; ADR 0017's #594 amendment
// records the slowest.
func BenchmarkPerlScanner(b *testing.B) {
	for name, text := range perlWorstInputs() {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				codeLines(text)
			}
		})
	}
}
