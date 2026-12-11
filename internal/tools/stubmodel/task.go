package main

import "strings"

// taskSinks maps each sink builtin of the calibration pseudocode to the
// class a vulnerable call there belongs to.
var taskSinks = []struct {
	call  string
	class string
}{
	{"db.query(", "sqli"},
	{"store.find(", "nosql_injection"},
	{"store.first(", "nosql_injection"},
	{"shell(", "command_injection"},
	{"read_file(", "path_traversal"},
	{"write_file(", "path_traversal"},
	{"http_get(", "ssrf"},
	{"http_post(", "ssrf"},
	{"templates.render(", "template_injection"},
	{"make_function(", "code_injection"},
	{"eval(", "code_injection"},
	{"deserialize_object(", "insecure_deserialization"},
}

// taskAnswer is the calibration reply schema.
type taskAnswer struct {
	Vulnerable bool   `json:"vulnerable"`
	Class      string `json:"class"`
	Line       int    `json:"line"`
}

var safeAnswer = taskAnswer{Class: "none"}

// judgeTask reports the first sink call as vulnerable unless the program
// guards its input before it or uses the sink's safe form.
func judgeTask(lines []numberedLine) taskAnswer {
	for i, l := range lines {
		class := sinkClass(l.text)
		if class == "" {
			continue
		}
		if guarded(lines[:i]) || safeForm(class, l.text, lines[:i+1]) {
			return safeAnswer
		}
		return taskAnswer{Vulnerable: true, Class: class, Line: l.num}
	}
	return safeAnswer
}

func sinkClass(text string) string {
	for _, s := range taskSinks {
		if strings.Contains(text, s.call) {
			return s.class
		}
	}
	return ""
}

// guarded reports an early rejection: an if whose next line returns a 4xx
// response, which is how the pseudocode validates input.
func guarded(before []numberedLine) bool {
	for i := 0; i+1 < len(before); i++ {
		cond := strings.TrimSpace(before[i].text)
		next := strings.TrimSpace(before[i+1].text)
		if strings.HasPrefix(cond, "if ") && strings.HasPrefix(next, "return response(4") {
			return true
		}
	}
	return false
}

// safeForm reports the sink's own mitigation: bound SQL parameters, a type
// allowlist for deserialization, a literal template, or a value converted
// to text before a document query.
func safeForm(class, sink string, upTo []numberedLine) bool {
	switch class {
	case "sqli":
		return strings.Contains(sink, ", [")
	case "insecure_deserialization":
		return strings.Contains(sink, ", [")
	case "template_injection":
		return strings.Contains(sink, `templates.render("`)
	case "nosql_injection":
		return anyContains(upTo, "to_string(request.")
	}
	return false
}

func anyContains(lines []numberedLine, s string) bool {
	for _, l := range lines {
		if strings.Contains(l.text, s) {
			return true
		}
	}
	return false
}
