package compiler

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestEqualAllRejectsMalformedPairs(t *testing.T) {
	const notPairs = "test.EqualAll expects a nonempty List of (actual, expected) pairs"
	const badPair = "test.EqualAll: pair 2 must be a Tuple of two scalar values"
	for _, tc := range []struct{ name, pairs, want string }{
		{"empty", "[]", notPairs},
		{"not a List", "(1, 1)", notPairs},
		{"item is not a Tuple", "[(1, 2), 3]", badPair},
		{"item is a List", "[(1, 2), [1, 1]]", badPair},
		{"one item too many", "[(1, 2), (1, 1, 1)]", badPair},
		{"actual is not scalar", "[(1, 2), ([1], 1)]", badPair},
		{"expected is not scalar", "[(1, 2), (1, [1])]", badPair},
		{"evaluation error", "[(1, 2), (1 / 0, 1)]", "division by zero"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := source(t, t.TempDir(), "main.nutria",
				"pkg main\nimport core/test\ntest \"case\" {\n    test.EqualAll("+tc.pairs+")\n}\n")
			var d *token.Diagnostic
			err := RunTest(entry, "case", io.Discard)
			if !errors.As(err, &d) || d.Message != tc.want || d.Details != nil || d.At.Line != 4 {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestEqualAllOnlyRunsInTests(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", "pkg main\nimport core/test\nfun Main() { test.EqualAll([(1, 1)]) }\n")
	if err := Run(entry, io.Discard); err == nil || !strings.Contains(err.Error(), "test.EqualAll is only available in a test run") {
		t.Fatal(err)
	}
}

func TestEqualAllEvaluatesPairsOnceInOrder(t *testing.T) {
	entry := source(t, t.TempDir(), "main.nutria", `pkg main
import core/test
fun Show(n: Int) Int {
    Print(n)
    return n
}
test "case" { test.EqualAll([(Show(1), Show(2)), (Show(3), Show(4))]) }
`)
	var out strings.Builder
	err := RunTest(entry, "case", &out)
	if out.String() != "1234" {
		t.Errorf("evaluated %q", out.String())
	}
	// Go callers and the playground see only the error text.
	if err == nil || !strings.HasSuffix(err.Error(), ": 2 of 2 assertions failed: [1] Expected 2, got 1; [2] Expected 4, got 3") {
		t.Error(err)
	}
}

func TestEqualAllChargesEachPair(t *testing.T) {
	pairs := &list{}
	for i := int64(0); i < 5; i++ {
		pairs.appendItem(&tupleValue{items: []any{i, i}})
	}
	run := func(steps int) (err error) {
		m := machine{testing: true, stepBudgetDelta: steps - DefaultRunSteps}
		defer m.captureDiagnostic(&err)
		testEqualAll(&m, token.Pos{}, []any{pairs})
		return nil
	}
	if err := run(5); err != nil {
		t.Error(err)
	}
	var d *token.Diagnostic
	if err := run(4); !errors.As(err, &d) || d.Code != token.StepLimit {
		t.Errorf("got %v, want the step limit", err)
	}
}

func TestEqualAllMismatchStepBoundary(t *testing.T) {
	for _, count := range []int{2, 101} {
		pairs := &list{}
		for i := 0; i < count; i++ {
			pairs.appendItem(&tupleValue{items: []any{int64(i), int64(i + 1)}})
		}
		run := func(steps int) (used int, err error) {
			m := machine{testing: true, stepBudgetDelta: steps - DefaultRunSteps}
			defer func() { used = m.steps }()
			defer m.captureDiagnostic(&err)
			testEqualAll(&m, token.Pos{}, []any{pairs})
			return
		}
		used, err := run(count)
		var d *token.Diagnostic
		if !errors.As(err, &d) || d.Code != token.TestAssertion || used != count {
			t.Fatalf("%d pairs, exact budget: steps=%d err=%v", count, used, err)
		}
		wantDetails := min(count, equalAllDetails)
		if count > equalAllDetails {
			wantDetails++
		}
		if got := len(d.Details); got != wantDetails {
			// The 101-pair case has the 100 detailed mismatches and one summary.
			t.Fatalf("details=%d for %d pairs", got, count)
		}
		if _, err := run(count - 1); !errors.As(err, &d) || d.Code != token.StepLimit {
			t.Fatal("one-less budget did not fail", err)
		}
	}
}

func TestEqualAllBoundedDifferenceScan(t *testing.T) {
	prefix := strings.Repeat("x", equalAllDifferenceScan)
	report := equalAllDetail(1, prefix+"a", prefix+"b")
	if !strings.Contains(report, "after at least 4096 shared bytes") || !strings.Contains(report, "expected 4097 bytes, got 4097 bytes") || len(report) > 200 {
		t.Fatal(report)
	}
	// A shorter string that shares a truncated prefix reports where it ends.
	report = equalAllDetail(2, strings.Repeat("x", 100), strings.Repeat("x", 101))
	if !strings.Contains(report, "byte offset 100") || !strings.Contains(report, "expected 101 bytes, got 100 bytes") {
		t.Fatal(report)
	}
}
