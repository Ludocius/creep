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
	c, ok := maskCode(lines, language(file))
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
		{"c# initializer", "A.cs", "class A\n{\n    public void Run(string cmd) //S\n    {\n        var p = new ProcessStartInfo(\"sh\")\n        {\n            Arguments = cmd //K\n        };\n    }\n}"},
		{"c# base constructor and attribute", "A.cs", "class A : B\n{\n    [Obsolete(\"x\")]\n    public A(string name) : base(name) //S\n    {\n        Open(name); //K\n    }\n}"},
		{"c# split parameters", "A.cs", "class A\n{\n    async Task<int> Save(string a, //S\n        string b = \"{\")\n    {\n        Open(a); //K\n    }\n}"},
		{"php brace below", "a.php", "<?php\nclass A\n{\n    public function save($out) //S\n    {\n        $r = match(true) {\n            default => fopen($out), //K\n        };\n    }\n}"},
		{"go method", "a.go", "package a\n\nfunc (s *S) Save(out string) error { //S\n\tif out == \"\" {\n\t\treturn nil\n\t}\n\treturn os.Remove(out) //K\n}"},
		{"go composite and closure", "a.go", "package a\n\nfunc Save(out string) { //S\n\tx := get(out).Foo{\n\t\tRun: func(p string) {\n\t\t\tos.Remove(p) //K\n\t\t},\n\t}\n}"},
		{"scala", "A.scala", "object A {\n  def save(out: String): Unit = { //S\n    open(out) //K\n  }\n}"},
		{"kotlin", "A.kt", "class A(val db: Db) {\n    suspend fun save( //S\n        out: File,\n    ): Unit {\n        withContext(Dispatchers.IO) {\n            val r = if (out.ok) {\n                open(out) //K\n            }\n        }\n    }\n}"},
		{"rust", "a.rs", "impl<'a> A<'a> {\n    #[inline]\n    pub(crate) fn save<T>(out: &'a str, t: T) -> io::Result<()> //S\n    where\n        T: Into<String>,\n    {\n        let r = match f(out) {\n            Ok(_) => fs::remove_file(out), //K\n        };\n    }\n}"},
		{"swift", "A.swift", "class A {\n    func save(_ out: String) throws { //S\n        queue.async(group: g) {\n            remove(out) //K\n        }\n    }\n}"},
		{"javascript arrow", "a.js", "const save = async (out) => { //S\n  await fs.rm(out); //K\n};"},
		{"javascript one bare parameter", "a.js", "const save = p => { //S\n  fs.rm(p); //K\n};"},
		{"typescript method", "a.ts", "export class A {\n  async save(out: string): Promise<void> { //S\n    if (out) {\n      await rm(`${out ? 'a' : \"}\"}`); //K\n    }\n  }\n}"},
		{"javascript regular expression", "a.js", "function save(out) { //S\n  out = out.replace(/[\"/{]/g, '');\n  rm(out); //K\n}"},
		{"kotlin where clause in a nested function", "A.kt", "fun outer(a: File) {\n    fun <T> save(out: T) //S\n        where T : File\n    {\n        open(out) //K\n    }\n}"},
		{"scala body on the next line", "A.scala", "def outer(a: File) = {\n  def save(out: File) = //S\n    run {\n      open(out) //K\n    }\n}"},
		{"swift throws on its own line", "A.swift", "func outer(a: URL) {\n    func save(out: URL) //S\n        throws -> Int\n    {\n        remove(out) //K\n    }\n}"},
		{"python", "a.py", "async def save( //S\n    out,\n):\n    \"\"\"Saves.\ndef main(argv):\n    \"\"\"\n    if out:\n        helper.run(\n            open(out)) //K"},
		{"ruby", "a.rb", "class A\n  def save(out) //S\n    files.each do |f|\n      File.delete(f) //K\n    end\n  end\nend"},
		{"elixir private", "a.ex", "defmodule A do\n  defp save(out) do //S\n    File.rm(out) //K\n  end\nend"},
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
		{"fake signature in a template", "a.js", "const s = `\nfunction main(argv) {\n`;\nrm(path()); //K"},
		{"fake signature in a docstring", "a.py", "\"\"\"\ndef main(argv):\n\"\"\"\nif x:\n    rm(path()) //K"},
		{"string never closed", "A.java", "class A {\n  void main(String[] args) {\n    String s = \"x;\n    rm(s); //K\n  }\n}"},
		{"comment never closed", "A.java", "class A {\n  void main(String[] args) {\n    /* x\n    rm(s); //K\n  }\n}"},
		{"quote in an interpolation", "A.kt", "fun save(m: Map<String, String>) {\n    val a = \"${m[\"{\"]}\"\n    rm(a) //K\n}"},
		{"field of a class", "A.java", "class A {\n    Out o = new Out(path()); //K\n}"},
		{"kotlin primary constructor", "A.kt", "class A(val db: Db) {\n    val o = open(db) //K\n}"},
		{"kotlin top-level block", "a.kts", "withContext(Dispatchers.IO) {\n    open(x) //K\n}"},
		{"java enum constant", "A.java", "enum A {\n  ONE(\"x\") {\n    Out o = open(x); //K\n  }\n}"},
		{"java static block", "A.java", "class A {\n  static {\n    open(x); //K\n  }\n}"},
		{"c# property", "A.cs", "class A {\n  string P\n  {\n    get { return Open(x);\n    } set {\n      Open(value); //K\n    }\n  }\n}"},
		{"c# local function it cannot read", "A.cs", "class A {\n  void Outer(string a) {\n    (int, string) Save(string b = \"x\") {\n      Open(b); //K\n    }\n  }\n}"},
		{"c for-each macro", "a.c", "void f(char *p) {\n  list_for_each(a, b) {\n    remove(p); //K\n  }\n}"},
		{"javascript call above a block", "a.js", "log(p)\n{\n  rm(p); //K\n}"},
		{"javascript object method", "a.js", "const a = {\n  save(out) {\n    rm(out); //K\n  }\n}"},
		{"javascript route callback", "a.js", "router.each(files, (f) => {\n  rm(f); //K\n});"},
		{"call split around the sink", "a.js", "helper.run(\n  open(out)); //K"},
		{"sink on its own function's line", "a.js", "function outer(a) {\n  function save(out) { rm(out); } //K\n}"},
		{"python module level", "a.py", "import os\nfor p in sorted(os.listdir()):\n    os.remove(p) //K"},
		{"python after a function", "a.py", "def main(argv):\n    pass\nos.remove(p) //K"},
		{"python class body", "a.py", "def main(argv):\n    class A:\n        x = open(p) //K"},
		{"ruby after an end", "a.rb", "  def main(argv)\n  end\n    File.delete(p) //K"},
		{"ruby heredoc", "a.rb", "def main(argv)\n  s = <<~SQL\n  SQL\n  File.delete(p) //K\nend"},
		{"html before php", "a.php", "<p>\n<?php\nfunction main($argv) {\n  unlink($argv); //K\n}"},
		{"unknown language", "a.zz", "function main(argv) {\n  rm(argv); //K\n}"},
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
		c, ok := maskCode(lines, "java")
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
		maskCode(lines, "java")
	}
}

func BenchmarkSignatureLine(b *testing.B) {
	c, _ := maskCode(hostileSource("if ("+strings.Repeat("a b ", 240)+") {"), "java")
	for b.Loop() {
		signatureLine(c, len(c.starts))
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
