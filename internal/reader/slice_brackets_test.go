package reader

import (
	"reflect"
	"strings"
	"testing"
)

// springController is the shape of the field test in #480: a Kotlin
// handler whose parameters span lines and an SSRF sink whose arguments do.
// Before #480 its slice showed `fun fetch(` without a parameter and
// `restTemplate.exchange(` without an argument, so the model could only
// answer inconclusive.
const springController = `package com.example.web

@RestController
class PreviewController(private val restTemplate: RestTemplate) {
    @PostMapping("/fetch")
    fun fetch(
        @RequestBody request: PreviewRequest,
        @RequestHeader("X-Tenant") tenant: String,
    ): ResponseEntity<String> {
        log.info("tenant {}", tenant)
        val target = request.url.trim()
        audit.record(tenant)
        val response = restTemplate.exchange(
            target,
            HttpMethod.GET,
            null,
            String::class.java,
        )
        return ResponseEntity.ok(response.body)
    }
}
`

// Acceptance (#480): at every tier the slice of a multi-line handler and
// sink shows the parameters the source comes from, the sink's arguments,
// and the assignment that feeds an argument named only on an argument line.
func TestBuildFollowsOpenBrackets(t *testing.T) {
	target := Target{Hypothesis: 1, Class: ClassSSRF, Path: "Preview.kt", SourceLine: 6, SinkLine: 13}
	want := []LineRange{{5, 9}, {11, 11}, {13, 18}}
	for _, tier := range []Tier{TierS, TierM, TierL} {
		t.Run(string(tier), func(t *testing.T) {
			s := build(t, tier, map[string]string{"Preview.kt": springController}, target).Slices[0]
			if !reflect.DeepEqual(s.Shown, want) || s.Partial {
				t.Fatalf("Shown = %v, partial %v; want %v, false\n%s", s.Shown, s.Partial, want, s.Text)
			}
			for _, line := range []string{"7|         @RequestBody request: PreviewRequest,", "14|             target,", "11|         val target = request.url.trim()"} {
				if !strings.Contains(s.Text, line+"\n") {
					t.Errorf("slice lacks %q:\n%s", line, s.Text)
				}
			}
		})
	}
}

// A multi-line sink call long enough to fill tier S's budget cannot push
// the route's auth decorator out of the slice: the argument lines are
// picked after the handler's header, so they are the ones cut (#480 audit).
func TestLongSinkCallKeepsAuthDecorator(t *testing.T) {
	// maxHeaderLines lines each cut to budget/lineCapDivisor fill the budget.
	arg := "        " + strings.Repeat("x", 400) + ",\n"
	src := "@app.route(\"/run\")\n@login_required\ndef run_job(a):\n    subprocess.run(\n" + strings.Repeat(arg, maxHeaderLines) + "    )\n"
	target := Target{Hypothesis: 1, Class: ClassCommandInjection, Path: "app.py", SourceLine: 3, SinkLine: 4}
	s := build(t, TierS, map[string]string{"app.py": src}, target).Slices[0]
	if !s.Partial {
		t.Fatalf("slice not cut; make the arguments longer:\n%s", s.Text)
	}
	for _, line := range []string{"1| @app.route(\"/run\")\n", "2| @login_required\n", "3| def run_job(a):\n", "4|     subprocess.run(\n"} {
		if !strings.Contains(s.Text, line) {
			t.Errorf("slice lacks %q:\n%s", line, s.Text)
		}
	}
}

// An answer citing the handler through the sink as one block keeps only
// the lines the Kotlin slice showed (#480).
func TestKotlinSliceEvidenceIsCut(t *testing.T) {
	target := Target{Hypothesis: 1, Class: ClassSSRF, Path: "Preview.kt", SourceLine: 6, SinkLine: 13}
	s := build(t, TierL, map[string]string{"Preview.kt": springController}, target).Slices[0]
	conf := 90
	sig, err := Project(1, Answer{Verdict: answerVulnerable, Evidence: []Evidence{{Start: 7, End: 14}}, Confidence: &conf}, s.Shown)
	if err != nil {
		t.Fatal(err)
	}
	if want := []LineRange{{7, 9}, {11, 11}, {13, 14}}; !reflect.DeepEqual(sig.Evidence, want) {
		t.Fatalf("evidence = %v, want %v", sig.Evidence, want)
	}
}
