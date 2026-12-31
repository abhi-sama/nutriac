//go:build nutria_experimental_typed_json

package compiler

import (
	"fmt"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

const maxTypedJSONContractDepth = 32
const maxTypedJSONSchemaNodes = 4096

type typedJSONShape struct {
	kind     string
	nullable bool
	elem     *typedJSONShape
	record   *recordType
	enum     *enumType
}
type typedJSONContractState struct{ shape *typedJSONShape }

// A later call can mutate an already checked collection through an alias.
// Decide once when linking so simple literals need only one deep pass.
type typedJSONLiteralState struct{ recheck bool }

func (p *typedJSONLiteralState) checkLaterCalls(fields []*ast.Expr) {
	pending := append([]*ast.Expr(nil), fields...)
	for len(pending) != 0 {
		i := len(pending) - 1
		e := pending[i]
		pending = pending[:i]
		if e == nil {
			continue
		}
		if e.Kind == "call" {
			p.recheck = true
			return
		}
		pending = append(pending, e.Args...)
	}
}
func (p typedJSONLiteralState) needsRecheck() bool { return p.recheck }

type typedJSONRecordState struct {
	typedFields  map[int]*typedJSONShape
	cachedFields []*typedJSONShape
	typedDeep    bool
}

func typedJSONRichName(s string) bool { return strings.ContainsAny(s, "[?") }
func typedJSONOuterProof(s string) string {
	if strings.HasSuffix(s, "?") {
		return ""
	}
	if strings.HasPrefix(s, "List[") {
		return "List"
	}
	if strings.HasPrefix(s, "Dict[") {
		return "Dict"
	}
	return ""
}
func typedJSONRichRecord(r *recordType) bool { return r != nil && r.typedDeep }

func shapeFromText(pkg *module, imports map[string]*module, text string) (*typedJSONShape, error) {
	if len(text) > 4096 {
		return nil, fmt.Errorf("typed contract text exceeds 4096 bytes")
	}
	i := 0
	var read func(int) (*typedJSONShape, error)
	read = func(depth int) (*typedJSONShape, error) {
		if depth > maxTypedJSONContractDepth {
			return nil, fmt.Errorf("typed contract nesting limit exceeded")
		}
		begin := i
		for i < len(text) && !strings.ContainsRune("[,]?", rune(text[i])) {
			i++
		}
		name := text[begin:i]
		if name == "" {
			return nil, fmt.Errorf("expected contract name")
		}
		s := &typedJSONShape{kind: name}
		if i < len(text) && text[i] == '[' {
			if name != "List" && name != "Dict" {
				return nil, fmt.Errorf("only List and Dict accept element contracts")
			}
			i++
			v, err := read(depth + 1)
			if err != nil {
				return nil, err
			}
			if name == "Dict" {
				if v.kind != "String" || v.nullable || v.elem != nil {
					return nil, fmt.Errorf("typed Dict keys must be String")
				}
				if i == len(text) || text[i] != ',' {
					return nil, fmt.Errorf("Dict requires String and a value contract")
				}
				i++
				v, err = read(depth + 1)
				if err != nil {
					return nil, err
				}
			}
			s.elem = v
			if i == len(text) || text[i] != ']' {
				return nil, fmt.Errorf("missing closing contract bracket")
			}
			i++
		} else {
			switch name {
			case "Int", "Float", "String", "Bool":
			case "List", "Dict":
				return nil, fmt.Errorf("typed collection requires an explicit element contract")
			default:
				s.record = recordContract(pkg, imports, name)
				s.enum = enumContract(pkg, imports, name)
				if s.record == nil && s.enum == nil {
					return nil, fmt.Errorf("unsupported typed contract %s", name)
				}
			}
		}
		if i < len(text) && text[i] == '?' {
			s.nullable = true
			i++
		}
		return s, nil
	}
	s, err := read(0)
	if err == nil && i != len(text) {
		err = fmt.Errorf("invalid trailing contract syntax")
	}
	return s, err
}
func (m *machine) linkTypedJSONContract(pkg *module, imports map[string]*module, t token.Token) (typedJSONContractState, bool) {
	if !typedJSONRichName(t.Text) {
		return typedJSONContractState{}, false
	}
	s, err := shapeFromText(pkg, imports, t.Text)
	if err != nil {
		m.report(&token.Diagnostic{At: t.At, Range: t.Span(), Code: token.ContractMismatch, Message: err.Error()})
	}
	return typedJSONContractState{shape: s}, true
}
func (m *machine) linkTypedJSONField(r *recordType, slot int, imports map[string]*module) bool {
	c, ok := m.linkTypedJSONContract(r.pkg, imports, r.fields[slot].Contract)
	if !ok {
		return false
	}
	if c.shape != nil {
		if r.typedFields == nil {
			r.typedFields = make(map[int]*typedJSONShape)
		}
		r.typedFields[slot] = c.shape
	}
	return true
}

// Existing bare contracts remain shallow; only the new explicit rich contracts
// cause traversal of reachable records at a contract boundary.
func (m *machine) finalizeTypedJSONRecords(pkg *module, files []*ast.Program) {
	// Build all field descriptors before any validation. No cache is mutated
	// after linking or on a shared prepared-program execution.
	var kinds []*recordType
	for _, file := range files {
		for _, decl := range file.Records {
			r := pkg.records[decl.Name.Text]
			if r == nil || r.name.At != decl.Name.At {
				continue
			}
			fields := make([]*typedJSONShape, len(r.fields))
			for i := range fields {
				fields[i] = typedJSONFieldShape(r, i)
			}
			r.cachedFields = fields
			kinds = append(kinds, r)
		}
	}
	memo := make(map[*recordType]bool)
	seen := make(map[*recordType]bool)
	var hasDeep func(*recordType) bool
	hasDeep = func(r *recordType) bool {
		if r == nil {
			return false
		}
		if r.pkg != pkg {
			return r.typedDeep
		}
		if seen[r] {
			return memo[r]
		}
		seen[r] = true
		// Required plain-record cycles are diagnosed by the ordinary linker.
		if len(r.typedFields) > 0 {
			memo[r] = true
			return true
		}
		for _, x := range r.fieldRecords {
			if hasDeep(x) {
				memo[r] = true
				return true
			}
		}
		return false
	}
	for _, r := range kinds {
		r.typedDeep = hasDeep(r)
	}
	// Every newly expressible recursive graph includes a rich edge.
	for _, r := range kinds {
		if len(r.typedFields) == 0 {
			continue
		}
		if err := validateTypedJSONShape(&typedJSONShape{kind: r.name.Text, record: r}, false); err != nil {
			m.report(&token.Diagnostic{At: r.name.At, Range: r.name.Span(), Code: token.ContractMismatch, Message: err.Error()})
		}
	}
}

// Resolve a linked declaration field without looking up any mutable guest value.
// For closed wire contracts, untyped and non-JSON field kinds are not allowed.
func typedJSONFieldShape(r *recordType, i int) *typedJSONShape {
	if r.cachedFields != nil {
		return r.cachedFields[i]
	}
	if s := r.typedFields[i]; s != nil {
		return s
	}
	name := r.fields[i].Contract.Text
	if name == "" {
		return nil
	}
	if x := r.fieldRecords[i]; x != nil {
		return &typedJSONShape{kind: name, record: x}
	}
	if x := r.fieldEnums[i]; x != nil {
		return &typedJSONShape{kind: name, enum: x}
	}
	if r.fieldTimestamps[i] {
		return &typedJSONShape{kind: timestampContractLabel}
	}
	return &typedJSONShape{kind: name}
}
func validateTypedJSONShape(root *typedJSONShape, closed bool) error {
	active := map[*recordType]bool{}
	// Bound the expanded schema, not just the distinct declarations: a DAG
	// with shared descendants must not cause unbounded expansion.
	nodes := 0
	var visit func(*typedJSONShape, int) error
	visit = func(s *typedJSONShape, depth int) error {
		nodes++
		if depth > maxTypedJSONContractDepth || nodes > maxTypedJSONSchemaNodes {
			return fmt.Errorf("typed contract graph exceeds expansion limit")
		}
		if s == nil {
			if closed {
				return fmt.Errorf("closed JSON contract requires every record field to be typed")
			}
			return nil
		}
		if s.record != nil {
			r := s.record
			if active[r] {
				return fmt.Errorf("recursive typed contract through %s is not supported", r.name.Text)
			}
			active[r] = true
			defer delete(active, r)
			for i, f := range r.fields {
				if err := visit(typedJSONFieldShape(r, i), depth+1); err != nil {
					return fmt.Errorf("%s.%s: %w", r.name.Text, f.Name.Text, err)
				}
			}
			return nil
		}
		if s.enum != nil {
			return nil
		}
		switch s.kind {
		case "Int", "Float", "String", "Bool":
			return nil
		case "List", "Dict":
			if s.elem != nil {
				return visit(s.elem, depth+1)
			}
		}
		if closed {
			return fmt.Errorf("unsupported closed JSON contract %s; collections require element contracts", s.kind)
		}
		return nil
	}
	return visit(root, 0)
}

func typedJSONMatches(m *machine, at token.Pos, s *typedJSONShape, v any, depth int) bool {
	m.step(at)
	if depth > maxDocumentDepth {
		panic(&token.Diagnostic{At: at, Code: token.JSONDocumentLimit, Message: "typed contract validation exceeds nesting limit"})
	}
	if s == nil {
		return true
	}
	if v == nil {
		return s.nullable
	}
	if s.record != nil {
		r, ok := v.(*recordValue)
		if !ok || r.kind != s.record {
			return false
		}
		for i, x := range r.values {
			if field := typedJSONFieldShape(r.kind, i); field != nil && !typedJSONMatches(m, at, field, x, depth+1) {
				return false
			}
		}
		return true
	}
	if s.enum != nil {
		e, ok := v.(*enumValue)
		return ok && e.kind == s.enum
	}
	if s.kind == timestampContractLabel {
		_, ok := v.(*timestampValue)
		return ok
	}
	switch s.kind {
	case "List":
		x, ok := v.(*list)
		if !ok {
			return false
		}
		if s.elem != nil {
			for i := 0; i < x.length(); i++ {
				if !typedJSONMatches(m, at, s.elem, x.item(i), depth+1) {
					return false
				}
			}
		}
		return true
	case "Dict":
		x, ok := v.(*ordered)
		if !ok || x.set {
			return false
		}
		if s.elem != nil {
			for _, k := range x.keys {
				key, ok := k.(string)
				if !ok {
					return false
				}
				m.charge(at, 1+(len(key)+15)/16)
				if !typedJSONMatches(m, at, s.elem, x.items[k], depth+1) {
					return false
				}
			}
		}
		return true
	default:
		return contractKind(v) == s.kind
	}
}
func (m *machine) typedJSONParamMatches(c parameterContract, at token.Pos, v any) (bool, bool) {
	if c.shape != nil {
		return true, typedJSONMatches(m, at, c.shape, v, 0)
	}
	if typedJSONRichRecord(c.record) {
		return true, typedJSONMatches(m, at, &typedJSONShape{record: c.record}, v, 0)
	}
	return false, false
}
func (m *machine) typedJSONReturnMatches(f *function, at token.Pos, v any) (bool, bool) {
	if f.typedReturn.shape != nil {
		return true, typedJSONMatches(m, at, f.typedReturn.shape, v, 0)
	}
	if typedJSONRichRecord(f.returnRecord) {
		return true, typedJSONMatches(m, at, &typedJSONShape{record: f.returnRecord}, v, 0)
	}
	return false, false
}
func (m *machine) typedJSONFieldMatches(r *recordType, slot int, at token.Pos, v any) (bool, bool) {
	if s := r.typedFields[slot]; s != nil {
		return true, typedJSONMatches(m, at, s, v, 0)
	}
	if x := r.fieldRecords[slot]; typedJSONRichRecord(x) {
		return true, typedJSONMatches(m, at, &typedJSONShape{record: x}, v, 0)
	}
	return false, false
}
func (m *machine) typedJSONUpdateFields(r *recordValue, at token.Pos) {
	if !typedJSONRichRecord(r.kind) {
		return
	}
	if !typedJSONMatches(m, at, &typedJSONShape{record: r.kind}, r, 0) {
		panic(&token.Diagnostic{At: at, Code: token.ContractMismatch, Message: "record violates a deep field contract: " + r.kind.name.Text})
	}
}

func (c typedJSONContractState) typedShapeKnown() bool { return c.shape != nil }
func (c typedJSONContractState) typedShapeLabel(fallback string) string {
	if c.shape != nil {
		return typedJSONShapeLabel(c.shape)
	}
	return fallback
}
func (c typedJSONContractState) typedProofMismatch(got nominalProof) (bool, bool) {
	if c.shape == nil {
		return false, false
	}
	s := c.shape
	if got == (nominalProof{}) || s.nullable && got.other == "null" {
		return true, false
	}
	var want nominalProof
	if s.enum != nil || s.record != nil {
		want = nominalProof{record: s.record, enum: s.enum}
	} else {
		want = nominalProof{other: s.kind}
	}
	return true, want.mismatch(got)
}
func (r *recordType) typedFieldLabel(i int, fallback string) string {
	return (typedJSONContractState{shape: r.typedFields[i]}).typedShapeLabel(fallback)
}
func (r *recordType) typedFieldProofMismatch(i int, got nominalProof) (bool, bool) {
	return (typedJSONContractState{shape: r.typedFields[i]}).typedProofMismatch(got)
}

// Root mismatches keep their established field diagnostic. Only explicit
// collection literals supply element evidence; aliases/locals remain
// dynamically checked at construction, update, arguments and returns.
func (m *machine) checkTypedJSONRecordFieldLiteral(r *recordType, slot int, value *ast.Expr, proof func(*ast.Expr) nominalProof) {
	s := r.typedFields[slot]
	if s == nil || s.elem == nil || (value.Kind != "list" && value.Kind != "dict") {
		return
	}
	m.checkTypedJSONLiteral(value, s, proof, token.ContractMismatch, r.name.Text+"."+r.fields[slot].Name.Text)
}
