package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// maxInputBytes bounds each input so a huge payload or file list cannot stall CI.
const maxInputBytes = 32 << 20

// inputs name what the check reads: the event payload, the changed paths,
// the pull request's commits, AGENTS.md and CODEOWNERS as they were on the
// base, and the checked-out tree.
type inputs struct {
	event, files, commits, baseAgents, baseCodeowners, root string
}

func main() {
	var in inputs
	flag.StringVar(&in.event, "event", "", "pull_request event payload ($GITHUB_EVENT_PATH)")
	flag.StringVar(&in.files, "files", "", "changed paths, NUL-separated (git diff --name-only -z)")
	flag.StringVar(&in.commits, "commits", "", "pull request commits (git log -z --format='%H %P%n%B' HEAD^1..HEAD^2)")
	flag.StringVar(&in.baseAgents, "base-agents", "", "AGENTS.md on the base commit (git show HEAD^1:AGENTS.md)")
	flag.StringVar(&in.baseCodeowners, "base-codeowners", "", "CODEOWNERS on the base commit (git show HEAD^1:.github/CODEOWNERS)")
	flag.StringVar(&in.root, "root", ".", "checked-out pull request tree")
	ciScope := flag.Bool("ci-scope", false, "print docs_only=true|false for $GITHUB_OUTPUT: whether CI may skip its heavy jobs (needs only -files)")
	flag.Parse()
	if *ciScope {
		os.Exit(runCIScope(in.files, os.Stdout, os.Stderr))
	}
	os.Exit(run(in, os.Stdout))
}

// run prints the problems and returns 0 when there are none, 1 when there
// are, and 2 when an input cannot be read, so the check fails closed.
func run(in inputs, out io.Writer) int {
	problems, err := check(in)
	if err != nil {
		fmt.Fprintln(out, "prcheck:", err)
		return 2
	}
	for _, p := range problems {
		fmt.Fprintln(out, "prcheck:", p)
	}
	if len(problems) > 0 {
		return 1
	}
	fmt.Fprintln(out, "prcheck: ok")
	return 0
}

func check(in inputs) ([]string, error) {
	if in.event == "" || in.files == "" || in.commits == "" || in.baseAgents == "" || in.baseCodeowners == "" {
		return nil, errors.New("-event, -files, -commits, -base-agents and -base-codeowners are required")
	}
	pr, err := readEvent(in.event)
	if err != nil {
		return nil, err
	}
	files, err := readFiles(in.files)
	if err != nil {
		return nil, err
	}
	problems, err := commitProblems(in.commits, pr)
	if err != nil {
		return nil, err
	}
	rest, err := fileProblems(in, pr, files)
	if err != nil {
		return nil, err
	}
	return append(problems, rest...), nil
}

// fileProblems checks the changed paths: ADR on policy, the security label
// and the docs-only claim.
func fileProblems(in inputs, pr pullRequest, files []string) ([]string, error) {
	problems, err := policyProblems(in, files)
	if err != nil {
		return nil, err
	}
	label, err := labelProblems(in, pr, files)
	if err != nil {
		return nil, err
	}
	problems = append(problems, label...)
	if docsOnlyClaimed(pr.body) {
		problems = append(problems, docsOnlyProblems(files)...)
	}
	return problems, nil
}

// commitProblems checks the title and every commit's sign-off.
func commitProblems(name string, pr pullRequest) ([]string, error) {
	data, err := readBounded(name)
	if err != nil {
		return nil, fmt.Errorf("read commits: %w", err)
	}
	commits, err := parseCommits(string(data))
	if err != nil {
		return nil, err
	}
	unsigned, err := signoffProblems(commits, pr.commits)
	if err != nil {
		return nil, err
	}
	return append(titleProblems(pr.title), unsigned...), nil
}

func policyProblems(in inputs, files []string) ([]string, error) {
	base, err := readBounded(in.baseAgents)
	if err != nil {
		return nil, fmt.Errorf("read base AGENTS.md: %w", err)
	}
	return adrProblems(files, in.root, string(base))
}

// pullRequest is what the check reads from the event payload.
type pullRequest struct {
	title, body string
	commits     int
	labels      []string
}

// readEvent reads the pull request from a GitHub event payload. A payload
// without a pull request (another event) fails rather than passing
// unchecked; a pull request with no body claims nothing.
func readEvent(name string) (pullRequest, error) {
	data, err := readBounded(name)
	if err != nil {
		return pullRequest{}, fmt.Errorf("read event: %w", err)
	}
	var ev struct {
		PullRequest *struct {
			Number  int     `json:"number"`
			Title   string  `json:"title"`
			Body    *string `json:"body"`
			Commits int     `json:"commits"`
			Labels  []struct {
				Name string `json:"name"`
			} `json:"labels"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(data, &ev); err != nil {
		return pullRequest{}, fmt.Errorf("decode event: %w", err)
	}
	if ev.PullRequest == nil || ev.PullRequest.Number <= 0 {
		return pullRequest{}, errors.New("event has no pull request")
	}
	pr := pullRequest{title: ev.PullRequest.Title, commits: ev.PullRequest.Commits}
	if ev.PullRequest.Body != nil {
		pr.body = *ev.PullRequest.Body
	}
	for _, l := range ev.PullRequest.Labels {
		pr.labels = append(pr.labels, l.Name)
	}
	return pr, nil
}

// readFiles splits git's NUL-separated path list; -z keeps odd names intact.
func readFiles(name string) ([]string, error) {
	data, err := readBounded(name)
	if err != nil {
		return nil, fmt.Errorf("read changed files: %w", err)
	}
	var files []string
	for _, f := range strings.Split(string(data), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

func readBounded(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxInputBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxInputBytes {
		return nil, fmt.Errorf("%s is over %d bytes", name, maxInputBytes)
	}
	return data, nil
}
