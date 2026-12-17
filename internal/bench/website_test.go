package bench

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// benchPage is the docs site page for creep bench (ADR 0045).
const benchPage = "../../website/docs/commands/bench.md"

// languageNames are how the page names each corpus language.
var languageNames = map[string]string{
	"csharp": "C#", "go": "Go", "java": "Java", "javascript": "JavaScript",
	"php": "PHP", "python": "Python", "ruby": "Ruby", "typescript": "TypeScript",
}

var countWords = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"}

// #732 tester T3: the docs page states the corpus as it is: its case
// count, every language it holds, and how many languages that is.
func TestBenchPageMatchesCorpus(t *testing.T) {
	data, err := os.ReadFile(benchPage)
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	cases, err := Corpus()
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%d embedded cases", len(cases)); !strings.Contains(page, want) {
		t.Errorf("%s does not say %q", benchPage, want)
	}
	langs := map[string]bool{}
	for _, c := range cases {
		langs[c.Language] = true
	}
	for lang := range langs {
		name, ok := languageNames[lang]
		if !ok {
			t.Fatalf("no page name for corpus language %q", lang)
		}
		if !strings.Contains(page, name+",") && !strings.Contains(page, name+" ") {
			t.Errorf("%s does not name %s", benchPage, name)
		}
	}
	if len(langs) >= len(countWords) {
		t.Fatalf("%d languages: extend countWords", len(langs))
	}
	if want := countWords[len(langs)] + " languages"; !strings.Contains(page, want) {
		t.Errorf("%s does not say %q", benchPage, want)
	}
	for i, w := range countWords {
		if i != len(langs) && strings.Contains(page, w+" languages") {
			t.Errorf("%s says %q", benchPage, w+" languages")
		}
	}
}
