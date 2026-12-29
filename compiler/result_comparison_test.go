package compiler

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const resultComparisonPrelude = `pkg main
import (core/result, datetime, math, strconv)
fun Identity(x) { return x }
fun Parse(s: String) Result { return strconv.TryParseInt(s) }
fun Main() {
`

// Run in the interpreter and, where it is built in, the bytecode VM.
func runResultComparison(t *testing.T, entry string, check func(string, error)) {
	t.Helper()
	for _, vm := range []bool{false, true} {
		if vm && !ExperimentalVMAvailable {
			continue
		}
		var out bytes.Buffer
		err := RunWithOptions(entry, &out, RunOptions{ExperimentalBytecode: vm})
		check(out.String(), err)
	}
}

func TestResultComparisonIsDiagnosed(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		op         string // the marked operator
		static     bool   // --check proves it too
	}{
		{"ok and payload", `Println(strconv.TryParseInt("42") == 42)`, "==", true},
		{"err and null", `Println(strconv.TryParseInt("x") == null)`, "==", true},
		{"not equal", `Println(strconv.TryParseInt("42") != 42)`, "!=", true},
		{"reversed", `Println(42 == strconv.TryParseInt("42"))`, "==", true},
		{"reversed err", `Println(null != strconv.TryParseInt("x"))`, "!=", true},
		{"two Results", `Println(math.TryAbs(1) == math.TryAbs(1))`, "==", true},
		{"list operand", `Println(math.TryAbs(1) == [1])`, "==", true},
		{"constructed", `Println(result.Success(null) == null)`, "==", true},
		{"datetime", `Println(datetime.TryParse("x") == null)`, "==", true},
		{"contract", `Println(Parse("1") == 1)`, "==", true},
		{"local", `let r = Parse("1"); Println(r == 1)`, "==", true},
		{"condition", `if strconv.TryParseInt("1") == 1 { Println("one") }`, "==", true},
		{"unknown callee", `Println(Identity(Parse("1")) == 1)`, "==", false},
		{"alias", `let f = strconv.TryParseInt; Println(f("1") == 1)`, "==", false},
		{"possible reassignment", `let r = 1; if Identity(true) { r = Parse("1") }; Println(r == 1)`, "==", false},
		{"list item", `Println(null in [Identity(Parse("x"))])`, "in", false},
		{"result needle", `Println(Parse("x") !in [null])`, "!in", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := "    " + tc.body
			entry := source(t, t.TempDir(), "main.nutria", resultComparisonPrelude+line+"\n}\n")
			assert := func(d *token.Diagnostic) {
				t.Helper()
				start := strings.LastIndex(line, " "+tc.op+" ") + 2
				if d.Code != token.ResultComparison || d.At.Line != 6 || d.At.Column != start ||
					!strings.Contains(d.Hint, "match") || len(d.Hint) > 100 {
					t.Fatalf("wrong diagnostic: %+v, want column %d", d, start)
				}
				if op := tc.op; op != "in" && op != "!in" && (d.Message != "a Result does not support "+op ||
					d.Range != token.Span{6, int32(start), 6, int32(start + len(op))}) {
					t.Fatalf("wrong diagnostic: %+v", d)
				}
			}
			ds := Check(entry, nil).Diagnostics
			if tc.static != (len(ds) == 1) || len(ds) > 1 {
				t.Fatalf("check: %v", ds)
			}
			if tc.static {
				assert(ds[0])
			}
			runResultComparison(t, entry, func(out string, err error) {
				var d *token.Diagnostic
				if !errors.As(err, &d) || out != "" {
					t.Fatalf("got %q, %v", out, err)
				}
				assert(d)
			})
		})
	}
}

func TestResultComparisonAllowsPayloads(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", resultComparisonPrelude+`
    let r = Parse("42")
    Println(result.Value(r) == 42, result.Ok(r) != false, result.Code(Parse("x")) == "invalid_integer")
    r = 42
    Println(r == 42)
    match Parse("7") {
        ok(n) { Println(n == 7) }
        err(_, _) { Println("unexpected") }
    }
    Println(datetime.Compare(datetime.Parse("2026-01-01T00:00:00Z"), datetime.Parse("2026-01-01T00:00:00Z")) == 0)
}
`)
	if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
		t.Fatal(ds)
	}
	runResultComparison(t, entry, func(out string, err error) {
		if err != nil || out != "true true true\ntrue\ntrue\ntrue\n" {
			t.Fatalf("got %q, %v", out, err)
		}
	})
}

// A name that merely looks like the standard function proves nothing.
func TestResultComparisonCheckIgnoresLookalikes(t *testing.T) {
	root := t.TempDir()
	source(t, root, "lib/lib.nutria", "pkg lib\nfun TryParseInt(s: String) { return 42 }\n")
	entry := source(t, root, "main.nutria", `pkg main
import lib as strconv
fun TryLoad() { return null }
fun Main() { Println(strconv.TryParseInt("42") == 42, TryLoad() == null) }
`)
	if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
		t.Fatal(ds)
	}
	if err := Run(entry, io.Discard); err != nil {
		t.Fatal(err)
	}
}

// Every documented Result, and nothing else, is proven to be one.
func TestResultReturnProofMatchesDocumentation(t *testing.T) {
	var imports strings.Builder
	for _, standard := range standardPackages {
		imports.WriteString("import " + standard.path + "\n")
	}
	results := 0
	for _, pkg := range documentedExports(t) {
		for _, export := range pkg.Exports {
			name := strings.TrimSpace(strings.SplitN(export.Signature, "(", 2)[0])
			if export.Kind != "function" || strings.HasPrefix(name, "test.") {
				continue
			}
			call := name + "(" + strings.ReplaceAll(docCalls[name], "\n", ", ") + ")"
			entry := source(t, t.TempDir(), "main.nutria", "pkg main\n"+imports.String()+"fun Main() { Println("+call+" == null) }\n")
			found := false
			for _, d := range Check(entry, nil).Diagnostics {
				found = found || d.Code == token.ResultComparison
			}
			if want := strings.HasSuffix(export.Signature, " Result"); found != want {
				t.Errorf("%s: proven Result is %v, want %v", export.Signature, found, want)
			} else if want {
				results++
			}
		}
	}
	if results < 15 {
		t.Errorf("only %d documented Results", results)
	}
}

// Knowing that a call returns a Result also proves these runtime failures.
func TestResultReturnProofChecksContracts(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import strconv
fun Need(n: Int) { Println(n) }
fun Give() Int { return strconv.TryParseInt("1") }
fun Keep() Result { return strconv.TryParseInt("1") }
fun Main() {
    Need(strconv.TryParseInt("1"))
    let _ = Keep()
}
`)
	ds := Check(entry, nil).Diagnostics
	if len(ds) != 2 || ds[0].Code != token.ReturnContractMismatch || ds[0].At.Line != 4 ||
		ds[1].Code != token.ContractMismatch || ds[1].At.Line != 7 {
		t.Fatalf("got %v", ds)
	}
	var d *token.Diagnostic
	if err := Run(entry, io.Discard); !errors.As(err, &d) || d.Code != token.ContractMismatch || d.At.Line != 7 {
		t.Fatalf("got %v", d)
	}
}
