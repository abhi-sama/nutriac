package compiler

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestEnumImportedContractsAndValues(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "jobs"), 0700); err != nil {
		t.Fatal(err)
	}
	source(t, root, "jobs/types.nutria", `pkg jobs
enum Event { Start, retry }
enum hidden { Internal }
`)
	entry := source(t, root, "main.nutria", `pkg main
import jobs as tasks
enum Phase { Start }
rec Job { event: tasks.Event }
Job::Name(self) String {
    match self.event {
        case tasks.Event.Start { ret "start" }
        case tasks.Event.retry { ret "retry" }
    }
}
fun Identify(event: tasks.Event) tasks.Event { ret event }
fun Describe(value) String {
    match value {
        case tasks.Event.Start { ret "event" }
        case Phase.Start { ret "phase" }
        else { ret "other" }
    }
}
fun Main() {
    let enum = 42
    let j = Job { event: Identify(tasks.Event.retry) }
    let read = j.event
    let get = fun() { ret read }
    let (x, y) = (get(), tasks.Event.Start)
    Println(enum, j.Name(), j.event, x == tasks.Event.retry, x != y)
    Println(Describe(Phase.Start), Describe("start"), Describe(y))
    Println((x, y) == (tasks.Event.retry, tasks.Event.Start))
}
`)
	var out bytes.Buffer
	const want = "42 retry Event.retry true true\nphase other event\ntrue\n"
	if d := Check(entry, nil).Diagnostics; len(d) != 0 {
		t.Fatalf("check = %v", d)
	}
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("run = %q, %v; want %q", out.String(), err, want)
	}
}

func TestEnumDiagnostics(t *testing.T) {
	const decls = "pkg main\nenum Event { Start, Retry }\nenum Phase { Start }\n"
	const cases = "case Event.Start {}\ncase Event.Retry {}\n"
	for _, tc := range []struct {
		name, body, code, message string
		static                    bool
	}{
		{"unknown variant", "fun Main() { Println(Event.Retyr) }", token.InvalidEnum, "has no variant Retyr", true},
		{"unknown case", "fun Main() { match 1 { case Event.Retyr {}\nelse {} } }", token.InvalidEnum, "has no variant Retyr", true},
		{"missing variant", "fun verify(e: Event) { match e { case Event.Start {} } }\nfun Main() {}", token.InvalidEnum, "missing Event.Retry", true},
		{"added variant", "enum Job { Ready, Pending, Paused }\nfun verify(job: Job) { match job { case Job.Ready {}\ncase Job.Pending {} } }\nfun Main() {}", token.InvalidEnum, "missing Job.Paused", true},
		{"duplicate variant case", "fun verify(e: Event) { match e { case Event.Start {}\ncase Event.Start {}\nelse {} } }\nfun Main() {}", token.InvalidMatch, "already covered", true},
		{"wrong case", "fun verify(e: Event) { match e { case Phase.Start {}\nelse {} } }\nfun Main() {}", token.InvalidMatch, "cannot match", true},
		{"untyped", "fun Main() { let e = Event.Start\nmatch e {\n" + cases + "}\n}", token.InvalidEnum, "requires else", true},
		{"reassigned", "fun verify(e: Event) { e = \"start\"\nmatch e {\n" + cases + "}\n}\nfun Main() {}", token.InvalidEnum, "requires else", true},
		{"conditional write", "fun verify(e: Event, change) { if change { e = false }\nmatch e {\n" + cases + "}\n}\nfun Main() {}", token.InvalidEnum, "requires else", true},
		{"loop-carried write", "fun verify(e: Event) { for i := 0..<2 { match e {\n" + cases + "}\ne = false\n}\n}\nfun Main() {}", token.InvalidEnum, "requires else", true},
		{"field receiver reassigned", "rec Job { event: Event }\nfun Main() { let j = Job { event: Event.Start }\nj = 0\nmatch j.event {\n" + cases + "}\n}", token.InvalidEnum, "requires else", true},
		{"param contract", "fun verify(e: Event) {}\nfun Main() { verify(\"start\") }", token.ContractMismatch, "expects Event, got String", false},
		{"field contract", "rec Job { event: Event }\nfun Main() { Println(Job { event: Phase.Start }) }", token.ContractMismatch, "expects Event, got main.Phase", false},
		{"return contract", "fun Bad() Event { ret Phase.Start }\nfun Main() { Println(Bad()) }", token.ReturnContractMismatch, "expects Event, got main.Phase", false},
		{"missing return", "fun Bad() Event {}\nfun Main() { Println(Bad()) }", token.ReturnContractMismatch, "no value returned", false},
		{"cross equality", "fun Main() { Println(Event.Start == Phase.Start) }", token.InvalidEnum, "different enum types", false},
		{"cross inequality", "fun Main() { Println(Phase.Start != Event.Start) }", token.InvalidEnum, "different enum types", false},
		{"tuple mismatch", "fun Main() { Println((Event.Start, 1) == (Phase.Start, 1)) }", "", "tuple[0] does not support", false},
		{"duplicate declaration", "enum Event { Stop }\nfun Main() {}", token.InvalidEnum, "duplicate enum", true},
		{"duplicate name", "enum Mode { Fast, Fast }\nfun Main() {}", token.InvalidEnum, "duplicate variant", true},
		{"empty enum", "enum Mode {}\nfun Main() {}", token.Unexpected, "at least one variant", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria", decls+tc.body+"\n")
			diags := Check(entry, nil).Diagnostics
			if tc.static {
				if len(diags) == 0 || diags[0].Code != tc.code || !strings.Contains(diags[0].Message, tc.message) {
					t.Fatalf("check = %v; want %s %s", diags, tc.code, tc.message)
				}
			} else if len(diags) != 0 {
				t.Fatalf("check = %v", diags)
			}
			var out bytes.Buffer
			var d *token.Diagnostic
			if err := Run(entry, &out); !errors.As(err, &d) || d.Code != tc.code || !strings.Contains(d.Message, tc.message) || out.Len() != 0 {
				t.Fatalf("run = %q, %v; want %s %s", out.String(), err, tc.code, tc.message)
			}
		})
	}
}

func TestEnumFallbackAndRecordFieldProof(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
enum Event { Start, Retry, Stop }
rec Job { event: Event }
fun Continue(event: Event) String {
    match event {
        case Event.Start { ret "start" }
        else { ret "other" }
    }
}
fun Main() {
    let j = Job { event: Event.Stop }
    match j.event {
        case Event.Start {}
        case Event.Retry {}
        case Event.Stop { Println(Continue(j.event)) }
    }
}
`)
	var out bytes.Buffer
	if d := Check(entry, nil).Diagnostics; len(d) != 0 {
		t.Fatalf("check = %v", d)
	}
	if err := Run(entry, &out); err != nil || out.String() != "other\n" {
		t.Fatalf("run = %q, %v", out.String(), err)
	}
}

func TestEnumPackagePrivacyAndNominalIdentity(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"one", "two"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		source(t, root, dir+"/types.nutria", "pkg jobs\nenum Event { Start }\nenum hidden { Internal }\n")
	}
	entry := source(t, root, "main.nutria", `pkg main
import one
import two
fun Main() { Println(one.Event.Start == two.Event.Start) }
`)
	if err := Run(entry, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "different enum types") {
		t.Fatalf("got %v", err)
	}
	entry = source(t, root, "main.nutria", `pkg main
import one
fun Main() { Println(one.hidden.Internal) }
`)
	if ds := Check(entry, nil).Diagnostics; len(ds) != 1 || ds[0].Code != token.InvalidEnum || !strings.Contains(ds[0].Message, "not exported") {
		t.Fatalf("got %v", ds)
	}
}
