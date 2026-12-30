//go:build nutria_experimental_typed_json

package compiler

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

// Map nominal fixture values to wire JSON only in the benchmark harness;
// no typed encoder is introduced to the guest.
func policyWireValue(v any) any {
	switch x := v.(type) {
	case *recordValue:
		out := make(map[string]any, len(x.values))
		for i, f := range x.kind.fields {
			out[f.Name.Text] = policyWireValue(x.values[i])
		}
		return out
	case *enumValue:
		return x.name.Text
	default:
		return v
	}
}

const typedJSONPolicyAdapter = `
fun WirePhase(s: String) Phase {
    match s { case "Open" -> return Phase.Open; case "Closed" -> return Phase.Closed; else -> cli.Fail("phase") }
    return Phase.Open
}
fun WireCoverage(s: String) Coverage {
    match s { case "None" -> return Coverage.None; case "Partial" -> return Coverage.Partial; case "Complete" -> return Coverage.Complete; else -> cli.Fail("coverage") }
    return Coverage.None
}
fun WireFindingStatus(s: String) FindingStatus {
    match s { case "None" -> return FindingStatus.None; case "Open" -> return FindingStatus.Open; case "Fixed" -> return FindingStatus.Fixed; else -> cli.Fail("status") }
    return FindingStatus.None
}
fun WireEventKind(s: String) EventKind {
    match s {
        case "Push" -> return EventKind.Push
        case "PartialReceipt" -> return EventKind.PartialReceipt
        case "CompleteReceipt" -> return EventKind.CompleteReceipt
        case "Finding" -> return EventKind.Finding
        case "Publish" -> return EventKind.Publish
        case "VerifyFix" -> return EventKind.VerifyFix
        case "ResolveThread" -> return EventKind.ResolveThread
        case "Approve" -> return EventKind.Approve
        case "Close" -> return EventKind.Close
        else -> cli.Fail("event")
    }
    return EventKind.Push
}
fun WireEvidence(d: Dict) Evidence {
    if Len(d) != 2 { cli.Fail("evidence shape") }
    return Evidence {revision:d["revision"], coverage:WireCoverage(d["coverage"])}
}
fun WireFinding(d: Dict) Finding {
    if Len(d) != 5 { cli.Fail("finding shape") }
    return Finding {revision:d["revision"], id:d["id"], status:WireFindingStatus(d["status"]), published:d["published"], resolved:d["resolved"]}
}
fun WireState(d: Dict) State {
    if Len(d) != 5 { cli.Fail("state shape") }
    return State {phase:WirePhase(d["phase"]), revision:d["revision"], evidence:WireEvidence(d["evidence"]), finding:WireFinding(d["finding"]), approved:d["approved"]}
}
fun WireEvent(d: Dict) Event {
    if Len(d) != 3 { cli.Fail("event shape") }
    return Event {kind:WireEventKind(d["kind"]), revision:d["revision"], id:d["id"]}
}
fun ManualWireStep(s: String,e: String) Result { return Step(WireState(json.Loads(s)),WireEvent(json.Loads(e))) }
fun TypedWireStep(s: String,e: String) Result { return Step(json.Decode(json.Parse(s),State),json.Decode(json.Parse(e),Event)) }
`

func policyTypedJSONFixture(tb testing.TB) (*machine, *module, token.Pos, [][]any) {
	tb.Helper()
	path := reviewPolicyFixture(tb)
	raw, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	// A disposable copy of the pinned fixture with an additive boundary;
	// the original regression program and exact steps remain unchanged.
	if err = os.WriteFile(path, append(raw, []byte(typedJSONPolicyAdapter)...), 0600); err != nil {
		tb.Fatal(err)
	}
	m, pkg, at := reviewPolicyPrepare(path, false, io.Discard)
	rows := reviewPolicyRows(tb, m, pkg, at)
	inputs := make([][]any, rows.length())
	for i := 0; i < rows.length(); i++ {
		row := rows.item(i).(*tupleValue)
		rawState, err := json.Marshal(policyWireValue(row.items[0]))
		if err != nil {
			tb.Fatal(err)
		}
		rawEvent, err := json.Marshal(policyWireValue(row.items[1]))
		if err != nil {
			tb.Fatal(err)
		}
		inputs[i] = []any{string(rawState), string(rawEvent)}
		ref := m.call(pkg.funcs["Step"], at, row.items[:2]).(inputResult)
		for _, name := range []string{"ManualWireStep", "TypedWireStep"} {
			m.steps = 0
			got := m.call(pkg.funcs[name], at, inputs[i]).(inputResult)
			if (got.failure == nil) != (ref.failure == nil) {
				tb.Fatalf("%d %s result parity", i, name)
			}
			if ref.failure != nil {
				if ref.failure.code != got.failure.code {
					tb.Fatalf("%d %s code parity", i, name)
				}
			} else {
				eq, invalid := m.equalTuple(at, got.value.(*tupleValue), ref.value.(*tupleValue), 0)
				if !eq || invalid != "" {
					tb.Fatalf("%d %s state/action parity", i, name)
				}
			}
		}
	}
	return m, pkg, at, inputs
}
func TestTypedJSONPolicyWireParity(t *testing.T) { policyTypedJSONFixture(t) }
func BenchmarkTypedJSONPolicyWire(b *testing.B) {
	m, pkg, at, inputs := policyTypedJSONFixture(b)
	for _, name := range []string{"ManualWireStep", "TypedWireStep"} {
		b.Run(name, func(b *testing.B) {
			var steps int64
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.steps = 0
				documentBenchSink = m.call(pkg.funcs[name], at, inputs[i%len(inputs)])
				steps += int64(m.steps)
			}
			b.StopTimer()
			b.ReportMetric(float64(steps)/float64(b.N), "steps/op")
		})
	}
}

const typedJSONReviewAdapter = `
fun ManualFinding(d: Dict) Finding {
    if Len(d) != 6 { cli.Fail("finding shape") }
    let sev = Severity.Low
    match d["severity"] {
        case "Low" -> sev = Severity.Low
        case "Medium" -> sev = Severity.Medium
        case "High" -> sev = Severity.High
        else -> cli.Fail("severity")
    }
    return Finding {title:d["title"],line:d["line"],severity:sev,confidence:d["confidence"],tags:d["tags"],counts:d["counts"]}
}
fun ManualOne(s: String) Finding {return ManualFinding(wire.Loads(s))}
fun TypedOne(s: String) Finding {return wire.Decode(wire.Parse(s),Finding)}
fun ManualMany(s: String) List[Finding] {
    let out=[]
    for x := wire.Loads(s) {list.Append(out, ManualFinding(x))}
    return out
}
fun TypedMany(s: String) List[Finding] {return wire.Decode(wire.Parse(s),List[Finding])}
fun Main() {}
`

func BenchmarkTypedJSONReviewBoundary(b *testing.B) {
	// An identical supported wire payload for both methods. The generic
	// baseline cannot preserve all original numeric lexemes; correctness
	// differences are tested separately rather than hidden in this timing.
	item := `{"title":"Validate this boundary","line":415,"severity":"High","confidence":0.95,"tags":["contract","review"],"counts":{"related":2}}`
	program := strings.Replace(typedFindingSource, "import (enc/json as wire, core/result, collections/list)", "import (enc/json as wire, core/result, collections/list, os/cli)", 1) + typedJSONReviewAdapter
	root := b.TempDir()
	path := filepath.Join(root, "main.nutria")
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		b.Fatal(err)
	}
	m := &machine{}
	pkg, at := m.preparePackage(path, io.Discard, false)
	for _, tc := range []struct{ name, s, manual, typed string }{{"single", item, "ManualOne", "TypedOne"}, {"1000", "[" + strings.Repeat(item+",", 999) + item + "]", "ManualMany", "TypedMany"}} {
		b.Run(tc.name, func(b *testing.B) {
			m.steps = 0
			a := m.call(pkg.funcs[tc.manual], at, []any{tc.s})
			m.steps = 0
			d := m.call(pkg.funcs[tc.typed], at, []any{tc.s})
			// Independently compare all scalar and nested collection fields.
			// Nominal equality rejects collection-valued fields; inspect structure.
			if !sameTypedFinding(a, d) {
				b.Fatal("boundary output mismatch")
			}
			for _, name := range []string{tc.manual, tc.typed} {
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(tc.s)))
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						m.steps = 0
						documentBenchSink = m.call(pkg.funcs[name], at, []any{tc.s})
					}
					b.StopTimer()
					b.ReportMetric(float64(m.steps), "steps/op")
				})
			}
		})
	}
}
func sameTypedFinding(a, b any) bool {
	switch x := a.(type) {
	case *recordValue:
		y, ok := b.(*recordValue)
		if !ok || x.kind != y.kind || len(x.values) != len(y.values) {
			return false
		}
		for i, v := range x.values {
			if !sameTypedFinding(v, y.values[i]) {
				return false
			}
		}
		return true
	case *list:
		y, ok := b.(*list)
		if !ok || x.length() != y.length() {
			return false
		}
		for i := 0; i < x.length(); i++ {
			if !sameTypedFinding(x.item(i), y.item(i)) {
				return false
			}
		}
		return true
	case *ordered:
		y, ok := b.(*ordered)
		if !ok || len(x.keys) != len(y.keys) {
			return false
		}
		for _, k := range x.keys {
			v, ok := y.items[k]
			if !ok || !sameTypedFinding(x.items[k], v) {
				return false
			}
		}
		return true
	default:
		return a == b
	}
}
