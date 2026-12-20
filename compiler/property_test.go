package compiler

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func TestIntPropertyGenerationAndReplay(t *testing.T) {
	collect := func(seed uint64) []int64 {
		var values []int64
		failure, err := CheckIntProperty(seed, nil, func(n int64) error {
			values = append(values, n)
			return nil
		})
		if failure != nil || err != nil {
			t.Fatalf("unexpected failure: %v, %v", failure, err)
		}
		return values
	}
	fixed := []int64{math.MinInt64, math.MinInt64 + 1, -9007199254740993, -1, 0, 1, 9007199254740993, math.MaxInt64}
	a, b := collect(1), collect(42)
	if len(a) != len(fixed)+PropertySamples || !reflect.DeepEqual(a[:len(fixed)], fixed) ||
		!reflect.DeepEqual(b[:len(fixed)], fixed) || !reflect.DeepEqual(a, collect(1)) ||
		reflect.DeepEqual(a[len(fixed):], b[len(fixed):]) {
		t.Fatal("generator must preserve fixed inputs and vary deterministically by seed")
	}
	if got := a[len(fixed)]; got != -7995527694508729151 {
		t.Fatalf("first seeded input changed: %d", got)
	}
	replay := int64(math.MinInt64)
	count := 0
	want := errors.New("example failed")
	failure, err := CheckIntProperty(math.MaxUint64, &replay, func(n int64) error {
		count++
		if n != replay {
			t.Fatalf("got %d, want %d", n, replay)
		}
		return want
	})
	if count != 1 || !errors.Is(err, want) || failure == nil || failure.Input != "-9223372036854775808" || failure.Seed != "" || failure.Mode != "replay" {
		t.Fatalf("replay: %d calls, failure=%+v, err=%v", count, failure, err)
	}
	count = 0
	failure, err = CheckIntProperty(1, nil, func(n int64) error {
		count++
		return want
	})
	if count != 1 || !errors.Is(err, want) || failure == nil || failure.Input != "-9223372036854775808" || failure.Seed != "1" || failure.Mode != "" {
		t.Fatalf("expected failure to stop generation: %d calls, failure=%+v, err=%v", count, failure, err)
	}
}

func TestExhaustiveIntTraversalAndBound(t *testing.T) {
	for _, tc := range []struct {
		want []int64
	}{
		{[]int64{math.MinInt64, math.MinInt64 + 1}},
		{[]int64{math.MaxInt64 - 1, math.MaxInt64}},
		{[]int64{2, 1, 0, -1}},
		{[]int64{0}},
	} {
		var seen []int64
		spec := PropertySpec{Domain: &ast.TestDomain{First: tc.want[0], Last: tc.want[len(tc.want)-1]}}
		coverage, failure, err := CheckProperty(spec, 9, nil, func(n int64) (TestObservation, error) {
			seen = append(seen, n)
			return TestObservation{Executed: true, Asserted: true}, nil
		})
		if err != nil || failure != nil || !reflect.DeepEqual(seen, tc.want) || coverage.Attempts != len(tc.want) || coverage.Attempts != coverage.Exercised {
			t.Fatalf("values=%v want=%v coverage=%v err=%v failure=%v", seen, tc.want, coverage, err, failure)
		}
	}
	spec := PropertySpec{Domain: &ast.TestDomain{First: math.MinInt64, Last: math.MaxInt64}}
	_, failure, err := CheckProperty(spec, 1, nil, func(int64) (TestObservation, error) {
		t.Fatal("invalid domain must not execute any input")
		return TestObservation{}, nil
	})
	var d *token.Diagnostic
	if failure != nil || !errors.As(err, &d) || d.Code != token.InvalidPropertyDomain {
		t.Fatalf("oversized test: %v %v", failure, err)
	}
}

func TestShrinkMinIntBound(t *testing.T) {
	diag := &token.Diagnostic{Code: token.TestAssertion, At: token.Pos{Line: 1, Column: 1}}
	calls := 0
	coverage, failure, err := CheckProperty(PropertySpec{}, 22, nil, func(n int64) (TestObservation, error) {
		calls++
		obs := TestObservation{Executed: true}
		if n <= -4 {
			obs.Asserted = true
			obs.assertionFailure = "equal"
			return obs, diag
		}
		return obs, nil
	})
	if err != diag || failure == nil || failure.ShrunkInput != "-4" || failure.Input != "-9223372036854775808" ||
		failure.Seed != "22" || calls > 65 || coverage.Attempts != 1 || coverage.Exercised != 1 {
		t.Fatalf("wrong shrink: coverage=%v failure=%+v calls=%d err=%v", coverage, failure, calls, err)
	}
}
