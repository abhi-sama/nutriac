package compiler

import (
	"math"
	"reflect"
	"testing"

	"github.com/nutria-lang/nutriac/token"
)

func TestFiniteProductOrderReplayAndCoverage(t *testing.T) {
	spec := PropertySpec{domains: []propertyDomain{{name: "Phase", variants: []token.Token{{Text: "Zed"}, {Text: "Alpha"}}}, {name: "Bool"}, {first: math.MaxInt64, last: math.MaxInt64 - 1}}}
	var seen []string
	coverage, failure, err := CheckPropertyValues(spec, 1, nil, func(input []PropertyValue) (TestObservation, error) {
		seen = append(seen, propertyInputText(input))
		return TestObservation{Executed: true, Asserted: true}, nil
	})
	want := []string{"Phase.Zed,false,9223372036854775807", "Phase.Zed,false,9223372036854775806", "Phase.Zed,true,9223372036854775807", "Phase.Zed,true,9223372036854775806", "Phase.Alpha,false,9223372036854775807", "Phase.Alpha,false,9223372036854775806", "Phase.Alpha,true,9223372036854775807", "Phase.Alpha,true,9223372036854775806"}
	if failure != nil || err != nil || coverage.Attempts != 8 || coverage.Exercised != 8 || !reflect.DeepEqual(seen, want) {
		t.Fatalf("seen=%v coverage=%+v failure=%v err=%v", seen, coverage, failure, err)
	}
	exact, err := spec.ParseReplay(want[5])
	if err != nil {
		t.Fatal(err)
	}
	// Reordering the declaration changes generation order, not replay meaning.
	spec.domains[0].variants[0], spec.domains[0].variants[1] = spec.domains[0].variants[1], spec.domains[0].variants[0]
	coverage, failure, err = CheckPropertyValues(spec, 1, exact, func(input []PropertyValue) (TestObservation, error) {
		if propertyInputText(input) != want[5] {
			t.Fatal("replay changed value")
		}
		return TestObservation{Executed: true}, nil
	})
	if err == nil || failure == nil || failure.Input != want[5] || failure.Mode != "replay" || coverage.Attempts != 1 || coverage.Exercised != 0 {
		t.Fatalf("skip replay: %+v %v %v", coverage, failure, err)
	}
	for _, bad := range []string{"Phase.Zed,false", "Phase.Zed,false,0", "Other.Zed,false,9223372036854775807", "Phase.Unknown,false,9223372036854775807", "Phase.Zed,False,9223372036854775807", "Phase.Zed,false,9223372036854775807,0"} {
		if _, err := spec.ParseReplay(bad); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestFinitePropertyLimitAndFailFast(t *testing.T) {
	for _, domains := range [][]propertyDomain{{{first: math.MinInt64, last: math.MaxInt64}}, {{first: 0, last: 128}, {name: "Bool"}}} {
		_, failure, err := CheckPropertyValues(PropertySpec{domains: domains}, 1, nil, func([]PropertyValue) (TestObservation, error) {
			t.Fatal("invalid product executed")
			return TestObservation{}, nil
		})
		if err == nil || failure != nil {
			t.Fatalf("invalid product: %v %v", failure, err)
		}
	}
	spec := PropertySpec{domains: []propertyDomain{{first: math.MinInt64, last: math.MinInt64 + 127}, {name: "Bool"}}}
	coverage, failure, err := CheckPropertyValues(spec, 1, nil, func([]PropertyValue) (TestObservation, error) {
		return TestObservation{Executed: true, Asserted: true}, nil
	})
	if err != nil || failure != nil || coverage.Attempts != 256 || coverage.Exercised != 256 {
		t.Fatalf("at limit: %+v %v %v", coverage, failure, err)
	}
	calls := 0
	coverage, failure, err = CheckPropertyValues(spec, 1, nil, func([]PropertyValue) (TestObservation, error) {
		calls++
		return TestObservation{Executed: true, Asserted: calls != 3}, nil
	})
	if err == nil || failure == nil || failure.Input != "-9223372036854775807,false" || coverage.Attempts != 3 || coverage.Exercised != 2 || calls != 3 {
		t.Fatalf("fail fast: %+v %v %v", coverage, failure, err)
	}
}
