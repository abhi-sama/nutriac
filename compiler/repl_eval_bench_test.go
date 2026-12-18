package compiler

import (
	"fmt"
	"io"
	"testing"
)

// Include parsing, name validation, execution, and session accounting, but
// exclude terminal I/O and creation of the retained list.
func BenchmarkREPLEvalWithRetainedList(b *testing.B) {
	for _, n := range []int{1000, 100000} {
		for _, tc := range []struct{ name, source string }{
			{"arithmetic", "1 + 1"},
			{"preview", "xs"},
			{"mutate", "xs[0] = 42"},
		} {
			b.Run(fmt.Sprintf("%s/%d", tc.name, n), func(b *testing.B) {
				r, err := NewREPL(b.TempDir(), io.Discard)
				if err != nil {
					b.Fatal(err)
				}
				xs := &list{items: make([]any, n)}
				for i := range xs.items {
					xs.items[i] = int64(i)
				}
				r.frame.scopes[0]["xs"] = xs
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if err := r.EvalInteractive(tc.source, "=> ", nil); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
