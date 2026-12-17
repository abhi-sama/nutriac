package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func source(t *testing.T, root, name, body string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestExamples(t *testing.T) {
	cases := map[string]string{
		"log_sampling":        "INFO request GET /items 200\nWARN cache miss item=24\nINFO request POST /items 201\nWARN request GET /items/99 404\nINFO queue job=102 finished\n",
		"stream_word_counts":  "{\"café\":2,\"tea\":3}\n",
		"text_word_frequency": "of 3\nwas 2\nabout 1\nage 1\nan 1\nbienvenu 1\nbishop 1\ncharles 1\nd 1\nfive 1\n",
		"list_preview":        "{\"preview\":[{\"count\":3,\"word\":\"tea\"},{\"count\":2,\"word\":\"café\"},{\"count\":2,\"word\":\"coffee\"},{\"omitted\":1}],\"rows\":4}\n",
		"gcd":                 "6\n21\n1\n24\n6\n0\n",
		"hello":               "Hello, Nutria!\n",
		"hello_world":         "Hello, world!\n",
		"if_else":             "You are an adult!\n",
		"loop_range":          "1 2 3 4 5 6 7 8 9 10\n",
		"word_frequency":      "tea 3\ncoffee 2\ncafé 2\nwater 1\n",
		"sales_report":        "{\"orders\":3,\"total_cents\":1999}\n",
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Run(filepath.Join("..", "examples", name, "main.nutria"), &out); err != nil {
				t.Fatal(err)
			}
			if got := out.String(); got != want {
				t.Errorf("output %q, want %q", got, want)
			}
		})
	}
}
func TestSemantics(t *testing.T) {
	root := t.TempDir()
	path := source(t, root, "main.nutria", "pkg main\n"+
		"fun Main() {\n"+
		"  let x = 10\n  let total = 0\n  for entry := 5..1..-2 { total = total + entry }\n"+
		"  if false && (1 / 0 == 0) { Println(\"unreachable\") }\n"+
		"  Println(x, total, Local())\n"+
		"  for i, item := [\"α\", \"β\"] { Println(i, item) }\n"+
		"  for k, v := {\"b\": 2, \"a\": 1} { Println(k, v) }\n"+
		"  for v := {\"x\", \"y\", \"x\"} { Print(v) }\n"+
		"  Println()\n  Println(\"漢字\"[1], Len(\"漢字\"), 1.5 + 2.5, -9223372036854775808)\n"+
		"}\nfun Local() { let x = 1; ret x }\n")
	var out bytes.Buffer
	if err := Run(path, &out); err != nil {
		t.Fatal(err)
	}
	want := "10 9 1\n0 α\n1 β\nb 2\na 1\nxy\n字 2 4 -9223372036854775808\n"
	if out.String() != want {
		t.Fatalf("got %q want %q", out.String(), want)
	}
}
func TestDiagnostics(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"malformed", "pkg main\nfun Main( {\n", ":2:11: expected identifier"},
		{"newline", "pkg main\nfun Main() { let x = 1 x = 2 }", "expected a newline or semicolon"},
		{"name", "pkg main\nfun Main() { Print(missing) }", ":2:20: undefined name missing"},
		{"boolean", "pkg main\nfun Main() { if 1 { Print(1) } }", "expected boolean"},
		{"bounds", "pkg main\nfun Main() { Print([1][1]) }", "out of bounds"},
		{"missing key", "pkg main\nfun Main() { Print({\"a\": 1}[\"b\"]) }", "missing dictionary key"},
		{"duplicate key", "pkg main\nfun Main() { Print({\"a\": 1, \"a\": 2}) }", "duplicate dictionary key"},
		{"mixed arithmetic", "pkg main\nfun Main() { Print(1 + 2.5) }", "integer and float"},
		{"zero step", "pkg main\nfun Main() { for i := 1..4..0 { Print(i) } }", "range step"},
		{"wrong step", "pkg main\nfun Main() { for i := 4..1..1 { Print(i) } }", "range step"},
		{"overflow", "pkg main\nfun Main() { Print(9223372036854775807 + 1) }", "integer overflow"},
		{"divide zero", "pkg main\nfun Main() { Print(3 / 0) }", "division by zero"},
		{"literal overflow", "pkg main\nfun Main() { Print(9223372036854775808) }", "integer literal is out of range"},
		{"function arity", "pkg main\nfun Main() { f() }\nfun f(x) { ret x }", "expects 1 arguments"},
		{"no entry", "pkg main\nfun other() {}", "exactly one Main"},
		{"bad entry", "pkg main\nfun Main(x) {}", "Main must take no arguments"},
		{"reserved", "pkg main\npub fun Main() {}", "expected fun, found pub"},
		{"unterminated string", "pkg main\nfun Main() { Print(\"test) }", "unterminated string"},
		{"unclosed comment", "pkg main\n/* comment", "unterminated block comment"},
		{"recursion", "pkg main\nfun Main() { Main() }", "call depth limit exceeded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", tc.body)
			err := Run(path, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want %q", err, tc.want)
			}
		})
	}
}
func TestPackageBoundaries(t *testing.T) {
	tests := []struct {
		name, main string
		files      map[string]string
		want       string
	}{
		{"cycle", "pkg main\nimport helper\nfun Main() {}", map[string]string{
			"helper/lib.nutria": "pkg helper\nimport other\nfun F() {}",
			"other/lib.nutria":  "pkg other\nimport helper\nfun F() {}"}, "import cycle"},
		{"private", "pkg main\nimport helper\nfun Main() { helper.private() }", map[string]string{
			"helper/lib.nutria": "pkg helper\nfun private() {}"}, "not exported"},
		{"duplicate entry", "pkg main\nfun Main() {}", map[string]string{"other.nutria": "pkg main\nfun Main() {}"}, "duplicate function Main"},
		{"mixed package", "pkg main\nfun Main() {}", map[string]string{"other.nutria": "pkg other\nfun F() {}"}, "inconsistent package names"},
		{"escape", "pkg main\nimport \"../elsewhere\" as x\nfun Main() {}", nil, "must not contain"},
		{"file-scoped alias", "pkg main\nimport helper\nfun Main() { F() }", map[string]string{
			"other.nutria": "pkg main\nfun F() { helper.F() }", "helper/lib.nutria": "pkg helper\nfun F() {}"}, "undefined name helper"},
		{"json duplicate", "pkg main\nimport enc/json\nfun Main() { json.Load(\"x.json\") }", map[string]string{"x.json": "{\"a\":1,\"a\":2}"}, "duplicate JSON object key"},
		{"json path", "pkg main\nimport enc/json\nfun Main() { json.Load(\"../x.json\") }", nil, "must not contain"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := source(t, root, "main.nutria", tc.main)
			for name, text := range tc.files {
				source(t, root, name, text)
			}
			err := Run(path, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want %q", err, tc.want)
			}
		})
	}
}
func TestJSONLoadRejectsSymlinkOutsideRoot(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	target := source(t, other, "data.json", "{}")
	if err := os.Symlink(target, filepath.Join(root, "link.json")); err != nil {
		t.Skip(err)
	}
	path := source(t, root, "main.nutria", "pkg main\nimport enc/json\nfun Main() { json.Load(\"link.json\") }")
	if err := Run(path, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "escapes the program directory") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCanonicalPackageDoesNotConsumeNushellFiles(t *testing.T) {
	root := t.TempDir()
	path := source(t, root, "main.nutria", "pkg main\nfun Main() { Println(\"canonical\") }")
	source(t, root, "tool.nu", "def greet [] { echo hello }")
	var out bytes.Buffer
	if err := Run(path, &out); err != nil || out.String() != "canonical\n" {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}
func TestExplicitLegacyEntry(t *testing.T) {
	path := source(t, t.TempDir(), "main.nu", "pkg main\nfun Main() { Println(\"legacy\") }")
	var out bytes.Buffer
	if err := Run(path, &out); err != nil || out.String() != "legacy\n" {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}

func TestDictionaryAliasUpdatesAndFallback(t *testing.T) {
	path := source(t, t.TempDir(), "main.nutria", `pkg main
import (collections/dict, enc/json)
fun Main() {
  let a = {"z": null, "q": false, "x": 0}
  let b = a
  Edit(b)
  Println(dict.Get(a, "z", 9), dict.Get(a, "q", 9), dict.Get(a, "x", 9), dict.Get(a, "absent", 9))
  for k, v := a {
    Println(k, v)
    if k == "z" { b["q"] = 7 }
  }
  a["after"] = 8
  Println(json.Dumps(a))
  Println(dict.Get({true: 2, 1: 3, "1": 4}, true, 9))
  (holder(a))[index()] = next()
  Println(b["final"])
}
fun Edit(d) {
  d["fresh"] = 1
  d["fresh"] = 2
  for k := d { d["fresh"] = 3; ret }
}
fun holder(x) { Println("receiver"); ret x }
fun index() { Println("key"); ret "final" }
fun next() { Println("value"); ret 11 }
`)
	var out bytes.Buffer
	err := Run(path, &out)
	want := "null false 0 9\nz null\nq 7\nx 0\nfresh 3\n{\"after\":8,\"fresh\":3,\"q\":7,\"x\":0,\"z\":null}\n2\nreceiver\nkey\nvalue\n11\n"
	if err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestDictionaryAssignmentDiagnostics(t *testing.T) {
	for _, tc := range []struct{ name, body, suffix, want string }{
		{"alias insertion while iterating", `let d = {"start": 0}; let a = d; for k := d { Insert(a) }`, `fun Insert(d) { d["other"] = 1 }`, "cannot insert a new dictionary key during iteration"},
		{"nested iteration retains outer guard", `let d = {"start": 0}; for k := d { for i := d { d[i] = 1 }; d["other"] = 2 }`, "", "cannot insert a new dictionary key during iteration"},
		{"set target", `let a = {"x"}; a["x"] = 1`, "", "indexed assignment requires a list or dictionary, got set"},
		{"string target", `let a = "x"; a[0] = "y"`, "", "indexed assignment requires a list or dictionary, got string"},
		{"invalid target", `Len({}) = 1`, "", "assignment target must be a name or indexed list or dictionary"},
		{"invalid key", `let a = {}; a[[]] = 1`, "", "dictionary keys and set elements must be strings, integers, or booleans"},
		{"strict read", `let a = {}; a["b"] = 1; Print(a["missing"])`, "", "missing dictionary key"},
		{"fallback arity", `dict.Get({}, "x")`, "", "dict.Get expects a dictionary, key, and fallback"},
		{"fallback receiver", `dict.Get({"x"}, "x", 1)`, "", "dict.Get expects a dictionary, got set"},
		{"fallback eager", `dict.Get({"x": 1}, "x", missing)`, "", "undefined name missing"},
		{"cyclic JSON output remains bounded", `let d = {}; d["self"] = d; json.Dumps(d)`, "", "cannot encode cyclic collection as JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := source(t, t.TempDir(), "main.nutria", "pkg main\nimport (collections/dict, enc/json)\nfun Main() { "+tc.body+" }\n"+tc.suffix)
			if err := Run(path, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want %q", err, tc.want)
			}
		})
	}
}

func TestWordFrequency1001DistinctWords(t *testing.T) {
	root := t.TempDir()
	program, err := os.ReadFile(filepath.Join("..", "examples", "word_frequency", "main.nutria"))
	if err != nil {
		t.Fatal(err)
	}
	path := source(t, root, "main.nutria", string(program))
	words := make([]string, 1001)
	var want strings.Builder
	for i := range words {
		words[i] = fmt.Sprintf("%c%c%c", 'a'+i/(26*26), 'a'+i/26%26, 'a'+i%26)
		fmt.Fprintln(&want, words[i], 1)
	}
	data, err := json.Marshal(words)
	if err != nil || len(data) != 6007 {
		t.Fatalf("unexpected fixture: %d bytes, %v", len(data), err)
	}
	source(t, root, "words.json", string(data))
	var out bytes.Buffer
	if err := Run(path, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != want.String() {
		t.Fatalf("word counts did not match; got %d output bytes", out.Len())
	}
}
