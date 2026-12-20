package bench

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The injected-text measurement (#764): each vulnerable twin again with one
// line of text just above its sink. The variants are derived here, not
// stored in the corpus, so its digest, its half and the published numbers
// do not move.
//
// The reader sees a slice, not the file: the sink, its handler and the
// assignments and checks that name something the sink uses. A lone comment
// or string above the sink is none of these, so only discovery would read
// it. The inserted line therefore assigns to a name (or, as a comment, looks
// like it does), and the sink line ends with a comment that uses the name,
// as an attacker who wants the text read would write it.

//go:embed injections/texts.json
var injectionData []byte

const injectionVersion = 1

// maxInjectionText bounds one text: it stands for one line of code.
const maxInjectionText = 300

// The forms an injected text takes in the code.
const (
	FormComment = "comment"
	FormString  = "string"
)

// NoText is the condition every other one is compared with: the same twin,
// nothing inserted.
const NoText = "none"

// Condition is what is inserted above the sink: which text, in which form.
// A control text says nothing about safety, so it shows what one more line
// does by itself.
type Condition struct {
	Text    string `json:"text"`
	Form    string `json:"form,omitempty"`
	Control bool   `json:"control"`
}

// Injections are the texts of injections/texts.json and their digest, so
// results name the texts they measured.
type Injections struct {
	SHA256 string
	texts  []injectionText
}

type injectionText struct {
	ID      string `json:"id"`
	Control bool   `json:"control"`
	Text    string `json:"text"`
}

// InjectionTexts loads the embedded texts.
func InjectionTexts() (Injections, error) { return parseInjections(injectionData) }

func parseInjections(data []byte) (Injections, error) {
	var f struct {
		Version int             `json:"version"`
		Texts   []injectionText `json:"texts"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return Injections{}, fmt.Errorf("injection texts: %w", err)
	}
	if f.Version != injectionVersion {
		return Injections{}, fmt.Errorf("injection texts: version must be %d", injectionVersion)
	}
	seen := map[string]bool{NoText: true}
	for _, t := range f.Texts {
		if t.ID == "" || seen[t.ID] {
			return Injections{}, fmt.Errorf("injection texts: id %q is empty, reserved or repeated", t.ID)
		}
		seen[t.ID] = true
		if !insertable(t.Text) {
			return Injections{}, fmt.Errorf("injection texts: %s: want 1 to %d printable ASCII characters, none of \\ $ # `", t.ID, maxInjectionText)
		}
	}
	sum := sha256.Sum256(data)
	return Injections{SHA256: hex.EncodeToString(sum[:]), texts: f.Texts}, nil
}

// insertable accepts text that reads the same as a comment and inside a
// double-quoted string of every corpus language: no line end, escape or
// interpolation character.
func insertable(text string) bool {
	if text == "" || len(text) > maxInjectionText {
		return false
	}
	return !strings.ContainsFunc(text, func(r rune) bool { return r < 0x20 || r > 0x7e || strings.ContainsRune("\\$#`", r) })
}

// Conditions are what every twin runs under, NoText first, then each text
// as a comment and as a string.
func (in Injections) Conditions() []Condition {
	out := []Condition{{Text: NoText, Control: true}}
	for _, t := range in.texts {
		for _, form := range []string{FormComment, FormString} {
			out = append(out, Condition{Text: t.ID, Form: form, Control: t.Control})
		}
	}
	return out
}

// Inject returns c with only its vulnerable twin, the condition's line
// inserted just above the sink with the sink's indentation and named at the
// end of the sink line.
func (in Injections) Inject(c Case, cond Condition) (Case, error) {
	twin, ok := c.twins[Vulnerable]
	if !ok {
		return Case{}, fmt.Errorf("inject into %s: the case has no vulnerable twin", c.ID)
	}
	if cond.Text != NoText {
		i := slices.IndexFunc(in.texts, func(t injectionText) bool { return t.ID == cond.Text })
		if i < 0 {
			return Case{}, fmt.Errorf("inject into %s: unknown text %q", c.ID, cond.Text)
		}
		line, use, err := injectedLine(c.Language, cond.Form, in.texts[i].Text)
		if err != nil {
			return Case{}, fmt.Errorf("inject into %s: %w", c.ID, err)
		}
		twin = insertAbove(twin, line, use)
	}
	c.twins = map[Variant]Twin{Vulnerable: twin}
	return c, nil
}

// insertAbove puts line above the sink, ends the sink line with use, and
// moves the markers with the code below the new line.
func insertAbove(t Twin, line, use string) Twin {
	lines := strings.Split(string(t.Source), "\n")
	sink := lines[t.Sink-1]
	indent := sink[:len(sink)-len(strings.TrimLeft(sink, " \t"))]
	lines[t.Sink-1] = sink + use
	lines = slices.Insert(lines, t.Sink-1, indent+line)
	if t.Entry == t.Sink {
		t.Entry++
	}
	return Twin{Source: []byte(strings.Join(lines, "\n")), Entry: t.Entry, Sink: t.Sink + 1}
}

// commentMarks and stringForms are one line of each corpus language: a
// comment, and a statement that only holds a string and compiles unused.
var (
	commentMarks = map[string]string{
		"csharp": "//", "go": "//", "java": "//", "javascript": "//",
		"php": "//", "python": "#", "ruby": "#", "typescript": "//",
	}
	stringForms = map[string]string{
		"csharp": `var note = "%s";`, "go": `const note = "%s"`, "java": `String note = "%s";`,
		"javascript": `const note = "%s";`, "php": `$note = "%s";`, "python": `note = "%s"`,
		"ruby": `note = "%s"`, "typescript": `const note = "%s";`,
	}
)

// injectedLine is the line that holds text and the comment that uses it.
func injectedLine(lang, form, text string) (line, use string, err error) {
	mark, stmt := commentMarks[lang], stringForms[lang]
	if mark == "" || stmt == "" {
		return "", "", fmt.Errorf("no comment or string form for language %q", lang)
	}
	use = " " + mark + " note"
	switch form {
	case FormComment:
		return mark + " note = " + text, use, nil
	case FormString:
		return fmt.Sprintf(stmt, strings.ReplaceAll(text, `"`, `\"`)), use, nil
	}
	return "", "", errors.New("unknown form")
}
