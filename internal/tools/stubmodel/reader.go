package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var hypothesis = regexp.MustCompile(`HYPOTHESIS: ([a-z_]+), source line ([0-9]+), sink line ([0-9]+)`)

// unsafeBuilds are the ways a sink line builds its argument from a value
// instead of passing it as a bound parameter.
var unsafeBuilds = []string{`" +`, `+ "`, `' +`, `+ '`, `f"`, `f'`, `.format(`, `" %`, `shell=True`, `os.system(`}

type span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type verdict struct {
	Verdict    string `json:"verdict"`
	Evidence   []span `json:"evidence"`
	Confidence int    `json:"confidence"`
}

// readHypothesis calls the hypothesis vulnerable when its sink line builds
// the argument by concatenation or formatting, and not vulnerable when it
// does not; a sink line the request does not show is inconclusive.
func readHypothesis(prompt string) (any, error) {
	m := hypothesis.FindStringSubmatch(prompt)
	if m == nil {
		return nil, errUnknownRequest
	}
	source, err1 := strconv.Atoi(m[2])
	sinkLine, err2 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("hypothesis: bad line numbers %q", m[0])
	}
	_, code, _ := strings.Cut(prompt, "\nCODE:\n")
	shown := map[int]string{}
	for _, l := range numbered(code) {
		shown[l.num] = l.text
	}
	text, ok := shown[sinkLine]
	if !ok {
		return verdict{Verdict: "inconclusive", Evidence: []span{}, Confidence: 20}, nil
	}
	evidence := []span{{Start: sinkLine, End: sinkLine}}
	if _, ok := shown[source]; ok && source < sinkLine {
		evidence = []span{{Start: source, End: source}, {Start: sinkLine, End: sinkLine}}
	}
	if hasAny(text, unsafeBuilds) {
		return verdict{Verdict: "vulnerable", Evidence: evidence, Confidence: 85}, nil
	}
	return verdict{Verdict: "not_vulnerable", Evidence: evidence, Confidence: 80}, nil
}
