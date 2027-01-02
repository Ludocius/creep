package reader

import (
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/redact"
)

// marked returns the lines of src, with the line marked S (the signature, 0
// for none) and the one marked K (the sink).
func marked(t testing.TB, src string) (lines []string, signature, sink int) {
	t.Helper()
	lines = strings.Split(src, "\n")
	for i, l := range lines {
		if s, ok := strings.CutSuffix(l, " //S"); ok {
			lines[i], signature = s, i+1
		}
		if s, ok := strings.CutSuffix(l, " //K"); ok {
			lines[i], sink = s, i+1
		}
	}
	if sink == 0 {
		t.Fatal("no sink marked")
	}
	return lines, signature, sink
}

func findSignature(t testing.TB, file, src string) (got, want int) {
	t.Helper()
	lines, want, sink := marked(t, src)
	c, ok := maskCode(lines, file)
	if !ok {
		return 0, want
	}
	return signatureLine(c, sink), want
}

// signatureLine finds the line marked S for the sink marked K.
func TestSignatureLine(t *testing.T) {
	tests := []struct{ name, file, src string }{
		{"java method", "A.java", "class A {\n    void other(int a) {\n        x();\n    }\n    void save(File out) throws IOException { //S\n        try (Out o = new Out(out)) {\n            o.write(out); //K\n        }\n    }\n}"},
		{"java sink on the try line", "A.java", "class A {\n    void save(File out) { //S\n        File p = out.getParent();\n        try (Out o = new Out(out)) { //K\n        }\n    }\n}"},
		{"java parameters over several lines", "A.java", "class A {\n    void save(File out, //S\n            String name) throws IOException {\n        open(out, name); //K\n    }\n}"},
		{"java many parameter lines", "A.java", "class A {\n  void save( //S\n    int a,\n    int b,\n    int c,\n    int d,\n    int e,\n    int f,\n    int g,\n    int h,\n    int i) {\n    open(a); //K\n  }\n}"},
		{"java throws on its own line", "A.java", "class A {\n    public static void save(File out) //S\n            throws IOException {\n        open(out); //K\n    }\n}"},
		{"java generics, annotation and comments", "A.java", "class A {\n    /** Saves (or not) { */\n    @Size(max = 3)\n    protected <T> Map<String, T> save(Map<String, T> out) { // note (a) { //S\n        // note (a) {\n        open(out); //K\n    }\n}"},
		{"java constructor", "A.java", "class A {\n    A(File out) { //S\n        open(out); //K\n    }\n}"},
		{"java synchronized method", "A.java", "class A {\n    synchronized void save(File out) { //S\n        synchronized (this) {\n            open(out); //K\n        }\n    }\n}"},
		{"java callback", "A.java", "class A {\n  void all(List<File> l) { //S\n    l.forEach(f -> {\n      rm(f); //K\n    });\n  }\n}"},
		{"java anonymous class", "A.java", "class A {\n  void all(File a) {\n    run(new Task() {\n      public void run(File b) { //S\n        rm(b); //K\n      }\n    });\n  }\n}"},
		{"java array initializer", "A.java", "class A {\n  void all(String a) { //S\n    run(new String[] {\n      a }); //K\n  }\n}"},
		{"java plain block after a call", "A.java", "class A {\n  void all(String p) { //S\n    log(p);\n    {\n      rm(p); //K\n    }\n  }\n}"},
		{"java brace in a string", "A.java", "class A {\n  void all(String p) { //S\n    log(\"} void x(String y) {\");\n    char c = '{';\n    rm(p); //K\n  }\n}"},
		{"go method", "a.go", "package a\n\nfunc (s *S) Save(out string) error { //S\n\tif out == \"\" {\n\t\treturn nil\n\t}\n\treturn os.Remove(out) //K\n}"},
		{"go composite and closure", "a.go", "package a\n\nfunc Save(out string) { //S\n\tx := get(out).Foo{\n\t\tRun: func(p string) {\n\t\t\tos.Remove(p) //K\n\t\t},\n\t}\n}"},
		{"rust", "a.rs", "impl<'a> A<'a> {\n    #[inline]\n    pub(crate) fn save<T>(out: &'a str, t: T) -> io::Result<()> //S\n    where\n        T: Into<String>,\n    {\n        let r = match f(out) {\n            Ok(_) => fs::remove_file(out), //K\n        };\n    }\n}"},
		{"java constructor of a generic type", "A.java", "public final class A<T> extends B {\n    protected A(T out) { //S\n        open(out); //K\n    }\n}"},
		{"java block after a default label", "A.java", "class A {\n  void save(int a) { //S\n    switch (a) {\n      default:\n        if (a > 1) {\n          open(a); //K\n        }\n    }\n  }\n}"},
		{"java annotated generic return type", "A.java", "class A {\n  <T> @Nullable Bean<T> save(T out) { //S\n    open(out); //K\n  }\n}"},
		{"java method named union", "A.java", "class A {\n  List<Type> union(List<Type> a) { //S\n    open(a); //K\n  }\n}"},
		{"java synchronized block on a choice", "A.java", "class A {\n  void save(File out) { //S\n    synchronized (a ? b : c) {\n      open(out); //K\n    }\n  }\n}"},
		{"java wildcard parameter", "A.java", "class A {\n  void save(List<? extends File> out) { //S\n    open(out); //K\n  }\n}"},
		{"rust nested function after an attribute", "a.rs", "fn outer(a: u8) {\n    #[a([1])]\n    fn save(out: u8) { //S\n        open(out); //K\n    }\n}"},
		{"java method of an enum", "A.java", "enum A {\n  ONE, TWO;\n  Map.Entry<String, T>[] save(T out) { //S\n    open(out); //K\n  }\n}"},
		{"java method named like a keyword", "A.java", "class A {\n  void record(String out) { //S\n    open(out); //K\n  }\n}"},
		{"rust extern function", "a.rs", "pub extern \"C\" fn save(out: *const u8) { //S\n    open(out); //K\n}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, want := findSignature(t, tt.file, tt.src)
			if want == 0 {
				t.Fatal("the case marks no signature")
			}
			if got != want {
				t.Errorf("signatureLine = %d, want %d", got, want)
			}
		})
	}
}

// In doubt there is no signature: nothing here is a line that surely
// declares the function around the sink (#848 T1).
func TestSignatureLineRefuses(t *testing.T) {
	tests := []struct{ name, file, src string }{
		{"fake signature in a block comment", "A.java", "class A {\n/*\npublic static void main(String[] args) {\n*/\n    Out o = new Out(path()); //K\n}"},
		{"fake signature in a text block", "A.java", "class A {\n  String s = \"\"\"\n  void main(String[] args) {\n  \"\"\";\n    Out o = new Out(path()); //K\n}"},
		{"string never closed", "A.java", "class A {\n  void main(String[] args) {\n    String s = \"x;\n    rm(s); //K\n  }\n}"},
		{"comment never closed", "A.java", "class A {\n  void main(String[] args) {\n    /* x\n    rm(s); //K\n  }\n}"},
		{"field of a class", "A.java", "class A {\n    Out o = new Out(path()); //K\n}"},
		{"java enum constant", "A.java", "enum A {\n  ONE(\"x\") {\n    Out o = open(x); //K\n  }\n}"},
		{"java static block", "A.java", "class A {\n  static {\n    open(x); //K\n  }\n}"},
		{"c for-each macro", "a.c", "void f(char *p) {\n  list_for_each(a, b) {\n    remove(p); //K\n  }\n}"},
		{"unknown language", "a.zz", "function main(argv) {\n  rm(argv); //K\n}"},
		// #848 T4: text that is not code, or a construct maskCode does not model.
		{"java escape opens a comment", "A.java", "class A {\n\\u002f\\u002a\n  void main(String args) {\n\\u002a\\u002f\n    Out o = new Out(path()); //K\n}"},
		{"java escape ends a string", "A.java", "class A {\n  void main(String args) {\n    log(\"\\uu0022); } /*\");\n    rm(s); //K\n  }\n}"},
		{"carriage return ends a comment", "A.java", "class A {\n  // x \\x0d /*\n  void main(String args) {\n    Out o = open(x); //K\n  }\n}"},
		{"rust raw string", "a.rs", "const S: &str = r#\"\"\nfn main(args: u8) {\n\"#;\nconst O: File = open(x); //K"},
		{"rust byte raw string", "a.rs", "const S: &[u8] = br\"\\\";\nfn main(args: u8) {\n    open(x); //K\n}"},
		{"sink on its own function's line", "A.java", "class A {\n  void outer(int a) {\n    void save(File out) { rm(out); } //K\n  }\n}"},
		{"fake signature in a go raw string", "a.go", "package a\n\nvar s = `\\`\nvar t = `\nfunc main(args string) {\n`\nvar o = open(x) //K"},
		{"fake signature in a nested rust comment", "a.rs", "/* /* */\nfn main(args: u8) {\n*/\nstatic O: File = open(x); //K"},
		// #848 T9.
		{"java enum constant with a product", "A.java", "enum A {\n  ONE(B * C) {\n    Out o = open(x); //K\n  }\n}"},
		{"java enum constant with a test", "A.java", "enum A {\n  ONE(b instanceof C) {\n    Out o = open(x); //K\n  }\n}"},
		{"rust function with a brace in its return type", "a.rs", "fn outer(a: u8) {\n    fn save(out: u8) -> Foo<{ N }> {\n        open(out); //K\n    }\n}"},
		{"rust function after a deep attribute", "a.rs", "fn outer(a: u8) {\n    #[a([[1]])]\n    fn save(out: u8) {\n        open(out); //K\n    }\n}"},
		{"java enum constant with an exclusive or", "A.java", "enum A {\n  ONE(B ^ C) {\n    Out o = open(x); //K\n  }\n}"},
		{"java enum constant with a method reference", "A.java", "enum A {\n  ONE(B :: c) {\n    Out o = open(x); //K\n  }\n}"},
		// Languages with constructs maskCode does not model at all.
		{"javascript", "a.js", "function main(args) {\n  rm(args); //K\n}"},
		{"kotlin", "A.kt", "fun main(args: String) {\n  rm(args) //K\n}"},
		{"c#", "A.cs", "class A {\n  void Main(string args) {\n    Rm(args); //K\n  }\n}"},
		{"php", "a.php", "<?php\nfunction main($args) {\n  rm($args); //K\n}"},
		{"ruby", "a.rb", "def main(args)\n  rm(args) //K\nend"},
		{"swift", "a.swift", "func main(args: String) {\n  rm(args) //K\n}"},
		{"python, which the slicer already shows with its function", "a.py", "def main(args):\n    rm(args) //K"},
		// #848 T5.
		{"java inner class creation through an object", "A.java", "class A {\n  Out o = add(b.new C() {\n    Out p = open(x); //K\n  });\n}"},
		{"java record header", "A.java", "class B {\n  void main(String args) {\n    record R(String p) {\n      static Out o = open(x); //K\n    }\n  }\n}"},
		{"java enum constant with a body", "A.java", "enum A {\n  ONE, DEFAULT() {\n    Out o = open(x); //K\n  }\n}"},
		{"java first enum constant", "A.java", "enum A {\n  DEFAULT() {\n    Out o = open(x); //K\n  }\n}"},
		{"java anonymous class as an argument", "A.java", "class A {\n  Out o = add(new B() {\n    Out p = open(x); //K\n  });\n}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := findSignature(t, tt.file, tt.src); got != 0 {
				t.Errorf("signatureLine = %d, want none", got)
			}
		})
	}
}

// hostileSource is a file of about 1 MiB whose lines make the finder work
// hardest: blocks it must walk out of, with long headers.
func hostileSource(header string) []string {
	lines := []string{"class A { void main(String[] args) {"}
	for size := 0; size < 1<<20; size += len(header) + 1 {
		lines = append(lines, header)
	}
	return lines
}

// Work per sink is bounded: nested too deep or past maxScanBytes, there is
// no signature.
func TestSignatureLineIsBounded(t *testing.T) {
	for name, lines := range map[string][]string{
		"flat":       hostileSource("    x();"),
		"nested":     hostileSource("if (a) {"),
		"one header": hostileSource("a(b) &&"),
	} {
		c, ok := maskCode(lines, "A.java")
		if !ok || c.bad <= len(lines) {
			t.Fatalf("%s: not masked", name)
		}
		if got := signatureLine(c, len(lines)); got != 0 {
			t.Errorf("%s: signatureLine = %d, want none", name, got)
		}
	}
}

func BenchmarkMaskCode(b *testing.B) {
	lines := hostileSource("x = \"a\" + 'b'; // c")
	b.SetBytes(1 << 20)
	for b.Loop() {
		maskCode(lines, "A.java")
	}
}

// Long headers, and headers of blank lines (#848 T6).
func BenchmarkSignatureLine(b *testing.B) {
	for name, header := range map[string]string{"long": "if (" + strings.Repeat("a b ", 240) + ") {", "blank lines": "if (a)" + strings.Repeat("\n", 900) + "{"} {
		b.Run(name, func(b *testing.B) {
			c, _ := maskCode(hostileSource(header), "A.java")
			for b.Loop() {
				signatureLine(c, len(c.starts))
			}
		})
	}
}

// What a hostile file of 1 MiB costs on both sides, the redacted and the
// raw: masking it, and each sink whose signature both find, 29 long headers
// out and far down the file (#848 T14).
func BenchmarkSignatures(b *testing.B) {
	lines := hostileSource("x = 1;")
	lines = append(lines, "} void save(File out) {")
	want := len(lines)
	header := "a = " + strings.Repeat("A<b> ", 200) + "-> {"
	for range 29 {
		lines = append(lines, header)
	}
	lines = append(lines, "open(out);")
	content := []byte(strings.Join(lines, "\n"))
	check := func(b *testing.B, got int) {
		if got != want {
			b.Fatalf("signature on line %d, want %d", got, want)
		}
	}
	b.Run("file and one sink", func(b *testing.B) {
		for b.Loop() {
			check(b, signatures(content, lines, "A.java")(len(lines)))
		}
	})
	b.Run("each sink", func(b *testing.B) {
		find := signatures(content, lines, "A.java")
		check(b, find(len(lines))) // masks the file
		for b.Loop() {
			check(b, find(len(lines)))
		}
	})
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

// #848 T8, T12: redaction can take the end of a comment, or what opens one,
// along with a secret, and text then passes for code. The raw lines do not
// give that line, so there is no signature; an ordinary secret changes
// nothing (A10).
func TestSliceRefusesSignatureAfterCutRedaction(t *testing.T) {
	const end = "*/"
	tests := []struct {
		name, file, src string
		want            int // source line
		marker          string
	}{
		{"java", "A.java", "class A {\n  /* password=hunter2Xyzzy99" + end + "\n  String s = \"*/; void main(String args) {\"; // \"\n  Out o = open(x);\n}\n", 4, "<SECRET_"},
		{"go", "a.go", "package a\n/* password=hunter2Xyzzy99" + end + "\nvar s = g(`*/\nfunc main(a string) {\n`) // `\nvar o = open(x)\n", 6, "<SECRET_"},
		{"rust", "a.rs", "/* password=hunter2Xyzzy99" + end + "\nstatic S: &str = \"*/\nfn main(a: u8) {\n\"; // \"\nstatic O: File = open(x);\n", 5, "<SECRET_"},
		{"secret alone", "A.java", "class A {\n  /* password=hunter2Xyzzy99 */\n  void save(File out) {\n    Out o = open(x);\n  }\n}\n", 3, "<SECRET_"},
		{"java email takes an escape", "A.java", "class A {\n/* *\\u002f@example.com String s = \"*/ ; void main(String args) { \"; // \"\n  Out o = open(x);\n}\n", 3, "<PII_"},
		{"rust email takes a raw string's mark", "a.rs", "m!(a@example.br\"\\\", \"); fn main(args: u8) { //\");\nstatic O: File = open(x);\n", 2, "<PII_"},
		{"java known secret takes a slash", "A.java", "class A {\n  String password = \"/hunter2Xyzzy99\";\n  /* *///hunter2Xyzzy99; void main(String args) {\n  Out o = open(x);\n}\n", 4, "*//<SECRET_"},
		{"ordinary quoted secret", "A.java", "class A {\n  String password = \"hunter2Xyzzy99\";\n  void save(File out) {\n    Out o = open(x);\n  }\n}\n", 3, "= <SECRET_"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := redact.New()
			if err != nil {
				t.Fatal(err)
			}
			// Discovery redacts the file first, so its secrets are known.
			if _, err := r.File([]byte(tt.src)); err != nil {
				t.Fatal(err)
			}
			if text, err := r.File([]byte(tt.src)); err != nil || !strings.Contains(text, tt.marker) {
				t.Fatalf("the redaction is not the one under test: %q, %v", text, err)
			}
			sink := 1 + strings.Count(tt.src[:strings.Index(tt.src, "open(x)")], "\n")
			s := Slicer{Redactor: r, Tier: TierM, Read: func(string) ([]byte, error) { return []byte(tt.src), nil }}
			rep, err := s.Build([]Target{{Hypothesis: 1, Class: ClassPathTraversal, Path: tt.file, SourceLine: sink, SinkLine: sink, NoEntry: true}})
			if err != nil || len(rep.Slices) != 1 {
				t.Fatalf("Build = %+v, %v", rep, err)
			}
			if got := rep.Slices[0].Source; got != tt.want {
				t.Errorf("source line %d, want %d", got, tt.want)
			}
		})
	}
}
