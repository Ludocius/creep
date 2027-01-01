package reader

import (
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/redact"
)

// The line marked S is the signature signatureLine must find for the line
// marked K; a case with no S has none.
func TestSignatureLine(t *testing.T) {
	tests := []struct{ name, src string }{
		{"java method", "class A {\n    void other(int a) {\n        x();\n    }\n    void save(File out) throws IOException { //S\n        try (Out o = new Out(out)) {\n            o.write(out); //K\n        }\n    }\n}"},
		{"sink on the try line", "class A {\n    void save(File out) { //S\n        File p = out.getParent();\n        try (Out o = new Out(out)) { //K\n        }\n    }\n}"},
		{"parameters over several lines", "class A {\n    void save(File out, //S\n            String name) throws IOException {\n        open(out, name); //K\n    }\n}"},
		{"closing bracket on its own line", "class A {\n    fun save( //S\n        out: File,\n    ): Unit {\n        open(out) //K\n    }\n}"},
		{"brace below, C# and PHP", "class A\n{\n    public function save($out) //S\n    {\n        if ($out)\n        {\n            fopen($out); //K\n        }\n    }\n}"},
		{"call split around the sink", "class A {\n    void save(File out) { //S\n        helper.run(\n            open(out)); //K\n    }\n}"},
		{"call split around the sink, no function", "helper.run(\n    open(out)); //K"},
		{"split call above the sink", "class A {\n    void save(File out) { //S\n      log(a,\n          b);\n        open(out); //K\n    }\n}"},
		{"brace below split parameters", "class A\n{\n    void Save(string a, //S\n        string b)\n    {\n        Open(a); //K\n    }\n}"},
		{"synchronized method", "class A {\n    synchronized void save(File out) { //S\n        synchronized (this) {\n            open(out); //K\n        }\n    }\n}"},
		{"go", "package a\n\nfunc (s *S) Save(out string) error { //S\n\tif out == \"\" {\n\t\treturn nil\n\t}\n\treturn os.Remove(out) //K\n}"},
		{"scala", "object A {\n  def save(out: String): Unit = { //S\n    open(out) //K\n  }\n}"},
		{"python with the colon below", "def save( //S\n    out,\n):\n    open(out) //K"},
		{"javascript arrow", "const save = async (out) => { //S\n  await fs.rm(out); //K\n};"},
		{"callback inside a method", "class A {\n  void all(List<File> l) { //S\n    l.forEach(f -> {\n      rm(f); //K\n    });\n  }\n}"},
		{"annotation and comment between", "class A {\n    /** Saves (or not) { */\n    @Size(\n    void save(File out) { //S\n        // note (a) {\n        open(out); //K\n    }\n}"},
		{"module level", "import os\nfor p in sorted(os.listdir()):\n    os.remove(p) //K"},
		{"field of a class", "class A {\n    Out o = new Out(path()); //K\n}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := strings.Split(tt.src, "\n")
			want, sink := 0, 0
			for i, l := range lines {
				if s, ok := strings.CutSuffix(l, " //S"); ok {
					lines[i], want = s, i+1
				}
				if s, ok := strings.CutSuffix(l, " //K"); ok {
					lines[i], sink = s, i+1
				}
			}
			if got := signatureLine(lines, sink); got != want {
				t.Errorf("signatureLine = %d, want %d", got, want)
			}
		})
	}
}

// A file past maxScanBytes costs a bounded walk and finds no signature
// rather than a wrong one.
func TestSignatureLineIsBounded(t *testing.T) {
	lines := []string{"void save(File out) {"}
	for range maxScanBytes / 16 {
		lines = append(lines, "    "+strings.Repeat("x", 16))
	}
	if got := signatureLine(lines, len(lines)); got != 0 {
		t.Errorf("signatureLine = %d past the cap, want 0", got)
	}
}

// #843: a sink with no entry point is shown with the signature of the
// function around it, which becomes the source line; a hypothesis with an
// entry point is cut exactly as before, even when both lines are the same.
func TestSliceShowsSignatureWithoutEntry(t *testing.T) {
	src := "class Pack {\n    void write(File destination) {\n        log(1);\n        new Out(destination);\n    }\n}\n"
	tests := []struct {
		name    string
		noEntry bool
		sink    int
		source  int
		text    string
	}{
		{"no entry point", true, 4, 2, "HYPOTHESIS: path_traversal, source line 2, sink line 4\nCODE:\n2|     void write(File destination) {\n4|         new Out(destination);\n"},
		{"entry on the sink's line", false, 4, 4, "HYPOTHESIS: path_traversal, source line 4, sink line 4\nCODE:\n4|         new Out(destination);\n"},
		{"no function around", true, 1, 1, "HYPOTHESIS: path_traversal, source line 1, sink line 1\nCODE:\n1| class Pack {\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := redact.New()
			if err != nil {
				t.Fatal(err)
			}
			s := Slicer{Redactor: r, Tier: TierM, Read: func(string) ([]byte, error) { return []byte(src), nil }}
			rep, err := s.Build([]Target{{Hypothesis: 1, Class: ClassPathTraversal, Path: "Pack.java", SourceLine: tt.sink, SinkLine: tt.sink, NoEntry: tt.noEntry}})
			if err != nil || len(rep.Slices) != 1 {
				t.Fatalf("Build = %+v, %v", rep, err)
			}
			if got := rep.Slices[0]; got.Text != tt.text || got.Source != tt.source {
				t.Errorf("source %d, want %d; slice:\n%s\nwant:\n%s", got.Source, tt.source, got.Text, tt.text)
			}
		})
	}
}
