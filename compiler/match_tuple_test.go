package compiler

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestTupleCases(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "events"), 0700); err != nil {
		t.Fatal(err)
	}
	source(t, root, "events/types.nutria", `pkg events
enum Event { Fail }
`)
	entry := source(t, root, "main.nutria", `pkg main
import events as jobs
enum Phase { Running, Fail }

fun Pair() Tuple {
    Println("subject once")
    ret (Phase.Running, jobs.Event.Fail)
}
fun Guard() Bool {
    Println("guard once")
    ret false
}
fun Pick(value) String {
    match value {
        case (Phase.Running, jobs.Event.Fail) if Guard() { ret "unexpected" }
        case (Phase.Running, jobs.Event.Fail) { ret "fail" }
        case (Phase.Running, _) { ret "running" }
        case (0, null) { ret "int zero" }
        case (-0.0, null) { ret "float zero" }
        case (false, null) { ret "false" }
        case ("é", _) { ret "unicode" }
        else { ret "other" }
    }
}
fun Main() {
    Println(Pick(Pair()))
    Println(Pick((Phase.Running, Phase.Fail)))
    Println(Pick((Phase.Running, [])))
    Println(Pick((Phase.Running, jobs.Event.Fail, 1)))
    Println(Pick([Phase.Running, jobs.Event.Fail]))
    Println(Pick((0, null)), Pick((0.0, null)), Pick((false, null)))
    Println(Pick(("é", ("nested", 1))))
    Println(Pick("not a tuple"))
}
`)
	const want = "subject once\nguard once\nfail\nrunning\nrunning\nother\nother\nint zero float zero false\nunicode\nother\n"
	if d := Check(entry, nil).Diagnostics; len(d) != 0 {
		t.Fatalf("check = %v", d)
	}
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("run = %q, %v; want %q", out.String(), err, want)
	}
}

func TestTupleCaseDiagnostics(t *testing.T) {
	for _, tc := range []struct{ name, arms, code, msg string }{
		{"fallback", "case (_, _) {}", token.Unexpected, "tuple match requires"},
		{"fallback with enum case", "case E.A {}\ncase (_, _) {}", token.Unexpected, "tuple match requires"},
		{"nested", "case ((1, 2), _) {}\nelse {}", token.Unexpected, "tuple case slots"},
		{"binding", "case (name, _) {}\nelse {}", token.Unexpected, "tuple case slots"},
		{"type", "case (Int(n), _) {}\nelse {}", token.Unexpected, "tuple case slots"},
		{"one", "case (1,) {}\nelse {}", token.Unexpected, "at least two"},
		{"empty", "case () {}\nelse {}", token.Unexpected, "at least two"},
		{"variant typo", "case (E.Typo, _) {}\nelse {}", token.InvalidEnum, "has no variant Typo"},
		{"type shadow", "case Tuple {}\ncase (1, _) {}\nelse {}", token.InvalidMatch, "already covered"},
		{"covered", "case (_, 2) {}\ncase (1, 3) {}\ncase (1, 2) if true {}\nelse {}", token.InvalidMatch, "already covered"},
		{"duplicate", "case (E.A, -0.0) {}\ncase (E.A, 0.0) {}\nelse {}", token.InvalidMatch, "already covered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", "pkg main\nenum E { A }\nfun pick(value) {\nmatch value {\n"+tc.arms+"\n}\n}\nfun Main() {}\n")
			if ds := Check(entry, nil).Diagnostics; len(ds) != 1 || ds[0].Code != tc.code || !strings.Contains(ds[0].Message, tc.msg) {
				t.Fatalf("check = %v; want %s %q", ds, tc.code, tc.msg)
			}
			var d *token.Diagnostic
			if err := Run(entry, io.Discard); !errors.As(err, &d) || d.Code != tc.code || !strings.Contains(d.Message, tc.msg) {
				t.Fatalf("run = %v; want %s %q", err, tc.code, tc.msg)
			}
		})
	}
}

func TestTupleCaseGuardMustBeBool(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun Main() {
    match (1, 2) {
        case (1, _) if 3 { }
        else {}
    }
}
`)
	var d *token.Diagnostic
	if err := Run(entry, io.Discard); !errors.As(err, &d) || !strings.Contains(strings.ToLower(d.Message), "bool") {
		t.Fatalf("run = %v; want Bool diagnostic", err)
	}
}

func TestInlineTupleMatchPreservesEvaluationAndBinding(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun Log(n: Int) Int {
    Println(n)
    ret n
}
fun Decline(t: Tuple) Bool {
    let (a, b) = t
    Println(a + b)
    ret false
}
fun Choose() Tuple {
    match (Log(4), Log(5)) {
        case null { ret (0, 0) }
        case (5, _) { ret (5, 5) }
        case Tuple(t) if Decline(t) { ret (1, 1) }
        case Tuple(t) { ret t }
        else { ret (2, 2) }
    }
}
fun Main() {
    let (a, b) = Choose()
    Println(a, b)
    match (Log(6), Log(7)) {
        case (8, _) {}
        else { Println("miss") }
    }
}
`)
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "4\n5\n9\n4 5\n6\n7\nmiss\n" {
		t.Fatalf("run = %q, %v", out.String(), err)
	}
}

func TestTupleCaseSharingKeepsArityAndWildcardBarriers(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
fun Pick(v) String {
    match v {
        case (1, "a") { ret "pair a" }
        case (1, "b") { ret "pair b" }
        case (1, "z", 2) { ret "triple z" }
        case (1, "b", 3) { ret "triple b" }
        case (_, "c") { ret "wildcard c" }
        case (1, "d") { ret "pair d" }
        case (1, "e") { ret "pair e" }
        else { ret "miss" }
    }
}
fun Main() {
    Println(Pick((1, "b")))
    Println(Pick((1, "b", 3)))
    Println(Pick((1, "c")))
    Println(Pick((0, "c")))
    Println(Pick((1, "e")))
    Println(Pick((0, "e")))
    Println(Pick([1, "a"]))
}
`)
	var out bytes.Buffer
	const want = "pair b\ntriple b\nwildcard c\nwildcard c\npair e\nmiss\nmiss\n"
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("run = %q, %v; want %q", out.String(), err, want)
	}
}

func TestTupleCaseEnumContractDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, decl, subject, pattern, offending, message string
	}{
		{"parameter", "fun Pick(p: Phase, e: Event)", "(p, e)", "Phase.Waiting, Phase.Running", "Phase.Running", "slot 2 expects a variant of main.Event, got Phase.Running"},
		{"receiver field", "Job::Pick(self, e: Event)", "(self.phase, e)", "Event.Retry, _", "Event.Retry", "slot 1 expects a variant of main.Phase, got Event.Retry"},
		{"imported nominal types", "fun Pick(e: one.Event)", "(0, e)", "0, two.Event.Retry", "two.Event.Retry", "slot 2 expects a variant of events.Event, got two.Event.Retry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"one", "two"} {
				if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
					t.Fatal(err)
				}
				source(t, root, dir+"/enum.nutria", "pkg events\nenum Event { Retry }\n")
			}
			body := "    case (" + tc.pattern + ") if true {}"
			entry := source(t, root, "main.nutria", "pkg main\nimport one\nimport two\nenum Phase { Waiting, Running }\nenum Event { Retry }\nrec Job { phase: Phase }\n"+tc.decl+" {\n  match "+tc.subject+" {\n"+body+"\n    else {}\n  }\n}\nfun Main() { Println(\"must not run\") }\n")
			column := int32(strings.Index(body, tc.offending) + 1)
			verify := func(d *token.Diagnostic) {
				t.Helper()
				if d.Code != token.InvalidMatch || !strings.Contains(d.Message, tc.message) ||
					d.Range != (token.Span{9, column, 9, column + int32(len(tc.offending))}) {
					t.Fatalf("unexpected diagnostic: %+v (range %+v); want %q at column %d", d, d.Range, tc.message, column)
				}
			}
			ds := Check(entry, nil).Diagnostics
			if len(ds) != 1 {
				t.Fatalf("check = %v; want one diagnostic", ds)
			}
			verify(ds[0])
			var out bytes.Buffer
			var d *token.Diagnostic
			if err := Run(entry, &out); !errors.As(err, &d) || out.Len() != 0 {
				t.Fatalf("run = %q, %v; want rejection before Main", out.String(), err)
			}
			verify(d)
		})
	}
}

func TestTupleCaseEnumProofDoesNotChangeDynamicMatching(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
enum Phase { Waiting, Running }
enum Event { Retry }

fun Dynamic(e) String {
    match (Phase.Waiting, e) {
        case (Phase.Waiting, Phase.Running) { ret "phase" }
        else { ret "miss" }
    }
}
fun Reassigned(e: Event) String {
    e = Phase.Running
    match (Phase.Waiting, e) {
        case (Phase.Waiting, Phase.Running) { ret "assigned" }
        else { ret "miss" }
    }
}
fun Known(e: Event) String {
    match (Phase.Waiting, e) {
        case (Phase.Waiting, Phase.Running, _) { ret "wrong arity" }
        case (_, Event.Retry) { ret "retry" }
        else { ret "miss" }
    }
}
fun Main() {
    Println(Dynamic(Phase.Running), Dynamic(Event.Retry), Reassigned(Event.Retry), Known(Event.Retry))
}
`)
	if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
		t.Fatalf("check = %v", ds)
	}
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != "phase miss assigned retry\n" {
		t.Fatalf("run = %q, %v", out.String(), err)
	}
}
