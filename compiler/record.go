package compiler

import (
	"fmt"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// Each resolved declaration has its own identity, even across packages
// that happen to declare identically named and shaped records.
type recordType struct {
	typedJSONRecordState
	pkg             *module
	name            token.Token
	fields          []ast.Field
	slots           map[string]int
	methods         map[string]*function
	fieldEnums      map[int]*enumType
	fieldRecords    map[int]*recordType
	fieldTimestamps map[int]bool
}

type recordValue struct {
	kind   *recordType
	values []any
}

// Keep the common small records in one allocation without adding unused
// inline storage to wide records. The slice is never grown or exposed.
func newRecordValue(kind *recordType, fields int) *recordValue {
	switch fields {
	case 0:
		return &recordValue{kind: kind}
	case 1, 2:
		value := &struct {
			recordValue
			inline [2]any
		}{}
		value.kind = kind
		value.values = value.inline[:fields:fields]
		return &value.recordValue
	default:
		return &recordValue{kind: kind, values: make([]any, fields)}
	}
}

type recordLiteralPlan struct {
	typedJSONLiteralState
	kind  *recordType
	slots []int // source order for evaluation; declaration order for storage
}

func (m *machine) registerRecords(pkg *module, records []ast.Record) {
	for _, decl := range records {
		name := decl.Name.Text
		if name == "_" || knownContract(name) {
			m.bindingError(decl.Name.At, "invalid record name %s", name)
			continue
		}
		if pkg.enums[name] != nil {
			m.bindingError(decl.Name.At, "%s is already declared as an enum", name)
			continue
		}
		if pkg.records[name] != nil {
			if m.check != nil {
				if pkg.ambiguous == nil {
					pkg.ambiguous = make(map[string]bool)
				}
				pkg.ambiguous[name] = true
			}
			m.bindingError(decl.Name.At, "duplicate record %s", name)
			continue
		}
		kind := &recordType{pkg: pkg, name: decl.Name, fields: decl.Fields, slots: make(map[string]int, len(decl.Fields))}
		invalid := false
		for i, field := range decl.Fields {
			key := field.Name.Text
			if _, duplicate := kind.slots[key]; key == "_" || duplicate {
				m.bindingError(field.Name.At, "invalid or duplicate field %s.%s", name, key)
				invalid = true
				continue
			}
			kind.slots[key] = i
		}
		if invalid {
			// Do not offer members of a later declaration with the same
			// name if this malformed declaration never made it into records.
			if m.check != nil {
				if pkg.ambiguous == nil {
					pkg.ambiguous = make(map[string]bool)
				}
				pkg.ambiguous[name] = true
			}
			continue
		}
		if pkg.records == nil {
			pkg.records = make(map[string]*recordType)
		}
		pkg.records[name] = kind
	}
}

func (m *machine) registerMethod(decl ast.Function, pkg *module, imports map[string]*module, sites map[string]token.Pos, ambiguous map[string]bool) *function {
	kind := pkg.records[decl.Receiver.Text]
	if kind == nil {
		if !pkg.partial {
			m.bindingError(decl.Receiver.At, "methods require a record declared in this package: %s", decl.Receiver.Text)
		}
		return nil
	}
	name := decl.Name.Text
	if _, exists := kind.slots[name]; name == "_" || exists || kind.methods[name] != nil {
		if m.check != nil {
			if pkg.ambiguous == nil {
				pkg.ambiguous = make(map[string]bool)
			}
			pkg.ambiguous[kind.name.Text+"."+name] = true
		}
		m.bindingError(decl.Name.At, "invalid or duplicate member %s.%s", kind.name.Text, name)
		return nil
	}
	fn := m.newFunction(decl, pkg, imports, sites, ambiguous)
	if kind.methods == nil {
		kind.methods = make(map[string]*function)
	}
	kind.methods[name] = fn
	return fn
}

func (m *machine) validateRecordLiteral(fn *function, e *ast.Expr, query *definitionQuery) *recordType {
	target := e.Args[0]
	pkg := fn.pkg
	if target.Kind == "member" {
		alias := target.Args[0]
		pkg = fn.imports[alias.Text]
		if pkg == nil {
			m.bindingError(alias.At, "unknown record package %s", alias.Text)
			return nil
		}
		if pkg.partial {
			return nil
		}
		if !exported(target.Text) {
			m.bindingError(target.At, "record %s.%s is not exported", alias.Text, target.Text)
			return nil
		}
	}
	kind := pkg.records[target.Text]
	if kind == nil {
		if !pkg.partial {
			m.bindingError(target.At, "unknown record %s", target.Text)
		}
		return nil
	}
	safeQuery := query != nil && !pkg.partial && !pkg.ambiguous[target.Text] && (target.Kind != "member" || !fn.ambiguousImports[target.Args[0].Text])
	if safeQuery {
		query.link(target.At, target.Text, kind.name.At, nil)
	}
	base, fields := recordLiteralParts(e)
	if safeQuery && query.completion != nil {
		query.completeRecordFields(kind, fields)
	}
	slots := make([]int, len(fields))
	seen := make([]bool, len(kind.fields))
	valid := true
	for i, field := range fields {
		slot, ok := kind.slots[field.Text]
		if !ok {
			m.report(&token.Diagnostic{At: field.At, Range: token.WordSpan(field.At, field.Text), Code: token.UnknownRecordMember,
				Message: fmt.Sprintf("%s has no field %s", kind.name.Text, field.Text)})
			valid = false
			continue
		}
		if seen[slot] {
			m.report(&token.Diagnostic{At: field.At, Range: token.WordSpan(field.At, field.Text), Code: token.InvalidRecordFields,
				Message: fmt.Sprintf("duplicate field %s.%s", kind.name.Text, field.Text)})
			valid = false
			continue
		}
		if safeQuery && !pkg.ambiguous[kind.name.Text+"."+field.Text] {
			query.link(field.At, field.Text, kind.fields[slot].Name.At, nil)
		}
		seen[slot] = true
		slots[i] = slot
	}
	if base == nil {
		for i, field := range kind.fields {
			if m.diagnosticLimitReached() {
				break
			}
			if !seen[i] {
				m.report(&token.Diagnostic{At: target.At, Range: token.WordSpan(target.At, target.Text), Code: token.InvalidRecordFields,
					Message: fmt.Sprintf("%s requires field %s", kind.name.Text, field.Name.Text)})
				valid = false
			}
		}
	}
	if valid && m.check == nil {
		if m.recordLiterals == nil {
			m.recordLiterals = make(map[*ast.Expr]recordLiteralPlan)
		}
		plan := recordLiteralPlan{kind: kind, slots: slots}
		if typedJSONEnabled && base == nil && typedJSONRichRecord(kind) && len(fields) > 1 {
			plan.checkLaterCalls(fields[1:])
		}
		m.recordLiterals[e] = plan
	}
	if !valid || pkg.partial || pkg.ambiguous[target.Text] ||
		target.Kind == "member" && fn.ambiguousImports[target.Args[0].Text] {
		return nil
	}
	return kind
}

// A record update uses the ordinary literal layout with an optional first
// entry for the base. Ordinary expression nodes keep their existing size.
func recordLiteralParts(e *ast.Expr) (base *ast.Expr, fields []*ast.Expr) {
	fields = e.Args[1:]
	if len(fields) != 0 && fields[0].Kind == "recordBase" {
		return fields[0], fields[1:]
	}
	return nil, fields
}

func (t *recordType) updateLabel() string { return t.pkg.name + "." + t.name.Text }

// Literal kinds whose values cannot be records. Do not infer through
// arbitrary expressions, calls, or reassigned locals here.
func knownNonRecordLiteral(e *ast.Expr) string {
	switch e.Kind {
	case "string":
		return "String"
	case "integer":
		return "Int"
	case "float":
		return "Float"
	case "true", "false":
		return "Bool"
	case "null":
		return "null"
	case "list":
		return "List"
	case "dict":
		return "Dict"
	case "set":
		return "Set"
	case "tuple":
		return "Tuple"
	case "range", "halfOpenRange":
		return "range"
	case "closure":
		return "Function"
	}
	return ""
}

func invalidRecordUpdateBase(base *ast.Expr, want *recordType, got string) *token.Diagnostic {
	return &token.Diagnostic{
		At: base.At, Range: base.Range, Code: token.RecordUpdateBase,
		Message: fmt.Sprintf("record update needs a base from the %s declaration, got %s", want.updateLabel(), got),
	}
}

func (m *machine) constructRecord(f *frame, e *ast.Expr) *recordValue {
	plan, ok := m.recordLiterals[e]
	if !ok {
		m.fail(e.At, "record literal was not resolved")
	}
	base, fields := recordLiteralParts(e)
	var source *recordValue
	if base != nil {
		value := m.eval(f, base.Args[0])
		if v, ok := value.(*recordValue); ok {
			if v.kind != plan.kind {
				panic(invalidRecordUpdateBase(base, plan.kind, "a different record declaration ("+v.kind.updateLabel()+")"))
			}
			source = v
		} else {
			panic(invalidRecordUpdateBase(base, plan.kind, typeName(value)))
		}
		// Charge the bounded copy before allocating, not once per element.
		m.charge(base.At, len(plan.kind.fields))
	}
	out := newRecordValue(plan.kind, len(plan.kind.fields))
	if source != nil {
		copy(out.values, source.values)
	}
	for i, field := range fields {
		slot := plan.slots[i]
		value := m.eval(f, field.Args[0])
		m.requireStorable(field.At, value)
		if expected := plan.kind.fields[slot].Contract.Text; expected != "" {
			if typedJSONEnabled && typedJSONRichRecord(plan.kind) {
				if !m.recordFieldMatches(plan.kind, slot, field.At, value) {
					failFieldContract(plan.kind, field, expected, value)
				}
			} else if plan.kind.fieldEnums == nil && plan.kind.fieldRecords == nil && plan.kind.fieldTimestamps == nil {
				if contractKind(value) != expected {
					failFieldContract(plan.kind, field, expected, value)
				}
			} else if !m.recordFieldMatches(plan.kind, slot, field.At, value) {
				failFieldContract(plan.kind, field, expected, value)
			}
		}
		out.values[slot] = value
	}
	if typedJSONEnabled && (source != nil || plan.needsRecheck()) {
		m.typedJSONUpdateFields(out, e.At)
	}
	return out
}

func (m *machine) missingExport(e *ast.Expr, pkg *module, message string) *token.Diagnostic {
	d := m.runtimeDiagnostic(e.At, token.UndefinedName, token.EmbeddedRuntime, message)
	d.Range = token.WordSpan(e.At, e.Text)
	d.Hint = exportHint(e, pkg)
	return d
}

func missingRecordMember(e *ast.Expr, kind *recordType) *token.Diagnostic {
	return &token.Diagnostic{
		At: e.At, Range: token.WordSpan(e.At, e.Text), Code: token.UnknownRecordMember,
		Message: fmt.Sprintf("%s has no field or method %s", kind.name.Text, e.Text),
	}
}

func (m *machine) member(f *frame, e *ast.Expr, base any, calling bool) (any, *recordValue) {
	switch v := base.(type) {
	case *recordValue:
		if i, ok := v.kind.slots[e.Text]; ok {
			return v.values[i], nil
		}
		if fn := v.kind.methods[e.Text]; fn != nil {
			if f.fn.pkg != v.kind.pkg && !exported(e.Text) {
				m.fail(e.At, "%s.%s is not exported", v.kind.name.Text, e.Text)
			}
			if !calling {
				m.fail(e.At, "%s.%s is a method; call it with parentheses", v.kind.name.Text, e.Text)
			}
			return fn, v
		}
		panic(missingRecordMember(e, v.kind))
	case *module:
		if !exported(e.Text) {
			panic(m.missingExport(e, v, fmt.Sprintf("%s.%s is not exported", v.name, e.Text)))
		}
		if fn, ok := v.funcs[e.Text]; ok {
			return fn, nil
		}
		if fn, ok := v.native[e.Text]; ok {
			switch v.callModes[e.Text] {
			case nativeLine:
				return lineBuiltin(fn), nil
			case nativeSpan:
				return spanBuiltin(fn), nil
			}
			return fn, nil
		}
		panic(m.missingExport(e, v, fmt.Sprintf("package %s does not export %s", v.name, e.Text)))
	default:
		m.fail(e.At, "qualified access requires an imported package or record")
	}
	return nil, nil
}

func comparableRecordField(v any) bool {
	switch v.(type) {
	case nil, bool, int64, float64, string, *recordValue, *tupleValue, *enumValue:
		return true
	}
	return false
}

func (m *machine) equalRecord(at token.Pos, a, b *recordValue, depth int) (eq bool, invalid string) {
	if depth >= 128 {
		m.fail(at, "record equality nesting limit exceeded")
	}
	eq = true
	for i, x := range a.values {
		m.step(at)
		y := b.values[i]
		if !comparableRecordField(x) || !comparableRecordField(y) {
			return false, a.kind.fields[i].Name.Text
		}
		if incompatibleEnums(x, y) {
			return false, a.kind.fields[i].Name.Text
		}
		if child, ok := x.(*recordValue); ok {
			if other, ok := y.(*recordValue); ok && child.kind == other.kind {
				same, path := m.equalRecord(at, child, other, depth+1)
				if path != "" {
					return false, a.kind.fields[i].Name.Text + "." + path
				}
				eq = eq && same
			} else {
				eq = false
			}
		} else if child, ok := x.(*tupleValue); ok {
			if other, ok := y.(*tupleValue); ok {
				same, path := m.equalTuple(at, child, other, depth+1)
				if path != "" {
					return false, a.kind.fields[i].Name.Text + path
				}
				eq = eq && same
			} else {
				eq = false
			}
		} else if x != y {
			eq = false
		}
	}
	return eq, ""
}

// Preserve the same evaluation step and nesting behavior as an ordinary
// member expression while passing the receiver separately, without a closure.
func (m *machine) callMember(f *frame, e *ast.Expr) (any, *recordValue) {
	m.step(e.At)
	m.nesting++
	defer func() { m.nesting-- }()
	if m.nesting > 512 {
		m.fail(e.At, "expression evaluation limit exceeded")
	}
	return m.member(f, e, m.eval(f, e.Args[0]), true)
}

func recordContract(pkg *module, imports map[string]*module, name string) *recordType {
	if alias, member, qualified := strings.Cut(name, "."); qualified {
		if imported := imports[alias]; imported != nil && exported(member) {
			return imported.records[member]
		}
		return nil
	}
	// A pre-existing record named Result remains constructible, but the
	// unqualified built-in contract always retains its original meaning.
	if knownReturnContract(name) {
		return nil
	}
	return pkg.records[name]
}

func (m *machine) linkRecordContracts(pkg *module, decls []ast.Record, imports map[string]*module, ambiguousImports map[string]bool) {
	for _, decl := range decls {
		kind := pkg.records[decl.Name.Text]
		if kind == nil || kind.name.At != decl.Name.At {
			continue
		}
		for slot, field := range kind.fields {
			name := field.Contract.Text
			if m.check != nil && m.check.definition != nil && ambiguousContractAlias(ambiguousImports, name) {
				if pkg.ambiguous == nil {
					pkg.ambiguous = make(map[string]bool)
				}
				pkg.ambiguous[kind.name.Text+"."+field.Name.Text] = true
				continue
			}
			if typedJSONEnabled && m.linkTypedJSONField(kind, slot, imports) {
				continue
			}
			if name == "" || knownContract(name) {
				continue
			}
			if isTimestampContract(imports, name) {
				if kind.fieldTimestamps == nil {
					kind.fieldTimestamps = make(map[int]bool)
				}
				kind.fieldTimestamps[slot] = true
			} else if expected := enumContract(pkg, imports, name); expected != nil {
				if kind.fieldEnums == nil {
					kind.fieldEnums = make(map[int]*enumType)
				}
				kind.fieldEnums[slot] = expected
			} else if expected := recordContract(pkg, imports, name); expected != nil {
				if kind.fieldRecords == nil {
					kind.fieldRecords = make(map[int]*recordType)
				}
				kind.fieldRecords[slot] = expected
				m.linkRecordContractUse(field.Contract, expected, ambiguousImports)
			} else {
				m.bindingError(field.Contract.At, "unknown field contract %s; expected Int, Float, Bool, String, List, Dict, Set, Tuple, datetime.Timestamp, or a declared enum or record", name)
			}
		}
	}
}

func (m *machine) recordFieldMatches(kind *recordType, slot int, at token.Pos, value any) bool {
	if typedJSONEnabled {
		if handled, ok := m.typedJSONFieldMatches(kind, slot, at, value); handled {
			return ok
		}
	}
	if kind.fieldTimestamps[slot] {
		_, ok := value.(*timestampValue)
		return ok
	}
	if expected := kind.fieldEnums[slot]; expected != nil {
		v, ok := value.(*enumValue)
		return ok && v.kind == expected
	}
	if expected := kind.fieldRecords[slot]; expected != nil {
		return matchesRecordContract(expected, value)
	}
	return contractKind(value) == kind.fields[slot].Contract.Text
}

func failFieldContract(kind *recordType, field *ast.Expr, expected string, value any) {
	panic(&token.Diagnostic{At: field.At, Range: field.Range, Code: token.ContractMismatch,
		Message: fmt.Sprintf("%s.%s expects %s, got %s", kind.name.Text, field.Text, expected, contractActual(value))})
}

// Required record-valued fields cannot form cycles: immutable records must
// be fully initialized, and no named record contract accepts null. Imports
// already form an acyclic graph, so a cycle would stay within this package.
func (m *machine) rejectRequiredRecordCycles(pkg *module, files []*ast.Program) {
	const (
		visiting = 1
		done     = 2
	)
	var marks map[*recordType]uint8
	var visit func(*recordType)
	visit = func(kind *recordType) {
		marks[kind] = visiting
		for i, field := range kind.fields {
			next := kind.fieldRecords[i]
			if next == nil || next.pkg != pkg {
				continue
			}
			switch marks[next] {
			case visiting:
				m.report(&token.Diagnostic{At: field.Contract.At, Range: field.Contract.Span(), Code: token.ContractMismatch,
					Message: fmt.Sprintf("required record-field cycle: %s.%s requires %s", kind.name.Text, field.Name.Text, next.name.Text)})
			case 0:
				if len(next.fieldRecords) != 0 {
					visit(next)
				}
			}
		}
		marks[kind] = done
	}
	// Walk source order so the diagnosed cycle edge is deterministic.
	for _, file := range files {
		for _, decl := range file.Records {
			kind := pkg.records[decl.Name.Text]
			if kind == nil || len(kind.fieldRecords) == 0 || marks[kind] != 0 {
				continue
			}
			if marks == nil {
				marks = make(map[*recordType]uint8)
			}
			visit(kind)
		}
	}
}
