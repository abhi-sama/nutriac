package compiler

import (
	"fmt"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

type parameterContract struct {
	typedJSONContractState
	slot      int
	kind      string
	enum      *enumType
	record    *recordType
	timestamp bool
}

const timestampContractLabel = "datetime.Timestamp"

func isTimestampContract(imports map[string]*module, name string) bool {
	alias, member, qualified := strings.Cut(name, ".")
	if !qualified || member != "Timestamp" {
		return false
	}
	mod := imports[alias]
	return mod != nil && mod.datetime
}

func knownContract(kind string) bool {
	switch kind {
	case "Int", "Float", "Bool", "String", "List", "Dict", "Set", "Tuple":
		return true
	default:
		return false
	}
}

func knownReturnContract(kind string) bool {
	return kind == "Result" || knownContract(kind)
}

func (m *machine) checkReturnContract(fn *function, at token.Pos, site string, value any) {
	if typedJSONEnabled {
		if handled, ok := m.typedJSONReturnMatches(fn, at, value); handled {
			if ok {
				return
			}
			failReturnContract(fn, at, site, "deep contract mismatch, got "+contractActual(value))
		}
	}
	if fn.returnTimestamp {
		if _, ok := value.(*timestampValue); ok {
			return
		}
		failReturnContract(fn, at, site, "got "+contractActual(value))
	}
	if fn.returnEnum != nil {
		if v, ok := value.(*enumValue); ok && v.kind == fn.returnEnum {
			return
		}
		failReturnContract(fn, at, site, "got "+contractActual(value))
	}
	if fn.returnRecord != nil {
		if matchesRecordContract(fn.returnRecord, value) {
			return
		}
		failReturnContract(fn, at, site, "got "+contractActual(value))
	}
	got := contractKind(value)
	if _, ok := value.(inputResult); ok {
		got = "Result"
	}
	if got == fn.decl.Return.Type.Text {
		return
	}
	if got == "" {
		got = typeName(value)
	}
	failReturnContract(fn, at, site, "got "+got)
}

func failReturnContract(fn *function, at token.Pos, site, detail string) {
	panic(returnContractDiagnostic(fn, at, site, detail))
}

func returnContractDiagnostic(fn *function, at token.Pos, site, detail string) *token.Diagnostic {
	name := fn.decl.Name.Text
	if recv := fn.decl.Receiver.Text; recv != "" {
		name = recv + "::" + name
	}
	return &token.Diagnostic{At: at, Range: token.WordSpan(at, site), Code: token.ReturnContractMismatch,
		Message: fmt.Sprintf("%s: return contract expects %s, %s", name, fn.decl.Return.Type.Text, detail)}
}

func contractKind(value any) string {
	switch v := value.(type) {
	case int64:
		return "Int"
	case float64:
		return "Float"
	case bool:
		return "Bool"
	case string:
		return "String"
	case *list:
		return "List"
	case *tupleValue:
		return "Tuple"
	case *ordered:
		if v.set {
			return "Set"
		}
		return "Dict"
	default:
		return ""
	}
}

func (m *machine) checkContracts(fn *function, at token.Pos, args []any, argExprs []*ast.Expr) {
	for _, c := range fn.contracts {
		value := args[c.slot]
		got := contractKind(value)
		handled, valid := false, false
		if typedJSONEnabled {
			handled, valid = m.typedJSONParamMatches(c, at, value)
		}
		if handled {
			if valid {
				continue
			}
			got = contractActual(value) + " with invalid deep data"
		} else if c.enum != nil {
			if v, ok := value.(*enumValue); ok && v.kind == c.enum {
				continue
			}
		} else if c.record != nil {
			if matchesRecordContract(c.record, value) {
				continue
			}
		} else if c.timestamp {
			if _, ok := value.(*timestampValue); ok {
				continue
			}
		} else if got == c.kind {
			continue
		}
		if got == "" {
			got = contractActual(value)
		}
		var span token.Span
		index := c.slot
		if fn.decl.Receiver.Text != "" {
			index--
		}
		if index >= 0 && index < len(argExprs) {
			span = argExprs[index].Range
		}
		panic(&token.Diagnostic{At: at, Range: span, Code: token.ContractMismatch,
			Message: fmt.Sprintf("%s: parameter %s expects %s, got %s", fn.decl.Name.Text, fn.decl.Params[c.slot].Text, c.kind, got)})
	}
}

func matchesRecordContract(expected *recordType, value any) bool {
	v, ok := value.(*recordValue)
	return ok && v.kind == expected
}

func contractActual(value any) string {
	if _, ok := value.(*timestampValue); ok {
		return timestampContractLabel
	}
	if v, ok := value.(*recordValue); ok {
		return v.kind.updateLabel()
	}
	if got := contractKind(value); got != "" {
		return got
	}
	return typeName(value)
}
