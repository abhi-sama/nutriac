// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

import (
	"bytes"
	"context"
	"errors"
	"github.com/nutria-lang/nutriac/token"
	"io"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTextByteLen(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import io/text
fun Main() {
    let samples = ["", "abc", "é", "e\u0301", "界", "🙂", "\x00", "\uFFFD", "\uFFFF", "aé界🙂"]
    for s := samples { Println(Len(s), text.ByteLen(s)) }
    let f = text.ByteLen
    Println(f("🙂"))
    Println(text.ByteLen(text.Repeat("🙂", 262144)))
    let x = "aé界🙂"
    Println(x[1], x[2], x[3])
}
`)
	const want = "0 0\n3 3\n1 2\n2 3\n1 3\n1 4\n1 1\n1 3\n1 3\n4 10\n4\n1048576\né 界 🙂\n"
	var out bytes.Buffer
	if err := Run(entry, &out); err != nil || out.String() != want {
		t.Fatalf("got %q %v; want %q", out.String(), err, want)
	}
	if ds := Check(entry, nil).Diagnostics; len(ds) != 0 {
		t.Fatal(ds)
	}
}

func TestTextByteLenArgumentChecks(t *testing.T) {
	for _, tc := range []struct{ call, marked string }{
		{`text.ByteLen()`, "("},
		{`text.ByteLen("x", "y")`, "("},
		{`text.ByteLen(42)`, "42"},
		{`text.ByteLen([1])`, "[1]"},
		{`text.ByteLen(null)`, "null"},
	} {
		t.Run(tc.call, func(t *testing.T) {
			src := "pkg main\nimport io/text\nfun Main() { let _ = " + tc.call + " }\n"
			entry := source(t, t.TempDir(), "main.nutria", src)
			ds := Check(entry, nil).Diagnostics
			if len(ds) != 1 || !ds[0].Range.Valid() {
				t.Fatal(ds)
			}
			line := []rune(strings.Split(src, "\n")[ds[0].Range[0]-1])
			if got := string(line[ds[0].Range[1]-1 : ds[0].Range[3]-1]); got != tc.marked {
				t.Fatalf("marked %q want %q", got, tc.marked)
			}
			var d *token.Diagnostic
			if err := Run(entry, io.Discard); !errors.As(err, &d) || d.Code != ds[0].Code {
				t.Fatalf("checker/runtime mismatch %v %v", ds, err)
			}
		})
	}
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import io/text
fun Identity(x) { return x }
fun Main() { let f = text.ByteLen; Println(f(Identity(42))) }
`)
	var out bytes.Buffer
	if err := Run(entry, &out); err == nil || !strings.Contains(err.Error(), "text.ByteLen expects a string") || out.Len() != 0 {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestTextByteLenConstantCost(t *testing.T) {
	root := t.TempDir()
	entry := source(t, root, "main.nutria", `pkg main
import io/text
fun Work(s: String) Int { return text.ByteLen(s) }
fun Main() {}
`)
	m := &machine{}
	pkg, at := m.preparePackage(entry, io.Discard, false)
	wantSteps := 0
	for _, s := range []string{"", "é", strings.Repeat("a", sourceLimit), strings.Repeat("🙂", sourceLimit/4)} {
		m.steps = 0
		got := m.call(pkg.funcs["Work"], at, []any{s})
		if got != int64(len(s)) {
			t.Fatalf("%v != %d", got, len(s))
		}
		if wantSteps == 0 {
			wantSteps = m.steps
		}
		if m.steps != wantSteps || wantSteps <= 0 {
			t.Fatalf("length-dependent meter: %d vs %d", m.steps, wantSteps)
		}
	}
	// The ordinary call path is still metered and cancellable.
	m.steps = 0
	m.stepBudgetDelta = wantSteps - 1 - DefaultRunSteps
	_, failure := captureLeafEval(func() any { return m.call(pkg.funcs["Work"], at, []any{"é"}) })
	if d, ok := failure.(*token.Diagnostic); !ok || d.Code != token.StepLimit {
		t.Fatalf("want step limit: %v", failure)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	if err := RunEmbedded(ctx, EmbeddedOptions{Source: `pkg main
import io/text
fun Main() { Println(text.ByteLen("é")) }
`, Stdout: &out}); err == nil || out.Len() != 0 {
		t.Fatalf("cancelled execution %q %v", out.String(), err)
	}
}

func TestTextByteLenEffectsAndLimit(t *testing.T) {
	r := inspectFixture(t, `pkg main
import io/text
fun Main() { let _ = text.ByteLen("café") }
`)
	wantEffect(t, r.Entry, false)
	if !r.Entry.MayFail {
		t.Fatal("argument validation must stay fallible")
	}
	// Check the existing io/text bound without constructing a forbidden script string.
	m := &machine{}
	at := token.Pos{File: "fixture", Line: 1, Column: 1}
	_, failure := captureLeafEval(func() any { return textByteLen(m, at, []any{strings.Repeat("a", sourceLimit+1)}) })
	if d, ok := failure.(*token.Diagnostic); !ok || !strings.Contains(d.Message, "input exceeds size limit") {
		t.Fatalf("size limit: %v", failure)
	}
}

func BenchmarkTextByteLen(b *testing.B) {
	for _, input := range []struct{ name, s string }{
		{"SmallASCII", "hello world"},
		{"LargeASCII", strings.Repeat("a", sourceLimit)},
		{"LargeUnicode", strings.Repeat("🙂", sourceLimit/4)},
	} {
		for _, op := range []string{"Len", "text.ByteLen"} {
			b.Run(input.name+"/"+op, func(b *testing.B) {
				run, m := benchRunnerWithMachine(b, "pkg main\nimport io/text\nfun Work(s: String) Int { return "+op+"(s) }")
				want := int64(len(input.s))
				if op == "Len" {
					want = int64(utf8.RuneCountInString(input.s))
				}
				if got := run(input.s); got != want {
					b.Fatalf("%v != %d", got, want)
				}
				steps := m.steps
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if got := run(input.s); got != want {
						b.Fatal("length mismatch")
					}
				}
				b.StopTimer()
				b.ReportMetric(float64(steps), "steps/op")
			})
		}
	}
}
