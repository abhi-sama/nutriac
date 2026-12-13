package compiler

import (
	"fmt"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

type parameterContract struct {
	slot int
	kind string
}

func knownContract(kind string) bool {
	switch kind {
	case "Int", "Float", "Bool", "String", "List", "Dict", "Set", "Tuple":
		return true
	default:
		return false
	}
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
		if got == c.kind {
			continue
		}
		if got == "" {
			got = typeName(value)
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
