package compiler

import (
	"fmt"
	"github.com/nutria-lang/nutriac/token"
	"runtime"
	"strings"
	"testing"
)

// Exercise the independently existing runtime against every documented
// descriptor. The fixture includes every import, but never executes in Check.
func TestNativeArgumentRules(t *testing.T) {
	t.Setenv("NUTRIA_DOC_TEST", "set")
	var imports strings.Builder
	for _, pkg := range standardPackages {
		imports.WriteString("import " + pkg.path + "\n")
	}
	check := func(t *testing.T, name string, args []string) []*token.Diagnostic {
		t.Helper()
		call := name + "(" + strings.Join(args, ", ") + ")"
		body := "fun Main() { let _ = " + call + " }"
		if strings.HasPrefix(name, "test.") {
			body = "fun Main() {}\ntest \"call\" { " + call + " }"
		}
		entry := source(t, t.TempDir(), "main.nutria", "pkg main\n"+imports.String()+body+"\n")
		return CheckWithOptions(entry, nil, CheckOptions{Tests: true}).Diagnostics
	}
	for _, pkg := range documentedExports(t) {
		for _, export := range pkg.Exports {
			if export.Kind != "function" {
				if export.Arguments != nil {
					t.Errorf("type %s has argument rules", export.Name)
				}
				continue
			}
			name := export.Name
			if pkg.Name != "" {
				name = pkg.Name + "." + name
			}
			t.Run(name, func(t *testing.T) {
				r := export.Arguments
				if r == nil || r.MinArgs < 0 || r.MaxArgs >= 0 && r.MaxArgs < r.MinArgs || len(r.Alternatives) == 0 {
					t.Fatalf("invalid rules: %+v", r)
				}
				var args []string
				if listed := docCalls[name]; listed != "" {
					args = strings.Split(listed, "\n")
				}
				if ds := check(t, name, args); len(ds) != 0 {
					t.Fatalf("valid args: %v", ds)
				}
				compare := func(bad []string) {
					t.Helper()
					ds := check(t, name, bad)
					// WASM hosts deny clock, network, env and stdin grants before
					// argument validation can run. Still check the guest's exact
					// preflight result; native runs independently check runtime parity.
					if runtime.GOARCH == "wasm" && (export.Grant != "" || name == "text.WordCounts") {
						if len(ds) != 1 {
							t.Errorf("%v: checker %v", bad, ds)
						}
						return
					}
					observed := runDocCall(t, export, name, "", bad, export.Grant)
					if observed == nil || len(ds) != 1 || ds[0].Code != observed.Code {
						t.Errorf("%v: checker %v runtime %v", bad, ds, observed)
					}
				}
				if r.MinArgs > 0 {
					compare(args[:r.MinArgs-1])
				}
				if r.MaxArgs >= 0 {
					compare(append(append([]string(nil), args...), "1"))
				}
				for _, form := range r.Alternatives {
					if r.MaxArgs >= 0 && len(form) != r.MaxArgs || r.MaxArgs < 0 && len(form) != r.MinArgs+1 {
						t.Fatalf("mismatched form: %+v", r)
					}
				}
				for i := range args {
					// Choose a literal that every alternative excludes.
					for _, value := range []struct{ kind, literal string }{{"null", "null"}, {"List", "[1]"}, {"Bool", "true"}, {"String", "\"x\""}, {"Int", "1"}, {"Float", "1.0"}} {
						rejected := true
						for _, form := range r.Alternatives {
							k := i
							if k >= len(form) {
								k = len(form) - 1
							}
							if k < 0 || form[k] == nil {
								rejected = false
								break
							}
							for _, kind := range form[k] {
								if kind == value.kind {
									rejected = false
								}
							}
						}
						if rejected {
							bad := append([]string(nil), args...)
							bad[i] = value.literal
							compare(bad)
							break
						}
					}
				}
			})
		}
	}
}

func TestProvenArgumentChecks(t *testing.T) {
	cases := []struct{ name, body, code, marked string }{
		{"literal", `fun F(x: Int) {}
fun Main() { F("wrong") }`, token.ContractMismatch, `"wrong"`},
		{"local", `fun Main() { let x = "wrong"; let y = x; math.Abs(y) }`, "N3003", "y"},
		{"mixed numbers", `fun Main() { math.Min(1, 2.0) }`, "N3003", "2.0"},
		{"return contract", `fun F() String { return "x" }; fun Main() { math.Abs(F()) }`, "N3003", "F()"},
		{"unused body", `fun Unused() { text.Split("x") }; fun Main() {}`, "N3010", "("},
		{"method contract", `record R { n: Int }
fun R::Use(self, x: Int) {}
fun Main() { let r = R { n: 2 }; r.Use("x") }`, token.ContractMismatch, `"x"`},
		{"record field", `record R { n: String }
fun Main() { let r = R { n: "x" }; math.Abs(r.n) }`, "N3003", "r.n"},
		{"unknown param", `fun F(x) { math.Abs(x) }; fun Main() { F(1) }`, "", ""},
		{"assignment invalidation", `fun Main() { let x = "x"; x = 1; math.Abs(x) }`, "", ""},
		{"branch invalidation", `fun F(b: Bool) { let x = "x"; if b { x = 1 }; math.Abs(x) }; fun Main() { F(true) }`, "", ""},
		{"loop invalidation", `fun Main() { let x = 1; for i := 0..<2 { text.Lower(x); x = "x" } }`, "", ""},
		{"shadowed builtin", `fun Len(x: Int) {}; fun Main() { Len(2) }`, "", ""},
		{"unknown alias", `fun Main() { let f = math.Abs; f("x") }`, "", ""},
		{"optional", `fun Main() { let _ = text.WordCounts(text.StdinLines()) }`, "", ""},
		{"variadic", `fun Main() { Println(1, "a", null) }`, "", ""},
		{"code point count", `fun Main() { text.CodePoint("ab") }`, token.InvalidCodePoint, `"ab"`},
		{"negative code point", `fun Main() { text.FromCodePoint(-1) }`, token.InvalidCodePoint, "-1"},
		{"recoverable code point", `fun Main() { let _ = text.TryFromCodePoint(-1) }`, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Single-line functions are separated by newlines in the grammar.
			body := strings.ReplaceAll(tc.body, "; fun ", "\nfun ")
			src := "pkg main\nimport math\nimport io/text\n" + body + "\n"
			entry := source(t, t.TempDir(), "main.nutria", src)
			ds := Check(entry, nil).Diagnostics
			if tc.code == "" {
				if len(ds) != 0 {
					t.Fatal(ds)
				}
				return
			}
			if len(ds) != 1 || ds[0].Code != tc.code {
				t.Fatalf("want %s, got %v", tc.code, ds)
			}
			d := ds[0]
			lines := strings.Split(src, "\n")
			span := d.Range
			if !span.Valid() || span[0] != span[2] {
				t.Fatal(d)
			}
			line := []rune(lines[span[0]-1])
			if got := string(line[span[1]-1 : span[3]-1]); got != tc.marked {
				t.Fatal(fmt.Sprintf("span %v: got %q, want %q", span, got, tc.marked))
			}
		})
	}
}
