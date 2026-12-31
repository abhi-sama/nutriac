package compiler

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

type list struct {
	listNumericState
	parallelListState
	boxed     []any
	iterating int
	sorting   int
}

// floatText preserves the Float marker even when shortest form is integral.
func floatText(v float64) string {
	s := strconv.FormatFloat(v, 'g', -1, 64)
	if !math.IsNaN(v) && !math.IsInf(v, 0) && !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

type interval struct{ start, end, step int64 }
type halfOpenInterval struct{ start, end int64 }
type ordered struct {
	set       bool
	keys      []any
	items     map[any]any
	iterating int
}

func newOrdered(set bool) *ordered { return &ordered{set: set, items: map[any]any{}} }

// Only callers with a known number of entries should use this. Do not
// mistake input length for distinct-key count in streaming tally code.
func newOrderedSized(set bool, size int) *ordered {
	return &ordered{set: set, keys: make([]any, 0, size), items: make(map[any]any, size)}
}
func (o *ordered) put(key, value any) {
	if _, ok := o.items[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.items[key] = value
}
func typeName(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case int64:
		return "integer"
	case float64:
		return "float"
	case string, *streamBinding:
		return "string"
	case *list:
		return "list"
	case *tupleValue:
		return "tuple"
	case *ordered:
		if x.set {
			return "set"
		}
		return "dictionary"
	case interval, halfOpenInterval:
		return "range"
	case *regexPattern:
		return "compiled regex"
	case *randomGenerator:
		return "random generator"
	case *globPattern:
		return "compiled glob"
	case *textReplacer:
		return "text replacer"
	case *timestampValue:
		return "timestamp"
	case durationValue:
		return "duration"
	case textLines:
		return "text line stream"
	case jsonStdinItems:
		return "JSON item result stream"
	case textTryLines:
		return "text result stream"
	case inputResult:
		return "result"
	case *enumValue:
		return x.kind.label()
	case *recordValue:
		return "record " + x.kind.name.Text
	case *module:
		return "package"
	case *function, builtin, lineBuiltin, spanBuiltin:
		return "function"
	default:
		if typedJSONEnabled {
			if s := typedJSONType(v); s != "" {
				return s
			}
		}
		return jpType(v)
	}
}
func (m *machine) boolean(at token.Pos, v any) bool {
	b, ok := v.(bool)
	if !ok {
		panic(expectedBoolean(at, typeName(v)))
	}
	return b
}
func expectedBoolean(at token.Pos, got string) *token.Diagnostic {
	return &token.Diagnostic{At: at, Range: token.Between(at, at.Point()), Code: token.InvalidValueType,
		Message: fmt.Sprintf("expected boolean, got %s", got)}
}

func (m *machine) key(at token.Pos, v any) any {
	switch v.(type) {
	case string, int64, bool:
		return v
	}
	m.fail(at, "dictionary keys and set elements must be strings, integers, or booleans")
	return nil
}
func (m *machine) intLiteral(e *ast.Expr) int64 {
	n, err := strconv.ParseInt(e.Text, 10, 64)
	if err != nil {
		m.fail(e.At, "integer literal is out of range")
	}
	return n
}
func (m *machine) floatLiteral(e *ast.Expr) float64 {
	n, err := strconv.ParseFloat(e.Text, 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
		m.fail(e.At, "float literal is out of range")
	}
	return n
}
func addInt(a, b int64) (int64, bool) {
	if b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b {
		return 0, false
	}
	return a + b, true
}
func (m *machine) unary(f *frame, e *ast.Expr) any {
	if e.Text == "-" && e.Args[0].Kind == "integer" && e.Args[0].Text == "9223372036854775808" {
		return int64(math.MinInt64)
	}
	return m.unaryValue(e, m.eval(f, e.Args[0]))
}
func (m *machine) unaryValue(e *ast.Expr, v any) any {
	if e.Text == "!" {
		return !m.boolean(e.At, v)
	}
	if e.Text == "~" {
		n, ok := v.(int64)
		if !ok {
			m.bitwiseError(e.At, "~", "expected Int, got %s", typeName(v))
		}
		return ^n
	}
	switch x := v.(type) {
	case int64:
		if e.Text == "+" {
			return x
		}
		if x == math.MinInt64 {
			m.fail(e.At, "integer overflow")
		}
		return -x
	case float64:
		if e.Text == "+" {
			return x
		}
		return -x
	}
	m.fail(e.At, "%s requires a number, got %s", e.Text, typeName(v))
	return nil
}
func (m *machine) binary(at token.Pos, op string, a, b any) any {
	switch op {
	case "&", "|", "^", "<<", ">>":
		return m.bitwise(at, op, a, b)
	}
	if op == "==" || op == "!=" {
		_, leftDuration := a.(durationValue)
		_, rightDuration := b.(durationValue)
		if leftDuration || rightDuration {
			failDatetime(at, "durations do not support %s; use datetime.DurationParts", op)
		}
		_, leftTimestamp := a.(*timestampValue)
		_, rightTimestamp := b.(*timestampValue)
		if leftTimestamp || rightTimestamp {
			failDatetime(at, "timestamps do not support %s; use datetime.Compare", op)
		}
		_, leftResult := a.(inputResult)
		_, rightResult := b.(inputResult)
		if leftResult || rightResult {
			panic(resultComparison(at, op))
		}
		eq := false
		if left, ok := a.(*enumValue); ok {
			if right, ok := b.(*enumValue); ok {
				if left.kind != right.kind {
					m.enumError(at, token.WordSpan(at, op), "cannot compare different enum types %s and %s", left.kind.label(), right.kind.label())
				}
				eq = left == right
			}
		} else if left, ok := a.(*recordValue); ok {
			if right, ok := b.(*recordValue); ok && left.kind == right.kind {
				var invalid string
				eq, invalid = m.equalRecord(at, left, right, 0)
				if invalid != "" {
					m.fail(at, "%s.%s does not support ==", left.kind.name.Text, invalid)
				}
			}
		} else if left, ok := a.(*tupleValue); ok {
			if right, ok := b.(*tupleValue); ok {
				var invalid string
				eq, invalid = m.equalTuple(at, left, right, 0)
				if invalid != "" {
					m.fail(at, "tuple%s does not support ==", invalid)
				}
			}
		} else if typeName(a) == typeName(b) {
			switch a.(type) {
			case nil, bool, int64, float64, string:
				eq = a == b
			default:
				m.fail(at, "%s values are not comparable", typeName(a))
			}
		}
		if op == "!=" {
			return !eq
		}
		return eq
	}
	if op == "<" || op == "<=" || op == ">" || op == ">=" {
		var relation int
		compare := func(less, more bool) int {
			if less {
				return -1
			}
			if more {
				return 1
			}
			return 0
		}
		ok := false
		switch x := a.(type) {
		case int64:
			if y, is := b.(int64); is {
				ok = true
				relation = compare(x < y, x > y)
			}
		case float64:
			if y, is := b.(float64); is {
				ok = true
				relation = compare(x < y, x > y)
			}
		case string:
			if y, is := b.(string); is {
				ok = true
				relation = strings.Compare(x, y)
			}
		}
		if !ok {
			m.fail(at, "%s requires comparable operands of the same type", op)
		}
		switch op {
		case "<":
			return relation < 0
		case "<=":
			return relation <= 0
		case ">":
			return relation > 0
		default:
			return relation >= 0
		}
	}
	switch x := a.(type) {
	case int64:
		if y, ok := b.(int64); ok {
			if op := decodeIntArithmetic(op); op != intNotArithmetic {
				return m.intArithmetic(at, op, x, y)
			}
		}
	case float64:
		if y, ok := b.(float64); ok {
			var result float64
			switch op {
			case "+":
				result = x + y
			case "-":
				result = x - y
			case "*":
				result = x * y
			case "/":
				if y == 0 {
					panic(m.runtimeDiagnostic(at, token.DivisionByZero, token.EmbeddedRuntime, "division by zero"))
				}
				result = x / y
			default:
				if op == "%" {
					panic(arithmeticOperandDiagnostic(at, op, "float", "float"))
				}
				m.fail(at, "%s is not defined for floats", op)
			}
			if math.IsInf(result, 0) || math.IsNaN(result) {
				m.fail(at, "float overflow")
			}
			return result
		}
	case string:
		if y, ok := b.(string); ok && op == "+" {
			if len(x)+len(y) > sourceLimit {
				m.fail(at, "string size limit exceeded")
			}
			return x + y
		}
	}
	if arithmeticOperator(op) {
		if d := arithmeticOperandDiagnostic(at, op, typeName(a), typeName(b)); d != nil {
			panic(d)
		}
	}
	m.fail(at, "%s is not defined for %s and %s", op, typeName(a), typeName(b))
	return nil
}

type intArithmeticOp uint8

const (
	intNotArithmetic intArithmeticOp = iota
	intAdd
	intSub
	intMul
	intDiv
	intRem
)

func decodeIntArithmetic(op string) intArithmeticOp {
	switch op {
	case "+":
		return intAdd
	case "-":
		return intSub
	case "*":
		return intMul
	case "/":
		return intDiv
	case "%":
		return intRem
	}
	return intNotArithmetic
}

func (m *machine) intArithmetic(at token.Pos, op intArithmeticOp, x, y int64) int64 {
	switch op {
	case intAdd:
		if n, ok := addInt(x, y); ok {
			return n
		}
	case intSub:
		if !(y > 0 && x < math.MinInt64+y || y < 0 && x > math.MaxInt64+y) {
			return x - y
		}
	case intMul:
		if x == 0 || y == 0 {
			return 0
		}
		if !(x == math.MinInt64 && y == -1 || y == math.MinInt64 && x == -1) {
			n := x * y
			if n/y == x {
				return n
			}
		}
	case intDiv, intRem:
		if y == 0 {
			panic(m.runtimeDiagnostic(at, token.DivisionByZero, token.EmbeddedRuntime, "division by zero"))
		}
		if op == intRem {
			return x % y
		}
		if x != math.MinInt64 || y != -1 {
			return x / y
		}
	default:
		panic("not an integer arithmetic operator")
	}
	m.fail(at, "integer overflow")
	return 0
}

func (m *machine) index(at token.Pos, keyExpr *ast.Expr, container, key any) any {
	switch v := container.(type) {
	case *list:
		i, ok := key.(int64)
		if !ok {
			m.fail(at, "list index must be an integer")
		}
		if i < 0 || i >= int64(v.length()) {
			listIndexBounds(at, keyExpr.Range, i, v.length())
		}
		return v.item(int(i))
	case string:
		i, ok := key.(int64)
		if !ok {
			m.fail(at, "string index must be an integer")
		}
		if i < 0 {
			panic(&token.Diagnostic{At: at, Range: keyExpr.Range, Code: token.IndexBounds,
				Message: fmt.Sprintf("string index %d out of bounds", i)})
		}
		if r, ok := m.stringIndex.at(v, i); ok {
			return string(r)
		}
		panic(&token.Diagnostic{At: at, Range: keyExpr.Range, Code: token.IndexBounds, Message: "string index out of bounds"})
	case *ordered:
		if v.set {
			m.fail(at, "sets cannot be indexed")
		}
		result, ok := v.items[m.key(at, key)]
		if !ok {
			m.fail(at, "missing dictionary key")
		}
		return result
	default:
		m.fail(at, "cannot index %s", typeName(container))
	}
	return nil
}

func incompatibleEnums(a, b any) bool {
	x, ok := a.(*enumValue)
	y, other := b.(*enumValue)
	return ok && other && x.kind != y.kind
}
