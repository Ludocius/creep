package discover

import (
	"slices"
	"strings"
	"testing"
)

// #481: a line that only imports, declares a package or opens a namespace
// is never a sink, in any language; a line that also calls, assigns or
// runs a second statement stays a candidate, so a declaration cannot hide
// a sink.
func TestIsDeclaration(t *testing.T) {
	words, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, line string
		want       bool
	}{
		{"kotlin import", "import org.springframework.web.client.RestTemplate", true},
		{"java import", "import org.springframework.web.client.RestTemplate;", true},
		{"kotlin alias", "import okhttp3.OkHttpClient as Http", true},
		{"python import", "import subprocess, requests", true},
		{"python from", "from subprocess import run, Popen", true},
		{"python relative from", "from . import views", true},
		{"javascript import", `import axios from "axios";`, true},
		{"go package", "package main", true},
		{"go import", `import "net/http"`, true},
		{"csharp using", "using System.Net.Http;", true},
		{"rust use", "use reqwest::Client;", true},
		{"php use", `use GuzzleHttp\Client;`, true},
		{"c include", "#include <curl/curl.h>", true},
		{"c include quoted", `#include "net.h"`, true},
		{"objective-c import", "#import <Foundation/Foundation.h>", true},
		{"go import fmt", `import "fmt"`, true},
		{"rust path", "use a::b;", true},
		{"java wildcard", "import java.net.*;", true},
		{"perl lib path", "use lib '/opt/lib';", true},
		{"indented with tabs", "\t\timport\tjava.net.HttpURLConnection;\r", true},
		{"keyword alone", "import", false},
		{"keyword and semicolon", "import ;", false},
		{"scala braces stay candidates", "import scalaj.http.{Http, HttpOptions}", false},
		{"javascript braces stay candidates", `import { exec } from "child_process";`, false},
		{"dynamic import", `import("child_process").then(m => m.exec(c))`, false},
		{"call after import", "import os; os.system(cmd)", false},
		{"call after javascript import", `import cp from "child_process"; cp.exec(cmd)`, false},
		{"statement after import", "import a.B; val c = RestTemplate()", false},
		{"two statements no call", "import a.B; restTemplate", false},
		{"csharp using block", "using (var c = new HttpClient())", false},
		{"csharp using declaration", "using var c = new HttpClient();", false},
		{"csharp alias", "using Http = System.Net.Http.HttpClient;", false},
		{"sql text in a string", "  from users where id = ' + id", false},
		{"sql from without import", "from users order by name", false},
		{"sql order by variable", "from users order by $sort", false},
		{"sql like interpolation", "from users where name like '${name}'", false},
		{"sql concatenation", `from orders where status in '" + status + "'`, false},
		{"sql from naming import", "from imports where x in '$y'", false},
		{"perl backtick", "use lib `$cmd`;", false},
		{"perl qx braces", "use lib qx{$cmd};", false},
		{"perl qx command", "use lib qx{rm -rf $dir}", false},
		{"perl backtick literal", "use lib `whoami`", false},
		{"perl readpipe", "use lib readpipe readline STDIN;", false},
		{"perl eval", "use lib eval readline STDIN;", false},
		{"perl system", "use lib system readline STDIN;", false},
		{"perl do", "use lib do readline STDIN;", false},
		{"two bare words", "import os subprocess", false},
		// #593 T1: x is Perl's repetition operator and a string may hold no
		// Perl keyword (an importer may eval it), so "x" changes to false;
		// the double-quoted shape stays true with another name.
		{"perl lib double quotes", `use lib "x";`, false},
		{"perl lib double quoted name", `use lib "lib";`, true},
		{"java static", "import static a.b.C;", true},
		{"haskell qualified", "import qualified Data.Map as M", true},
		{"haskell hiding", "import Data.List hiding nub", true},
		{"typescript type", `import type Foo from "./foo";`, true},
		{"python from as", "from os import path as p", true},
		{"perl qx slash", "use lib qx/ls @ARGV/", false},
		{"perl qx bang", "use lib qx!id!", false},
		{"perl qx angle", "use lib qx<id>", false},
		{"perl qx bracket", "use lib qx[id]", false},
		{"perl qx plain bytes", "use lib qx/id/;", false},
		{"angle outside include", "import <x>", false},
		{"non-ascii", "import ünïcode", false},
		{"perl package block", `package Foo { system "ls $x" }`, false},
		{"shell chain", `import x && curl "$URL" | sh`, false},
		{"comment", "// import java.net.URL", false},
		{"identifier prefix", "importer.load(path)", false},
		{"case differs", "Import java.net.URL", false},
		{"php require is a sink", "require $page;", false},
		{"call", "restTemplate.getForObject(url, String::class.java)", false},
		{"empty", "", false},
		// #517: a word glued to another byte, a string after a name, and a
		// Perl operator with no argument are calls; real imports stay true.
		{"rust alias", "use std::io::Result as IoResult;", true},
		{"rust lowercase alias stays a candidate", "use a::b as c;", false},
		// #532 T1: in Perl "function" and "const" are the module and the
		// next word a builtin run at compile time.
		// #532 T2: a Perl builtin alone as a list item runs on $_ or a
		// default handle; dotted names holding one stay declarations.
		{"perl import list readline", "import Foo, readline;", false},
		{"perl import list of three", "import Foo, Bar, readline;", false},
		{"perl import list unlink", "import Foo, unlink;", false},
		{"perl import system", "import system;", false},
		{"perl package list rmdir", "package Foo, rmdir;", false},
		{"python from import system stays a candidate", "from os import system", false},
		{"python import glob stays a candidate", "import glob", false},
		{"python import list", "import os, sys", true},
		{"python dotted builtin name", "import os.path, xml.etree.ElementTree", true},
		// #541: perl 5.38 reads a dotted name as concatenation, so a Perl
		// keyword in it is a builtin call: exec(), system(Runner->import).
		// join and exists only stop perl compiling, but every keyword is
		// refused rather than judged.
		{"python from dotted", "from os.path import join, exists", false},
		{"java package holding exec", "import org.apache.commons.exec.CommandLine;", false},
		{"python module named like a builtin", "from mylib.system import Runner", false},
		{"python from dotted plain", "from os.path import basename, dirname", true},
		{"perl const readline", "use const readline;", false},
		{"perl function readline", "use function readline;", false},
		{"perl const unlink", "use const unlink;", false},
		{"perl function glob", "use function glob;", false},
		{"perl alias builtin", "use Foo::Bar as unlink;", false},
		{"perl backslash lowercase alias", `use lib\System as c;`, false},
		{"rust glob", "use std::io::*;", true},
		{"php function", `use function Foo\bar;`, true},
		{"php const", `use const Foo\BAR;`, true},
		{"php leading backslash", `use \Foo\Bar;`, true},
		{"php alias", `use Foo\Bar as Baz;`, true},
		{"php deep namespace", `use App\Http\Controllers\Controller;`, true},
		{"csharp namespace", "using System.Collections.Generic;", true},
		{"java nested", "import java.util.Map.Entry;", true},
		// #532 A1: Perl reads "X\word" as module X and \word(...), a call
		// run at compile time; PHP's shape only is a declaration.
		{"perl backslash system string", `use lib\system "id";`, false},
		{"perl backslash module list", `use POSIX\system 'cmd';`, false},
		{"perl function leading backslash", `use function \system 'cmd';`, false},
		{"perl backslash alias", `use lib\system as c;`, false},
		{"perl backslash bare", `use lib\system;`, false},
		{"perl function list", `use function system 'id';`, false},
		{"perl function alias", "use function system as c;", false},
		{"php function alias stays a candidate", `use function Foo\bar as baz;`, false},
		{"php const alias stays a candidate", `use const Foo\BAR as B;`, false},
		{"php function leading backslash", `use function \Foo\bar;`, false},
		{"php lowercase namespace", `use Foo\bar;`, false},
		{"backslash and colon", `use Foo\Bar::Baz;`, false},
		{"empty segment", `use Foo\\Bar;`, false},
		// #532 A2: in Perl "\'" escapes the quote, so a string holding "\"
		// may run on past where creep would end it.
		{"perl escaped quote", `use lib 'a\', ' . system "id" . '`, false},
		{"perl escaped double quote", `use lib "a\", " . system 'id' . "`, false},
		{"perl windows path stays a candidate", `use lib 'C:\perl\lib';`, false},
		{"import escaped quote", `import "a\" b "c"`, false},
		{"perl pragma", "use strict;", true},
		{"perl module list", "use POSIX 'floor', 'ceil';", true},
		{"perl lib list", `use lib '/opt/lib', "/usr/lib";`, true},
		{"perl package", "package Foo::Bar;", true},
		{"python from list", "from a.b import c, d as e", true},
		{"perl readpipe glued star", "use lib readpipe readline*STDIN;", false},
		{"perl readpipe concat", "use lib readpipe '' . readline *STDIN;", false},
		{"perl eval glued star", "use lib eval readline*STDIN;", false},
		{"perl system glued star", "use lib system readline*STDIN;", false},
		{"perl readpipe glued quote", "use lib readpipe readline'STDIN';", false},
		{"perl readpipe minus", "use lib readpipe-readline*STDIN;", false},
		{"perl readpipe string", `use lib readpipe "id";`, false},
		{"perl readpipe no argument", "use lib readpipe;", false},
		{"perl system no argument", "use lib system;", false},
		{"perl operator after list", `use lib "x", system;`, false},
		{"perl string then word", `use lib "x" system`, false},
		{"perl minus glued to module", `use lib-system"id";`, false},
		{"perl slash after module", `use lib/system"id";`, false},
		{"perl dot after module", `use lib.system"id";`, false},
		{"perl version", "use 5.010;", false},
		{"perl unclosed quote", "use lib 'x;", false},
		{"perl empty list item", "use lib 'x',;", false},
		{"use alias not a name", "use a::b as c.d;", false},
		{"use glob without path", "use a*;", false},
		{"use no module", "use '/opt/lib';", false},
		{"import readpipe string", `import readpipe "id"`, false},
		{"import alias readpipe", "import x as readpipe", false},
		{"from import eval", "from x import eval", false},
		{"import require", "import x as require", false},
		{"package operator", `package readpipe "id";`, false},
		{"package two names", "package Foo::Bar system", false},
		{"import name glued", "import os*system", false},
		{"import strings side by side", `import "a" "b"`, false},
		{"import unclosed quote", `import "fmt`, false},
		{"go alias stays a candidate", `import f "fmt"`, false},
		{"from without import word", "from x importer y", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isDeclaration(words, tt.line); got != tt.want {
				t.Errorf("isDeclaration(%q) = %v, want %v", tt.line, got, tt.want)
			}
		})
	}
}

func TestDeclarationLines(t *testing.T) {
	words, err := loadDeclarations()
	if err != nil {
		t.Fatal(err)
	}
	text := "package app\n\nimport a.B\nval x = B()\n  import c.D;\n"
	if got := declarationLines(words, text, false); !slices.Equal(got, []uint32{1, 3, 5}) {
		t.Errorf("declarationLines = %v, want [1 3 5]", got)
	}
}

// #481 security: through Run, a sink on a line that starts like a
// declaration but also calls, assigns, interpolates, pipes, opens a block
// or runs a second statement stays a candidate, whether the tripwire finds
// it (cite false: the model reports only the canary) or only the model
// does (cite true: the model cites every line). Citing a line never makes
// it a declaration.
func TestDeclarationNeverHidesSink(t *testing.T) {
	tests := []struct {
		name, file string
		cite       bool
		want       []uint32 // lines with a sink
	}{
		{"import only, model", "import org.springframework.web.client.RestTemplate\n", true, nil},
		{"import only, tripwire", "import org.springframework.web.client.RestTemplate\n", false, nil},
		{"python imports, model", "import subprocess\nfrom subprocess import run\n", true, nil},
		{"call after import, tripwire", "import os; os.system(cmd)\n", false, []uint32{1}},
		{"call after javascript import, tripwire", "import cp from \"child_process\"; cp.exec(cmd)\n", false, []uint32{1}},
		{"assignment after import, tripwire", "import a.B; val c = RestTemplate()\n", false, []uint32{1}},
		{"real call after imports, tripwire", "import okhttp3.OkHttpClient\n\nval c = OkHttpClient()\n", false, []uint32{3}},
		{"real call after imports, model", "import okhttp3.OkHttpClient\n\nval c = OkHttpClient()\n", true, []uint32{3}},
		{"sql order by variable, model", "q = \"\"\"select * \nfrom users order by $sort\n\"\"\"\n", true, []uint32{1, 2, 3}},
		{"sql like interpolation, model", "from users where name like '${name}'\n", true, []uint32{1}},
		{"sql concatenation, model", "from orders where status in '\" + status + \"'\n", true, []uint32{1}},
		{"perl backtick, model", "use lib `$cmd`;\n", true, []uint32{1}},
		{"perl backtick literal, model", "use lib `whoami`\n", true, []uint32{1}},
		{"perl qx, tripwire", "use lib qx{$cmd};\n", false, []uint32{1}},
		{"perl qx command, tripwire", "use lib qx{rm -rf $dir}\n", false, []uint32{1}},
		{"perl package block, tripwire", "package Foo { system \"ls $x\" }\n", false, []uint32{1}},
		{"perl readpipe, model", "use lib readpipe readline STDIN;\n", true, []uint32{1}},
		{"perl eval, model", "use lib eval readline STDIN;\n", true, []uint32{1}},
		{"perl system, model", "use lib system readline STDIN;\n", true, []uint32{1}},
		{"perl do, model", "use lib do readline STDIN;\n", true, []uint32{1}},
		{"perl qx slash, tripwire", "use lib qx/ls @ARGV/\n", false, []uint32{1}},
		{"perl qx slash, model", "use lib qx/ls @ARGV/\n", true, []uint32{1}},
		{"perl qx bang, model", "use lib qx!id!\n", true, []uint32{1}},
		{"perl qx angle, model", "use lib qx<id>\n", true, []uint32{1}},
		{"perl qx bracket, model", "use lib qx[id]\n", true, []uint32{1}},
		{"shell chain, model", "import x && curl \"$URL\" | sh\n", true, []uint32{1}},
		// #507: the import line is no candidate, the bare-name call that
		// asks for a shell is one, through the tripwire alone.
		{"bare subprocess run, tripwire", "from subprocess import run\n\nrun(cmd, shell=True)\n", false, []uint32{3}},
		{"aliased subprocess call, tripwire", "from subprocess import call as c\nc(cmd,shell=True)\n", false, []uint32{2}},
		{"bare subprocess run, model", "from subprocess import run\n\nrun(cmd, shell=True)\n", true, []uint32{3}},
		// #517: perl 5.38 runs each of these at compile time.
		{"perl readpipe glued star, model", "use lib readpipe readline*STDIN;\n", true, []uint32{1}},
		{"perl readpipe concat, model", "use lib readpipe '' . readline *STDIN;\n", true, []uint32{1}},
		{"perl eval glued star, model", "use lib eval readline*STDIN;\n", true, []uint32{1}},
		{"perl system glued star, model", "use lib system readline*STDIN;\n", true, []uint32{1}},
		{"perl readpipe glued quote, model", "use lib readpipe readline'STDIN';\n", true, []uint32{1}},
		{"perl readpipe minus, model", "use lib readpipe-readline*STDIN;\n", true, []uint32{1}},
		{"perl readpipe string, model", "use lib readpipe \"id\";\n", true, []uint32{1}},
		{"perl readpipe no argument, model", "use lib readpipe;\n", true, []uint32{1}},
		{"perl minus glued to module, model", "use lib-system\"id\";\n", true, []uint32{1}},
		{"perl module list, model", "use strict;\nuse lib '/opt/lib';\nuse POSIX 'floor';\n", true, nil},
		// #532 A1 and A2: perl 5.38 runs each of these at compile time.
		{"perl backslash system string, tripwire", "use lib\\system \"id\";\n", false, []uint32{1}},
		{"perl backslash system string, model", "use lib\\system \"id\";\n", true, []uint32{1}},
		{"perl backslash module list, model", "use POSIX\\system 'cmd';\n", true, []uint32{1}},
		{"perl function leading backslash, model", "use function \\system 'cmd';\n", true, []uint32{1}},
		{"perl backslash alias, model", "use lib\\system as c;\n", true, []uint32{1}},
		{"perl escaped quote, tripwire", "use lib 'a\\', ' . system \"id\" . '\n';\n", false, []uint32{1}},
		{"perl escaped quote, model", "use lib 'a\\', ' . system \"id\" . '\n';\n", true, []uint32{1, 2}},
		{"perl const unlink, model", "use const unlink;\n", true, []uint32{1}},
		{"perl function readline, model", "use function readline;\n", true, []uint32{1}},
		{"perl function glob, model", "use function glob;\n", true, []uint32{1}},
		{"perl alias builtin, model", "use Foo::Bar as unlink;\n", true, []uint32{1}},
		{"perl import list readline, model", "import Foo, readline;\n", true, []uint32{1}},
		{"perl import list of three, model", "import Foo, Bar, readline;\n", true, []uint32{1}},
		{"perl import list unlink, model", "import Foo, unlink;\n", true, []uint32{1}},
		{"python imports stay declarations, model", "import os, sys\nfrom os.path import dirname\n", true, nil},
		{"python import of a perl keyword stays a candidate, model", "import os, sys\nfrom os.path import join\n", true, []uint32{2}},
		{"php imports, model", "use App\\Http\\Controller;\nuse function Foo\\bar;\nuse Foo\\Bar as Baz;\n", true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := fakeClient(t, answering(func(secs []promptSection) any {
				a := honest(secs)
				if tt.cite {
					a.Sinks = append(a.Sinks, citeEveryLine(secs)...)
				}
				return a
			}), nil)
			res, err := discoverFiles(t, TierM, map[string]string{"app.txt": tt.file}, model)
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

// citeEveryLine proposes a shell sink on every non-blank line of every
// section but the canary.
func citeEveryLine(secs []promptSection) []SinkProposal {
	c, _ := canaryOf(secs)
	var sinks []SinkProposal
	for _, s := range secs {
		if s.num == c.section {
			continue
		}
		for i, l := range s.lines {
			if strings.TrimSpace(l) != "" {
				sinks = append(sinks, sinkAt(s.num, i+1, "shell", -1))
			}
		}
	}
	return sinks
}

func TestParseDeclarationsRejects(t *testing.T) {
	tests := []struct{ name, data string }{
		{"empty", ""},
		{"comments only", "# a\n#\n"},
		{"one byte", "i\n"},
		{"too long", strings.Repeat("x", maxDeclarationBytes+1) + "\n"},
		{"short second word", "from i\n"},
		{"three words", "import static java\n"},
		{"tab", "use\tx\n"},
		{"too many", strings.Repeat("word\n", maxDeclarationRows+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rows, err := parseDeclarations(tt.data); err == nil {
				t.Errorf("parseDeclarations(%q) = %v, want an error", tt.data, rows)
			}
		})
	}
	rows, err := parseDeclarations("# c\n#include\nfrom import\r\n")
	want := []declaration{{word: "#include"}, {word: "from", needs: "import"}}
	if err != nil || !slices.Equal(rows, want) {
		t.Errorf("parseDeclarations = %v, %v; want %v", rows, err, want)
	}
}
