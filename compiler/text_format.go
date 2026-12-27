package compiler

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

const textFormatMaxPrecision = 16

// scanTextFormat walks the original template once. emit receives nonempty
// literal spans, or an empty literal with the next zero-based argument index.
// A precision of -1 means default scalar rendering. A nil emitter validates
// the same grammar without creating a result or token list.
func scanTextFormat(template string, emit func(literal string, index, precision int)) (count int, issue string) {
	for i := 0; i < len(template); {
		offset := strings.IndexAny(template[i:], "{}")
		if offset == -1 {
			if emit != nil {
				emit(template[i:], -1, -1)
			}
			break
		}
		j := i + offset
		if offset > 0 && emit != nil {
			emit(template[i:j], -1, -1)
		}
		brace := template[j]
		i = j + 1
		if i < len(template) && template[i] == brace {
			if emit != nil {
				emit(template[j:i], -1, -1)
			}
			i++
			continue
		}
		if brace == '}' {
			return count, fmt.Sprintf("unmatched '}' at template byte %d; use '}}' for a literal brace", j+1)
		}
		precision := -1
		if i == len(template) {
			return count, fmt.Sprintf("unmatched '{' at template byte %d", j+1)
		}
		switch template[i] {
		case '}':
			i++
		case ':':
			if i+2 >= len(template) || template[i+1] != '.' || !formatDigit(template[i+2]) {
				return count, formatBadField(j)
			}
			i += 2
			precision = int(template[i] - '0')
			i++
			if i < len(template) && formatDigit(template[i]) {
				precision = 10*precision + int(template[i]-'0')
				i++
			}
			if precision > textFormatMaxPrecision || (i < len(template) && formatDigit(template[i])) {
				return count, fmt.Sprintf("precision must be 0 through 16 (one or two digits) at template byte %d", j+1)
			}
			if i+1 >= len(template) || template[i] != 'f' || template[i+1] != '}' {
				return count, formatBadField(j)
			}
			i += 2
		default:
			return count, formatBadField(j)
		}
		if emit != nil {
			emit("", count, precision)
		}
		count++
	}
	return count, ""
}

func formatDigit(b byte) bool { return b >= '0' && b <= '9' }

func formatBadField(offset int) string {
	return fmt.Sprintf("expected '{}' or '{:.Nf}' at template byte %d; use '{{' for a literal brace", offset+1)
}

func formatCountIssue(want, got int) string {
	return fmt.Sprintf("template needs %d value(s), got %d", want, got)
}

func checkFormatTemplate(template string, got int) string {
	if len(template) > sourceLimit {
		return "template exceeds 1 MiB"
	}
	want, issue := scanTextFormat(template, nil)
	if issue == "" && want != got {
		return formatCountIssue(want, got)
	}
	return issue
}

// Static checks apply only to the standard package, including import aliases.
func (m *machine) checkFormatLiteral(e *ast.Expr, fn *function, visible map[string]token.Pos) {
	if e.Kind != "call" || len(e.Args) < 2 || e.Args[1].Kind != "string" {
		return
	}
	callee, tmpl := e.Args[0], e.Args[1]
	if callee.Kind != "member" || callee.Text != "Format" || len(callee.Args) != 1 || callee.Args[0].Kind != "identifier" {
		return
	}
	alias := callee.Args[0].Text
	if _, shadowed := visible[alias]; shadowed || fn.ambiguousImports[alias] {
		return
	}
	mod := fn.imports[alias]
	if mod == nil || mod.name != "text" || mod.native == nil {
		return
	}
	if issue := checkFormatTemplate(tmpl.Text, len(e.Args)-2); issue != "" {
		// Decoded byte offsets are not source columns, especially when the
		// literal contains Unicode or escapes. Point to the original span.
		m.report(&token.Diagnostic{At: tmpl.At, Range: tmpl.Range, Code: token.InvalidTextFormat, Message: "text.Format: " + issue})
	}
}

// Keep cold diagnostic construction out of callers.
//
//go:noinline
func failTextFormat(at token.Pos, issue string) {
	panic(&token.Diagnostic{At: at, Code: token.InvalidTextFormat, Message: "text.Format: " + issue})
}

func (m *machine) formatText(at token.Pos, args []any) any {
	if len(args) == 0 {
		failTextFormat(at, "expected a String template followed by values")
	}
	template, ok := args[0].(string)
	if !ok {
		failTextFormat(at, "expected a String template, got "+typeName(args[0]))
	}
	return m.renderTextFormat(at, template, args[1:])
}

func (m *machine) renderTextFormat(at token.Pos, template string, values []any) string {
	if len(template) > sourceLimit {
		failTextFormat(at, "template exceeds 1 MiB")
	}
	m.charge(at, 1+(len(template)+15)/16)
	var b strings.Builder
	grow := func(n int) {
		size := b.Len() + n
		if size > sourceLimit {
			failTextFormat(at, "output exceeds 1 MiB")
		}
		m.charge(at, (size+15)/16-(b.Len()+15)/16)
		if size > b.Cap() {
			capacity := max(size, max(len(template), min(sourceLimit, 2*b.Cap())))
			m.charge(at, (b.Len()+15)/16)
			prefix := b.String()
			b = strings.Builder{}
			b.Grow(capacity)
			b.WriteString(prefix)
		}
	}
	appendString := func(s string) {
		grow(len(s))
		b.WriteString(s)
	}
	// Longest fixed result: sign, 309 integer digits, dot, and 16 decimals.
	var scratch [336]byte
	unchanged := false
	count, issue := scanTextFormat(template, func(literal string, index, precision int) {
		if index < 0 {
			if len(literal) == len(template) {
				unchanged = true
			} else {
				appendString(literal)
			}
			return
		}
		if index >= len(values) {
			return // Count remaining fields for a concise arity diagnostic.
		}
		m.step(at)
		value := values[index]
		out := scratch[:0]
		if precision >= 0 {
			f, ok := value.(float64)
			if !ok {
				failTextFormat(at, fmt.Sprintf("value %d for fixed precision must be a Float, got %s", index+1, typeName(value)))
			}
			// Go's fixed conversion rounds the stored binary64 value once,
			// ties to even, and preserves the sign when rounding to zero.
			out = strconv.AppendFloat(out, f, 'f', precision, 64)
		} else {
			switch v := value.(type) {
			case nil:
				appendString("null")
				return
			case string:
				appendString(v)
				return
			case bool:
				out = strconv.AppendBool(out, v)
			case int64:
				out = strconv.AppendInt(out, v, 10)
			case float64:
				out = strconv.AppendFloat(out, v, 'g', -1, 64)
			default:
				failTextFormat(at, fmt.Sprintf("value %d must be a scalar, got %s", index+1, typeName(value)))
			}
		}
		grow(len(out))
		b.Write(out)
	})
	if issue != "" {
		failTextFormat(at, issue)
	}
	if count != len(values) {
		failTextFormat(at, formatCountIssue(count, len(values)))
	}
	if unchanged {
		return template
	}
	return b.String()
}
