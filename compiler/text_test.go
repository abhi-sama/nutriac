package compiler

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

const textImports = "pkg main\nimport (io/text, enc/json)\n"

func TestTextLoadWordsPreserveCaseAndMarks(t *testing.T) {
	root := t.TempDir()
	source(t, root, "fixture.txt", "\u0301 Café CAFE\u0301; naïve 日本語 42 don't co-op CAFÉ\r\n")
	entry := source(t, root, "main.nutria", textImports+`fun Main() {
  let raw = text.Load("fixture.txt")
  Println(json.Dumps(text.Words(raw)))
  Println(json.Dumps(text.Words(text.Lower(raw))))
  Println(json.Dumps(text.Words("123?!")))
}`)
	var out bytes.Buffer
	want := "[\"Café\",\"CAFE\u0301\",\"naïve\",\"日本語\",\"don\",\"t\",\"co\",\"op\",\"CAFÉ\"]\n" +
		"[\"café\",\"cafe\u0301\",\"naïve\",\"日本語\",\"don\",\"t\",\"co\",\"op\",\"café\"]\n[]\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("got %q, %v; want %q", out.String(), err, want)
	}
}

func TestTextInputFailures(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"missing", `text.Load("missing.txt")`, "file not found"},
		{"invalid UTF-8", `text.Load("bad.txt")`, "text input must be valid UTF-8"},
		{"size limit", `text.Load("large.txt")`, "file exceeds 1048576 byte limit"},
		{"execution budget", `for i := 1..900000 {}; text.Words(text.Load("budget.txt"))`, "execution step limit exceeded"},
		{"path traversal", `text.Load("../secret.txt")`, "must not contain"},
		{"path type", `text.Load(1)`, "text.Load expects a string path"},
		{"words type", `text.Words([])`, "text.Words expects a string"},
		{"lower arity", `text.Lower()`, "text.Lower expects one string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			switch tc.name {
			case "invalid UTF-8":
				source(t, root, "bad.txt", string([]byte{0xff}))
			case "size limit":
				source(t, root, "large.txt", strings.Repeat("a", sourceLimit+1))
			case "execution budget":
				source(t, root, "budget.txt", strings.Repeat("a", 110000))
			}
			entry := source(t, root, "main.nutria", textImports+"fun Main() { "+tc.body+"; Println(\"not reached\") }")
			var out bytes.Buffer
			err := Run(entry, &out)
			if err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
				t.Fatalf("got %q, %v; want %q and no output", out.String(), err, tc.want)
			}
		})
	}
}

func TestTextLoadUsesSameSymlinkBoundaryAsJSON(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	source(t, other, "outside.txt", "outside")
	if err := os.Symlink(other, filepath.Join(root, "external")); err != nil {
		t.Skip(err)
	}
	entry := source(t, root, "main.nutria", textImports+`fun Main() { Println(text.Load("external/outside.txt")) }`)
	var out bytes.Buffer
	err := Run(entry, &out)
	if err == nil || !strings.Contains(err.Error(), "escapes the program directory") || out.Len() != 0 {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}

func TestTextCodePointConversions(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
	import (io/text, core/result, core/test)

	test "code points" {
    	for cp := [65, 233, 128512, 0, 65533, 888, 64976, 1114111] {
        	let ch = text.FromCodePoint(cp)
        	test.Equal(Len(ch), 1)
        	test.Equal(text.CodePoint(ch), cp)
        	test.Equal(result.Value(text.TryCodePoint(ch)), cp)
        	test.Equal(result.Value(text.TryFromCodePoint(cp)), ch)
    	}

    	test.Equal(text.FromCodePoint(0), "\x00")
    	test.Equal(text.FromCodePoint(233), "\u00e9")
    	test.Equal(text.CodePoint("\uFFFD"), 65533)
    	test.ExpectError(text.TryCodePoint(""), "invalid_code_point_count")
    	test.ExpectError(text.TryCodePoint("e\u0301"), "invalid_code_point_count")

    	for cp := [-1, 55296, 57343, 1114112, 4294967361] {
        	test.ExpectError(text.TryFromCodePoint(cp), "invalid_code_point")
    	}
	}
	`)
	if err := RunTest(entry, "code points", io.Discard); err != nil {
		t.Fatal(err)
	}
}

// Both static preflight and runtime diagnostics use the actual offending source
// argument, not the call's opening parenthesis. Include aliased native calls
// and nested evaluation; the tree evaluator also supplies the fallback path
// in accelerated builds.
func TestTextCodePointArgumentSpans(t *testing.T) {
	for _, tc := range []struct {
		name, body, marked, code string
		check                    bool
	}{
		{"empty", `text.CodePoint("")`, `""`, token.InvalidCodePoint, true},
		{"decomposed", `text.CodePoint("e\u0301")`, `"e\u0301"`, token.InvalidCodePoint, true},
		{"surrogate", `text.FromCodePoint(55296)`, "55296", token.InvalidCodePoint, true},
		{"max int", `text.FromCodePoint(9223372036854775807)`, "9223372036854775807", token.InvalidCodePoint, true},
		{"min int", `text.FromCodePoint(-9223372036854775808)`, "-9223372036854775808", token.InvalidCodePoint, true},
		{"large wrap", `text.FromCodePoint(4294967361)`, "4294967361", token.InvalidCodePoint, true},
		{"dynamic type", `let bad = Identity(1); let _ = text.TryCodePoint(bad)`, "bad", token.InvalidCodePoint, false},
		{"dynamic scalar", `text.FromCodePoint(Identity(-1))`, "Identity(-1)", token.InvalidCodePoint, false},
		{"alias", `let f = text.CodePoint; f(Identity("ab"))`, `Identity("ab")`, token.InvalidCodePoint, false},
		{"try wrong kind", `let _ = text.TryFromCodePoint("x")`, `"x"`, token.InvalidCodePoint, true},
		{"wrong count", `let _ = text.TryCodePoint()`, "(", token.ArgumentCount, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "pkg main\nimport io/text\nfun Identity(x) { return x }\nfun Main() { " + tc.body + " }\n"
			entry := source(t, t.TempDir(), "main.nutria", src)
			assert := func(d *token.Diagnostic) {
				t.Helper()
				if d == nil || d.Code != tc.code || !d.Range.Valid() || d.Range[0] != d.Range[2] {
					t.Fatalf("wrong diagnostic: %+v", d)
				}
				line := []rune(strings.Split(src, "\n")[d.Range[0]-1])
				got := string(line[d.Range[1]-1 : d.Range[3]-1])
				if got != tc.marked {
					t.Fatalf("span %v: got %q, want %q", d.Range, got, tc.marked)
				}
			}
			ds := Check(entry, nil).Diagnostics
			if tc.check {
				if len(ds) != 1 {
					t.Fatal(ds)
				}
				assert(ds[0])
			} else if len(ds) != 0 {
				t.Fatal(ds)
			}
			for _, vm := range []bool{false, true} {
				if vm && !ExperimentalVMAvailable {
					continue
				}
				err := RunWithOptions(entry, io.Discard, RunOptions{ExperimentalBytecode: vm})
				d, ok := err.(*token.Diagnostic)
				if !ok {
					t.Fatalf("runtime (VM=%t): %v", vm, err)
				}
				assert(d)
			}
		})
	}
}

func TestTextCodePointLiteralRecoveryAndBoundary(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import (io/text, core/result)
fun Main() {
    Println(text.CodePoint("\uFFFD"), text.CodePoint("\x00"), text.FromCodePoint(+65), text.CodePoint(text.FromCodePoint(-0)))
    Println(result.Code(text.TryCodePoint("")), result.Code(text.TryFromCodePoint(-9223372036854775808)))
}`)
	if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
		t.Fatal(ds)
	}
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "65533 0 A 0\ninvalid_code_point_count invalid_code_point\n" {
		t.Fatalf("got %q, %v", out.String(), err)
	}
}

func TestTextCodePointBudgetAndCancel(t *testing.T) {
	at := token.Pos{File: "fixture", Line: 1, Column: 1}
	for _, name := range []string{"CodePoint", "TryCodePoint", "FromCodePoint", "TryFromCodePoint"} {
		t.Run(name, func(t *testing.T) {
			fn := textModule().native[name]
			var value any = "A"
			if strings.Contains(name, "From") {
				value = int64(65)
			}
			m := &machine{}
			_ = fn(m, at, []any{value})
			if m.steps != 1 {
				t.Fatalf("steps=%d", m.steps)
			}
			m = &machine{stepBudgetDelta: -DefaultRunSteps}
			_, failure := captureLeafEval(func() any { return fn(m, at, []any{value}) })
			d, ok := failure.(*token.Diagnostic)
			if !ok || d.Code != token.StepLimit || m.steps != 0 {
				t.Fatalf("step boundary %v, steps=%d", failure, m.steps)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			m = &machine{embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
			_, failure = captureLeafEval(func() any { return fn(m, at, []any{value}) })
			if e, ok := failure.(embeddedCancellation); !ok || e.err != context.Canceled || m.steps != 0 {
				t.Fatalf("cancellation %v, steps=%d", failure, m.steps)
			}
		})
	}
	for _, s := range []string{"", "ab", "e\u0301", string([]byte{0xff}), strings.Repeat("a", sourceLimit)} {
		if _, ok := singleTextScalar(s); ok {
			t.Fatal("invalid scalar accepted")
		}
	}
}

func TestTextCodePointREPLAlias(t *testing.T) {
	var out bytes.Buffer
	r, err := NewREPL(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"import io/text", "let cp = text.CodePoint"} {
		if err := r.Eval(line); err != nil {
			t.Fatal(err)
		}
	}
	const bad = `cp("ab")`
	err = r.Eval(bad)
	d, ok := err.(*token.Diagnostic)
	if !ok || d.Code != token.InvalidCodePoint || !d.Range.Valid() || d.SourceLine != bad || bad[d.Range[1]-1:d.Range[3]-1] != `"ab"` {
		t.Fatalf("REPL diagnostic: %+v", err)
	}
	if err := r.Eval(`cp("A")`); err != nil || out.String() != "65\n" {
		t.Fatalf("REPL output %q, err %v", out.String(), err)
	}
}

func TestTextCodePointParallelParity(t *testing.T) {
	if !parallelExperimentEnabled {
		t.Skip("collection transforms are not included in the isolated typed-loop profile")
	}
	for _, name := range []string{"Map", "ParallelMap"} {
		t.Run(name, func(t *testing.T) {
			body := `pkg main
import (io/text,collections/list)
fun Convert(ch) { return text.CodePoint(ch) }
fun Main() {
    let xs = []
    for i := 1..4096 { list.Append(xs,"A") }
    let values = list.` + name + `(xs,Convert)
    Println(Len(values),values[0],values[4095])
}`
			root := t.TempDir()
			entry := source(t, root, "main.nutria", body)
			var out bytes.Buffer
			if err := Run(entry, &out); err != nil || out.String() != "4096 65 65\n" {
				t.Fatalf("%q, %v", out.String(), err)
			}
			bad := strings.Replace(body, "    let values", `    xs[20] = "ab"`+"\n    let values", 1)
			entry = source(t, root, "main.nutria", bad)
			var failOut bytes.Buffer
			err := Run(entry, &failOut)
			d, ok := err.(*token.Diagnostic)
			if !ok || d.Code != token.InvalidCodePoint || !d.Range.Valid() || failOut.Len() != 0 {
				t.Fatalf("runtime diagnostic: %v, output %q", err, failOut.String())
			}
			line := strings.Split(bad, "\n")[d.Range[0]-1]
			if line[d.Range[1]-1:d.Range[3]-1] != "ch" {
				t.Fatalf("wrong callback span: %v", d.Range)
			}
		})
	}
}

func TestTextCodePointCallStateRestored(t *testing.T) {
	for _, tc := range []struct{ name, expr, want string }{
		{"wrong arity", `cp()`, token.ArgumentCount},
		{"bad value", `cp("ab")`, token.InvalidCodePoint},
		{"success", `cp("A")`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", "pkg main\nimport io/text\nfun Main() { let cp = text.CodePoint; let _ = "+tc.expr+" }\n")
			m := &machine{}
			fn := m.prepare(entry, io.Discard, false)
			_, failure := captureLeafEval(func() any { return m.call(fn, fn.decl.Name.At, nil) })
			if tc.want == "" {
				if failure != nil {
					t.Fatal(failure)
				}
			} else if d, ok := failure.(*token.Diagnostic); !ok || d.Code != tc.want {
				t.Fatalf("want %s, got %v", tc.want, failure)
			}
			if m.nativeCall != nil {
				t.Fatalf("expired native call retained: %+v", m.nativeCall)
			}
		})
	}
}

func TestTextCodePointPriorSpanRestoredOnBudgetAndCancellation(t *testing.T) {
	at := token.Pos{File: "fixture", Line: 1, Column: 1}
	prior := &ast.Expr{Kind: "call", At: at}
	call := &ast.Expr{Kind: "call", At: token.Pos{File: "fixture", Line: 2, Column: 1}}
	fn := spanBuiltin(textModule().native["CodePoint"])
	m := &machine{nativeCall: prior, stepBudgetDelta: -DefaultRunSteps}
	_, failure := captureLeafEval(func() any { return m.callSpanBuiltin(fn, call, []any{"A"}) })
	if d, ok := failure.(*token.Diagnostic); !ok || d.Code != token.StepLimit || m.nativeCall != prior {
		t.Fatalf("budget failure %v, restored %t", failure, m.nativeCall == prior)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m = &machine{nativeCall: prior, embedded: &embeddedRun{ctx: ctx, done: ctx.Done()}}
	_, failure = captureLeafEval(func() any { return m.callSpanBuiltin(fn, call, []any{"A"}) })
	if c, ok := failure.(embeddedCancellation); !ok || c.err != context.Canceled || m.nativeCall != prior {
		t.Fatalf("cancel failure %v, restored %t", failure, m.nativeCall == prior)
	}
}
