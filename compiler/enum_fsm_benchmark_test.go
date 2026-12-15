package compiler

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

var enumFSMDeclaration = regexp.MustCompile("(?m)^enum .*\\n")
var enumFSMVariant = regexp.MustCompile(`(?:Phase|Event)\.([A-Z][A-Za-z]+)`)

// enumFSMStrings projects the enum example into equivalent Nutria v0.33
// source. In particular, the dispatch order and work loop stay identical.
func enumFSMStrings(src string) string {
	src = enumFSMDeclaration.ReplaceAllString(src, "")
	src = strings.NewReplacer(
		"phase: Phase,", "phase: String,",
		"event: Event", "event: String",
		"case Phase.Cancelled { ret (self, false) }",
		"case Phase.Cancelled { ret (self, false) }\n        else { ret (self, false) }",
	).Replace(src)
	return enumFSMVariant.ReplaceAllStringFunc(src, func(variant string) string {
		return "\"" + strings.ToLower(variant[strings.IndexByte(variant, '.')+1:]) + "\""
	})
}

func BenchmarkEnumStateMachine(b *testing.B) {
	nested, _ := enumFSMBenchmarkSources(b)
	b.Run("String", func(b *testing.B) { benchmarkEnumFSM(b, enumFSMStrings(nested)) })
	b.Run("Enum", func(b *testing.B) { benchmarkEnumFSM(b, nested) })
}

func benchmarkEnumFSM(b *testing.B, source string) {
	b.Helper()
	path := filepath.Join(b.TempDir(), "main.nutria")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		b.Fatal(err)
	}
	m := machine{}
	pkg, _ := m.preparePackage(path, io.Discard, false)
	fn := pkg.funcs["Work"]
	at := token.Pos{File: path, Line: 1, Column: 1}
	if got := m.call(fn, at, nil); got != int64(5520) {
		b.Fatalf("got checksum %v, want 5520", got)
	}
	steps := m.steps
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.steps = 0
		m.call(fn, at, nil)
	}
	b.StopTimer()
	b.ReportMetric(float64(steps), "steps/op")
	b.ReportMetric(2800, "transitions/op")
}
