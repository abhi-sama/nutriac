//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestRegexCallbackScopeParity(t *testing.T) {
	m, pkg, at := parallelMachine(t, `pkg main
import (regex, collections/list)
fun Main() {}
fun Work(rx) {
    let cb = fun(s) { return regex.Match(rx, s) }
    return list.Filter(["win"], cb)
}
`)
	if len(m.closures) != 1 {
		t.Fatal("expected one validated closure")
	}
	for _, tc := range []struct {
		name, pattern string
		inputs        []any
		badPattern    bool
	}{
		{"mixed", `(?i)\b(win|urgent)\b`, []any{"", "éWIN", "winner", "urgent", "no", "WIN"}, false},
		{"all", `^`, []any{"", "é", "x"}, false},
		{"none", `a^`, []any{"", "é", "x"}, false},
		{"first bad type", `win`, []any{"win", int64(7), strings.Repeat("x", regexTextLimit+1)}, false},
		{"first oversized", `win`, []any{"win", strings.Repeat("x", regexTextLimit+1), int64(7)}, false},
		{"invalid compiled capture", "win", []any{"win", "x"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, reason, _ := inspectRegex(tc.pattern)
			if reason != "" {
				t.Fatal(reason)
			}
			var capture any = &regexPattern{compiled: regexp.MustCompile(tc.pattern), work: work, sourceBytes: len(tc.pattern)}
			if tc.badPattern {
				capture = int64(1)
			}
			parent := frame{fn: pkg.funcs["Work"]}
			parent.bindArgs([]any{capture})
			m.steps, m.stepBudgetDelta = 0, 0
			var fast *function
			for e := range m.closures {
				fast = m.closeFunction(&parent, e)
			}
			if !fast.noLocals {
				t.Fatal("expected direct-return closure")
			}
			old := *fast
			old.noLocals = false
			xs := &list{boxed: append([]any(nil), tc.inputs...)}
			for _, filter := range []bool{false, true} {
				for _, budget := range []int{0, 1, 3, 6, 7, 8, 9, 10, 12, 20, 30, 60, 100, 150, 200, 500, 1000, DefaultRunSteps} {
					m.steps, m.stepBudgetDelta = 0, budget-DefaultRunSteps
					want, wantErr := attemptTransform(m, at, []any{xs, &old}, filter, false)
					wantSteps := m.steps
					for _, workers := range []int{0, 1, 2, 4, 8} {
						m.steps, m.parallelWorkers, m.parallelRuns, m.parallelReplays = 0, workers, 0, 0
						got, err := attemptTransform(m, at, []any{xs, fast}, filter, workers != 0)
						if !sameListResult(got, want) || !reflect.DeepEqual(err, wantErr) || m.steps != wantSteps || xs.mapping != 0 || m.calls != 0 || m.nesting != 0 || !reflect.DeepEqual(xs.boxed, tc.inputs) {
							t.Fatalf("filter=%v budget=%d workers=%d got=%v/%v/%d want=%v/%v/%d", filter, budget, workers, got, err, m.steps, want, wantErr, wantSteps)
						}
						if got != nil && filter && cap(got.boxed) != got.length() {
							t.Fatalf("filter retained excess storage: %d/%d", got.length(), cap(got.boxed))
						}
					}
				}
			}
		})
	}
}
