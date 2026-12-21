package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkReturnContractCheck(b *testing.B) {
	for _, count := range []int{1, 100} {
		for _, contracted := range []bool{true, false} {
			b.Run(fmt.Sprintf("functions=%d/contracted=%t", count, contracted), func(b *testing.B) {
				var src strings.Builder
				src.WriteString("pkg main\nfun Main() {}\n")
				for i := 0; i < count; i++ {
					fmt.Fprintf(&src, "fun F%d(n: Int)", i)
					if contracted {
						src.WriteString(" Int")
					}
					src.WriteString(" {\nif n < 0 { ret 0 }\nlet x = n + 1\nret x * 2\n}\n")
				}
				path := filepath.Join(b.TempDir(), "main.nutria")
				if err := os.WriteFile(path, []byte(src.String()), 0600); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if d := Check(path, nil).Diagnostics; len(d) != 0 {
						b.Fatal(d)
					}
				}
			})
		}
	}
}
