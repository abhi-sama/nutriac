package compiler

import (
	"fmt"
	"math"

	"github.com/nutria-lang/nutriac/token"
)

// +2^63 is outside Int's range, but -2^63 is representable by both types.
const intLimit = 0x1p63

func mathModule() *module {
	return &module{name: "math", native: map[string]builtin{
		"Abs":           absBuiltin("Abs", false),
		"TryAbs":        absBuiltin("TryAbs", true),
		"Sqrt":          sqrtBuiltin,
		"Min":           extremumBuiltin("Min", math.Min, func(a, b int64) bool { return a < b }),
		"Max":           extremumBuiltin("Max", math.Max, func(a, b int64) bool { return a > b }),
		"ToFloat":       toFloat,
		"ToInt":         toInt,
		"FloorToInt":    roundingBuiltin("FloorToInt", math.Floor, false),
		"CeilToInt":     roundingBuiltin("CeilToInt", math.Ceil, false),
		"TruncToInt":    roundingBuiltin("TruncToInt", math.Trunc, false),
		"TryFloorToInt": roundingBuiltin("TryFloorToInt", math.Floor, true),
		"TryCeilToInt":  roundingBuiltin("TryCeilToInt", math.Ceil, true),
		"TryTruncToInt": roundingBuiltin("TryTruncToInt", math.Trunc, true),
	}}
}

func sqrtBuiltin(_ *machine, at token.Pos, args []any) any {
	if len(args) != 1 {
		failNumericConversion(at, "math.Sqrt expects one Float argument")
	}
	x, ok := args[0].(float64)
	if !ok {
		failNumericConversion(at, "math.Sqrt expects Float, got %s", typeName(args[0]))
	}
	if math.IsNaN(x) || math.IsInf(x, 0) {
		failNumericConversion(at, "math.Sqrt expects a finite Float")
	}
	if x < 0 {
		failNumericConversion(at, "math.Sqrt expects a nonnegative Float, got %g", x)
	}
	// The domain check accepts both signs of zero; Sqrt preserves the sign.
	return math.Sqrt(x)
}

func toFloat(_ *machine, at token.Pos, args []any) any {
	if len(args) != 1 {
		failNumericConversion(at, "math.ToFloat expects one Int argument")
	}
	n, ok := args[0].(int64)
	if !ok {
		failNumericConversion(at, "math.ToFloat expects Int, got %s", typeName(args[0]))
	}
	f := float64(n)
	// MaxInt64 rounds to +2^63. Check before converting back to avoid
	// implementation-dependent overflow in the host conversion.
	if f >= intLimit || int64(f) != n {
		failNumericConversion(at, "math.ToFloat: %d cannot be represented exactly as Float", n)
	}
	return f
}

func toInt(_ *machine, at token.Pos, args []any) any {
	if len(args) != 1 {
		failNumericConversion(at, "math.ToInt expects one Float argument")
	}
	f, ok := args[0].(float64)
	if !ok {
		failNumericConversion(at, "math.ToInt expects Float, got %s", typeName(args[0]))
	}
	if !(f >= -intLimit && f < intLimit) {
		failNumericConversion(at, "math.ToInt: %g is outside the Int range", f)
	}
	if math.Trunc(f) != f {
		failNumericConversion(at, "math.ToInt: %g is not a whole number", f)
	}
	return int64(f)
}

// Both modes share the same rounding and range checks. Only the expected
// range failure is converted into a Result; argument diagnostics stay fatal.
func roundingBuiltin(name string, round func(float64) float64, recoverRange bool) builtin {
	operation := "math." + name
	return func(_ *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			failNumericConversion(at, "%s expects one Int or Float argument", operation)
		}
		var n int64
		switch v := args[0].(type) {
		case int64:
			n = v // Don't route large integers through binary64.
		case float64:
			if math.IsNaN(v) || math.IsInf(v, 0) {
				failNumericConversion(at, "%s expects a finite Float", operation)
			}
			rounded := round(v)
			if rounded < -intLimit || rounded >= intLimit {
				message := fmt.Sprintf("%s: rounding %g produces a value outside the Int range", operation, v)
				return numericRangeFailure(at, message, recoverRange)
			}
			n = int64(rounded)
		default:
			failNumericConversion(at, "%s expects Int or Float, got %s", operation, typeName(args[0]))
		}
		if recoverRange {
			return inputResult{value: n}
		}
		return n
	}
}

func absBuiltin(name string, recoverRange bool) builtin {
	operation := "math." + name
	return func(_ *machine, at token.Pos, args []any) any {
		if len(args) != 1 {
			failNumericConversion(at, "%s expects one Int or Float argument", operation)
		}
		var value any
		switch v := args[0].(type) {
		case int64:
			if v == math.MinInt64 {
				return numericRangeFailure(at, fmt.Sprintf("%s: absolute value of %d is outside the Int range", operation, v), recoverRange)
			}
			if v < 0 {
				v = -v
			}
			value = v
		case float64:
			value = math.Abs(v)
		default:
			failNumericConversion(at, "%s expects Int or Float, got %s", operation, typeName(args[0]))
		}
		if recoverRange {
			return inputResult{value: value}
		}
		return value
	}
}

func extremumBuiltin(name string, compareFloat func(float64, float64) float64, preferFirst func(int64, int64) bool) builtin {
	operation := "math." + name
	return func(_ *machine, at token.Pos, args []any) any {
		if len(args) != 2 {
			failNumericConversion(at, "%s expects exactly two numeric arguments", operation)
		}
		switch a := args[0].(type) {
		case int64:
			if b, ok := args[1].(int64); ok {
				if preferFirst(a, b) {
					return a
				}
				return b
			}
		case float64:
			if b, ok := args[1].(float64); ok {
				// math.Min and math.Max choose the correct sign for mixed signed zeros.
				return compareFloat(a, b)
			}
		}
		failNumericConversion(at, "%s expects two Ints or two Floats, got %s and %s", operation, typeName(args[0]), typeName(args[1]))
		return nil // failNumericConversion does not return
	}
}

func numericRangeFailure(at token.Pos, message string, recoverRange bool) any {
	if recoverRange {
		return inputResult{failure: &inputFailure{code: "out_of_range", message: message}}
	}
	failNumericConversion(at, "%s", message)
	return nil // failNumericConversion does not return
}

// Keep error construction out of successful native call sites.
//
//go:noinline
func failNumericConversion(at token.Pos, format string, args ...any) {
	panic(&token.Diagnostic{At: at, Code: token.NumericConversion, Message: fmt.Sprintf(format, args...)})
}
