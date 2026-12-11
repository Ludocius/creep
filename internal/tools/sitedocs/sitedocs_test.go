package sitedocs

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Ludocius/creep/internal/cli"
)

// Acceptance (#460): every command and flag creep help lists has a page on
// the site, and no page shows a command or flag creep lacks.
func TestSiteDocumentsEveryCommandAndFlag(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := cli.Run([]string{"help"}, &out, &errOut); code != 0 {
		t.Fatalf("creep help exit %d: %s", code, errOut.String())
	}
	c := ParseHelp(out.String())
	if len(c.Commands) < 10 || len(c.Flags) < 15 || !slices.Contains(c.Commands, "scan") || !slices.Contains(c.Flags, "--changed") {
		t.Fatalf("help parsed to %d commands and %d flags; the parser no longer matches creep help: %+v", len(c.Commands), len(c.Flags), c)
	}
	problems, err := Problems(os.DirFS("../../.."), c)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

const sampleHelp = `creep finds vulnerabilities in local source code.

Commands:
  scan     scan the repository
  why      why <id>: show the evidence
  help     show this help

Global flags (before or after the command; "--" ends flags):
  --config <path>     config file used instead
  --mode <mode>       scan: pr or nightly, which gate judges it (default pr, nightly
                      on a GitHub Actions schedule event); only nightly verifies
  --replay            serve recorded responses only

Exit codes:
  0  nothing blocking
`

func TestParseHelp(t *testing.T) {
	got := ParseHelp(sampleHelp)
	want := CLI{
		Commands: []string{"scan", "why", "help"},
		Flags:    []string{"--config", "--mode", "--replay"},
		Valued:   []string{"--config", "--mode"},
	}
	if !slices.Equal(got.Commands, want.Commands) || !slices.Equal(got.Flags, want.Flags) || !slices.Equal(got.Valued, want.Valued) {
		t.Fatalf("ParseHelp = %+v, want %+v", got, want)
	}
}

// goodSite documents sampleHelp completely.
func goodSite() fstest.MapFS {
	page := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	return fstest.MapFS{
		"website/docs/intro.md":          page("Run `creep scan --mode nightly`.\n"),
		"website/docs/commands/index.md": page("```text\ncreep [global flags] <command> [flags] [args]\n```\n"),
		"website/docs/commands/flags.md": page("## `--config`\n\n## `--mode`\n\n## `--replay`\n"),
		"website/docs/commands/scan.md":  page("# `creep scan`\n\n```text\ncreep scan [--mode pr|nightly] [--replay | --config <path>]\n```\n"),
		"website/docs/commands/why.md":   page("# `creep why`\n\n```sh\ncreep why sink-2   # evidence\n```\n"),
		"website/docs/commands/help.md":  page("# `creep help`\n"),
	}
}

// Protection (#460): each kind of drift fails the check, and shell text that
// is not a creep command line does not.
func TestProblemsCatchDrift(t *testing.T) {
	cases := []struct {
		name   string
		edit   func(fstest.MapFS)
		expect string // substring of the one problem; "" means none
	}{
		{"complete site", func(fstest.MapFS) {}, ""},
		{"missing command page", func(m fstest.MapFS) { delete(m, "website/docs/commands/why.md") }, `command "why" has no page`},
		{"page without its heading", func(m fstest.MapFS) { m["website/docs/commands/why.md"].Data = []byte("# why\n") }, "lacks the heading"},
		{"flag without a heading", func(m fstest.MapFS) {
			m["website/docs/commands/flags.md"].Data = []byte("## `--config`\n## `--mode`\n")
		}, "flag --replay has no"},
		{"page for a command creep lacks", func(m fstest.MapFS) { m["website/docs/commands/fix.md"] = &fstest.MapFile{Data: []byte("# fix\n")} }, `documents "fix"`},
		{"invented flag in a block", func(m fstest.MapFS) {
			m["website/docs/x.md"] = &fstest.MapFile{Data: []byte("```sh\ncreep scan --diff main\n```\n")}
		}, "creep has no flag --diff"},
		{"invented flag after a separator", func(m fstest.MapFS) {
			m["website/docs/x.md"] = &fstest.MapFile{Data: []byte("`cd app && creep --version`\n")}
		}, "creep has no flag --version"},
		{"invented command inline", func(m fstest.MapFS) { m["website/docs/x.md"] = &fstest.MapFile{Data: []byte("Run `creep audit`.\n")} }, `creep has no command "audit"`},
		{"invented command after a flag value", func(m fstest.MapFS) {
			m["website/docs/x.md"] = &fstest.MapFile{Data: []byte("`creep --config my.yaml fixall`\n")}
		}, `creep has no command "fixall"`},
		{"program output is not a command line", func(m fstest.MapFS) {
			m["website/docs/x.md"] = &fstest.MapFile{Data: []byte("```output\ncreep v1.0.0\ncreep will send code\n```\n")}
		}, ""},
		{"a block after output is checked again", func(m fstest.MapFS) {
			m["website/docs/x.md"] = &fstest.MapFile{Data: []byte("```output\ncreep v1.0.0\n```\n\n```sh\ncreep --verbose scan\n```\n")}
		}, "creep has no flag --verbose"},
		{"other tools' flags are not creep's", func(m fstest.MapFS) {
			m["website/docs/x.md"] = &fstest.MapFile{Data: []byte("```sh\nscoop bucket add creep https://example.invalid/creep\nbrew install --cask x/creep/creep\ncreep why sink-2 | grep --color status\nclaude mcp add creep -- creep scan\n```\n")}
		}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			site := goodSite()
			tc.edit(site)
			problems, err := Problems(site, ParseHelp(sampleHelp))
			if err != nil {
				t.Fatal(err)
			}
			if tc.expect == "" {
				if len(problems) != 0 {
					t.Fatalf("problems = %q, want none", problems)
				}
				return
			}
			if len(problems) != 1 || !strings.Contains(problems[0], tc.expect) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.expect)
			}
		})
	}
}

// Failure path: a site without its commands directory or flags page is an
// error, never an empty pass.
func TestProblemsRefusesMissingReference(t *testing.T) {
	for _, drop := range []string{"website/docs/commands/flags.md"} {
		site := goodSite()
		delete(site, drop)
		if _, err := Problems(site, ParseHelp(sampleHelp)); err == nil {
			t.Errorf("without %s: no error", drop)
		}
	}
	if _, err := Problems(fstest.MapFS{}, CLI{}); err == nil {
		t.Error("an empty tree: no error")
	}
}
