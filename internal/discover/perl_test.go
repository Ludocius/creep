package discover

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// perlPositions are declaration lines with a W where a word goes: every
// position the shape rules let a name stand in, for each keyword row.
var perlPositions = []string{
	"import W", "import W;", "import a.W", "import a.W.B;", "import a, W", "import a, b, W;",
	"import a as W", "import static a.W;", "import qualified a.W as M", "import a.B hiding W",
	"import W from \"x\";", "import type W from \"x\";",
	"from W import a", "from a import W", "from a.W import b", "from a import b as W", "from a import b, W",
	"package W", "package W;", "package a.W;", "package a::W;",
	"using W;", "using a.W;", "using a.W.B;",
	"use W;", "use a::W;", "use W::a;", "use a::b as W;", "use lib W;", "use lib 'x', W;",
	"use function W;", "use const W;", `use A\W;`, `use W\A;`, `use function A\W;`,
	"use lib-W;", "use a::b, W;", "import a, -W", "import a.W'x'", "import CORE::W",
}

// #541: no Perl keyword, in any position a name may stand in, leaves a
// line a declaration, in any file or in a Perl file's header. Perl reads
// each as a builtin, an operator or a quote-like operator.
func TestPerlKeywordsNeverDeclare(t *testing.T) {
	table, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range slices.Sorted(maps.Keys(table.perl)) {
		for _, p := range perlPositions {
			line := strings.ReplaceAll(p, "W", w)
			if isDeclaration(table, line) {
				t.Errorf("isDeclaration(%q) = true, want false", line)
			}
			if perlDeclaration(table.perl, line) {
				t.Errorf("perlDeclaration(%q) = true, want false", line)
			}
		}
	}
}

// #541: lines perl 5.38 runs a builtin or a file test on that the
// lexical rules of #517 and #532 read as declarations (checked with
// perl -MO=Deparse), and real declarations that stay true.
func TestIsDeclarationPerlReading(t *testing.T) {
	table, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, line string
		want       bool
	}{
		{"dotted unlink", "import a.unlink;", false}, // 'a'->import . unlink($_)
		{"dotted kill", "using System.kill;", false}, // 'System'->using . kill()
		{"list fork", "import Foo, fork;", false},
		{"list chdir", "import Foo, chdir", false},
		{"list open", "from a import open", false},
		{"file test", "import a, -e, b;", false}, // -e $_
		{"file test last", "import a, -d", false},
		{"core scoped", "import CORE::system;", false},
		{"old package separator", "import Foo'system;", false},
		{"glob quote", "import a, *'x, unlink, *'y;", false},
		{"glob quote no keyword", "import a, *'x, b, *'y;", false},
		{"regex", "import a, /x/, b;", false},
		{"slash in name", "import net/http", false},
		{"hex prefix", "import a, 0xsystem;", false},
		{"number word", "import a, 1e5", false},
		{"quote glued after", `import "a"b`, false},
		{"quote glued before", `use lib x"a";`, false},
		{"tr operator", "import a.y.b", false},
		{"substitution", "import a, s.x.y.", false},
		{"quote op dot delimiter", "import a, q.x.", false},
		{"repetition", "import a x b", false},
		{"string operator", "import a eq b", false},
		{"perl if pragma", "use if;", false},
		{"perl open pragma", "use open 'x';", false},
		{"end of program", "import a, __END__", false},
		{"begin block name", "import a, BEGIN", false},
		// #593 T1: core "ok" evals "use <first string>"; perl 5.38 deleted
		// a file on each of these two lines. A string may hold only a name
		// or path with no Perl keyword in it.
		{"ok evals list", "use ok 'POSIX unlink', 'victim';", false},
		{"ok evals statement", `use ok 'POSIX; unlink "victim"; #';`, false},
		{"string blank", "use lib 'a b';", false},
		{"string semicolon", `import x from "a;b"`, false},
		{"string hash", `import "a#b"`, false},
		{"string holding keyword", `use POSIX 'system';`, false},
		{"go os exec stays a candidate", `import "os/exec"`, false},
		{"go path", `import "github.com/a/b-c/v2"`, true},
		{"perl lib path", "use lib '/opt/lib';", true},
		{"empty string", "use lib '';", true},
		{"java", "import java.util.Map.Entry;", true},
		{"version digits only", "import a, 5", true},
		{"minus long word", "import a, -foo", true},
		{"include comment", "#include <unlink.h>", true},
		{"include quoted keyword", `#include "system.h"`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isDeclaration(table, tt.line); got != tt.want {
				t.Errorf("isDeclaration(%q) = %v, want %v", tt.line, got, tt.want)
			}
		})
	}
}

func TestPerlDeclaration(t *testing.T) {
	table, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, line string
		want       bool
	}{
		{"use", "use strict;", true},
		{"use scoped", "use Foo::Bar;", true},
		{"use list", "use POSIX 'floor', 'ceil';", true},
		{"ok evals list", "use ok 'POSIX unlink', 'victim';", false},
		{"ok evals statement", `use ok 'POSIX; unlink "victim"; #';`, false},
		{"string keyword", "use POSIX 'system';", false},
		{"string blank", "use lib 'a b';", false},
		{"use lib", `use lib '/opt/lib', "/usr/lib";`, true},
		{"use blanks", "use  Foo  'a' ;", true},
		{"package", "package Foo::Bar;", true},
		{"package version", "package Foo 1.02;", true},
		{"package v-string", "package Foo v1.2.3;", true},
		{"no semicolon", "use strict", false},
		{"two statements", "use strict; use warnings;", false},
		{"import", "import Foo;", false},
		{"no name", "use ;", false},
		{"version only", "use 5.010;", false},
		{"keyword module", "use if 'x';", false},
		{"keyword segment", "use Foo::system;", false},
		{"core", "use CORE::GLOBAL;", false},
		{"leading scope", "use ::Foo;", false},
		{"trailing scope", "use Foo::;", false},
		{"old separator", "use Foo'Bar;", false},
		{"bare list", "use Foo bar;", false},
		{"interpolation", `use lib "$x";`, false},
		{"array interpolation", `use lib "@x";`, false},
		{"backslash", `use lib 'a\';`, false},
		{"unclosed", "use lib 'a;", false},
		{"unseparated strings", "use lib 'a' 'b';", false},
		{"qw", "use POSIX qw(floor);", false},
		{"tab inside", "use\tstrict;", false},
		{"control byte", "use lib 'a\x00';", false},
		{"non-ascii", "use lib 'ä';", false},
		{"package list", "package Foo, Bar;", false},
		{"package block", "package Foo { }", false},
		{"package short v-string", "package Foo v1;", false},
		{"package bad version", "package Foo 1..2;", false},
		{"package word version", "package Foo bar;", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := perlDeclaration(table.perl, tt.line); got != tt.want {
				t.Errorf("perlDeclaration(%q) = %v, want %v", tt.line, got, tt.want)
			}
		})
	}
}

// #541: in a Perl file only the header counts, so no line after one that
// may leave a string, a regex or a q{} open is a declaration.
func TestPerlHeaderLines(t *testing.T) {
	table, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, text string
		want       []uint32
	}{
		{"header", "#!/usr/bin/perl\n\nuse strict;\n  use lib '/opt/lib';\r\npackage Foo;\n", []uint32{3, 4, 5}},
		{"code ends header", "use strict;\nmy $x = 1;\nuse POSIX;\n", []uint32{1}},
		{"q with letter delimiter", "my $s = q X\nuse Xunlink;\n", nil},
		{"open string", "my $s = '\nuse lib ', unlink, ';\n", nil},
		{"pod", "=pod\n\nuse strict;\n", nil},
		{"import is no perl declaration", "import Foo;\nuse strict;\n", nil},
		{"form feed", "\fuse strict;\n", nil},
		{"empty", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := declarationLines(table, tt.text, true); !slices.Equal(got, tt.want) {
				t.Errorf("declarationLines(%q, perl) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

func TestPerlShebang(t *testing.T) {
	for text, want := range map[string]bool{
		"#!/usr/bin/perl\n": true, "#!/usr/bin/env -S perl -w\n": true, "#!perl5.38.2": true,
		"\xef\xbb\xbf#!/usr/bin/perl\n": true, "#!/usr/bin/perlx\n": false, "#!/bin/sh\nperl\n": false,
		"# !/usr/bin/perl\n": false, "use strict;\n#!/usr/bin/perl\n": false, "": false,
	} {
		if got := perlShebang(text); got != want {
			t.Errorf("perlShebang(%q) = %v, want %v", text, got, want)
		}
	}
}

// perlOpenList opens a Perl list on line 1 that line 2's quotes close and
// reopen: perl reads ('...', unlink, '...').
const perlOpenList = "my @x = ('\nimport a, ', unlink, '\n');\n"

// perlOkList holds the two lines on which perl 5.38's core "ok" module
// deleted a file (#593 T1).
const perlOkList = "use ok 'POSIX unlink', 'victim';\nuse ok 'POSIX; unlink \"victim\"; #';\n"

// perlOkExpr holds the lines on which "ok" evaluated an expression after
// the module name and deleted a file on perl 5.38.5 (#593 T1, cycle 3);
// line 5 imports rmtree for line 6.
const perlOkExpr = "use ok 'POSIX-POSIX::remove', 'victim';\n" +
	"use ok 'lib-POSIX::remove', 'victim';\n" +
	"use ok 'POSIX.1/POSIX::remove', 'victim';\n" +
	"use ok 'POSIX.0.POSIX::remove', 'victim';\n" +
	"use File::Path;\n" +
	"use ok 'File::Path-rmtree', 'victimdir';\n"

// #593 T1: in a "use" list of any module but lib a string is a module
// name, never a ":tag" ("ok" calls a loaded sub through one), on both the
// any-file and the Perl-file path.
func TestPerlUseListStrings(t *testing.T) {
	table, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(strings.TrimSuffix(perlOkExpr, "\n"), "\n") {
		want := i == 4 // use File::Path;
		if got := isDeclaration(table, line); got != want {
			t.Errorf("isDeclaration(%q) = %v, want %v", line, got, want)
		}
		if got := perlDeclaration(table.perl, line); got != want {
			t.Errorf("perlDeclaration(%q) = %v, want %v", line, got, want)
		}
	}
	for line, want := range map[string]bool{
		"use POSIX ':sys_wait_h';":           false,
		"use ok ':POSIX::remove', 'victim';": false, "use ok ':File::Path::rmtree', 'victimdir';": false, "use ok ':remove', 'victim';": false, "use Foo 'Bar::Baz', 'qux';": true,
		"use lib '/opt/lib', 'a-b.c';": true, "use lib '';": true,
		"use POSIX 'a-b';": false, "use POSIX 'a.b';": false, "use POSIX 'a/b';": false,
		"use Foo '';": false, "use Foo '::';": false, "use Foo '::a';": false, "use Foo 'a::';": false,
		"use Foo '::sys';": false, "use Foo 'a:b';": false, "use Foo ':a:b';": false,
	} {
		if got := isDeclaration(table, line); got != want {
			t.Errorf("isDeclaration(%q) = %v, want %v", line, got, want)
		}
		if got := perlDeclaration(table.perl, line); got != want {
			t.Errorf("perlDeclaration(%q) = %v, want %v", line, got, want)
		}
	}
}

// #541 through Run: a file the inventory labels perl keeps every sink
// after its header, even on a line that reads as a declaration elsewhere.
func TestPerlFileNeverHidesSink(t *testing.T) {
	tests := []struct {
		name, path, file string
		want             []uint32
	}{
		{"header only", "app.pl", "use strict;\nuse POSIX 'floor';\n", nil},
		{"q delimiter", "app.pl", "my $s = q X\nuse Xunlink;\n", []uint32{1, 2}},
		{"open string", "app.pm", "my $s = '\nimport a, ', unlink, ';\n", []uint32{1, 2}},
		{"late use", "app.cgi", "print 1;\nuse Foo;\n", []uint32{1, 2}},
		{"dotted builtin elsewhere", "app.txt", "import a.unlink;\nimport Foo, fork;\n", []uint32{1, 2}},
		// #593 A1: a list opened on line 1 makes line 2's quotes close and
		// reopen it, so perl runs unlink there; every Perl name and a perl
		// "#!" line read the file as Perl.
		{"open list .pl", "app.pl", perlOpenList, []uint32{1, 2, 3}},
		{"open list .t", "t/app.t", perlOpenList, []uint32{1, 2, 3}},
		{"open list .pmc", "app.pmc", perlOpenList, []uint32{1, 2, 3}},
		{"open list .perl", "app.perl", perlOpenList, []uint32{1, 2, 3}},
		{"open list .plx", "app.plx", perlOpenList, []uint32{1, 2, 3}},
		{"open list .ph", "app.ph", perlOpenList, []uint32{1, 2, 3}},
		{"open list .al", "auto/app.al", perlOpenList, []uint32{1, 2, 3}},
		{"perl shebang any name", "app.py", "#!/usr/bin/perl -w\n" + perlOpenList, []uint32{1, 2, 3, 4}},
		{"env perl version shebang", "app.txt", "#!/usr/bin/env perl5.38\n" + perlOpenList, []uint32{1, 2, 3, 4}},
		{"perl shebang header", "app.rb", "#!/usr/bin/perl\nuse strict;\n", []uint32{1}},
		// #594: perl may load a file of another name through do, require
		// or a perl command. Its lines carry Perl string, quote-like,
		// heredoc and POD state, so line 2, which starts inside a string
		// and calls unlink or a sub named tempfile, stays a candidate.
		{"open list x.inc", "x.inc", perlOpenList, []uint32{1, 2, 3}},
		{"open list .inc sub", "app.inc", "my @x = ('\nimport a, '.tempfile.'\n');\n", []uint32{1, 2, 3}},
		{"open double quote .inc", "app.inc", "my $s = \"\nimport a, \".tempfile.\"\n\";\n", []uint32{1, 2, 3}},
		{"open q .inc", "app.inc", "my $s = q{\nimport a;\n};\nimport b;\n", []uint32{1, 2, 3}},
		{"heredoc .inc", "app.inc", "print <<EOF;\nimport a;\nEOF\nimport b;\n", []uint32{1, 2, 3}},
		{"pod .inc", "app.inc", "=pod\nimport a;\n=cut\nimport b;\n", []uint32{1, 2, 3}},
		{"closed string .inc", "app.inc", "my $s = 'x';\nimport a;\n", []uint32{1}},
		// #593 T1: core "ok" evals its first string, in any file.
		{"ok list .pl", "app.pl", perlOkList, []uint32{1, 2}},
		{"ok list .t", "t/app.t", perlOkList, []uint32{1, 2}},
		{"ok list .py", "app.py", perlOkList, []uint32{1, 2}},
		{"ok list shebang", "app.py", "#!/usr/bin/perl\n" + perlOkList, []uint32{1, 2, 3}},
		// #593 T1 cycle 3: "-", "." and "/" after the module name.
		{"ok expression .pl", "app.pl", perlOkExpr, []uint32{1, 2, 3, 4, 5, 6}},
		{"ok expression .t", "t/app.t", perlOkExpr, []uint32{1, 2, 3, 4, 5, 6}},
		{"ok expression .py", "app.py", perlOkExpr, []uint32{1, 2, 3, 4, 6}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := fakeClient(t, answering(func(secs []promptSection) any {
				a := honest(secs)
				a.Sinks = append(a.Sinks, citeEveryLine(secs)...)
				return a
			}), nil)
			res, err := discoverFiles(t, TierM, map[string]string{tt.path: tt.file}, model)
			if err != nil || !res.Complete() {
				t.Fatalf("run: %v, %+v", err, res.Files)
			}
			var got []uint32
			for _, s := range res.Sinks {
				if !slices.Contains(got, s.Line) {
					got = append(got, s.Line)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("sink lines = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParsePerlWords(t *testing.T) {
	for _, data := range []string{"", "# only a comment\n", "a-b\n", "ünï\n", strings.Repeat("x", maxPerlWordBytes+1)} {
		if words, err := parsePerlWords(data); err == nil {
			t.Errorf("parsePerlWords(%q) = %d words, want an error", data, len(words))
		}
	}
	table, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"system", "exec", "unlink", "readpipe", "readline", "qx", "eval", "require", "do", "open", "fork", "kill", "CORE", "s", "y", "tr", "__END__"} {
		if !table.perl[w] {
			t.Errorf("perlwords.txt lacks %q", w)
		}
	}
}

// FuzzPerlKeywordSwap: in a declaration that is not a "#" line, putting a
// Perl keyword in place of any word but the first, inside a string or
// not, makes it no declaration, in any file or in a Perl file's header.
func FuzzPerlKeywordSwap(f *testing.F) {
	for _, s := range []string{
		"import a.b.C;", "from a import b, c as d", "use a::b;", "package main", "using A.B;",
		`import "net/http"`, "use POSIX 'floor', 'ceil';", `import x from "./y";`, "use lib '/opt/lib';", "use Foo 'Bar::Baz', ':tag';", "use ok 'POSIX-POSIX::remove', 'victim';",
	} {
		f.Add(s, uint16(0))
	}
	table, err := loadDeclarations()
	if err != nil {
		f.Fatal(err)
	}
	keywords := slices.Sorted(maps.Keys(table.perl))
	f.Fuzz(func(t *testing.T, line string, k uint16) {
		general, strict := isDeclaration(table, line), perlDeclaration(table.perl, line)
		if !general && !strict || strings.HasPrefix(strings.TrimLeft(line, " \t\r"), "#") {
			return
		}
		kw := keywords[int(k)%len(keywords)]
		for i, j := range identRuns(line)[1:] {
			swapped := line[:j[0]] + kw + line[j[1]:]
			if isDeclaration(table, swapped) || perlDeclaration(table.perl, swapped) {
				t.Errorf("word %d of %q swapped for %q: %q is a declaration", i+1, line, kw, swapped)
			}
		}
	})
}

// identRuns returns the [start, end) of each identifier run in s.
func identRuns(s string) [][2]int {
	var runs [][2]int
	for i := 0; i < len(s); {
		if !isIdentByte(s[i]) {
			i++
			continue
		}
		j := i + 1
		for j < len(s) && isIdentByte(s[j]) {
			j++
		}
		runs, i = append(runs, [2]int{i, j}), j
	}
	return runs
}
