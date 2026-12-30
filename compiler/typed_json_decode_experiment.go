//go:build nutria_experimental_typed_json

package compiler

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

const maxTypedJSONErrors = 16

func typedJSONSpecialName(s string) bool {
	switch s {
	case "Decode", "TryDecode", "Encode", "TryEncode", "Schema":
		return true
	}
	return false
}
func typedJSONSpecialCallee(fn *function, callee *ast.Expr, visible map[string]token.Pos) bool {
	if callee.Kind != "member" || len(callee.Args) != 1 || callee.Args[0].Kind != "identifier" || !typedJSONSpecialName(callee.Text) {
		return false
	}
	alias := callee.Args[0].Text
	if _, local := visible[alias]; local || fn.ambiguousImports[alias] {
		return false
	}
	mod := fn.imports[alias]
	return mod != nil && mod.name == "json" && mod.hostCalls == nil && mod.native[callee.Text] != nil && mod.funcs[callee.Text] == nil
}
func (m *machine) rejectTypedJSONMember(fn *function, e *ast.Expr, visible map[string]token.Pos) bool {
	if !typedJSONSpecialCallee(fn, e, visible) {
		return false
	}
	m.report(&token.Diagnostic{At: e.At, Range: e.Range, Code: token.InvalidJSONTarget, Message: "typed JSON APIs require a direct call with a static type operand"})
	return true
}
func (m *machine) bindTypedJSONCall(fn *function, e *ast.Expr, visible map[string]token.Pos) (nominalProof, bool) {
	if e.Kind != "call" || !typedJSONSpecialCallee(fn, e.Args[0], visible) {
		return nominalProof{}, false
	}
	name := e.Args[0].Text
	index := 2
	if name == "Schema" {
		index = 1
	}
	arity := len(e.Args) - 1
	if name == "Schema" && (arity < 1 || arity > 2) || name != "Schema" && arity != 2 {
		m.report(wrongArgumentCount(e.At, "json."+name, index, arity))
		return nominalProof{}, true
	}
	target := e.Args[index]
	text := target.Text
	if target.Kind == "member" && len(target.Args) == 1 && target.Args[0].Kind == "identifier" {
		text = target.Args[0].Text + "." + target.Text
	} else if target.Kind != "typedJSONTypeOperand" && target.Kind != "typedJSONTarget" && target.Kind != "identifier" {
		m.report(&token.Diagnostic{At: target.At, Range: target.Range, Code: token.InvalidJSONTarget, Message: "expected a static Nutria type operand"})
		return nominalProof{}, true
	}
	s, err := shapeFromText(fn.pkg, fn.imports, text)
	if err == nil {
		err = validateTypedJSONShape(s, true)
	}
	if err != nil {
		m.report(&token.Diagnostic{At: target.At, Range: target.Range, Code: token.InvalidJSONTarget, Message: err.Error()})
		return nominalProof{}, true
	}
	// The checker and execution linker share syntax in prepared programs.
	// Only execution linking replaces this one operand with a private,
	// immutable plan, never exposed as a first-class guest Type value.
	if m.check == nil {
		target.Kind = "typedJSONTarget"
		target.Text = text
		target.StringValue = s
	}
	switch name {
	case "TryDecode", "TryEncode":
		return nominalProof{other: "Result"}, true
	case "Encode":
		return nominalProof{other: "String"}, true
	case "Schema":
		return nominalProof{other: "Dict"}, true
	}
	if s.nullable {
		return nominalProof{}, true
	}
	if s.record != nil || s.enum != nil {
		return nominalProof{record: s.record, enum: s.enum}, true
	}
	return nominalProof{other: s.kind}, true
}

func typedJSONShapeLabel(s *typedJSONShape) string {
	label := s.kind
	if s.record != nil {
		label = s.record.updateLabel()
	} else if s.enum != nil {
		label = s.enum.label()
	} else if s.elem != nil {
		if s.kind == "Dict" {
			label += "[String," + typedJSONShapeLabel(s.elem) + "]"
		} else {
			label += "[" + typedJSONShapeLabel(s.elem) + "]"
		}
	}
	if s.nullable {
		label += "?"
	}
	return label
}

func registerTypedJSONDecode(mod *module) {
	mod.native["Decode"] = decodeDocumentCall(false)
	mod.native["TryDecode"] = decodeDocumentCall(true)
	mod.native["Schema"] = schemaDocumentCall
	mod.native["Encode"] = encodeTypedJSONCall(false)
	mod.native["TryEncode"] = encodeTypedJSONCall(true)
	for _, name := range []string{"Decode", "TryDecode", "Schema", "Encode", "TryEncode"} {
		mod.callModes[name] = nativeSpan
	}
}

func decodeDocumentCall(try bool) builtin {
	name := "json.Decode"
	if try {
		name = "json.TryDecode"
	}
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 2 {
			panic(wrongArgumentCount(at, name, 2, len(args)))
		}
		doc, ok := args[0].(*jsonDocument)
		if !ok || doc == nil {
			panic(typedJSONArgumentDiagnostic(m, at, 0, name+" expects JSON Document; parse first with json.Parse or json.TryParse"))
		}
		target, ok := args[1].(*typedJSONShape)
		if !ok || target == nil {
			panic(&token.Diagnostic{At: at, Code: token.InvalidJSONTarget, Message: "typed JSON target must be a statically resolved contract"})
		}
		d := typedJSONDecoder{m: m, at: at, doc: doc}
		v := d.decode(0, target, 0)
		if len(d.errors) != 0 {
			f := &inputFailure{code: "invalid_shape", message: fmt.Sprintf("JSON does not match %s: %d validation error(s)", typedJSONShapeLabel(target), len(d.errors)), details: &d.errors[0], moreDetails: d.errors[1:], detailsTruncated: d.truncated}
			if try {
				return inputResult{failure: f}
			}
			diag := &token.Diagnostic{At: at, Code: token.InvalidJSONShape, Message: f.message}
			for _, x := range d.errors {
				detail := fmt.Sprintf("%s at JSON Pointer %q, bytes [%d,%d): expected %s, got %s", x.message, x.path, x.start, x.end, x.expected, x.actual)
				if x.pathTruncated {
					detail += " (path truncated)"
				}
				diag.Details = append(diag.Details, detail)
			}
			if d.truncated {
				diag.Details = append(diag.Details, "additional validation errors omitted")
			}
			panic(diag)
		}
		if try {
			return inputResult{value: v}
		}
		return v
	}
}

type typedJSONDecoder struct {
	m         *machine
	at        token.Pos
	doc       *jsonDocument
	path      []documentPathPart
	errors    []documentDiagnostic
	truncated bool
}

func boundedJSONPointer(parts []documentPathPart) (string, bool) {
	var b strings.Builder
	for _, p := range parts {
		key := p.key
		if p.array {
			key = strconv.Itoa(p.index)
		}
		if b.Len()+1 > maxDocumentPath {
			return b.String(), true
		}
		b.WriteByte('/')
		for _, r := range key {
			s := string(r)
			if r == '~' {
				s = "~0"
			} else if r == '/' {
				s = "~1"
			}
			if b.Len()+len(s) > maxDocumentPath {
				return b.String(), true
			}
			b.WriteString(s)
		}
	}
	return b.String(), false
}
func (d *typedJSONDecoder) invalid(code, expected, actual, message string, start, end int) {
	d.m.charge(d.at, 0)
	if len(d.errors) >= maxTypedJSONErrors {
		d.truncated = true
		return
	}
	path, truncated := boundedJSONPointer(d.path)
	d.m.charge(d.at, 1+(len(path)+15)/16)
	d.errors = append(d.errors, documentDiagnostic{code: code, path: path, pathTruncated: truncated, expected: expected, actual: actual, message: message, start: start, end: end})
}
func documentKindLabel(k documentKind) string {
	switch k {
	case documentNull:
		return "null"
	case documentBool:
		return "Bool"
	case documentNumber:
		return "number"
	case documentString:
		return "String"
	case documentArray:
		return "List"
	case documentObject:
		return "Dict"
	default:
		return "key"
	}
}
func (d *typedJSONDecoder) raw(t *documentToken) string { return d.doc.source[t.start:t.end] }
func (d *typedJSONDecoder) text(t *documentToken, owned bool) string {
	raw := d.raw(t)
	d.m.charge(d.at, 1+(len(raw)+15)/16)
	key := raw[1 : len(raw)-1]
	if strings.ContainsRune(key, '\\') {
		var out string
		// A document is published only after strict lexical validation.
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			panic("invalid private JSON document string")
		}
		return out
	}
	if owned {
		return strings.Clone(key)
	}
	return key
}
func (d *typedJSONDecoder) wrong(t *documentToken, s *typedJSONShape) any {
	d.invalid("wrong_kind", typedJSONShapeLabel(s), documentKindLabel(t.kind), "unexpected JSON kind", int(t.start), int(t.end))
	return nil
}
func (d *typedJSONDecoder) decode(i int, s *typedJSONShape, depth int) any {
	if d.truncated {
		return nil
	}
	d.m.step(d.at)
	if depth > maxDocumentDepth {
		panic(&token.Diagnostic{At: d.at, Code: token.JSONDocumentLimit, Message: "typed decode nesting limit exceeded"})
	}
	t := d.doc.tokens.at(i)
	if t.kind == documentNull {
		if s.nullable {
			return nil
		}
		return d.wrong(t, s)
	}
	if s.record != nil {
		if t.kind != documentObject {
			return d.wrong(t, s)
		}
		r := s.record
		d.m.charge(d.at, len(r.fields))
		out := newRecordValue(r, len(r.fields))
		present := make([]bool, len(r.fields))
		for k := i + 1; k < int(t.next) && !d.truncated; {
			kt := d.doc.tokens.at(k)
			key := d.text(kt, false)
			child := int(kt.next)
			vt := d.doc.tokens.at(child)
			d.path = append(d.path, documentPathPart{key: key})
			if slot, ok := r.slots[key]; ok {
				present[slot] = true
				out.values[slot] = d.decode(child, typedJSONFieldShape(r, slot), depth+1)
			} else {
				d.invalid("unknown_field", "declared record field", "unknown field", "unknown record field", int(kt.start), int(kt.end))
			}
			d.path = d.path[:len(d.path)-1]
			k = int(vt.next)
		}
		for j, field := range r.fields {
			if d.truncated {
				break
			}
			if !present[j] {
				d.path = append(d.path, documentPathPart{key: field.Name.Text})
				d.invalid("missing_field", typedJSONShapeLabel(typedJSONFieldShape(r, j)), "missing", "required field is missing", int(t.end)-1, int(t.end)-1)
				d.path = d.path[:len(d.path)-1]
			}
		}
		return out
	}
	if s.enum != nil {
		if t.kind != documentString {
			return d.wrong(t, s)
		}
		if v := s.enum.variants[d.text(t, false)]; v != nil {
			return v
		}
		d.invalid("unknown_variant", s.enum.label(), "String", "unknown enum variant", int(t.start), int(t.end))
		return nil
	}
	switch s.kind {
	case "Bool":
		if t.kind != documentBool {
			return d.wrong(t, s)
		}
		return d.raw(t) == "true"
	case "String":
		if t.kind != documentString {
			return d.wrong(t, s)
		}
		return d.text(t, true)
	case "Int", "Float":
		if t.kind != documentNumber {
			return d.wrong(t, s)
		}
		raw := d.raw(t)
		d.m.charge(d.at, 1+(len(raw)+15)/16)
		if s.kind == "Int" {
			if n, ok := typedJSONInt(raw); ok {
				return n
			}
		} else {
			if n, ok := typedJSONFloat(raw); ok {
				return n
			}
		}
		d.invalid("number_not_representable", s.kind, "number", "JSON number is not exactly representable by the target", int(t.start), int(t.end))
		return nil
	case "List":
		if t.kind != documentArray {
			return d.wrong(t, s)
		}
		size := 0
		for k := i + 1; k < int(t.next); k = int(d.doc.tokens.at(k).next) {
			d.m.step(d.at)
			size++
		}
		d.m.charge(d.at, size)
		out := make([]any, size)
		for k, j := i+1, 0; k < int(t.next) && !d.truncated; j++ {
			d.path = append(d.path, documentPathPart{index: j, array: true})
			out[j] = d.decode(k, s.elem, depth+1)
			d.path = d.path[:len(d.path)-1]
			k = int(d.doc.tokens.at(k).next)
		}
		return &list{boxed: out}
	case "Dict":
		if t.kind != documentObject {
			return d.wrong(t, s)
		}
		size := 0
		for k := i + 1; k < int(t.next); {
			d.m.step(d.at)
			size++
			k = int(d.doc.tokens.at(int(d.doc.tokens.at(k).next)).next)
		}
		d.m.charge(d.at, size)
		out := newOrderedSized(false, size)
		for k := i + 1; k < int(t.next) && !d.truncated; {
			kt := d.doc.tokens.at(k)
			key := d.text(kt, true)
			d.path = append(d.path, documentPathPart{key: key})
			child := int(kt.next)
			out.put(key, d.decode(child, s.elem, depth+1))
			d.path = d.path[:len(d.path)-1]
			k = int(d.doc.tokens.at(child).next)
		}
		return out
	}
	panic("unvalidated internal JSON shape")
}

// Canonical decimal magnitude = digits * 10^scale, no leading/trailing zeros.
// Exponents saturate beyond a bound larger than any possible mantissa length;
// neither huge powers of ten nor arbitrarily large integers are allocated.
type typedDecimal struct {
	digits   string
	scale    int
	negative bool
}

func normalizeTypedDecimal(raw string) typedDecimal {
	x := typedDecimal{}
	if raw[0] == '-' {
		x.negative = true
		raw = raw[1:]
	}
	mant, e, ok := strings.Cut(strings.ToLower(raw), "e")
	exponent := 0
	if ok {
		negative := false
		if e[0] == '-' || e[0] == '+' {
			negative = e[0] == '-'
			e = e[1:]
		}
		limit := len(raw) + 1024
		for _, c := range e {
			if exponent > limit/10 {
				exponent = limit
				break
			}
			exponent = exponent*10 + int(c-'0')
			if exponent >= limit {
				exponent = limit
				break
			}
		}
		if negative {
			exponent = -exponent
		}
	}
	digits := mant
	if a, b, dot := strings.Cut(mant, "."); dot {
		digits = a + b
		exponent -= len(b)
	}
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		return typedDecimal{}
	}
	trim := strings.TrimRight(digits, "0")
	x.digits = trim
	x.scale = exponent + len(digits) - len(trim)
	return x
}
func typedJSONInt(raw string) (int64, bool) {
	if !strings.ContainsAny(raw, ".eE") {
		v, err := strconv.ParseInt(raw, 10, 64)
		return v, err == nil
	}
	x := normalizeTypedDecimal(raw)
	if x.digits == "" {
		return 0, true
	}
	if x.scale < 0 || x.scale > 19 || len(x.digits) > 19-x.scale {
		return 0, false
	}
	s := x.digits + strings.Repeat("0", x.scale)
	if x.negative {
		s = "-" + s
	}
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil
}
func typedJSONFloat(raw string) (float64, bool) {
	// Long mantissas can cancel a large exponent. Reduce them before
	// ParseFloat, whose exponent accumulator is deliberately bounded.
	if len(raw) > 64 {
		x := normalizeTypedDecimal(raw)
		if x.digits == "" {
			if raw[0] == '-' {
				return math.Copysign(0, -1), true
			}
			return 0, true
		}
		// A shortest binary64 round trip never needs more than 17 digits.
		if len(x.digits) > 17 {
			return 0, false
		}
		raw = x.digits + "e" + strconv.Itoa(x.scale)
		if x.negative {
			raw = "-" + raw
		}
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	// Canonical spellings require no decimal normalization.
	var buf [32]byte
	canonical := strconv.AppendFloat(buf[:0], f, 'g', -1, 64)
	if raw == string(canonical) {
		return f, true
	}
	if normalizeTypedDecimal(raw) != normalizeTypedDecimal(string(canonical)) {
		return 0, false
	}
	return f, true
}

// Infer only the opaque Document outer kind from the standard direct Parse API.
func typedJSONCallProof(e *ast.Expr, fn *function, visible map[string]token.Pos) nominalProof {
	c := e.Args[0]
	if c.Kind != "member" || c.Text != "Parse" || len(c.Args) != 1 || c.Args[0].Kind != "identifier" {
		return nominalProof{}
	}
	alias := c.Args[0].Text
	if _, local := visible[alias]; local || fn.ambiguousImports[alias] {
		return nominalProof{}
	}
	mod := fn.imports[alias]
	if mod != nil && mod.name == "json" && mod.hostCalls == nil && mod.native["TryDecode"] != nil {
		return nominalProof{other: "json.Document"}
	}
	return nominalProof{}
}

func (m *machine) checkTypedJSONCallOperands(e *ast.Expr, fn *function, linked nominalProof, proof func(*ast.Expr) nominalProof) {
	if len(e.Args) < 2 {
		return
	}
	if len(e.Args) == 3 && (e.Args[0].Text == "Decode" || e.Args[0].Text == "TryDecode") && e.Args[2].Kind == "typedJSONTypeOperand" {
		got := proof(e.Args[1])
		if got != (nominalProof{}) && got.other != "json.Document" {
			m.report(&token.Diagnostic{At: e.Args[1].At, Range: e.Args[1].Range, Code: token.InvalidValueType, Message: "typed JSON decode expects a Document, got " + got.label()})
		}
	}
	// Only a successfully bound strict Encode carries this String proof.
	// TryEncode must retain ordinary recoverable data failures even when
	// their mismatch is statically obvious. No facts about mutable
	// collection contents are inferred from a prior check.
	if len(e.Args) == 3 && e.Args[0].Kind == "member" && e.Args[0].Text == "Encode" &&
		linked.other == "String" && e.Args[2].Kind == "typedJSONTypeOperand" {
		if target, err := shapeFromText(fn.pkg, fn.imports, e.Args[2].Text); err == nil {
			m.checkTypedJSONLiteral(e.Args[1], target, proof, token.InvalidValueType, "json.Encode")
		}
	}
	if len(e.Args) == 3 && e.Args[1].Kind == "typedJSONTypeOperand" {
		got := proof(e.Args[2])
		if got != (nominalProof{}) && got.other != "String" {
			m.report(&token.Diagnostic{At: e.Args[2].At, Range: e.Args[2].Range, Code: token.InvalidValueType, Message: "JSON Schema profile must be String"})
		}
	}
}

// The checker's existing facts prove only outer kinds. Explicit collection
// literals also expose their individual operands, so check them against the
// bounded target graph. Expressions which are not literals (including
// mutable collection locals and nullable-returning calls) remain dynamic.
func (m *machine) checkTypedJSONLiteral(e *ast.Expr, s *typedJSONShape, proof func(*ast.Expr) nominalProof, code, label string) {
	if m.diagnosticLimitReached() {
		return
	}
	got := proof(e)
	if _, bad := (typedJSONContractState{shape: s}).typedProofMismatch(got); bad {
		m.report(&token.Diagnostic{At: e.At, Range: e.Range, Code: code, Message: label + " expects " + typedJSONShapeLabel(s) + ", got " + got.label()})
		return
	}
	if s.elem == nil {
		return
	}
	if s.kind == "List" && e.Kind == "list" {
		for _, item := range e.Args {
			if m.diagnosticLimitReached() {
				break
			}
			m.checkTypedJSONLiteral(item, s.elem, proof, code, label)
		}
	}
	if s.kind == "Dict" && e.Kind == "dict" {
		key := typedJSONShape{kind: "String"}
		for i := 0; i+1 < len(e.Args); i += 2 {
			if m.diagnosticLimitReached() {
				break
			}
			m.checkTypedJSONLiteral(e.Args[i], &key, proof, code, label)
			m.checkTypedJSONLiteral(e.Args[i+1], s.elem, proof, code, label)
		}
	}
}

func typedJSONArgumentDiagnostic(m *machine, at token.Pos, index int, message string) *token.Diagnostic {
	var span token.Span
	if e := m.nativeCall; e != nil && e.At == at && index+1 < len(e.Args) {
		at, span = e.Args[index+1].At, e.Args[index+1].Range
	}
	return &token.Diagnostic{At: at, Range: span, Code: token.InvalidValueType, Message: message}
}
