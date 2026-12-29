package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	nutria "github.com/nutria-lang/nutriac"
)

// Cost grid v1 is historical; keep it independent of evolving verifier
// fixtures/admission, just as the permanent performance suite is pinned.
//
//go:embed cost-model.nutria.txt
var costModelSource string

const costCaseCount = 19

func costFixtures() []Fixture { return fixtures()[:costCaseCount] }

func enumLiteral(kind, name string) string {
	parts := strings.Split(name, "_")
	for i, p := range parts {
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return kind + "." + strings.Join(parts, "")
}
func literalState(s State) string {
	return fmt.Sprintf(`State {phase: %s, revision: %q, evidence: Evidence {revision: %q, coverage: %s}, finding: Finding {revision: %q, id: %q, status: %s, published: %t, resolved: %t}, approved: %t}`, enumLiteral("Phase", string(s.Phase)), s.Revision, s.Evidence.Revision, enumLiteral("Coverage", string(s.Evidence.Coverage)), s.Finding.Revision, s.Finding.ID, enumLiteral("FindingStatus", string(s.Finding.Status)), s.Finding.Published, s.Finding.Resolved, s.Approved)
}
func literalEvent(e Event) string {
	return fmt.Sprintf(`Event {kind: %s, revision: %q, id: %q}`, enumLiteral("EventKind", string(e.Kind)), e.Revision, e.ID)
}
func literalAction(a Action) string {
	return fmt.Sprintf(`Action {kind: %s, revision: %q, id: %q}`, enumLiteral("ActionKind", string(a.Kind)), a.Revision, a.ID)
}
func costFixtureSource() string {
	var b strings.Builder
	b.WriteString("// Generated from independently specified fixtures() by TestCostFixturePins.\nfun CostCases() List {\n    return [\n")
	for _, f := range costFixtures() {
		w := f.Expected
		fmt.Fprintf(&b, "        (%s, %s, %t, %q, %s, %s),\n", literalState(f.Input.State), literalEvent(f.Input.Event), w.Accepted, w.Code, literalState(w.Next), literalAction(w.Action))
	}
	b.WriteString("    ]\n}\n")
	b.WriteString(`
fun CostCheck(row: Tuple) Bool {
    let (s, e, accepted, code, expected, proposed) = row
    match Step(s, e) {
        ok(pair) {
            let (next, action) = pair
            return accepted && next == expected && action == proposed
        }
        err(actual, _) -> return !accepted && actual == code && s == expected && proposed == Noop()
    }
}
fun CostBatch(count: Int) Int {
    let rows = CostCases()
    let accepted = 0
    for i := 0..<count {
        if !CostCheck(rows[i % Len(rows)]) { cli.Fail("cost fixture mismatch") }
        accepted += 1
    }
    return accepted
}
`)
	return b.String()
}
func singleCostSource() string {
	f := costFixtures()[6]
	w := f.Expected
	// Only the single representative row, not a 19-row table parsed on every cold call.
	all := costFixtureSource()
	start := strings.Index(all, "fun CostCheck(")
	end := strings.Index(all, "fun CostBatch(")
	return costModelSource + "\n" + all[start:end] + fmt.Sprintf("fun Main() { Println(CostCheck((%s, %s, %t, %q, %s, %s))) }", literalState(f.Input.State), literalEvent(f.Input.Event), w.Accepted, w.Code, literalState(w.Next), literalAction(w.Action))
}
func TestCostFixturePins(t *testing.T) {
	source := costFixtureSource()
	path := "cost-fixtures.nutria.txt"
	if os.Getenv("NUTRIA_UPDATE_COST_FIXTURES") == "1" {
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != source {
		t.Fatalf("pinned independent fixture source differs: %v", err)
	}
	for _, n := range []int{1, 64} {
		fs := costFixtures()
		cases := make([]Case, n)
		wants := make([]Outcome, n)
		for i := range cases {
			cases[i] = fs[(i+6)%len(fs)].Input
			wants[i] = fs[(i+6)%len(fs)].Expected
		}
		input, _ := json.Marshal(cases)
		output, _ := json.Marshal(wants)
		for _, pin := range []struct {
			path string
			data []byte
		}{{fmt.Sprintf("cost-input-%d.json", n), input}, {fmt.Sprintf("cost-output-%d.json", n), output}} {
			if os.Getenv("NUTRIA_UPDATE_COST_FIXTURES") == "1" {
				if err := os.WriteFile(pin.path, pin.data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			actual, err := os.ReadFile(pin.path)
			if err != nil || !bytes.Equal(actual, pin.data) {
				t.Fatalf("wire fixture differs %s: %v", pin.path, err)
			}
		}
	}
	if os.Getenv("NUTRIA_UPDATE_COST_FIXTURES") == "1" {
		if err := os.WriteFile("cost-single.nutria.txt", []byte(singleCostSource()), 0600); err != nil {
			t.Fatal(err)
		}
	}
	actual, err := os.ReadFile("cost-single.nutria.txt")
	if err != nil || string(actual) != singleCostSource() {
		t.Fatal("single fixture differs", err)
	}
	// Public embedded source without JSON: exact representative fixture, typed records, checked scalar output.
	var scalar bytes.Buffer
	if err := nutria.Run(context.Background(), nutria.RunOptions{Source: singleCostSource(), Stdout: &scalar}); err != nil || scalar.String() != "true\n" {
		t.Fatalf("scalar result %q: %v", scalar.String(), err)
	}
	// Native internal/CLI 10k batch requires an explicit higher step cap; public embed does not expose one.
	if err := nutria.Run(context.Background(), nutria.RunOptions{Source: costModelSource + "\n" + source + "\nfun Main() { Println(CostBatch(10000)) }", Stdout: ioDiscard{}}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "step") {
		t.Fatalf("expected public embedded step cap, got %v", err)
	}
}

// No external outputs or grants are used.
type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }

var costOutcome Outcome
var costBytes []byte

func BenchmarkTransitionCosts(b *testing.B) {
	fs := costFixtures()
	f := fs[6]
	rows := []Case{f.Input}
	input, _ := json.Marshal(rows)

	scalarSource := singleCostSource()
	e, err := newNutriaEngine(costModelSource)
	if err != nil {
		b.Fatal(err)
	}
	for _, c := range fs {
		if goStep(c.Input.State, c.Input.Event, "") != c.Expected {
			b.Fatal(c.Name)
		}
	}
	// The public engine evaluates the invariant and strict output shape. The scalar run
	// checks exact typed result, but excludes the invariant and JSON transport.
	out, err := e.Run(context.Background(), rows)
	if err != nil || len(out) != 1 || out[0] != f.Expected {
		b.Fatalf("wire parity %v %v", out, err)
	}
	for _, n := range []int{1, 64} {
		cases := make([]Case, n)
		wants := make([]Outcome, n)
		for i := range cases {
			cases[i] = fs[(i+6)%len(fs)].Input
			wants[i] = fs[(i+6)%len(fs)].Expected
		}
		data, _ := json.Marshal(cases)
		b.Run("GoWireEncode"+strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				p, err := json.Marshal(cases)
				if err != nil {
					b.Fatal(err)
				}
				costBytes = p
			}
		})
		encoded := make([][]byte, n)
		for i := range encoded {
			encoded[i], _ = json.Marshal(wants[i])
		}
		b.Run("GoWireDecode"+strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				for j, p := range encoded {
					v, err := decodeOutcome(p)
					if err != nil || v != wants[j] {
						b.Fatal("decode mismatch")
					}
					costOutcome = v
				}
			}
		})
		b.Run("GoJSONDecodeInput"+strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var got []Case
				if err := json.Unmarshal(data, &got); err != nil || len(got) != n {
					b.Fatal("decode input")
				}
			}
		})
		b.Run("EmbeddedFullWire"+strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			b.ReportMetric(float64(n), "transitions/op")
			for i := 0; i < b.N; i++ {
				out, err := e.Run(context.Background(), cases)
				if err != nil || len(out) != n {
					b.Fatal(err)
				}
				for j, v := range out {
					if v != wants[j] {
						b.Fatal("wire mismatch")
					}
				}
			}
		})
	}
	b.Run("GoSingle", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			costOutcome = goStep(f.Input.State, f.Input.Event, "")
		}
	})
	b.Run("GoMixed10000", func(b *testing.B) {
		b.ReportAllocs()
		b.ReportMetric(10000, "transitions/op")
		for i := 0; i < b.N; i++ {
			for j := 0; j < 10000; j++ {
				f := fs[j%len(fs)]
				costOutcome = goStep(f.Input.State, f.Input.Event, "")
				if costOutcome != f.Expected {
					b.Fatal("mismatch")
				}
			}
		}
	})
	b.Run("EmbeddedScalarNoJSON", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var buf bytes.Buffer
			if err := nutria.Run(context.Background(), nutria.RunOptions{Source: scalarSource, Stdout: &buf}); err != nil || buf.String() != "true\n" {
				b.Fatalf("%s: %v", buf.String(), err)
			}
		}
	})
	// Exact output shape was checked above through e.Run; timed row excludes host serialization and strict response validation.
	b.Run("EmbeddedSingleWireRunOnly", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var buf bytes.Buffer
			if err := nutria.Run(context.Background(), nutria.RunOptions{Source: e.source, Args: []string{string(input)}, Stdout: &buf}); err != nil || buf.Len() == 0 {
				b.Fatalf("%s: %v", buf.String(), err)
			}
		}
	})
}
