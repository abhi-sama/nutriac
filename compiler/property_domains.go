package compiler

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// Only declaration metadata survives discovery; enum values must be resolved
// again inside each fresh machine, never shared between test invocations.
type propertyDomain struct {
	first, last int64
	name        string
	variants    []token.Token
}

func (d propertyDomain) size() int {
	if d.name == "Bool" {
		return 2
	}
	if d.name != "" {
		return len(d.variants)
	}
	lo, hi := d.first, d.last
	if lo > hi {
		lo, hi = hi, lo
	}
	distance := uint64(hi) - uint64(lo)
	if distance >= ast.MaxPropertyCases {
		return 0
	}
	return int(distance) + 1
}

func (m *machine) resolvePropertyDomains(pkg *module, imports map[string]*module, declarations []ast.TestDomain) ([]propertyDomain, bool) {
	domains := make([]propertyDomain, len(declarations))
	total := 1
	for i, source := range declarations {
		d := propertyDomain{first: source.First, last: source.Last, name: source.Name.Text}
		if d.name != "" && d.name != "Bool" {
			kind := enumContract(pkg, imports, d.name)
			if kind == nil {
				m.report(&token.Diagnostic{At: source.At, Range: source.Name.Span(), Code: token.InvalidPropertyDomain, Message: "expected Bool or a declared enum, got " + d.name})
				return nil, false
			}
			d.variants = kind.order
		}
		size := d.size()
		// Check before multiplication, including the full Int range.
		if size == 0 || size > ast.MaxPropertyCases/total {
			m.report(propertyDomainLimit(source.At))
			return nil, false
		}
		total *= size
		domains[i] = d
	}
	return domains, true
}

func propertyDomainLimit(at token.Pos) *token.Diagnostic {
	return &token.Diagnostic{At: at, Code: token.InvalidPropertyDomain, Message: fmt.Sprintf("exhaustive property domain exceeds %d cases", ast.MaxPropertyCases)}
}

// PropertyValue represents an actual value, not a variant or combination index.
// A named enum is represented by its source-qualified type and variant spelling.
// A Bool uses the integer field internally as 0 or 1.
type PropertyValue struct {
	integer       int64
	name, variant string
}

func (v PropertyValue) String() string {
	if v.name == "Bool" {
		return strconv.FormatBool(v.integer != 0)
	}
	if v.name != "" {
		return v.name + "." + v.variant
	}
	return strconv.FormatInt(v.integer, 10)
}

func (d propertyDomain) value(index int) PropertyValue {
	if d.name == "Bool" {
		return PropertyValue{integer: int64(index), name: d.name}
	}
	if d.name != "" {
		return PropertyValue{name: d.name, variant: d.variants[index].Text}
	}
	n := d.first
	if d.first <= d.last {
		n += int64(index)
	} else {
		n -= int64(index)
	}
	return PropertyValue{integer: n}
}

func (d propertyDomain) accepts(v PropertyValue) bool {
	if d.name != v.name {
		return false
	}
	if d.name == "Bool" {
		return v.integer == 0 || v.integer == 1
	}
	if d.name != "" {
		for _, variant := range d.variants {
			if v.variant == variant.Text {
				return true
			}
		}
		return false
	}
	n := v.integer
	return d.first <= n && n <= d.last || d.last <= n && n <= d.first
}

func (s PropertySpec) finiteDomains() []propertyDomain {
	if len(s.domains) != 0 {
		return s.domains
	}
	if s.Domain != nil {
		return []propertyDomain{{first: s.Domain.First, last: s.Domain.Last}}
	}
	return nil
}

// ParseReplay validates actual ordered values before a test starts. Existing
// decimal Int replay syntax remains valid; names must match the declared domain.
func (s PropertySpec) ParseReplay(text string) ([]PropertyValue, error) {
	domains := s.finiteDomains()
	if len(domains) == 0 {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("--replay needs a signed decimal Int")
		}
		return []PropertyValue{{integer: n}}, nil
	}
	// Bound allocation by the number of parameters; reject extra commas.
	parts := strings.SplitN(text, ",", len(domains)+1)
	if len(parts) != len(domains) {
		return nil, fmt.Errorf("--replay requires %d ordered property values", len(domains))
	}
	values := make([]PropertyValue, len(domains))
	for i, d := range domains {
		part := parts[i]
		v := PropertyValue{name: d.name}
		switch d.name {
		case "":
			n, err := strconv.ParseInt(part, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("replay input %d needs a signed decimal Int", i+1)
			}
			v.integer = n
			if !d.accepts(v) {
				return nil, fmt.Errorf("replay input %d is outside property range %d..%d", n, d.first, d.last)
			}
		case "Bool":
			if part == "true" {
				v.integer = 1
			} else if part != "false" {
				return nil, fmt.Errorf("replay input %d needs true or false", i+1)
			}
		default:
			variant, ok := strings.CutPrefix(part, d.name+".")
			if !ok {
				return nil, fmt.Errorf("replay input %d needs a qualified %s variant", i+1, d.name)
			}
			v.variant = variant
			if !d.accepts(v) {
				return nil, fmt.Errorf("replay input %d is not a variant of %s", i+1, d.name)
			}
		}
		values[i] = v
	}
	return values, nil
}

func propertyInputText(values []PropertyValue) string {
	if len(values) == 1 {
		return values[0].String()
	}
	var b strings.Builder
	for i, v := range values {
		if i != 0 {
			b.WriteByte(',')
		}
		b.WriteString(v.String())
	}
	return b.String()
}

// visitPropertyProduct retains only one input vector and a mixed-radix
// counter. The rightmost domain advances first. The callback must not retain
// the reused value slice (copy it if needed).
func visitPropertyProduct(domains []propertyDomain, visit func([]PropertyValue) bool) {
	digits := make([]int, len(domains))
	values := make([]PropertyValue, len(domains))
	for i, d := range domains {
		values[i] = d.value(0)
	}
	for {
		if !visit(values) {
			return
		}
		advanced := false
		for i := len(domains) - 1; i >= 0; i-- {
			digits[i]++
			if digits[i] < domains[i].size() {
				values[i] = domains[i].value(digits[i])
				advanced = true
				break
			}
			digits[i] = 0
			values[i] = domains[i].value(0)
		}
		if !advanced {
			return
		}
	}
}

// CheckPropertyValues supports finite products while delegating seeded Int
// generation and shrinking to the existing runner. Values are reused between
// invocations; the callback must construct fresh runtime and fixture state.
func CheckPropertyValues(spec PropertySpec, seed uint64, replay []PropertyValue, run func([]PropertyValue) (TestObservation, error)) (coverage PropertyCoverage, failure *PropertyFailure, err error) {
	domains := spec.finiteDomains()
	if len(domains) == 0 {
		var exact *int64
		if replay != nil {
			if len(replay) != 1 || replay[0].name != "" {
				return coverage, nil, fmt.Errorf("seeded property requires one Int replay input")
			}
			exact = &replay[0].integer
		}
		var input [1]PropertyValue
		return CheckProperty(spec, seed, exact, func(n int64) (TestObservation, error) {
			input[0].integer = n
			return run(input[:])
		})
	}
	coverage.Mode = "exhaustive"
	if replay != nil {
		coverage.Mode = "replay"
	}
	total := 1
	for _, d := range domains {
		size := d.size()
		if size == 0 || size > ast.MaxPropertyCases/total {
			return coverage, nil, propertyDomainLimit(spec.At)
		}
		total *= size
	}
	if replay != nil {
		if len(replay) != len(domains) {
			return coverage, nil, fmt.Errorf("wrong property replay arity")
		}
		for i, d := range domains {
			if !d.accepts(replay[i]) {
				return coverage, nil, fmt.Errorf("replay input %d is outside declared property domain", i+1)
			}
		}
	}
	visit := func(values []PropertyValue) bool {
		observed, runErr := run(values)
		if !observed.Executed {
			if runErr == nil {
				runErr = fmt.Errorf("property case did not execute")
			}
			err = runErr
			return false
		}
		coverage.Attempts++
		if observed.Asserted {
			coverage.Exercised++
		}
		if runErr == nil && !observed.Asserted {
			runErr = &token.Diagnostic{At: spec.At, Code: token.PropertyNotExercised, Message: "exhaustive input did not reach an assertion"}
		}
		if runErr == nil {
			return true
		}
		err = runErr
		failure = &PropertyFailure{Input: propertyInputText(values), Mode: coverage.Mode}
		return false
	}
	if replay != nil {
		visit(replay)
	} else {
		visitPropertyProduct(domains, visit)
	}
	if err == nil && coverage.Exercised == 0 {
		err = &token.Diagnostic{At: spec.At, Code: token.PropertyNotExercised, Message: "no input reached an assertion"}
	}
	return coverage, failure, err
}
