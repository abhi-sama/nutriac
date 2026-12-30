package compiler

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// TestPlan describes declared tests and the loaded source graph. Inputs
// other than those source files are supplied separately by the test runner.
type TestPlan struct {
	Cases         []string
	Properties    map[string]bool // parameterized cases
	PropertySpecs map[string]PropertySpec
	Sources       []string // paths relative to the entry package directory
}

func DiscoverTests(filename string) (plan TestPlan, err error) {
	m := machine{testing: true}
	defer m.captureDiagnostic(&err)
	pkg, _ := m.preparePackage(filename, io.Discard, true)
	for _, t := range pkg.tests {
		name := t.decl.Name.Text
		plan.Cases = append(plan.Cases, name)
		if len(t.decl.Params) != 0 {
			if plan.Properties == nil {
				plan.Properties = make(map[string]bool)
				plan.PropertySpecs = make(map[string]PropertySpec)
			}
			plan.Properties[name] = true
			plan.PropertySpecs[name] = t.propertySpec()
		}
	}
	for source := range m.sources {
		rel, err := filepath.Rel(m.root, source)
		if err != nil {
			return TestPlan{}, err
		}
		plan.Sources = append(plan.Sources, rel)
	}
	sort.Strings(plan.Sources)
	return plan, nil
}

// RunTest runs one declaration in a new machine. It does not call Main.
func RunTest(filename, name string, out io.Writer) error {
	return runTestInput(filename, name, out, nil, true, HTTPTestResponses{}, nil)
}

// RunTestInput runs one test or one concrete property input in a fresh machine.
func RunTestInput(filename, name string, out io.Writer, input *int64) error {
	return RunTestInputWithHTTP(filename, name, out, input, HTTPTestResponses{})
}

// RunTestInputWithHTTP runs one test or concrete property input with its own
// offline responses. Each call constructs a fresh interpreter.
func RunTestInputWithHTTP(filename, name string, out io.Writer, input *int64, responses HTTPTestResponses) error {
	return runTestInput(filename, name, out, intPropertyInput(input), false, responses, nil)
}

// ObserveTestInput runs one isolated invocation and reports whether it reached
// an assertion. CheckProperty diagnoses missing assertions across invocations.
func ObserveTestInput(filename, name string, out io.Writer, input *int64, responses HTTPTestResponses) (TestObservation, error) {
	return ObservePropertyInput(filename, name, out, intPropertyInput(input), responses)
}

func intPropertyInput(input *int64) []PropertyValue {
	if input == nil {
		return nil
	}
	return []PropertyValue{{integer: *input}}
}

// ObservePropertyInput resolves actual values in a newly constructed machine.
func ObservePropertyInput(filename, name string, out io.Writer, input []PropertyValue, responses HTTPTestResponses) (observed TestObservation, err error) {
	err = runTestInput(filename, name, out, input, false, responses, &observed)
	return
}

func (f *function) propertySpec() PropertySpec {
	s := PropertySpec{At: f.decl.Name.At, domains: f.testDomains}
	if len(f.testDomains) == 1 && f.testDomains[0].name == "" {
		d := f.testDomains[0]
		s.Domain = &ast.TestDomain{First: d.first, Last: d.last}
	}
	return s
}

func (f *function) propertyArgs(input []PropertyValue) ([]any, error) {
	if len(input) != len(f.decl.Params) {
		return nil, fmt.Errorf("wrong property input arity")
	}
	args := make([]any, len(input))
	for i, v := range input {
		if len(f.testDomains) == 0 {
			if v.name != "" {
				return nil, fmt.Errorf("seeded property requires Int input")
			}
		} else if !f.testDomains[i].accepts(v) {
			return nil, fmt.Errorf("input %d is outside property domain", i+1)
		}
		switch v.name {
		case "":
			args[i] = v.integer
		case "Bool":
			args[i] = v.integer != 0
		default:
			kind := enumContract(f.pkg, f.imports, v.name)
			if kind == nil || kind.variants[v.variant] == nil {
				return nil, fmt.Errorf("unknown property variant %s", v.String())
			}
			args[i] = kind.variants[v.variant]
		}
	}
	return args, nil
}

func runTestInput(filename, name string, out io.Writer, input []PropertyValue, generate bool, responses HTTPTestResponses, observed *TestObservation) (err error) {
	m := machine{testing: true, httpTests: responses}
	defer m.captureDiagnostic(&err)
	pkg, at := m.preparePackage(filename, out, true)
	for _, t := range pkg.tests {
		if t.decl.Name.Text == name {
			m.validateBindings(t)
			if input == nil {
				if len(t.decl.Params) != 0 {
					if !generate {
						m.fail(t.decl.Name.At, "property test %q requires an input", name)
					}
					_, failure, err := CheckPropertyValues(t.propertySpec(), DefaultPropertySeed, nil, func(values []PropertyValue) (TestObservation, error) {
						return ObservePropertyInput(filename, name, out, values, responses)
					})
					if failure == nil {
						return err
					}
					suffix := " (" + failure.String() + ")"
					if failure.ShrunkInput != "" {
						suffix += " (smaller input: " + failure.ShrunkInput + ")"
					}
					var diag *token.Diagnostic
					if errors.As(err, &diag) {
						d := *diag
						d.Message += suffix
						return &d
					}
					return fmt.Errorf("%w%s", err, suffix)
				}
				m.call(t, t.decl.Name.At, nil)
			} else {
				if len(t.decl.Params) == 0 {
					m.fail(t.decl.Name.At, "ordinary test %q does not take a replay input", name)
				}
				args, err := t.propertyArgs(input)
				if err != nil {
					return err
				}
				single := observed == nil
				if single {
					observed = &TestObservation{}
				}
				m.propertyCase = observed
				observed.Executed = true
				m.call(t, t.decl.Name.At, args)
				if single && !observed.Asserted {
					return &token.Diagnostic{At: t.decl.Name.At, Code: token.PropertyNotExercised,
						Message: fmt.Sprintf("replayed input %s did not reach an assertion", propertyInputText(input))}
				}
			}
			return nil
		}
	}
	m.fail(at, "unknown test %q", name)
	return nil
}

func testModule() *module {
	return &module{name: "test", native: map[string]builtin{
		"Equal": func(m *machine, at token.Pos, args []any) any {
			requireTest(m, at, "Equal", args, 2)
			m.reachAssertion()
			if !testScalar(args[0]) || !testScalar(args[1]) {
				testFailure(at, "test.Equal expects two scalar values")
			}
			if args[0] != args[1] {
				m.assertionMismatch(at, "equal", "expected %v (%s), got %v (%s)", args[1], typeName(args[1]), args[0], typeName(args[0]))
			}
			return nil
		},
		"EqualAll": testEqualAll,
		"ExpectError": func(m *machine, at token.Pos, args []any) any {
			requireTest(m, at, "ExpectError", args, 2)
			m.reachAssertion()
			r, ok := args[0].(inputResult)
			code, valid := args[1].(string)
			if !ok || !valid || code == "" {
				testFailure(at, "test.ExpectError expects a Result and a nonempty error code")
			}
			if r.failure == nil {
				m.assertionMismatch(at, "expected-error-got-success", "expected error %q, got success", code)
			}
			if r.failure.code != code {
				m.assertionMismatch(at, "wrong-error-code", "expected error %q, got %q", code, r.failure.code)
			}
			return nil
		},
	}}
}

// Keep reports of huge lists readable. The message still counts every mismatch.
const equalAllDetails = 100

// testEqualAll compares each pair like test.Equal, but reports all mismatches
// together. A malformed pair stops the test instead, like a malformed Equal.
func testEqualAll(m *machine, at token.Pos, args []any) any {
	requireTest(m, at, "EqualAll", args, 1)
	pairs, ok := args[0].(*list)
	if !ok || pairs.length() == 0 {
		testFailure(at, "test.EqualAll expects a nonempty List of (actual, expected) pairs")
	}
	first, failed := 0, 0
	var details []string
	for i := 1; i <= pairs.length(); i++ {
		m.step(at)
		pair, ok := pairs.item(i - 1).(*tupleValue)
		if !ok || len(pair.items) != 2 || !testScalar(pair.items[0]) || !testScalar(pair.items[1]) {
			testFailure(at, "test.EqualAll: pair %d must be a Tuple of two scalar values", i)
		}
		m.reachAssertion()
		if pair.items[0] == pair.items[1] {
			continue
		}
		if failed++; failed == 1 {
			first = i
		}
		if failed <= equalAllDetails {
			details = append(details, equalAllDetail(i, pair.items[0], pair.items[1]))
		}
	}
	if failed == 0 {
		return nil
	}
	if failed > equalAllDetails {
		details = append(details, fmt.Sprintf("... and %d more", failed-equalAllDetails))
	}
	if m.propertyCase != nil {
		// Shrinking must keep the same first failing pair, as it would keep the
		// same call if each pair had its own test.Equal.
		m.propertyCase.assertionFailure = fmt.Sprintf("equal %d", first)
	}
	panic(&token.Diagnostic{At: at, Code: token.TestAssertion, Details: details,
		Message: fmt.Sprintf("%d of %d assertions failed", failed, pairs.length())})
}

// Bound extra diagnostic work independently of guest comparison steps. A
// report may not turn an already determined assertion failure into a budget
// failure merely because its scalar preview is rendered.
const equalAllDifferenceScan = 4096

func equalAllDetail(i int, actual, expected any) string {
	p := replPreview{}
	fmt.Fprintf(&p.b, "[%d] ", i)
	a, aString := actual.(string)
	e, eString := expected.(string)
	if aString && eString && previewPrefix(a) == previewPrefix(e) && len(previewPrefix(a)) < len(a) && len(previewPrefix(e)) < len(e) {
		limit := min(equalAllDifferenceScan, min(len(a), len(e)))
		diff := 0
		for diff < limit && a[diff] == e[diff] {
			diff++
		}
		if diff == equalAllDifferenceScan && diff < len(a) && diff < len(e) {
			fmt.Fprintf(&p.b, "Strings differ after at least %d shared bytes (expected %d bytes, got %d bytes); difference beyond diagnostic scan", diff, len(e), len(a))
			return p.b.String()
		}
		start := diff
		// Avoid starting an excerpt in a UTF-8 continuation byte. The
		// common prefix means both strings share the earlier rune start.
		for start > 0 && ((start < len(a) && !utf8.RuneStart(a[start])) || (start < len(e) && !utf8.RuneStart(e[start]))) {
			start--
		}
		fmt.Fprintf(&p.b, "String mismatch at byte offset %d (expected %d bytes, got %d bytes); from byte %d: ", diff, len(e), len(a), start)
		actual, expected = a[start:], e[start:]
	}
	p.b.WriteString("Expected ")
	p.scalar(expected)
	p.b.WriteString(", got ")
	p.scalar(actual)
	return p.b.String()
}

func requireTest(m *machine, at token.Pos, name string, args []any, count int) {
	if !m.testing {
		m.fail(at, "test.%s is only available in a test run", name)
	}
	if len(args) != count {
		testFailure(at, "test.%s: expected %d arguments, got %d", name, count, len(args))
	}
}

func (m *machine) reachAssertion() {
	if m.propertyCase != nil {
		m.propertyCase.Asserted = true
	}
}

func (m *machine) assertionMismatch(at token.Pos, kind, format string, args ...any) {
	if m.propertyCase != nil {
		m.propertyCase.assertionFailure = kind
	}
	testFailure(at, format, args...)
}
func testScalar(v any) bool {
	switch v.(type) {
	case nil, bool, int64, float64, string:
		return true
	}
	return false
}
func testFailure(at token.Pos, format string, args ...any) {
	panic(&token.Diagnostic{At: at, Code: token.TestAssertion, Message: fmt.Sprintf(format, args...)})
}
