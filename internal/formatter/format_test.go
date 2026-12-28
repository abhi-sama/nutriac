package formatter

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/parser"
)

func TestFormatCanonicalStyle(t *testing.T) {
	const in = " \tpkg\tmain \t\n\n" +
		"import( z / lib as zed,  a / core ) // order matters\n" +
		"fun  Main( a : Int ){ // keep this\n" +
		" \t// keep my  spaces  \n" +
		"let  xs=[\n" +
		"1 ,   - 2, { \"α\"  :  \"\\x41\" },\n" +
		"] \t\n" +
		"let x=xs [0] / 2+ - 3\n" +
		"for i:=1 .. 3{\n" +
		"if ( i < + 4 ) {Println(zed . Value( x, xs[0] ))}else{ret}\n" +
		"}\n" +
		"Println( [\n" +
		"\"do not   wrap this deliberately very long string literal or change its original spelling\", // trailing\n" +
		"])\n" +
		"  }\n"
	const want = "pkg main\n\n" +
		"import (z/lib as zed, a/core) // order matters\n" +
		"fun Main(a: Int) { // keep this\n" +
		"    // keep my  spaces  \n" +
		"    let xs = [\n" +
		"        1, -2, {\"α\": \"\\x41\"},\n" +
		"    ]\n" +
		"    let x = xs[0] / 2 + -3\n" +
		"    for i := 1..3 {\n" +
		"        if (i < +4) { Println(zed.Value(x, xs[0])) } else { return }\n" +
		"    }\n" +
		"    Println([\n" +
		"            \"do not   wrap this deliberately very long string literal or change its original spelling\", // trailing\n" +
		"    ])\n" +
		"}\n"
	check(t, in, want)
}

func TestFormatKeepsMixedLineEndingsAndMultilineComments(t *testing.T) {
	const in = "\ufeffpkg main\r\nfun Main(){\n\t/* punctuation } ] ( and spaces \r\n * retained\t\r */\tPrintln(\"/* not a comment */\")\r\n}\t"
	const want = "\ufeffpkg main\r\nfun Main() {\n    /* punctuation } ] ( and spaces \r\n * retained\t\r */ Println(\"/* not a comment */\")\r\n}"
	check(t, in, want)
}

func TestFormatRejectsInvalidSource(t *testing.T) {
	cases := []struct{ src, want string }{
		{"pkg main\nfun Main(){ Println(\"x\"\n}", "expected ')'"},
		{"pkg main\n/* unclosed", "unterminated block comment"},
		{"pkg main\n\xff", "valid UTF-8"},
		{strings.Repeat(" ", MaxSourceBytes+1), "byte limit"},
	}
	for _, c := range cases {
		got, err := Format("bad.nutria", c.src)
		if err == nil || !strings.Contains(err.Error(), c.want) || got != "" {
			t.Fatalf("wanted error %q and no output; got %q, %v", c.want, got, err)
		}
	}
}

func check(t *testing.T, in, want string) {
	t.Helper()
	got, err := Format("fixture.nutria", in)
	if err != nil || got != want {
		t.Fatalf("Format() = %q, %v\nwant %q", got, err, want)
	}
	twice, err := Format("fixture.nutria", got)
	if err != nil || twice != got {
		t.Fatalf("second format = %q, %v", twice, err)
	}
}

func FuzzFormat(f *testing.F) {
	f.Add("pkg main\nfun Main(){ret 2/ + 1}")
	f.Add("pkg main\r\nimport (io / text,\nenc/json)\r\nfun Main() {\n/* keep\n  ... */ Println(text.Lower(\"a\"))\n}")
	f.Add("pkg main\nfun Main() { let a = {1:2}; Println(a [1], 1 .. 2) }")
	f.Add("pkg main\nrec Point { x:Int }\nPoint::Get(self) Int { ret self.x }\nfun Main() { let rec=1; let record=rec; Println(record) }")
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 32768 {
			t.Skip()
		}
		got, err := Format("fuzz.nutria", src)
		if err != nil {
			if _, parseErr := parser.Parse("fuzz.nutria", src); parseErr == nil {
				t.Fatalf("valid program rejected by formatter: %v", err)
			}
			return
		}
		before, _ := lexer.Scan("before", src)
		layout, layoutErr := parser.Layout(before)
		if layoutErr != nil {
			t.Fatal(layoutErr)
		}
		before = canonicalDeclarationTokens(before, layout)
		after, err := lexer.Scan("after", got)
		if err != nil || !sameTokens(withoutNewlines(before), withoutNewlines(after)) {
			t.Fatal("formatted output changed non-layout tokens")
		}
		if !sameTokens(before, after) || len(layout.LegacyRecordIntroducers) != 0 || len(layout.LegacyMethodReceivers) != 0 || layout.LegacyReturns {
			assertSameProgram(t, src, got)
		}
		again, err := Format("fuzz.nutria", got)
		if err != nil || got != again {
			t.Fatalf("format not idempotent: %v", err)
		}
	})
}

func TestCompoundAssignmentFormatting(t *testing.T) {
	src := "pkg main\nfun Main(){\nlet x=1\nx+=-2\nx-=1\nx*=3\nx/=2\nlet counts={\"a\":4}\ncounts[\"a\"]%=2\n}\n"
	want := "pkg main\nfun Main() {\n    let x = 1\n    x += -2\n    x -= 1\n    x *= 3\n    x /= 2\n    let counts = {\"a\": 4}\n    counts[\"a\"] %= 2\n}\n"
	got, err := Format("main.nutria", src)
	if err != nil || got != want {
		t.Fatalf("got %q, err=%v, want %q", got, err, want)
	}
}

func TestFormatPreservesMultilineValue(t *testing.T) {
	src := "pkg main\r\nfun Main(){\r\nlet prompt=\"\"\"\r\n  # Heading  \r\n\r\n    indented\r\n  \"\"\"\r\nPrint(prompt)\r\n}\r\n"
	want := "pkg main\r\nfun Main() {\r\n    let prompt = \"\"\"\r\n  # Heading  \r\n\r\n    indented\r\n  \"\"\"\r\n    Print(prompt)\r\n}\r\n"
	got, err := Format("main.nutria", src)
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	again, err := Format("main.nutria", got)
	if err != nil || again != got {
		t.Fatalf("not idempotent: %q, %v", again, err)
	}
}

func TestHalfOpenRangeFormatting(t *testing.T) {
	check(t, "pkg main\nfun Main() { for i:=0 ..< 3 {Println(i)} }\n",
		"pkg main\nfun Main() { for i := 0..<3 { Println(i) } }\n")
}

func TestFormatReturnContracts(t *testing.T) {
	input := "pkg main\nrec Point {x:Int}\nPoint::Sum(self)Int{ret self.x}\nfun Count(x:List)Int{ret Len(x)}\nfun Main(){}\n"
	want := "pkg main\nrecord Point { x: Int }\nfun Point::Sum(self) Int { return self.x }\nfun Count(x: List) Int { return Len(x) }\nfun Main() {}\n"
	got, err := Format("main.nutria", input)
	if err != nil || got != want {
		t.Fatalf("Format = %q, %v; want %q", got, err, want)
	}
}

func TestFormatTupleCase(t *testing.T) {
	check(t, "pkg main\nfun Main(){\nmatch (1, -2){\ncase(1,-2) if true{ret}\nelse{}\n}\n}\n",
		"pkg main\nfun Main() {\n    match (1, -2) {\n        case (1, -2) if true { return }\n        else {}\n    }\n}\n")
}

func TestFormatRecordUpdate(t *testing.T) {
	src := "pkg main\nfun Main(){let p=Point{... old,x:10};Println(p.x)}\n"
	want := "pkg main\nfun Main() { let p = Point { ...old, x: 10 }; Println(p.x) }\n"
	got, err := Format("main.nutria", src)
	if err != nil || got != want {
		t.Fatalf("got %q, error %v; want %q", got, err, want)
	}
}

// Equal syntax trees, ignoring positions whose line numbers are the point
// of this change. This also covers grammar distinctions with identical tokens.
func assertSameProgram(t *testing.T, before, after string) {
	t.Helper()
	canonical := func(src string) any {
		prog, err := parser.Parse("main.nutria", src)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(prog)
		if err != nil {
			t.Fatal(err)
		}
		var tree any
		if err := json.Unmarshal(encoded, &tree); err != nil {
			t.Fatal(err)
		}
		var strip func(any)
		strip = func(node any) {
			switch node := node.(type) {
			case map[string]any:
				if node["Kind"] == "ret" {
					delete(node, "Op") // only source spelling, not semantics
				}
				for _, key := range []string{"At", "End", "Range", "Close"} {
					delete(node, key)
				}
				for _, value := range node {
					strip(value)
				}
			case []any:
				for _, value := range node {
					strip(value)
				}
			}
		}
		strip(tree)
		return tree
	}
	if !reflect.DeepEqual(canonical(before), canonical(after)) {
		t.Fatalf("formatting changed the syntax tree:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestReadableRecordAndListLayout(t *testing.T) {
	in := `pkg main
rec Options { format:String, count:Int, verbose:Bool, path }
enum Kind { A, B, C, D }
fun Main() {
    let p = Options { format: "text", count: 1, verbose: false, path: null }
    let lines = ["Usage:", "", "Options", "", "Flags:"]
    Println(Options { ...p, count: 2 }, lines)
}
`
	want := `pkg main
record Options {
    format: String,
    count: Int,
    verbose: Bool,
    path
}
enum Kind { A, B, C, D }
fun Main() {
    let p = Options {
        format: "text",
        count: 1,
        verbose: false,
        path: null
    }
    let lines = [
        "Usage:",
        "",
        "Options",
        "",
        "Flags:"
    ]
    Println(Options { ...p, count: 2 }, lines)
}
`
	check(t, in, want)
	assertSameProgram(t, in, want)
}

func TestReadableListRows(t *testing.T) {
	in := `pkg main
fun Main() {
    let table = [
        [1,-1,-1,-1,10],
        // Keep outcomes side by side.
        [-1,-1,4,6,11],
        ["a long label that takes up too much room to stay in one compact row", "start", "retry", "end", "unknown"]
    ]
    let inline = [[1,2,3,4,5], [6,7,8,9,10], [11,12,13,14,15], [16,17,18,19,20], [21,22,23,24,25]]
    let existing = [
        [
            1,
            2
        ]
    ]
    let standalone = [1,2,3,4,5]
    let expression = [["a","b","c","d","e"][0]]
}
`
	want := `pkg main
fun Main() {
    let table = [
        [1, -1, -1, -1, 10],
        // Keep outcomes side by side.
        [-1, -1, 4, 6, 11],
        [
            "a long label that takes up too much room to stay in one compact row",
            "start",
            "retry",
            "end",
            "unknown"
        ]
    ]
    let inline = [
        [1, 2, 3, 4, 5],
        [6, 7, 8, 9, 10],
        [11, 12, 13, 14, 15],
        [16, 17, 18, 19, 20],
        [21, 22, 23, 24, 25]
    ]
    let existing = [
        [
            1,
            2
        ]
    ]
    let standalone = [1, 2, 3, 4, 5]
    let expression = [[
            "a",
            "b",
            "c",
            "d",
            "e"
        ][0]]
}
`
	check(t, in, want)
	assertSameProgram(t, in, want)
}

func TestReadableNumericLists(t *testing.T) {
	in := `pkg main
fun Main() {
    for expected := [2,2,1,1,5] {
        Println(expected)
    }
    let signed = [-1,+2,-3.5,4,5,]
    let wide = [123456789012345678,123456789012345678,123456789012345678,123456789012345678,123456789012345678]
    let mixed = [1, 2, 3, 4, 5 + 6]
}
`
	want := `pkg main
fun Main() {
    for expected := [2, 2, 1, 1, 5] {
        Println(expected)
    }
    let signed = [-1, +2, -3.5, 4, 5,]
    let wide = [
        123456789012345678,
        123456789012345678,
        123456789012345678,
        123456789012345678,
        123456789012345678
    ]
    let mixed = [
        1,
        2,
        3,
        4,
        5 + 6
    ]
}
`
	check(t, in, want)
	assertSameProgram(t, in, want)
}

func TestReadableBooleanContinuations(t *testing.T) {
	in := `pkg main
fun Main() {
    if flagLike(value) && !(flag.kind == FlagKind.IntValue && Len(value) > 1 && value[1] >= "0" && value[1] <= "9") {
        ret failure("missing_value", at, "flag needs a value: " + spelling)
    }
    if true && (false || true) { ret }
}
`
	want := `pkg main
fun Main() {
    if flagLike(value) && !(
        flag.kind == FlagKind.IntValue &&
        Len(value) > 1 &&
        value[1] >= "0" &&
        value[1] <= "9"
    ) {
        return failure("missing_value", at, "flag needs a value: " + spelling)
    }
    if true && (false || true) { return }
}
`
	check(t, in, want)
	assertSameProgram(t, in, want)
}

func TestReadableRecordWithoutFinalNewline(t *testing.T) {
	in := "pkg main\r\nrec Thing {a,b,c,d}"
	want := "pkg main\r\nrecord Thing {\r\n    a,\r\n    b,\r\n    c,\r\n    d\r\n}"
	check(t, in, want)
	assertSameProgram(t, in, want)
}

func TestReadableLayoutKeepsCommentsAndOriginalLineEndings(t *testing.T) {
	in := "pkg main\r\nrec Thing { a,b,c,d }\r\nfun Main(){\nlet keep=[1,2,/* keep  here */ 3,4,5]\r\n\r\nPrintln(keep)\n}\r"
	want := "pkg main\r\nrecord Thing {\r\n    a,\r\n    b,\r\n    c,\r\n    d\r\n}\r\nfun Main() {\n    let keep = [1, 2, /* keep  here */ 3, 4, 5]\r\n\r\n    Println(keep)\n}\r"
	check(t, in, want)
	assertSameProgram(t, in, want)
}

func TestPropertyRangeFormatting(t *testing.T) {
	check(t, "pkg main\ntest \"signed\"(n:=-2..<-1){ret}\n",
		"pkg main\ntest \"signed\"(n := -2..<-1) { return }\n")
}

func TestFormatLegacyRecordIntroducerOnly(t *testing.T) {
	const in = "pkg main\nrec rec { record:Int, rec:Int }\nrecord Other { x:Int }\nfun record() { ret 1 }\nfun Main() {\nlet rec=record()\nlet record=rec\n// rec Other {}\nPrintln(\"rec record\", rec, record)\n}\n"
	const want = "pkg main\nrecord rec { record: Int, rec: Int }\nrecord Other { x: Int }\nfun record() { return 1 }\nfun Main() {\n    let rec = record()\n    let record = rec\n    // rec Other {}\n    Println(\"rec record\", rec, record)\n}\n"
	check(t, in, want)
	assertSameProgram(t, in, want)
}

func TestFormatLegacyMethodHeadOnly(t *testing.T) {
	const in = "\ufeffpkg main\r\nrec Point { x:Int }\r\n/* Point::Get(self) */ Point::Get(self)Int{ret self.x}\nfun Point::Other(self) Int { ret self.x }\nfun Main(){Println(\"Point::Get(self)\",Point{x:1}.Get())}\n"
	const want = "\ufeffpkg main\r\nrecord Point { x: Int }\r\n/* Point::Get(self) */ fun Point::Get(self) Int { return self.x }\nfun Point::Other(self) Int { return self.x }\nfun Main() { Println(\"Point::Get(self)\", Point { x: 1 }.Get()) }\n"
	check(t, in, want)
	assertSameProgram(t, in, want)
}

func TestFormatReturnKeywordOnly(t *testing.T) {
	const in = "pkg main\r\nfun F() String { ret \"ret return\" }\r\nfun Main() {\n// ret 1\nif false { ret }\nPrintln(F())\nreturn\n}\n"
	const want = "pkg main\r\nfun F() String { return \"ret return\" }\r\nfun Main() {\n    // ret 1\n    if false { return }\n    Println(F())\n    return\n}\n"
	check(t, in, want)
	assertSameProgram(t, in, want)
}

func TestFormatMembership(t *testing.T) {
	check(t, "pkg main\nfun Main(){let index=true;Println(1 in[1],2!in[1],!index,2 in 0 ..< 3)}\n", "pkg main\nfun Main() { let index = true; Println(1 in [1], 2 !in [1], !index, 2 in 0..<3) }\n")
}

func TestFormatContextualMembership(t *testing.T) {
	const in = "pkg main\nfun Main(){let in=[true]; Println(! in[0],true in[true],true !in[false],cfg.in, in[0])}\n"
	const want = "pkg main\nfun Main() { let in = [true]; Println(!in[0], true in [true], true !in [false], cfg.in, in[0]) }\n"
	check(t, in, want)
}

func TestFormatCompactMatch(t *testing.T) {
	in := "pkg main\nfun Main(){\nmatch x {\ncase 1->Println(1)\ncase Int(n) if n<0->Println(\nn,\n)\ncase 2 {Println(2)}\nelse->return\n}\nmatch r{ok(n)->Println(n);err(c,m)->Println(m)}\n}\n"
	want := "pkg main\nfun Main() {\n    match x {\n        case 1 -> Println(1)\n        case Int(n) if n < 0 -> Println(\n            n,\n        )\n        case 2 { Println(2) }\n        else -> return\n    }\n    match r { ok(n) -> Println(n); err(c, m) -> Println(m) }\n}\n"
	check(t, in, want)
}
