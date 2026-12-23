package compiler

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

type directOutputWriter struct {
	n     int
	err   error
	calls int
	text  string
}

func (w *directOutputWriter) Write(p []byte) (int, error) { return w.WriteString(string(p)) }
func (w *directOutputWriter) WriteString(s string) (int, error) {
	w.calls++
	w.text = s
	return w.n, w.err
}

type byteOnlyOutputWriter struct{ inner directOutputWriter }

func (w *byteOnlyOutputWriter) Write(p []byte) (int, error) { return w.inner.Write(p) }

func captureDirectOutput(run func()) (failure any) {
	defer func() { failure = recover() }()
	run()
	return nil
}

func TestDirectStringOutputWriterSemantics(t *testing.T) {
	at := token.Pos{File: "fixture.nutria", Line: 2, Column: 3}
	for _, tc := range []struct {
		name, text string
		n          int
		err        error
		want       string
		repr       bool
	}{
		{"complete", "hello", 5, nil, "", false},
		{"empty", "", 0, nil, "", false},
		{"short", "hello", 2, nil, "could not write complete output", false},
		{"error", "hello", 1, errors.New("closed"), "cannot write output: closed", false},
		{"complete with error", "hello", 5, errors.New("closed"), "cannot write output: closed", false},
		{"quoted", "a\n", 5, nil, "", true},
		{"unicode", "é🙂", 6, nil, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, stringWriter := range []bool{true, false} {
				w := &directOutputWriter{n: tc.n, err: tc.err}
				var out io.Writer = w
				if !stringWriter {
					w2 := &byteOnlyOutputWriter{inner: *w}
					w = &w2.inner
					out = w2
				}
				m := machine{out: out, written: 9}
				failure := captureDirectOutput(func() { m.writeValue(at, tc.text, tc.repr) })
				if tc.want == "" && failure != nil {
					t.Fatalf("failure %v", failure)
				}
				if tc.want != "" {
					d, ok := failure.(*token.Diagnostic)
					if !ok || d.At != at || d.Message != tc.want {
						t.Fatalf("failure %v want %s", failure, tc.want)
					}
				}
				want := tc.text
				if tc.repr {
					want = `"a\n"`
				}
				if w.calls != 1 || w.text != want || m.steps != 1 || m.written != 9+tc.n {
					t.Fatalf("writer %+v, steps %d, written %d", w, m.steps, m.written)
				}
			}
		})
	}
}

func TestDirectStringOutputLimitPrecedence(t *testing.T) {
	at := token.Pos{File: "fixture.nutria", Line: 2, Column: 3}
	for _, tc := range []struct {
		name                 string
		size, written, delta int
		want                 string
	}{
		{"exact value size", sourceLimit, 0, 0, ""},
		{"value too large", sourceLimit + 1, 0, 0, "output size limit exceeded"},
		{"exact cumulative size", 4, 16*sourceLimit - 4, 0, ""},
		{"cumulative limit", 4, 16*sourceLimit - 3, 0, "output size limit exceeded"},
		{"empty at limit", 0, 16 * sourceLimit, 0, ""},
		{"steps first", sourceLimit + 1, 16 * sourceLimit, -DefaultRunSteps, "execution step limit exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &directOutputWriter{n: tc.size}
			m := machine{out: w, written: tc.written, stepBudgetDelta: tc.delta}
			err := captureDirectOutput(func() { m.writeValue(at, strings.Repeat("x", tc.size), false) })
			if tc.want == "" {
				if err != nil || w.calls != 1 || m.written != tc.written+tc.size || m.steps != 1 {
					t.Fatalf("err %v, writer calls %d, written %d, steps %d", err, w.calls, m.written, m.steps)
				}
				return
			}
			d, ok := err.(*token.Diagnostic)
			wantSteps := 1
			if tc.delta != 0 {
				wantSteps = 0
			}
			if !ok || d.At != at || !strings.Contains(d.Message, tc.want) || w.calls != 0 || m.written != tc.written || m.steps != wantSteps {
				t.Fatalf("err %v, writer calls %d, written %d, steps %d", err, w.calls, m.written, m.steps)
			}
		})
	}
}

func TestDirectStringOutputNestedRenderingUnchanged(t *testing.T) {
	var out strings.Builder
	m := machine{out: &out}
	m.writeValue(token.Pos{}, &list{items: []any{"hello", "a\n", int64(7)}}, true)
	if out.String() != `["hello", "a\n", 7]` || m.steps != 4 || m.written != out.Len() {
		t.Fatalf("output %q, steps %d", out.String(), m.steps)
	}
}
