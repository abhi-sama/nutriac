package compiler

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/token"
)

// HostModule describes trusted, statically linked Go callbacks for one run.
// Path is host/<name>. Nothing here grants permission by itself.
type HostModule struct {
	Path      string
	Records   []HostRecord
	Functions []HostFunction
}

type HostRecord struct {
	Name   string
	Fields []HostField
}

type HostField struct{ Name, Type string }

// HostFunction returns a Nutria Result. Signatures use Int, Float, Bool,
// String, local record names, and List<T> (this is Go-side schema notation).
type HostFunction struct {
	Name    string
	Params  []string
	Result  string
	Effects []string
	Call    func(context.Context, []any) HostResult
}

// HostGrant approves a validated, independent copy of the arguments. Each
// grant is keyed by exact module path and function, e.g. host/inventory.Lookup.
// Grants and callbacks must be trusted, return normally, and cooperate with cancellation.
type HostGrant func(context.Context, []any) bool

// HostResult contains either a declared value or a lowercase error code, not
// both. Scalars are int64/float64/bool/string; records are map[string]any and
// lists are []any. No Go object handles cross the boundary.
type HostResult struct {
	Value any
	Code  string
}

// HostSignature describes a registered function, not necessarily a reachable
// call. Effects are host declarations, not evidence of callback behavior.
type HostSignature struct {
	Module, Name string
	Params       []string
	Result       string
	Effects      []string
}

type hostRun struct {
	modules    map[string]*module
	records    map[*recordType]*hostType
	signatures []HostSignature
	calls      int
	callLimit  int
	output     hostBudget
}
type hostFunction struct {
	key    string
	params []*hostType
	result *hostType
	grant  HostGrant
	call   func(context.Context, []any) HostResult
}
type hostType struct {
	name   string
	listOf *hostType
	record *recordType
	fields []*hostType
}
type hostBudget struct{ nodes, bytes int }

const hostDepth = 12

func newHostBudget() hostBudget { return hostBudget{4096, 65536} }

var (
	hostPath   = regexp.MustCompile(`^host/[a-z][a-z0-9_]{0,31}$`)
	hostExport = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]{0,31}$`)
	hostField  = regexp.MustCompile(`^[a-z][A-Za-z0-9_]{0,31}$`)
	hostEffect = regexp.MustCompile(`^[a-z][a-z0-9_]{0,23}(\.[a-z][a-z0-9_]{0,23}){1,2}$`)
	hostCode   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

func prepareHostRun(opts EmbeddedOptions) (*hostRun, error) {
	if len(opts.HostModules) == 0 && len(opts.HostGrants) == 0 && opts.HostCallLimit == 0 {
		return nil, nil
	}
	if len(opts.HostModules) > 8 || len(opts.HostGrants) > 128 || opts.HostCallLimit < 0 || opts.HostCallLimit > 128 {
		return nil, fmt.Errorf("invalid host module, grant, or call limit")
	}
	h := &hostRun{modules: map[string]*module{}, records: map[*recordType]*hostType{}, callLimit: opts.HostCallLimit, output: newHostBudget()}
	if h.callLimit == 0 {
		h.callLimit = 16
	}
	registered := map[string]bool{}
	for _, spec := range opts.HostModules {
		if !hostPath.MatchString(spec.Path) || !hostIdentifier(spec.Path[5:]) || h.modules[spec.Path] != nil || len(spec.Records) > 16 || len(spec.Functions) == 0 || len(spec.Functions) > 16 {
			return nil, fmt.Errorf("invalid or duplicate host module %q", spec.Path)
		}
		pkg := &module{name: spec.Path, records: map[string]*recordType{}, native: map[string]builtin{}, hostCalls: map[string]*hostFunction{}}
		types := map[string]*hostType{}
		for _, r := range spec.Records {
			if !hostExport.MatchString(r.Name) || knownReturnContract(r.Name) || types[r.Name] != nil || len(r.Fields) == 0 || len(r.Fields) > 16 {
				return nil, fmt.Errorf("%s: invalid or duplicate record %q", spec.Path, r.Name)
			}
			rec := &recordType{pkg: pkg, name: token.Token{Text: r.Name}, slots: map[string]int{}, fieldRecords: map[int]*recordType{}}
			pkg.records[r.Name] = rec
			types[r.Name] = &hostType{name: r.Name, record: rec}
			h.records[rec] = types[r.Name]
		}
		for _, r := range spec.Records {
			t := types[r.Name]
			for i, f := range r.Fields {
				ft := resolveHostType(types, f.Type, 0)
				_, duplicate := t.record.slots[f.Name]
				if !hostField.MatchString(f.Name) || !hostIdentifier(f.Name) || duplicate || ft == nil {
					return nil, fmt.Errorf("%s.%s: invalid or duplicate field %q", spec.Path, r.Name, f.Name)
				}
				t.fields = append(t.fields, ft)
				t.record.slots[f.Name] = i
				contract := f.Type
				if ft.listOf != nil {
					contract = "List"
				}
				if ft.record != nil {
					t.record.fieldRecords[i] = ft.record
				}
				t.record.fields = append(t.record.fields, ast.Field{Name: token.Token{Text: f.Name}, Contract: token.Token{Text: contract}})
			}
		}
		for _, r := range spec.Records {
			if !hostTypeFits(types[r.Name], 0) {
				return nil, fmt.Errorf("%s.%s: recursive or too deeply nested host record", spec.Path, r.Name)
			}
		}
		for _, f := range spec.Functions {
			key := spec.Path + "." + f.Name
			if !hostExport.MatchString(f.Name) || pkg.records[f.Name] != nil || registered[key] || f.Call == nil || len(f.Params) > 8 || len(f.Effects) == 0 || len(f.Effects) > 8 {
				return nil, fmt.Errorf("invalid or duplicate host function %q", key)
			}
			hf := &hostFunction{key: key, call: f.Call, grant: opts.HostGrants[key], result: resolveHostType(types, f.Result, 0)}
			if !hostTypeFits(hf.result, 0) {
				return nil, fmt.Errorf("%s: invalid result type", key)
			}
			for _, p := range f.Params {
				t := resolveHostType(types, p, 0)
				if !hostTypeFits(t, 0) {
					return nil, fmt.Errorf("%s: invalid parameter type", key)
				}
				hf.params = append(hf.params, t)
			}
			seen := map[string]bool{}
			for _, fx := range f.Effects {
				if !hostEffect.MatchString(fx) || fx == "host.pure" || seen[fx] {
					return nil, fmt.Errorf("%s: invalid or duplicate effect declaration", key)
				}
				seen[fx] = true
			}
			registered[key] = true
			pkg.hostCalls[f.Name] = hf
			pkg.native[f.Name] = hf.invoke
			h.signatures = append(h.signatures, HostSignature{Module: spec.Path, Name: f.Name, Params: append([]string{}, f.Params...), Result: f.Result, Effects: append([]string{}, f.Effects...)})
		}
		h.modules[spec.Path] = pkg
	}
	for key, grant := range opts.HostGrants {
		if !registered[key] || grant == nil {
			return nil, fmt.Errorf("invalid grant for unregistered or nil host function")
		}
	}
	return h, nil
}

// Use the language lexer so a reserved word cannot register an inaccessible
// field or module alias. The ASCII shape and length are checked first.
func hostIdentifier(name string) bool {
	tokens, err := lexer.Scan("", name)
	return err == nil && len(tokens) == 2 && tokens[0].Kind == token.Identifier
}

func resolveHostType(types map[string]*hostType, name string, depth int) *hostType {
	if depth >= hostDepth || len(name) > 100 {
		return nil
	}
	switch name {
	case "Int", "Float", "Bool", "String":
		return &hostType{name: name}
	}
	if strings.HasPrefix(name, "List<") && strings.HasSuffix(name, ">") {
		if t := resolveHostType(types, name[5:len(name)-1], depth+1); t != nil {
			return &hostType{name: name, listOf: t}
		}
	}
	return types[name]
}

func hostTypeFits(t *hostType, depth int) bool {
	cache := make(map[*hostType]int)
	var height func(*hostType) int
	height = func(t *hostType) int {
		if t == nil {
			return -1
		}
		if cached, ok := cache[t]; ok {
			return cached
		}
		cache[t] = -1 // A back edge is a schema cycle.
		result := 1
		children := t.fields
		if t.listOf != nil {
			children = []*hostType{t.listOf}
		}
		for _, child := range children {
			h := height(child)
			if h < 0 {
				return -1
			}
			result = max(result, h+1)
		}
		cache[t] = result
		return result
	}
	h := height(t)
	return h > 0 && h+depth <= hostDepth
}

// Resolve qualified function values as well as direct call targets. Record
// constructor targets are validated separately by validateRecordLiteral.
func (m *machine) hostFunctionAt(e *ast.Expr, owner *function, visible map[string]token.Pos) *hostFunction {
	if e.Kind != "member" || e.Args[0].Kind != "identifier" {
		return nil
	}
	alias := e.Args[0].Text
	if _, shadow := visible[alias]; shadow {
		return nil
	}
	pkg := owner.imports[alias]
	if pkg == nil || pkg.hostCalls == nil {
		return nil
	}
	fn := pkg.hostCalls[e.Text]
	if fn == nil {
		m.report(&token.Diagnostic{At: e.At, Range: token.WordSpan(e.At, e.Text), Code: token.UndefinedName,
			Message: fmt.Sprintf("%s does not export %s", pkg.name, e.Text), Hint: exportHint(e, pkg)})
	}
	return fn
}

func (m *machine) checkHostCall(e *ast.Expr, owner *function, visible map[string]token.Pos) {
	fn := m.hostFunctionAt(e.Args[0], owner, visible)
	if fn == nil {
		return
	}
	if len(e.Args)-1 != len(fn.params) {
		panic(wrongArgumentCount(e.At, fn.key, len(fn.params), len(e.Args)-1))
	}
	for i, t := range fn.params {
		if !t.literalCompatible(e.Args[i+1], owner) {
			m.fail(e.Args[i+1].At, "%s argument %d expects %s", fn.key, i+1, t.name)
		}
	}
}

// The normal record validator has already resolved nominal identity and field
// names. Check the complete host schema, including nested list element types.
// The expression walker visits every nested record literal independently.
func (m *machine) checkHostRecordLiteral(e *ast.Expr, owner *function, kind *recordType) {
	t := m.embedded.host.records[kind]
	if t == nil {
		return
	}
	base, fields := recordLiteralParts(e)
	if base != nil && !t.literalCompatible(base.Args[0], owner) {
		m.report(invalidRecordUpdateBase(base, kind, "an incompatible literal"))
	}
	for _, field := range fields {
		ft := t.fields[kind.slots[field.Text]]
		if !ft.literalCompatible(field.Args[0], owner) {
			m.fail(field.Args[0].At, "%s.%s field %s expects %s", kind.pkg.name, kind.name.Text, field.Text, ft.name)
		}
	}
}

func (t *hostType) literalCompatible(e *ast.Expr, owner *function) bool {
	if e.Kind == "record" {
		if t.record == nil {
			return false
		}
		target := e.Args[0]
		pkg := owner.pkg
		if target.Kind == "member" {
			pkg = owner.imports[target.Args[0].Text]
		}
		// Match the declaration, never only the name or shape.
		return pkg != nil && pkg.records[target.Text] == t.record
	}
	kind, known := literalOperandType(e)
	if !known {
		return true // Dynamic values still cross the checked runtime boundary.
	}
	if t.listOf != nil {
		if kind != "list" {
			return false
		}
		for _, v := range e.Args {
			if !t.listOf.literalCompatible(v, owner) {
				return false
			}
		}
		return true
	}
	switch t.name {
	case "Int":
		return kind == "integer"
	case "Float":
		return kind == "float"
	case "Bool":
		return kind == "boolean"
	case "String":
		return kind == "string"
	}
	return false
}

func (fn *hostFunction) invoke(m *machine, at token.Pos, values []any) any {
	if m.embedded == nil || m.embedded.host == nil || fn.grant == nil {
		failEmbedded(at, token.EmbeddedDenied, fn.key+": host grant denied")
	}
	if len(values) != len(fn.params) {
		panic(wrongArgumentCount(at, fn.key, len(fn.params), len(values)))
	}
	run := m.embedded.host
	if run.calls >= run.callLimit {
		m.fail(at, "host call limit exceeded")
	}
	m.charge(at, 1)
	run.calls++
	args := make([]any, len(values))
	const inputError = "incompatible or oversized host argument"
	budget := newHostBudget()
	for i, t := range fn.params {
		var ok bool
		args[i], ok = t.convert(values[i], false, &budget, 0)
		if !ok {
			m.fail(at, "%s: %s %d (expected %s)", fn.key, inputError, i+1, t.name)
		}
	}
	// A grant cannot mutate the independent argument snapshot sent to Call.
	grantArgs := make([]any, len(values))
	budget = newHostBudget()
	for i, t := range fn.params {
		grantArgs[i], _ = t.convert(values[i], false, &budget, 0)
	}
	// Charge conversion work for both copies, not provider cost.
	m.charge(at, 2*(4096-budget.nodes)+(65536-budget.bytes)/8)
	ctx := m.embedded.ctx
	hostCheckContext(ctx)
	allowed := hostInvoke(m, at, fn.key, "grant", func() bool {
		return fn.grant(ctx, grantArgs)
	})
	hostCheckContext(ctx)
	if !allowed {
		failEmbedded(at, token.EmbeddedDenied, fn.key+": host grant denied")
	}
	result := hostInvoke(m, at, fn.key, "callback", func() HostResult {
		return fn.call(ctx, args)
	})
	hostCheckContext(ctx)
	if result.Code != "" {
		if result.Value != nil || !hostCode.MatchString(result.Code) {
			m.fail(at, "%s: invalid host result", fn.key)
		}
		return inputResult{failure: &inputFailure{code: result.Code, message: "host operation failed"}}
	}
	before := run.output
	v, ok := fn.result.convert(result.Value, true, &run.output, 0)
	if !ok {
		m.fail(at, "%s: incompatible or oversized host result (expected %s)", fn.key, fn.result.name)
	}
	m.charge(at, before.nodes-run.output.nodes+(before.bytes-run.output.bytes)/16)
	return inputResult{value: v}
}

// Recover provider panics at the boundary, not interpreter panics. A provider
// panic is fatal for this run; never disclose its payload to the guest or
// suggest that prior side effects were rolled back.
func hostInvoke[T any](m *machine, at token.Pos, key, phase string, call func() T) T {
	completed := false
	defer func() {
		if !completed {
			_ = recover()
			m.fail(at, "%s: host %s panicked", key, phase)
		}
	}()
	value := call()
	completed = true
	return value
}

func hostCheckContext(ctx context.Context) {
	if err := ctx.Err(); err != nil {
		panic(embeddedCancellation{err: err})
	}
}

// Convert copies aggregates in either direction; nothing shares Go or Nutria
// collection storage. Schemas and the explicit depth budget bound recursion.
func (t *hostType) convert(v any, intoGuest bool, b *hostBudget, depth int) (any, bool) {
	if depth >= hostDepth || b.nodes == 0 {
		return nil, false
	}
	b.nodes--
	if t.listOf != nil {
		var source []any
		if intoGuest {
			var ok bool
			source, ok = v.([]any)
			if !ok {
				return nil, false
			}
		} else {
			l, ok := v.(*list)
			if !ok || l == nil {
				return nil, false
			}
			if l.length() > b.nodes {
				return nil, false
			}
			source = l.boxedView()
		}
		if len(source) > b.nodes {
			return nil, false
		}
		out := make([]any, len(source))
		for i, v := range source {
			item, ok := t.listOf.convert(v, intoGuest, b, depth+1)
			if !ok {
				return nil, false
			}
			out[i] = item
		}
		if intoGuest {
			return &list{boxed: out}, true
		}
		return out, true
	}
	if r := t.record; r != nil {
		if len(t.fields) > b.nodes {
			return nil, false
		}
		if intoGuest {
			rec, ok := v.(map[string]any)
			if !ok || len(rec) != len(t.fields) {
				return nil, false
			}
			out := newRecordValue(r, len(t.fields))
			for i, f := range t.fields {
				raw, exists := rec[r.fields[i].Name.Text]
				if !exists {
					return nil, false
				}
				item, ok := f.convert(raw, true, b, depth+1)
				if !ok {
					return nil, false
				}
				out.values[i] = item
			}
			return out, true
		}
		rec, ok := v.(*recordValue)
		if !ok || rec == nil || rec.kind != r {
			return nil, false
		}
		out := make(map[string]any, len(t.fields))
		for i, f := range t.fields {
			item, ok := f.convert(rec.values[i], false, b, depth+1)
			if !ok {
				return nil, false
			}
			out[r.fields[i].Name.Text] = item
		}
		return out, true
	}
	switch t.name {
	case "Int":
		_, ok := v.(int64)
		return v, ok
	case "Float":
		x, ok := v.(float64)
		return v, ok && !math.IsNaN(x) && !math.IsInf(x, 0)
	case "Bool":
		_, ok := v.(bool)
		return v, ok
	case "String":
		x, ok := v.(string)
		if !ok || len(x) > b.bytes || !utf8.ValidString(x) {
			return nil, false
		}
		b.bytes -= len(x)
		return x, true
	}
	return nil, false
}
