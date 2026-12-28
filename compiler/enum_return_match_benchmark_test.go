package compiler

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the fallback in the workload so it also runs on v0.54.0; the
// baseline and candidate execute exactly the same source.
func BenchmarkEnumReturnMatchCold(b *testing.B) {
	var code strings.Builder
	code.WriteString("pkg main\nenum Ordering { Less, Greater, Equal }\nfun compare(x: Int, y: Int) Ordering { return Ordering.Equal }\nfun Main() {\n")
	for i := 0; i < 32; i++ {
		fmt.Fprintf(&code, "let order%d = compare(14,14)\nmatch order%d { case Ordering.Less {} case Ordering.Greater {} case Ordering.Equal {} else {} }\n", i, i)
	}
	code.WriteString("}\n")
	path := filepath.Join(b.TempDir(), "main.nutria")
	if err := os.WriteFile(path, []byte(code.String()), 0600); err != nil {
		b.Fatal(err)
	}
	b.Run("Check", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if d := Check(path, nil).Diagnostics; len(d) != 0 {
				b.Fatal(d)
			}
		}
	})
	b.Run("Run", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := Run(path, io.Discard); err != nil {
				b.Fatal(err)
			}
		}
	})
}
