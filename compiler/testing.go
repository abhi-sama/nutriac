package compiler

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"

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
			requireTest(m, at, "Equal", args)
			if !testScalar(args[0]) || !testScalar(args[1]) {
				testFailure(at, "test.Equal expects two scalar values")
			}
			if args[0] != args[1] {
				m.assertionMismatch(at, "equal", "expected %v (%s), got %v (%s)", args[1], typeName(args[1]), args[0], typeName(args[0]))
			}
			return nil
		},
		"ExpectError": func(m *machine, at token.Pos, args []any) any {
			requireTest(m, at, "ExpectError", args)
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
func requireTest(m *machine, at token.Pos, name string, args []any) {
	if !m.testing {
		m.fail(at, "test.%s is only available in a test run", name)
	}
	if len(args) != 2 {
		testFailure(at, "test.%s expects two arguments", name)
	}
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
