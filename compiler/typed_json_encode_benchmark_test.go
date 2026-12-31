//go:build nutria_experimental_typed_json

package compiler

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

const typedJSONEncodeReviewAdapter = `
fun Projection(r) Dict {
    let severity = ""
    match r.severity {
        case Severity.Low -> severity = "Low"
        case Severity.Medium -> severity = "Medium"
        case Severity.High -> severity = "High"
        else -> cli.Fail("invalid severity")
    }
    return {"title":r.title, "line":r.line, "severity":severity, "confidence":r.confidence, "tags":r.tags, "counts":r.counts}
}
fun ManualEncodeOne(r: Finding) String { return wire.Dumps(Projection(r)) }
fun ManualEncodeMany(rs: List[Finding]) String {
    let out=[]
    for r := rs { list.Append(out, Projection(r)) }
    return wire.Dumps(out)
}
fun TypedEncodeOne(r) String { return wire.Encode(r,Finding) }
fun TypedEncodeMany(rs) String { return wire.Encode(rs,List[Finding]) }
fun Main() {}
`

func BenchmarkTypedJSONEncodeReview(b *testing.B) {
	program := strings.Replace(typedFindingSource, "import (enc/json as wire, core/result, collections/list)", "import (enc/json as wire, core/result, collections/list, os/cli)", 1) + typedJSONEncodeReviewAdapter
	path := filepath.Join(b.TempDir(), "main.nutria")
	if err := os.WriteFile(path, []byte(program), 0600); err != nil {
		b.Fatal(err)
	}
	m := &machine{}
	pkg, at := m.preparePackage(path, io.Discard, false)
	item := `{"title":"Validate this boundary","line":415,"severity":"High","confidence":0.95,"tags":["contract","review"],"counts":{"related":2}}`
	for _, tc := range []struct{ name, raw, target, manual, typed string }{
		{"single", item, "Finding", "ManualEncodeOne", "TypedEncodeOne"},
		{"1000", "[" + strings.Repeat(item+",", 999) + item + "]", "List[Finding]", "ManualEncodeMany", "TypedEncodeMany"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			target, err := shapeFromText(pkg, nil, tc.target)
			if err != nil {
				b.Fatal(err)
			}
			m.steps = 0
			value := decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, tc.raw), target})
			for _, name := range []string{tc.manual, tc.typed} {
				m.steps = 0
				raw := m.call(pkg.funcs[name], at, []any{value}).(string)
				got := decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, raw), target})
				if !sameTypedFinding(value, got) {
					b.Fatal("independent round trip mismatch")
				}
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(raw)))
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						m.steps = 0
						documentBenchSink = m.call(pkg.funcs[name], at, []any{value})
					}
					b.StopTimer()
					b.ReportMetric(float64(m.steps), "steps/op")
				})
			}
		})
	}
}

// The immutable #125 policy fixture is unchanged. Every representative
// state/event case is independently decoded, encoded and decoded again.
func typedJSONPolicyEncodeValues(tb testing.TB) (*machine, token.Pos, []any, []*typedJSONShape) {
	tb.Helper()
	m, pkg, at, inputs := policyTypedJSONFixture(tb)
	var values []any
	var shapes []*typedJSONShape
	for _, input := range inputs {
		for i, name := range []string{"State", "Event"} {
			m.steps = 0
			s, err := shapeFromText(pkg, nil, name)
			if err != nil {
				tb.Fatal(err)
			}
			v := decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, input[i].(string)), s})
			raw := encodeTypedJSONCall(false)(m, at, []any{v, s}).(string)
			got := decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, raw), s})
			if !sameTypedFinding(v, got) {
				tb.Fatalf("%s round trip mismatch", name)
			}
			values = append(values, v)
			shapes = append(shapes, s)
		}
	}
	return m, at, values, shapes
}

func TestTypedJSONEncodePolicyRoundTrip(t *testing.T) { typedJSONPolicyEncodeValues(t) }

func BenchmarkTypedJSONEncodePolicy(b *testing.B) {
	m, at, values, shapes := typedJSONPolicyEncodeValues(b)
	for _, roundTrip := range []bool{false, true} {
		name := "encode"
		if roundTrip {
			name = "encode-decode"
		}
		b.Run(name, func(b *testing.B) {
			var steps int64
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.steps = 0
				j := i % len(values)
				raw := encodeTypedJSONCall(false)(m, at, []any{values[j], shapes[j]}).(string)
				if roundTrip {
					documentBenchSink = decodeDocumentCall(false)(m, at, []any{parseDocument(m, at, raw), shapes[j]})
				} else {
					documentBenchSink = raw
				}
				steps += int64(m.steps)
			}
			b.StopTimer()
			b.ReportMetric(float64(steps)/float64(b.N), "steps/op")
		})
	}
}
