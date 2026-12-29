package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
)

// options are the command line and the parts of the Actions environment it
// needs.
type options struct {
	version, actor string // the dispatch form's version and who sent it
	readme, out    string // where a prep step reads and writes README.md
	ref, checkout  string // GITHUB_REF, GITHUB_SHA
	output         string // GITHUB_OUTPUT
	summary        string // GITHUB_STEP_SUMMARY, "" for none
}

func main() {
	o := options{ref: os.Getenv("GITHUB_REF"), checkout: os.Getenv("GITHUB_SHA"), output: os.Getenv("GITHUB_OUTPUT"), summary: os.Getenv("GITHUB_STEP_SUMMARY")}
	flag.StringVar(&o.version, "version", "", "the final version a maintainer dispatched, such as v0.14.0")
	flag.StringVar(&o.actor, "actor", "", "the login that dispatched -version")
	flag.StringVar(&o.readme, "readme", "README.md", "README.md of the checkout, read by a prep step")
	flag.StringVar(&o.out, "out", "", "where a prep step writes the drafted README.md")
	flag.Parse()
	os.Exit(run(o, github{get: ghAPI}, time.Now().UTC(), os.Stdout))
}

// run prints what happens next and returns 0, or prints why nothing does
// and returns 1. The step is written only when every check passed.
func run(o options, gh github, now time.Time, out io.Writer) int {
	p, err := decide(o, gh)
	if err == nil && p.step == stepPrep {
		err = draft(o, gh, p.version, now)
	}
	if err == nil && p.step == stepWait && o.summary != "" {
		// The other steps' commands come from release-next.sh.
		err = appendFile(o.summary, "## Not yet: "+p.version+"\n\n"+printable(p.why)+".\n")
	}
	if err == nil {
		err = writeOutput(o.output, p)
	}
	if err != nil {
		fmt.Fprintf(out, "::error::releasetrain: %s; the release does not go on\n", printable(err.Error()))
		return 1
	}
	fmt.Fprintf(out, "releasetrain: %s: %s\n", p.step, printable(p.why))
	return 0
}

func decide(o options, gh github) (plan, error) {
	if o.ref != "refs/heads/main" {
		return plan{}, errors.New("run this workflow from main only")
	}
	return gh.dispatched(o.version, o.actor, o.checkout)
}

func writeOutput(path string, p plan) error {
	if path == "" {
		return errors.New("GITHUB_OUTPUT is not set")
	}
	return appendFile(path, fmt.Sprintf("step=%s\nversion=%s\ntag=%s\nsha=%s\n", p.step, p.version, p.tag, p.sha))
}

func appendFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open a file of the step: %w", err)
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// printable keeps text from GitHub or the dispatch form from ending the log
// line it is on, where a new line could be a workflow command.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}
