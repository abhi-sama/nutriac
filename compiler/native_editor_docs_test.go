package compiler

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeEditorExamples(t *testing.T) {
	count := 0
	for _, pkg := range documentedExports(t) {
		for _, doc := range pkg.Exports {
			if doc.Example == "" {
				continue
			}
			count++
			t.Run(doc.Signature, func(t *testing.T) {
				call, expected, ok := strings.Cut(doc.Example, " // ")
				if !ok {
					t.Fatal("example must include expected output")
				}
				importLine := ""
				if pkg.Path != "builtin" {
					importLine = "import " + pkg.Path + "\n"
				}
				entry := source(t, t.TempDir(), "main.nutria", "pkg main\n"+importLine+"fun Main() { Println("+call+") }\n")
				var out bytes.Buffer
				if err := RunWithOptions(entry, &out, RunOptions{AllowRead: []string{}}); err != nil || out.String() != expected+"\n" {
					t.Fatalf("example got %q, %v, want %q", out.String(), err, expected)
				}
			})
		}
	}
	if count < 8 {
		t.Fatalf("only %d documented examples", count)
	}
}

func TestNativeHoverAndSignatureHelp(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", "pkg main\nfun Main() {}\n")
	header := "pkg main\nimport (io/text as txt, collections/set, enc/json, datetime)\nfun Main() {\n"
	for _, tc := range []struct{ expression, signature, doc string }{
		{"Println(txt.Byte|Len(\"é\"))", "txt.ByteLen(s: String) Int", "txt.ByteLen(\"é\") // 2"},
		{"Println(txt.TryL|oad(\"a\"))", "txt.TryLoad(path: String) Result", "--allow-read=PATH"},
		{"Print|ln(1)", "Println(values...)", "stdout.write"},
		{"let txt = {}\n    txt.Byte|Len(\"a\")", "", ""},
		{"let Len = 1\n    Println(Le|n)", "", ""},
		{"json.DoesNotEx|ist()", "", ""},
	} {
		s, at := completionCaret(t, header+"    "+tc.expression+"\n}\n")
		got := FindFunctionHover(entry, map[string]string{entry: s}, entry, at)
		if tc.signature == "" {
			if got != nil {
				t.Errorf("%s: got %+v", tc.expression, got)
			}
			continue
		}
		if got == nil || !got.Native || got.Signature != tc.signature || !strings.Contains(got.Documentation, tc.doc) {
			t.Errorf("%s: %+v", tc.expression, got)
		}
		if def := FindDefinition(entry, map[string]string{entry: s}, entry, at); def != nil {
			t.Errorf("native source definition: %+v", def)
		}
	}
	for _, tc := range []struct {
		expression, name string
		active           int
	}{
		{"txt.Contains(|)", "txt.Contains", 0},
		{"txt.Contains(\"a,b\", |)", "txt.Contains", 1},
		{"txt.Contains(txt.Lower(|), \"a\")", "txt.Lower", 0},
		{"txt.Contains(txt.Lower(\"A\"), |)", "txt.Contains", 1},
		{"txt.Contains(\"a\", |", "txt.Contains", 1},
		{"txt.Contains(\"a\", \"unfinished|", "txt.Contains", 1},
		{"Println(txt.Contains(\"a\", |", "txt.Contains", 1},
		{"Println(txt.Contains(|)", "txt.Contains", 0},
		{"Println(txt.Contains(\"a\", |)", "txt.Contains", 1},
		{"Println([txt.Contains(\"a\", |])", "txt.Contains", 1},
		{"Println([[txt.Contains(|]])", "txt.Contains", 0},
		{"let xs = [txt.Contains(|]", "txt.Contains", 0},
		{"Println(txt.Contains(|])", "", -1},
		{"Println([txt.Contains(|})", "", -1},
		{"let txt = {}\n    Println([txt.Contains(|])", "", -1},
		{"Println([txt.Contains(|])\n    let broken =", "", -1},
		{"Println(txt.Contains(txt.Lower(|))", "txt.Lower", 0},
		{"txt.Contains(\"a\", \"b\", |\"extra\")", "txt.Contains", -1},
		{"let txt = {}\n    Println(txt.Contains(|)", "", -1},
		{"Println(txt.Contains(|)\n    let broken =", "", -1},
		{"txt.Contains(\n        \"a\",\n        |)", "txt.Contains", 1},
		{"Println([1, 2], (\"x\", 1), |)", "Println", 0},
		{"datetime.Now(|)", "datetime.Now", -1},
		{"set.New(|)", "set.New", -1},
		{"let txt = {}\n    txt.Contains(|)", "", -1},
		{"Println(\"txt.Contains(|\")", "Println", 0},
		{"txt.Contains(\"x\", \"y\")|", "", -1},
		{"// txt.Contains(|", "", -1},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			s, at := completionCaret(t, header+"    "+tc.expression+"\n}\n")
			got := FindNativeSignatureHelp(entry, map[string]string{entry: s}, entry, at)
			if tc.name == "" {
				if got != nil {
					t.Fatalf("unexpected hint %+v", got)
				}
				return
			}
			if got == nil || !strings.HasPrefix(got.Signature, tc.name+"(") || got.ActiveParameter != tc.active {
				t.Fatalf("got %+v, want %s parameter %d", got, tc.name, tc.active)
			}
		})
	}
}

func TestNativeHintsBuildAvailability(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := source(t, root, "main.nutria", "pkg main\nfun Main() {}\n")
	for _, tc := range []struct {
		expression string
		want       string
		available  bool
	}{
		{"json.Dec|", "Decode", typedJSONEnabled},
		{"json.TryQuery|", "TryQuery", jpDocs != ""},
	} {
		src, at := completionCaret(t, "pkg main\nimport enc/json\nfun Main() { "+tc.expression+" }\n")
		got := Complete(entry, map[string]string{entry: src}, entry, at)
		found := false
		for _, c := range got.Items {
			if c.Name == tc.want {
				found = true
			}
		}
		if found != tc.available {
			t.Fatalf("%s: %+v, available %v", tc.want, got, tc.available)
		}
	}
	src, at := completionCaret(t, "pkg main\nimport enc/json\nfun Main() { json.Decode(| }\n")
	hint := FindNativeSignatureHelp(entry, map[string]string{entry: src}, entry, at)
	if (hint != nil) != typedJSONEnabled {
		t.Fatalf("typed JSON hint availability: %+v", hint)
	}
	src, at = completionCaret(t, "pkg main\nimport (io/text as txt, math as txt)\nfun Main() { txt.Contains(|) }\n")
	if hint := FindNativeSignatureHelp(entry, map[string]string{entry: src}, entry, at); hint != nil {
		t.Fatalf("ambiguous alias: %+v", hint)
	}
}
