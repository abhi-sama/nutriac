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
	contents, err := os.ReadFile("../examples/enum_state_machine/main.nutria")
	if err != nil {
		b.Fatal(err)
	}
	src := string(contents) + `
fun Work() Int {
    let states = States()
    let events = [Event.Start, Event.Retry, Event.Fail, Event.Succeed, Event.Cancel]
    let checksum = 0
    for pass := 0..<40 {
        for state := states {
            for event := events {
                let (next, accepted) = state.Step(event)
                checksum += next.attempt
                if accepted { checksum += 1 }
            }
        }
    }
    ret checksum
}
`
	for _, tc := range []struct{ name, source string }{
		{"String", enumFSMStrings(src)},
		{"Enum", src},
	} {
		b.Run(tc.name, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "main.nutria")
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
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
		})
	}
}
