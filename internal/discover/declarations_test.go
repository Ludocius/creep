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
		{"scala braces", "import scalaj.http.{Http, HttpOptions}", true},
		{"python import", "import subprocess, requests", true},
		{"python from", "from subprocess import run, Popen", true},
		{"javascript import", `import axios from "axios";`, true},
		{"javascript named", `import { exec } from "child_process";`, true},
		{"go package", "package main", true},
		{"go import", `import "net/http"`, true},
		{"csharp using", "using System.Net.Http;", true},
		{"rust use", "use reqwest::Client;", true},
		{"php use", `use GuzzleHttp\Client;`, true},
		{"c include", "#include <curl/curl.h>", true},
		{"indented with tabs", "\t\timport\tjava.net.HttpURLConnection;\r", true},
		{"keyword alone", "import", false},
		{"keyword and semicolon", "import ;", false},
		{"dynamic import", `import("child_process").then(m => m.exec(c))`, false},
		{"call after import", "import os; os.system(cmd)", false},
		{"call after javascript import", `import cp from "child_process"; cp.exec(cmd)`, false},
		{"statement after import", "import a.B; val c = RestTemplate()", false},
		{"two statements no call", "import a.B; restTemplate", false},
		{"csharp using block", "using (var c = new HttpClient())", false},
		{"csharp using declaration", "using var c = new HttpClient();", false},
		{"csharp alias", "using Http = System.Net.Http.HttpClient;", false},
		{"sql text in a string", "  from users where id = ' + id", false},
		{"comment", "// import java.net.URL", false},
		{"identifier prefix", "importer.load(path)", false},
		{"case differs", "Import java.net.URL", false},
		{"php require is a sink", "require $page;", false},
		{"call", "restTemplate.getForObject(url, String::class.java)", false},
		{"empty", "", false},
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
	if got := declarationLines(words, text); !slices.Equal(got, []uint32{1, 3, 5}) {
		t.Errorf("declarationLines = %v, want [1 3 5]", got)
	}
}

// #481 security: through Run, a sink written on an import line beside a
// call, an assignment or a second statement stays a candidate, and the
// model cannot make a line a declaration by citing it.
func TestDeclarationNeverHidesSink(t *testing.T) {
	tests := []struct {
		name, file string
		want       []uint32 // lines with a sink
	}{
		{"import only", "import org.springframework.web.client.RestTemplate\n", nil},
		{"python import only", "import subprocess\nfrom subprocess import run\n", nil},
		{"call after import", "import os; os.system(cmd)\n", []uint32{1}},
		{"call after javascript import", "import cp from \"child_process\"; cp.exec(cmd)\n", []uint32{1}},
		{"assignment after import", "import a.B; val c = RestTemplate()\n", []uint32{1}},
		{"real call after imports", "import okhttp3.OkHttpClient\n\nval c = OkHttpClient()\n", []uint32{3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := fakeClient(t, answering(func(secs []promptSection) any {
				a := honest(secs)
				for _, s := range secs {
					if s.num != sectionHolding(secs, "import") {
						continue
					}
					for i, l := range s.lines {
						if strings.TrimSpace(l) == "" {
							continue
						}
						a.Sinks = append(a.Sinks, sinkAt(s.num, i+1, "shell", -1))
					}
				}
				return a
			}), nil)
			res, err := discoverFiles(t, TierM, map[string]string{"app.kt": tt.file}, model)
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

func TestParseDeclarationsRejects(t *testing.T) {
	tests := []struct{ name, data string }{
		{"empty", ""},
		{"comments only", "# a\n#\n"},
		{"one byte", "i\n"},
		{"too long", strings.Repeat("x", maxDeclarationBytes+1) + "\n"},
		{"two words", "import static\n"},
		{"tab", "use\tx\n"},
		{"too many", strings.Repeat("word\n", maxDeclarationRows+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if words, err := parseDeclarations(tt.data); err == nil {
				t.Errorf("parseDeclarations(%q) = %v, want an error", tt.data, words)
			}
		})
	}
	words, err := parseDeclarations("# c\n#include\nimport\r\n")
	if err != nil || !slices.Equal(words, []string{"#include", "import"}) {
		t.Errorf("parseDeclarations = %v, %v; want [#include import]", words, err)
	}
}
