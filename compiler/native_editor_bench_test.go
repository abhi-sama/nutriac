package compiler

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func BenchmarkNativeEditorCompletion(b *testing.B) {
	dir, err := filepath.EvalSymlinks(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	file := filepath.Join(dir, "main.nutria")
	if err := os.WriteFile(file, []byte("pkg main\nfun Main() {}\n"), 0600); err != nil {
		b.Fatal(err)
	}
	for _, expression := range []string{"text.", "text.Byte"} {
		b.Run(expression, func(b *testing.B) {
			src := "pkg main\nimport io/text\nfun Main() {\n    " + expression + "\n}\n"
			overlay := map[string]string{file: src}
			at := token.Point{Line: 4, Column: int32(5 + len(expression))}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if len(Complete(file, overlay, file, at).Items) == 0 {
					b.Fatal("missing completion")
				}
			}
		})
	}
}
