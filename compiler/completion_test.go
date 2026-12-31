package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

func completionCaret(t *testing.T, marked string) (string, token.Point) {
	t.Helper()
	left, right, ok := strings.Cut(marked, "|")
	if !ok {
		t.Fatal("test source is missing cursor marker")
	}
	col := utf8.RuneCountInString(left[strings.LastIndexByte(left, '\n')+1:]) + 1
	return left + right, token.Point{Line: int32(strings.Count(left, "\n") + 1), Column: int32(col)}
}

func TestCompleteCurrentScope(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", "pkg main\nfun Main() {}\n")
	dep := source(t, root, "reports/reports.nutria", "pkg reports\nfun Removed() {}\n")
	sibling := source(t, root, "sibling.nutria", "pkg main\nfun Sibling(x: Int) { ret x }\n")
	const header = `pkg main
import reports
fun Main() {}
fun Make(param) {
    let first = 1
`
	const footer = "\n    let future = 1\n}\n"
	const imported = "pkg reports\nfun Empty() {}\nfun Total(amount: Int) {}\nfun private() {}\n"
	for _, tc := range []struct {
		name, expr string
		want       []string
		paren      bool
	}{
		{"bare dot", "    reports.|", []string{"Empty", "Total"}, false},
		{"filter", "    reports.T|", []string{"Total"}, false},
		{"existing paren", "    reports.To|trest  (1)", []string{"Total"}, true},
		{"existing paren bare", "    reports.|  (1)", []string{"Empty", "Total"}, true},
		{"current lexical names", "    Println(|)", []string{"first", "param", "Len", "Main", "Make", "Print", "Println", "Sibling"}, false},
		{"prefix match local", "    Println(fi|ZZ)", []string{"first"}, false},
		{"case-sensitive filtering", "    reports.t|", nil, false},
		{"loop lexical scope", "    for item := [1] { Println(it|) }", []string{"item"}, false},
		{"leaving loop scope", "    for item := [1] {}\n    it|", nil, false},
		{"initializer cannot see its binding", "    let newValue = new|", nil, false},
		{"closed branch", "    if true { let mine = 1 } else { mi| }", nil, false},
		{"shadowed alias", "    let reports = {}\n    reports.|", nil, false},
		{"dynamic member", "    first.|", nil, false},
		{"unresolved alias", "    unknown.|", nil, false},
		{"string", "    Println(\"reports.|\")", nil, false},
		{"comment", "    // reports.|", nil, false},
		{"multiline comment", "    /* comment\n    reports.|\n    */", nil, false},
		{"unrelated broken syntax", "    reports.|\n    let missing =", nil, false},
		{"ambiguous local", "    let first = 2\n    fir|", nil, false},
		{"after unsaved rename", "    reports.Rem|", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, at := completionCaret(t, header+tc.expr+footer)
			result := Complete(entry, map[string]string{entry: src, dep: imported, sibling: "pkg main\nfun Sibling() {}"}, entry, at)
			var names []string
			for _, item := range result.Items {
				names = append(names, item.Name)
			}
			if !reflect.DeepEqual(names, tc.want) || (len(names) > 0 && result.HasParen != tc.paren) {
				t.Fatalf("got %+v, want %v, paren=%v", result, tc.want, tc.paren)
			}
			if tc.name == "existing paren" && (result.Range[1] != at.Column-2 || result.Range[3] != at.Column+5) {
				t.Fatalf("edit must replace the full token, got %v at %v", result.Range, at)
			}
		})
	}
	if got, err := os.ReadFile(dep); err != nil || strings.Contains(string(got), "fun Total") {
		t.Fatalf("completion wrote on disk: %q %v", got, err)
	}

	// An invalid unsaved dependency must not fall back to the saved exports.
	src, at := completionCaret(t, header+"    reports.|"+footer)
	for _, broken := range []string{
		"pkg reports\nfun Removed(",
		"pkg reports\nfun Removed() {}\nfun Removed() {}\n",
	} {
		res := Complete(entry, map[string]string{entry: src, dep: broken}, entry, at)
		if len(res.Items) != 0 {
			t.Errorf("invalid dependency yielded %+v", res)
		}
	}
}

func TestCompletionLimitAndOrdering(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := source(t, root, "main.nutria", "pkg main\nfun Main() {}\n")
	s := "pkg main\nfun Main() { Test| }\n"
	for i := completionLimit + 10; i > 0; i-- {
		s += fmt.Sprintf("fun Test%03d() {}\n", i)
	}
	src, at := completionCaret(t, s)
	out := Complete(path, map[string]string{path: src}, path, at)
	if !out.Incomplete || len(out.Items) != completionLimit || out.Items[0].Name != "Test001" || out.Items[completionLimit-1].Name != "Test100" {
		t.Fatalf("unexpected limited completion list: %+v", out)
	}
}

func TestCompleteNominalMembersAndNativeExports(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", "pkg main\nfun Main() {}")
	dep := source(t, root, "models/models.nutria", "pkg models\nrec Old {}")
	const imported = `pkg models
enum Phase { Idle, Running }
enum privatePhase { Hidden }
rec Child { age: Int }
rec Widget { child: Child, phase: Phase }
Widget::Get(self) Child { ret self.child }
Widget::private(self) Int { ret 1 }
fun New() Widget { ret Widget { child: Child { age: 1 }, phase: Phase.Idle } }`
	const header = `pkg main
import (models as m, datetime as dt, io/text)
enum State { Idle, Running }
rec Point { x: Int, y: Int }
Point::SetX(self, x: Int) Point { ret Point { ...self, x: x } }
Point::X(self) Int { ret self.x }
fun Init() Point { ret Point { x: 1, y: 2 } }
fun Keep(t: dt.Timestamp) dt.Timestamp { ret t }
fun Main() {}
fun Example(param: Point, unknown) {
    let p = Init()
    let job = m.New()
`
	cases := []struct {
		name, body string
		want       []string
	}{
		{"record parameter", "param.|", []string{"x", "y", "SetX", "X"}},
		{"local from call", "p.|", []string{"x", "y", "SetX", "X"}},
		{"record literal", "let q = Point { x: 0, y: 1 }\n    q.|", []string{"x", "y", "SetX", "X"}},
		{"record spread", "let q = Point { ...p, x: 3 }\n    q.|", []string{"x", "y", "SetX", "X"}},
		{"method return", "p.SetX(2).x|", []string{"x"}},
		{"call chain", "Init().y|", []string{"y"}},
		{"nested field", "job.child.|", []string{"age"}},
		{"foreign methods", "job.|", []string{"child", "phase", "Get"}},
		{"foreign method result", "job.Get().|", []string{"age"}},
		{"local enum", "State.R|", []string{"Running"}},
		{"exported types", "m.|", []string{"Child", "Phase", "Widget", "New"}},
		{"local record type", "Poi|", []string{"Point"}},
		{"constructor field", "let q = Point { |: 2, y: 1 }", []string{"x"}},
		{"spread overrides", "let q = Point { ...p, |: 1 }", []string{"x", "y"}},
		{"imported enum", "m.Phase.|", []string{"Idle", "Running"}},
		{"private enum", "m.privatePhase.|", nil},
		{"enum case", "match State.Idle { case State.R| {} else {} }", []string{"Running"}},
		{"tuple enum case", "match (State.Idle, true) { case (State.R|, true) {} else {} }", []string{"Running"}},
		{"native alias", "dt.N|", []string{"Now"}},
		{"native arguments", "text.For|", []string{"Format"}},
		{"timestamp signature", "Kee|", []string{"Keep"}},
		{"unknown receiver", "unknown.|", nil},
		{"reassignment", "p = unknown\n    p.|", nil},
		{"loop backedge", "for n := 0..2 { p.|; p = unknown }", nil},
		{"duplicate local", "let p = Init()\n    p.|", nil},
		{"shadowed enum", "let State = unknown\n    State.|", nil},
		{"shadowed import", "let dt = unknown\n    dt.|", nil},
		{"non-type values", "let kind = State.Idle\n    kind.|", nil},
		{"native case sensitive", "dt.n|", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, at := completionCaret(t, header+"    "+tc.body+"\n}\n")
			out := Complete(entry, map[string]string{entry: src, dep: imported}, entry, at)
			var names []string
			for _, item := range out.Items {
				names = append(names, item.Name)
			}
			if !reflect.DeepEqual(names, tc.want) {
				t.Fatalf("got %+v, want %v", out.Items, tc.want)
			}
			if tc.name == "exported types" && (out.Items[0].Kind != CompletionRecord || out.Items[1].Kind != CompletionEnum) {
				t.Fatalf("type completion metadata: %+v", out.Items)
			}
			if tc.name == "record parameter" {
				if out.Items[0].Kind != CompletionField || out.Items[0].Signature != "Int" ||
					out.Items[2].Kind != CompletionMethod || !out.Items[2].HasArguments || out.Items[3].HasArguments {
					t.Fatalf("record completion metadata: %+v", out.Items)
				}
			}
			if tc.name == "local enum" && (out.Items[0].Kind != CompletionEnumMember || out.Items[0].Function) {
				t.Fatalf("enum completion metadata: %+v", out.Items)
			}
			if tc.name == "timestamp signature" && out.Items[0].Signature != "fun Keep(t: dt.Timestamp) dt.Timestamp" {
				t.Fatalf("timestamp completion signature: %+v", out.Items)
			}
			if tc.name == "native alias" && (!out.Items[0].Function || out.Items[0].Signature != "dt.Now() datetime.Timestamp" || out.Items[0].HasArguments) || tc.name == "native arguments" && (!out.Items[0].Function || !strings.HasPrefix(out.Items[0].Signature, "text.Format(") || !out.Items[0].HasArguments) {
				t.Fatalf("native completion metadata: %+v", out.Items)
			}
		})
	}
	if got, err := os.ReadFile(dep); err != nil || !strings.Contains(string(got), "rec Old") {
		t.Fatalf("completion changed saved import: %q %v", got, err)
	}
	// A renamed or invalid imported declaration must never leak stale results.
	src, at := completionCaret(t, header+"    job.|\n}\n")
	for _, invalid := range []string{"pkg models\nrec Widget {", imported + "\nrec Widget { value: Int }", "pkg models\nrec Widget { field: Int, field: Int }\nfun New() Widget { ret 0 }"} {
		if out := Complete(entry, map[string]string{entry: src, dep: invalid}, entry, at); len(out.Items) != 0 {
			t.Errorf("invalid imported record yielded %+v", out.Items)
		}
	}
	// Invalid field/method collisions and duplicate methods are not suggested.
	const broken = `pkg main
rec Point { x: Int, y: Int }
Point::x(self) Int { ret self.x }
Point::Get(self) Int { ret 1 }
Point::Get(self) Int { ret 2 }
fun Main() { let p = Point { x: 1, y: 2 }; p.| }`
	src, at = completionCaret(t, broken)
	out := Complete(entry, map[string]string{entry: src}, entry, at)
	if len(out.Items) != 1 || out.Items[0].Name != "y" {
		t.Fatalf("ambiguous members leaked: %+v", out.Items)
	}
	src, at = completionCaret(t, header+` }
test "all"(state := State) { Println(State.R|) }
`)
	if out := Complete(entry, map[string]string{entry: src, dep: imported}, entry, at); len(out.Items) != 1 || out.Items[0].Name != "Running" {
		t.Fatalf("property test body completion: %+v", out.Items)
	}
	const duplicateChain = `pkg main
rec Child { age: Int }
rec Parent {}
Parent::Get(self) Child { ret Child { age: 1 } }
Parent::Get(self) Child { ret Child { age: 2 } }
fun Main() { let p = Parent {}; p.Get().| }`
	src, at = completionCaret(t, duplicateChain)
	if out := Complete(entry, map[string]string{entry: src}, entry, at); len(out.Items) != 0 {
		t.Fatalf("ambiguous method return proof leaked: %+v", out.Items)
	}
}

func TestCompleteRejectsAmbiguousQualifiedRecordProof(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", "pkg main\nfun Main() {}")
	source(t, root, "one/one.nutria", "pkg one\nrec Job { first: Int }")
	source(t, root, "two/two.nutria", "pkg two\nrec Job { second: Int }")
	const head = `pkg main
import (one as dep, two as dep)
rec Outer { child: dep.Job }
fun Get() dep.Job { ret 0 }
fun Main() {}
fun Check(p: dep.Job, out: Outer) { `
	for _, expr := range []string{"p.|", "Get().|", "out.child.|", "dep.Job { first: 1 }.|", "dep.|"} {
		src, at := completionCaret(t, head+expr+" }")
		if got := Complete(entry, map[string]string{entry: src}, entry, at); len(got.Items) != 0 {
			t.Errorf("%s: ambiguous qualified proof: %+v", expr, got.Items)
		}
	}
}
