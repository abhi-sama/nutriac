package compiler

import (
	"strings"
	"testing"
)

// The released language's alphabet scan is the baseline, against the same
// input and output; compare integer and literal code-point bounds separately.
func BenchmarkTextCodePointHex(b *testing.B) {
	const common = `
fun Work(input) {
 let sum = 0
 for ch := input { sum += Hex(ch) }
 return sum
}
`
	const scan = `fun Hex(ch) {
 if Len(ch) != 1 { return -1 }
 for i, digit := "0123456789abcdefABCDEF" {
  if ch == digit { if i < 16 { return i }; return i - 6 }
 }
 return -1
}
`
	const numeric = `fun Hex(ch) {
 if Len(ch) != 1 { return -1 }
 let cp = text.CodePoint(ch)
 if cp >= 48 && cp <= 57 { return cp - 48 }
 if cp >= 97 && cp <= 102 { return cp - 97 + 10 }
 if cp >= 65 && cp <= 70 { return cp - 65 + 10 }
 return -1
}
`
	literal := strings.NewReplacer("48", `text.CodePoint("0")`, "57", `text.CodePoint("9")`, "97", `text.CodePoint("a")`, "102", `text.CodePoint("f")`, "65", `text.CodePoint("A")`, "70", `text.CodePoint("F")`).Replace(numeric)
	input := strings.Repeat("0123456789abcdefABCDEF?xé", 20)
	// 120 for lowercase all 16 digits + 75 for upper A-F - 3 invalids.
	want := int64(192 * 20)
	for _, tc := range []struct{ name, body string }{{"AlphabetScan", scan}, {"NumericBounds", numeric}, {"LiteralBounds", literal}} {
		b.Run(tc.name, func(b *testing.B) {
			run, m := benchRunnerWithMachine(b, "pkg main\nimport io/text\n"+tc.body+common)
			if got := run(input); got != want {
				b.Fatalf("got %v want %d", got, want)
			}
			steps := m.steps
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				run(input)
			}
			b.StopTimer()
			if m.steps != steps {
				b.Fatal("step mismatch")
			}
			b.ReportMetric(float64(steps), "steps/op")
		})
	}
}
func BenchmarkTextCodePointRoundTrip(b *testing.B) {
	input := strings.Repeat("Aé🙂\x00\uFFFD\U0010FFFF", 60)
	for _, tc := range []struct{ name, expr string }{{"Strict", `text.FromCodePoint(text.CodePoint(ch))`}, {"Try", `result.Value(text.TryFromCodePoint(result.Value(text.TryCodePoint(ch))))`}} {
		b.Run(tc.name, func(b *testing.B) {
			run, m := benchRunnerWithMachine(b, `pkg main
import (io/text,core/result)
fun Work(input) {
 let total = 0
 for ch := input { if `+tc.expr+` == ch { total += 1 } }
 return total
}`)
			if got := run(input); got != int64(360) {
				b.Fatal(got)
			}
			steps := m.steps
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				run(input)
			}
			b.StopTimer()
			if m.steps != steps {
				b.Fatal("step mismatch")
			}
			b.ReportMetric(float64(steps), "steps/op")
		})
	}
}
