package compiler

import (
	"fmt"
	"strings"
	"strconv"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// ArgumentRules describes the audited outer-kind/arity rules for a resolved
// native export. MaxArgs -1 denotes variadic. Each alternative describes
// positional arguments; a null kind list is unknown, not a guarantee that
// every value is valid. A variadic final position repeats.
type ArgumentRules struct {
	MinArgs      int          `json:"min_args"`
	MaxArgs      int          `json:"max_args"`
	Alternatives [][][]string `json:"alternatives"`
}

// Compact explicit signatures are stored beside their doc records, not
// inferred from display strings. Format: min/max digits (or * for max),
// then argument-count/type diagnostic codes, then positional kind masks.
// A semicolon separates correlated alternatives, ? means unknown.
// Diagnostic suffix 0 uses the runtime's existing uncoded diagnostic.
type nativeRule struct {
	min, max                   int
	countCode, kindCode, forms string
}

func decodeNativeRule(raw string) (r nativeRule, ok bool) {
	if len(raw) < 3 || raw[0] < '0' || raw[0] > '9' || raw[2] != '/' {
		return r, false
	}
	r.min = int(raw[0] - '0')
	if raw[1] == '*' {
		r.max = -1
	} else if raw[1] >= '0' && raw[1] <= '9' {
		r.max = int(raw[1] - '0')
	} else {
		return r, false
	}
	r.countCode, raw, ok = strings.Cut(raw[3:], "/")
	if !ok {
		return r, false
	}
	r.kindCode, r.forms, ok = strings.Cut(raw, "/")
	return r, ok
}

// The labels describe value kinds, not new language contracts.
func nativeKindLabel(c byte) string {
	switch c {
	case 'i':
		return "Int"
	case 'f':
		return "Float"
	case 's':
		return "String"
	case 'b':
		return "Bool"
	case 'l':
		return "List"
	case 'd':
		return "Dict"
	case 'e':
		return "Set"
	case 't':
		return "Tuple"
	case 'n':
		return "null"
	case 'u':
		return "Function"
	case 'r':
		return "Result"
	case 'T':
		return timestampContractLabel
	case 'D':
		return "duration"
	case 'G':
		return "compiled glob"
	case 'Q':
		return "compiled regex"
	case 'X':
		return "text replacer"
	case 'R':
		return "random generator"
	case 'L':
		return "text line stream"
	case 'P':
		return "compiled JSONPath"
	}
	return ""
}

func nativeLabels(mask string) []string {
	if mask == "?" || mask == "" {
		return nil
	}
	labels := make([]string, 0, len(mask))
	for i := 0; i < len(mask); i++ {
		labels = append(labels, nativeKindLabel(mask[i]))
	}
	return labels
}

func docArgumentRules(raw string) *ArgumentRules {
	r, ok := decodeNativeRule(raw)
	if !ok {
		return nil
	}
	out := &ArgumentRules{MinArgs: r.min, MaxArgs: r.max}
	for _, form := range strings.Split(r.forms, ";") {
		positions := make([][]string, 0)
		if form != "" {
			for _, mask := range strings.Split(form, ",") {
				positions = append(positions, nativeLabels(mask))
			}
		}
		out.Alternatives = append(out.Alternatives, positions)
	}
	return out
}

// Match only actual resolved standard-module native exports. A package
// name, alias spelling or function-valued local is not sufficient proof.
type nativeRuleKey struct {
	module *module
	name   string
}

func (m *machine) nativeCallRule(callee *ast.Expr, fn *function, visible map[string]token.Pos) string {
	key := nativeRuleKey{name: callee.Text}
	path := "builtin"
	switch callee.Kind {
	case "identifier":
		if _, local := visible[callee.Text]; local || fn.imports[callee.Text] != nil || fn.ambiguousImports[callee.Text] || fn.pkg.partial || fn.pkg.ambiguous[callee.Text] || fn.pkg.funcs[callee.Text] != nil || core[callee.Text] == nil {
			return ""
		}
	case "member":
		if len(callee.Args) != 1 || callee.Args[0].Kind != "identifier" || !exported(callee.Text) {
			return ""
		}
		alias := callee.Args[0].Text
		if _, local := visible[alias]; local || fn.ambiguousImports[alias] {
			return ""
		}
		mod := fn.imports[alias]
		if mod == nil || mod.partial || mod.ambiguous[callee.Text] || mod.hostCalls != nil || mod.native[callee.Text] == nil || mod.funcs[callee.Text] != nil {
			return ""
		}
		key.module = mod
		if raw, ok := m.check.nativeRules[key]; ok {
			return raw
		}
		path = ""
		for _, standard := range standardPackages {
			if docPackageName(standard.path) == mod.name {
				path = standard.path
				break
			}
		}
		if path == "" {
			return ""
		}
	default:
		return ""
	}
	if raw, ok := m.check.nativeRules[key]; ok {
		return raw
	}
	_, entries := docSection(standardDocs, path)
	_, _, raw, ok := docExportLine(entries, path, callee.Text, "(")
	if !ok || raw == "0*/0/0/?" {
		raw = "" // unconstrained variadic: there is nothing to prove
	}
	if m.check.nativeRules == nil {
		m.check.nativeRules = make(map[nativeRuleKey]string)
	}
	m.check.nativeRules[key] = raw
	return raw
}

func nativeCode(s string) string {
	if s == "0" {
		return ""
	}
	return "N" + s
}

func nativeAccepts(mask string, p nominalProof) bool {
	if mask == "" || mask == "?" || p == (nominalProof{}) {
		return true
	}
	if p.record != nil || p.enum != nil {
		return false
	}
	for i := 0; i < len(mask); i++ {
		if p.other == nativeKindLabel(mask[i]) {
			return true
		}
	}
	return false
}

// Report only when every alternative is contradicted by known facts. Pick
// the first position at which the longest viable prefix becomes impossible.
func (m *machine) checkNativeArguments(e *ast.Expr, fn *function, raw string, proof func(*ast.Expr) nominalProof) {
	r, ok := decodeNativeRule(raw)
	if !ok {
		return
	}
	name := e.Args[0].Text
	if callee := e.Args[0]; callee.Kind == "member" {
		name = fn.imports[callee.Args[0].Text].name + "." + name
	}
	actual := len(e.Args) - 1
	if actual < r.min || r.max >= 0 && actual > r.max {
		if r.countCode == "3025" && r.min == r.max {
			m.report(wrongArgumentCount(e.At, name, r.min, actual))
			return
		}
		expected := fmt.Sprintf("%d", r.min)
		if r.max < 0 {
			expected = fmt.Sprintf("at least %d", r.min)
		} else if r.min != r.max {
			expected = fmt.Sprintf("%d to %d", r.min, r.max)
		}
		m.report(&token.Diagnostic{At: e.At, Range: token.WordSpan(e.At, "("), Code: nativeCode(r.countCode), Message: fmt.Sprintf("%s expects %s arguments, got %d", name, expected, actual)})
		return
	}
	best := -1
	masks := ""
	forms := r.forms
	for {
		form, rest, more := strings.Cut(forms, ";")
		remaining := form
		mask := "?"
		mismatch := -1
		for i, arg := range e.Args[1:] {
			if remaining != "" {
				mask, remaining, _ = strings.Cut(remaining, ",")
			}
			if !nativeAccepts(mask, proof(arg)) {
				mismatch = i
				break
			}
		}
		if mismatch < 0 {
    		if actual == 1 && (name == "text.CodePoint" || name == "text.FromCodePoint") {
        		m.checkTextScalarLiteral(name, e.Args[1])
    		}
    		return
		}
		if mismatch > best {
			best, masks = mismatch, mask
		} else if mismatch == best {
			for _, k := range mask {
				if !strings.ContainsRune(masks, k) {
					masks += string(k)
				}
			}
		}
		if !more {
			break
		}
		forms = rest
	}
	if best >= 0 {
		arg := e.Args[best+1]
		got := proof(arg)
		m.report(&token.Diagnostic{At: e.At, Range: arg.Range, Code: nativeCode(r.kindCode), Message: fmt.Sprintf("%s: argument %d expects %s, got %s", name, best+1, strings.Join(nativeLabels(masks), " or "), got.label())})
	}
}

func (m *machine) checkTextScalarLiteral(name string, arg *ast.Expr) {
    if name == "text.CodePoint" {
        if arg.Kind == "string" {
            if _, ok := singleTextScalar(arg.Text); !ok {
                m.report(textScalarDiagnostic(arg.At, arg.Range, name, codePointCountMessage))
            }
        }
        return
    }

    literal := arg
    sign := ""
    if arg.Kind == "unary" && (arg.Text == "-" || arg.Text == "+") {
        sign, literal = arg.Text, arg.Args[0]
    }
    if literal.Kind != "integer" {
        return
    }
    if sign != "-" || literal.Text != "9223372036854775808" {
        n, err := strconv.ParseInt(literal.Text, 10, 64)
        if err != nil {
            return
        }
        if sign == "-" {
            n = -n
        }
        if validTextScalar(n) {
            return
        }
    }
    m.report(textScalarDiagnostic(arg.At, arg.Range, name, codePointValueMessage))
}
