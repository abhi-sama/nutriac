package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkCheck83(b *testing.B) {
	for _, name := range []string{"hello_world", "sales_report", "records", "regex_log", "fractal", "text_format", "synthetic"} {
		b.Run(name, func(b *testing.B) {
			var entry string
			if name == "synthetic" {
				dir := b.TempDir()
				entry = filepath.Join(dir, "main.nutria")
				code := "pkg main\nimport io/text\nimport math\nfun Main() {\n" + strings.Repeat("let _ = text.Split(\"a,b\", \",\"); let _ = math.Abs(-1)\n", 500) + "}\n"
				if err := os.WriteFile(entry, []byte(code), 0600); err != nil {
					b.Fatal(err)
				}
			} else {
				var err error
				entry, err = filepath.Abs("../examples/" + name + "/main.nutria")
				if err != nil {
					b.Fatal(err)
				}
			}
			if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
				b.Fatal(ds)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
					b.Fatal(ds)
				}
			}
		})
	}
}
