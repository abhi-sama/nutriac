package compiler

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

const DefaultPropertySeed uint64 = 1
const PropertySamples = 128

// PropertyFailure preserves the original values even when shrinking finds a
// simpler counterexample. Input is the exact replay text, including ordered
// comma-separated values for a finite product, in native and browser JSON.
type PropertyFailure struct {
	Input       string `json:"input"`
	Seed        string `json:"seed,omitempty"`
	Mode        string `json:"mode,omitempty"`
	ShrunkInput string `json:"shrunkInput,omitempty"`
}

func (f PropertyFailure) String() string {
	if f.Mode == "replay" {
		return "replayed input: " + f.Input
	}
	if f.Seed != "" {
		return fmt.Sprintf("counterexample: %s (seed %s)", f.Input, f.Seed)
	}
	return "counterexample: " + f.Input + " (exhaustive)"
}

// PropertySpec describes a property. No domain means seeded Int generation.
// Domain retains the single integer interval for existing Go callers.
type PropertySpec struct {
	At      token.Pos
	Domain  *ast.TestDomain
	domains []propertyDomain
}

func (s PropertySpec) ValidateReplay(input int64) error {
	if len(s.domains) != 0 && (len(s.domains) != 1 || s.domains[0].name != "") {
		return fmt.Errorf("property requires ordered finite-domain values")
	}
	if d := s.Domain; d != nil &&
		!(d.First <= input && input <= d.Last || d.Last <= input && input <= d.First) {
		return fmt.Errorf("replay input %d is outside property range %d..%d", input, d.First, d.Last)
	}
	return nil
}

// PropertyCoverage counts inputs, not assertion calls. Probe runs used for
// shrinking do not add to these counts.
type PropertyCoverage struct {
	Mode      string `json:"mode"`
	Attempts  int    `json:"attempts"`
	Exercised int    `json:"exercised"`
}

func (c PropertyCoverage) String() string {
	return fmt.Sprintf("%s: %d/%d inputs reached an assertion", c.Mode, c.Exercised, c.Attempts)
}

// TestObservation describes a single concrete invocation. Setup errors leave
// Executed false and are never reported as counterexamples.
type TestObservation struct {
	Executed         bool
	Asserted         bool
	assertionFailure string
}

// knownIntInputs visits deterministic boundaries and then SplitMix64 outputs.
func knownIntInputs(seed uint64, visit func(int64) bool) {
	for _, n := range [...]int64{math.MinInt64, math.MinInt64 + 1, -9007199254740993, -1, 0, 1, 9007199254740993, math.MaxInt64} {
		if !visit(n) {
			return
		}
	}
	state := splitMix64(seed)
	for i := 0; i < PropertySamples; i++ {
		if !visit(int64(state.next())) {
			return
		}
	}
}

// CheckIntProperty is the low-level seeded generator. Callers running Nutria
// tests use CheckProperty, which additionally enforces assertion coverage.
func CheckIntProperty(seed uint64, replay *int64, run func(int64) error) (failure *PropertyFailure, err error) {
	visit := func(n int64) bool {
		if err = run(n); err != nil {
			failure = &PropertyFailure{Input: strconv.FormatInt(n, 10)}
			if replay != nil {
				failure.Mode = "replay"
			} else {
				failure.Seed = strconv.FormatUint(seed, 10)
			}
		}
		return err == nil
	}
	if replay != nil {
		visit(*replay)
	} else {
		knownIntInputs(seed, visit)
	}
	return failure, err
}

// CheckProperty runs isolated invocations. Its callback must construct fresh
// runtime state and fixture state for each input, including shrink probes.
func CheckProperty(spec PropertySpec, seed uint64, replay *int64, run func(int64) (TestObservation, error)) (coverage PropertyCoverage, failure *PropertyFailure, err error) {
	coverage.Mode = "seeded"
	if len(spec.domains) != 0 && (len(spec.domains) != 1 || spec.domains[0].name != "") {
		return coverage, nil, fmt.Errorf("property requires ordered finite-domain values")
	}
	if spec.Domain != nil {
		// Preserve the original Go API while sharing the exhaustive runner.
		return CheckPropertyValues(spec, seed, intPropertyInput(replay), func(input []PropertyValue) (TestObservation, error) {
			return run(input[0].integer)
		})
	}
	if replay != nil {
		coverage.Mode = "replay"
	}
	visit := func(n int64) bool {
		observed, runErr := run(n)
		if observed.Executed {
			coverage.Attempts++
		}
		if observed.Asserted {
			coverage.Exercised++
		}
		if runErr == nil {
			return true
		}
		err = runErr
		if !observed.Executed {
			return false
		}
		failure = &PropertyFailure{Input: strconv.FormatInt(n, 10)}
		if coverage.Mode == "seeded" {
			failure.Seed = strconv.FormatUint(seed, 10)
			var diagnostic *token.Diagnostic
			if observed.assertionFailure != "" && errors.As(err, &diagnostic) && diagnostic.Code == token.TestAssertion {
				failure.ShrunkInput = shrinkInt(n, *diagnostic, observed.assertionFailure, run)
			}
		} else {
			failure.Mode = coverage.Mode
		}
		return false
	}

	if replay != nil {
		visit(*replay)
	} else {
		knownIntInputs(seed, visit)
	}
	if err == nil && coverage.Exercised == 0 {
		message := "no input reached an assertion"
		if replay != nil {
			message = fmt.Sprintf("replayed input %d did not reach an assertion", *replay)
		}
		err = &token.Diagnostic{At: spec.At, Code: token.PropertyNotExercised, Message: message}
	}
	return coverage, failure, err
}

// shrinkInt searches toward zero without claiming a global minimum. One zero
// probe and at most 63 bisections cover the full signed Int magnitude. Keep the
// original diagnostic and seed regardless of probe results.
func shrinkInt(n int64, original token.Diagnostic, kind string, run func(int64) (TestObservation, error)) string {
	if n == 0 {
		return ""
	}
	probe := func(candidate int64) (same, ran bool) {
		observed, err := run(candidate)
		var d *token.Diagnostic
		return observed.Executed && observed.assertionFailure == kind && errors.As(err, &d) &&
			d.Code == original.Code && d.At == original.At && d.Range == original.Range, observed.Executed
	}
	if same, ran := probe(0); same {
		return "0"
	} else if !ran {
		return ""
	}
	magnitude := uint64(n)
	if n < 0 {
		magnitude = 0 - magnitude
	}
	best := n
	for lo, hi := uint64(0), magnitude; hi-lo > 1; {
		mid := lo + (hi-lo)/2
		candidate := int64(mid)
		if n < 0 {
			candidate = -candidate // mid is below |MinInt64| even for that endpoint.
		}
		same, ran := probe(candidate)
		if !ran {
			break
		}
		if same {
			hi, best = mid, candidate
		} else {
			lo = mid
		}
	}
	if best == n {
		return ""
	}
	return strconv.FormatInt(best, 10)
}
