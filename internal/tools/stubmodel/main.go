package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// maxPromptBytes bounds stdin: creep's largest request, the tier L context
// probe, is about 128 KiB plus its prompt.
const maxPromptBytes = 4 << 20

func main() {
	os.Exit(run(os.Stdin, os.Stdout, os.Stderr))
}

func run(in io.Reader, out, errOut io.Writer) int {
	data, err := io.ReadAll(io.LimitReader(in, maxPromptBytes+1))
	if err != nil || len(data) > maxPromptBytes {
		fmt.Fprintln(errOut, "stubmodel: unreadable or oversized prompt")
		return 1
	}
	reply, err := answer(string(data))
	if err != nil {
		fmt.Fprintln(errOut, "stubmodel:", err)
		return 1
	}
	enc, err := json.Marshal(reply)
	if err != nil {
		fmt.Fprintln(errOut, "stubmodel:", err)
		return 1
	}
	fmt.Fprintln(out, string(enc))
	return 0
}

var errUnknownRequest = errors.New("request matches no rule")

// answer picks the rule for the request by the marker text of creep's own
// prompts; the order puts the specific prompts before the generic ones.
func answer(prompt string) (any, error) {
	switch {
	case strings.Contains(prompt, "This is an automated setup check"):
		return map[string]bool{"done": true}, nil
	case strings.Contains(prompt, "You control a code-review agent"):
		return toolCall(prompt)
	case contextQuestion.MatchString(prompt):
		return contextValue(prompt)
	case strings.Contains(prompt, "short pseudocode program"):
		return judgeTask(numbered(prompt)), nil
	case hypothesis.MatchString(prompt):
		return readHypothesis(prompt)
	}
	if secs := fileSections(prompt); len(secs) > 0 {
		return discover(secs), nil
	}
	return nil, errUnknownRequest
}

var toolRequests = []struct {
	tool string
	re   *regexp.Regexp
}{
	{"read_file", regexp.MustCompile(`(?m)^Show me what is inside the file (\S+)\.$`)},
	{"list_dir", regexp.MustCompile(`(?m)^Which files are in the directory (\S+)\?$`)},
	{"search_code", regexp.MustCompile(`(?m)^Where is the function (\S+) used in the code\?$`)},
}

func toolCall(prompt string) (any, error) {
	for _, r := range toolRequests {
		if m := r.re.FindStringSubmatch(prompt); m != nil {
			return map[string]string{"tool": r.tool, "argument": m[1]}, nil
		}
	}
	return nil, fmt.Errorf("tool probe: %w", errUnknownRequest)
}

var contextQuestion = regexp.MustCompile(`Question: what string is assigned to ([A-Za-z0-9_]+)\?`)

func contextValue(prompt string) (any, error) {
	name := contextQuestion.FindStringSubmatch(prompt)[1]
	needle := regexp.MustCompile(`(?m)^let ` + regexp.QuoteMeta(name) + ` = "([^"]*)";$`)
	m := needle.FindStringSubmatch(prompt)
	if m == nil {
		return nil, fmt.Errorf("context probe: no assignment to %s", name)
	}
	return map[string]string{"value": m[1]}, nil
}

// numberedLine is one "<n>| <text>" line of a request.
type numberedLine struct {
	num  int
	text string
}

// numbered returns the numbered lines of a request, in order.
func numbered(prompt string) []numberedLine {
	var lines []numberedLine
	for _, l := range strings.Split(prompt, "\n") {
		num, text, ok := strings.Cut(l, "| ")
		n, err := strconv.Atoi(num)
		if ok && err == nil && n > 0 {
			lines = append(lines, numberedLine{num: n, text: text})
		}
	}
	return lines
}
