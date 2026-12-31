//go:build nutria_experimental_prepared_program

package compiler

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

// These are detached data trees, not interpreter values/handles. Type names
// are canonical qualified names from Descriptor (e.g. "main.State").
// Fields, Items and Entries are copied on every boundary crossing; a caller
// must not mutate its Go inputs concurrently with conversion. Input aliases
// are expanded, not preserved as Go object identity.
type ProgramRecord struct {
	Type   string
	Fields map[string]any
}
type ProgramEnum struct {
	Type    string
	Variant string
}
type ProgramTuple struct {
	Items []any
}
type ProgramResultValue struct {
	OK            bool
	Value         any
	Code, Message string
}
type ProgramDictEntry struct{ Key, Value any }
type ProgramDict struct{ Entries []ProgramDictEntry }

// Per-invocation *cumulative* input+output boundary limits; not a claim of
// exact heap allocation. All guest execution remains step-metered separately.
const (
	ProgramValueMaxDepth = 32
	ProgramValueMaxNodes = 16384
	ProgramValueMaxBytes = 1 << 20
)

type programGoVisit struct {
	kind uint8
	ptr  uintptr
	len  int
}
type programBoundary struct {
	p            *Program
	m            *machine
	stats        *ProgramStats
	at           token.Pos
	site         string
	output       bool
	pendingNodes int // allocated child slots not yet converted
	goActive     map[programGoVisit]bool
	guestActive  map[any]bool
}

// Deep validation at host conversion is boundary work, not guest execution.
func (b *programBoundary) recordFieldMatches(kind *recordType, i int, v any) bool {
	if typedJSONEnabled && typedJSONRichRecord(kind) {
		before := b.m.steps
		defer func() { b.stats.BoundarySteps += b.m.steps - before }()
	}
	return b.m.recordFieldMatches(kind, i, b.at, v)
}
func (b *programBoundary) invalid(message string) {
	side, code := "input", token.InvalidEmbedConfig
	if b.output {
		side, code = "output", token.EmbeddedRuntime
	}
	panic(&token.Diagnostic{At: b.at, Range: token.WordSpan(b.at, b.site), Code: code, Message: "program " + side + ": " + message})
}
func (b *programBoundary) remainingNodes() int {
	return ProgramValueMaxNodes - b.stats.InputNodes - b.stats.OutputNodes - b.pendingNodes
}
func (b *programBoundary) remainingBytes() int {
	return ProgramValueMaxBytes - b.stats.InputBytes - b.stats.OutputBytes
}
func (b *programBoundary) spend(nodes, bytes int) {
	if nodes > b.remainingNodes() || bytes > b.remainingBytes() {
		b.invalid("value boundary budget exceeded")
	}
	steps := nodes + (bytes+15)/16
	// Charge before allocating or copying. A canceled/over-budget charge
	// does not count unperformed conversion work as completed.
	b.preflightSteps(steps)
	b.m.charge(b.at, steps)
	b.stats.BoundarySteps += steps
	if b.output {
		b.stats.OutputNodes += nodes
		b.stats.OutputBytes += bytes
	} else {
		b.stats.InputNodes += nodes
		b.stats.InputBytes += bytes
	}
}
func (b *programBoundary) node(depth int) {
	if depth >= ProgramValueMaxDepth {
		b.invalid("value nesting depth exceeded")
	}
	if b.pendingNodes > 0 {
		b.pendingNodes--
	}
	b.spend(1, 0)
}

// reserve counts all still-outstanding backing slots, including ancestor
// siblings not converted yet. Each child node consumes its reservation
// before charging actual work. Reservations are never billed as work.
func (b *programBoundary) reserve(n int) int {
	if n > b.remainingNodes() {
		b.invalid("value boundary node budget exceeded")
	}
	b.preflightSteps(n)
	previous := b.pendingNodes
	b.pendingNodes += n
	return previous
}

// Every allocating conversion scope restores its ancestor reservation on
// normal return or fatal unwinding. Pending slots never survive a run.
func (b *programBoundary) restoreReservation(previous int) {
	b.pendingNodes = previous
}

func (b *programBoundary) preflightSteps(steps int) {
	minimum := steps + b.pendingNodes
	if minimum > DefaultRunSteps+b.m.stepBudgetDelta-b.m.steps {
		// Use the existing cancellation/step-limit diagnostic. Boundary
		// conversion never executes inside a parallel worker budget.
		b.m.charge(b.at, minimum)
	}
}
func (b *programBoundary) checkText(s string) {
	b.spend(0, len(s))
	if !utf8.ValidString(s) {
		b.invalid("invalid UTF-8 string")
	}
}
func (b *programBoundary) text(s string) string {
	b.checkText(s)
	return strings.Clone(s)
}
func (b *programBoundary) enterGo(kind uint8, ptr uintptr, n int) func() {
	if n == 0 {
		return func() {}
	}
	key := programGoVisit{kind, ptr, n}
	if b.goActive == nil {
		b.goActive = map[programGoVisit]bool{}
	}
	if b.goActive[key] {
		b.invalid("cyclic Go input")
	}
	b.goActive[key] = true
	return func() { delete(b.goActive, key) }
}
func (b *programBoundary) enterGuest(v any) func() {
	if b.guestActive == nil {
		b.guestActive = map[any]bool{}
	}
	if b.guestActive[v] {
		b.invalid("cyclic guest output")
	}
	b.guestActive[v] = true
	return func() { delete(b.guestActive, v) }
}
func programResultCode(code string) bool {
	// Native host Results permit the existing bounded host-code grammar,
	// whereas script-created Results use the stricter constructor grammar.
	// Preserve either existing native data shape when crossing the boundary.
	return validResultCode(code) || hostCode.MatchString(code)
}
func (b *programBoundary) checkHostGo(v any, h *hostType) {
	if h == nil {
		return
	}
	if h.record != nil {
		r, ok := v.(ProgramRecord)
		if !ok || r.Type != h.record.updateLabel() {
			b.invalid("incompatible nominal host record")
		}
		return
	}
	if h.listOf != nil {
		if _, ok := v.([]any); !ok {
			b.invalid("incompatible host list")
		}
		return
	}
	ok := false
	switch h.name {
	case "Int":
		_, ok = v.(int64)
	case "Float":
		_, ok = v.(float64)
	case "Bool":
		_, ok = v.(bool)
	case "String":
		_, ok = v.(string)
	}
	if !ok {
		b.invalid("incompatible host value kind " + h.name)
	}
}
func (b *programBoundary) checkHostGuest(v any, h *hostType) {
	if h == nil {
		return
	}
	if h.record != nil {
		if !matchesRecordContract(h.record, v) {
			b.invalid("incompatible nominal host record")
		}
		return
	}
	if h.listOf != nil {
		if _, ok := v.(*list); !ok {
			b.invalid("incompatible host list")
		}
		return
	}
	if contractKind(v) != h.name {
		b.invalid("incompatible host value kind " + h.name)
	}
}
func (b *programBoundary) into(v any, h *hostType, depth int) any {
	b.node(depth)
	b.checkHostGo(v, h)
	switch x := v.(type) {
	case nil, int64, bool:
		return x
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			b.invalid("non-finite Float")
		}
		return x
	case string:
		return b.text(x)
	case []any:
		defer b.restoreReservation(b.reserve(len(x)))
		defer b.enterGo(1, reflect.ValueOf(x).Pointer(), len(x))()
		l := &list{boxed: make([]any, len(x))}
		var child *hostType
		if h != nil {
			child = h.listOf
		}
		for i, item := range x {
			l.boxed[i] = b.into(item, child, depth+1)
		}
		return l
	case ProgramTuple:
		if len(x.Items) < 2 {
			b.invalid("Tuple requires at least two slots")
		}
		defer b.restoreReservation(b.reserve(len(x.Items)))
		defer b.enterGo(2, reflect.ValueOf(x.Items).Pointer(), len(x.Items))()
		r := newTupleValue(len(x.Items))
		for i, item := range x.Items {
			r.items[i] = b.into(item, nil, depth+1)
		}
		return r
	case ProgramRecord:
		// Lookup-only labels are transient; the guest retains the canonical
		// prepared type, not the caller string. Still meter and validate them.
		b.checkText(x.Type)
		kind := b.p.recordTypes[x.Type]
		if kind == nil || len(x.Fields) != len(kind.fields) {
			b.invalid("unknown record or incorrect field count")
		}
		defer b.restoreReservation(b.reserve(len(kind.fields)))
		defer b.enterGo(3, uintptr(reflect.ValueOf(x.Fields).UnsafePointer()), len(x.Fields))()
		r := newRecordValue(kind, len(kind.fields))
		host := b.p.hostRecords[kind]
		for i, f := range kind.fields {
			raw, ok := x.Fields[f.Name.Text]
			if !ok {
				b.invalid("missing field " + f.Name.Text)
			}
			b.checkText(f.Name.Text)
			var expected *hostType
			if host != nil {
				expected = host.fields[i]
			}
			item := b.into(raw, expected, depth+1)
			if f.Contract.Text != "" && !b.recordFieldMatches(kind, i, item) {
				b.invalid("wrong record field kind " + kind.name.Text + "." + f.Name.Text)
			}
			r.values[i] = item
		}
		return r
	case ProgramEnum:
		b.checkText(x.Type)
		b.checkText(x.Variant)
		kind := b.p.enumTypes[x.Type]
		if kind == nil || kind.variants[x.Variant] == nil {
			b.invalid("unknown enum or variant")
		}
		return kind.variants[x.Variant]
	case ProgramResultValue:
		if x.OK {
			if x.Code != "" || x.Message != "" {
				b.invalid("success Result cannot carry a failure")
			}
			defer b.restoreReservation(b.reserve(1))
			return inputResult{value: b.into(x.Value, nil, depth+1)}
		}
		if x.Value != nil || !programResultCode(x.Code) {
			b.invalid("invalid failure Result")
		}
		return inputResult{failure: &inputFailure{code: b.text(x.Code), message: b.text(x.Message)}}
	case ProgramDict:
		if len(x.Entries) > b.remainingNodes()/2 {
			b.invalid("value boundary node budget exceeded")
		}
		defer b.restoreReservation(b.reserve(2 * len(x.Entries)))
		defer b.enterGo(4, reflect.ValueOf(x.Entries).Pointer(), len(x.Entries))()
		o := newOrderedSized(false, len(x.Entries))
		for _, entry := range x.Entries {
			key := b.into(entry.Key, nil, depth+1)
			switch key.(type) {
			case string, int64, bool:
			default:
				b.invalid("Dict key must be String, Int, or Bool")
			}
			if _, duplicate := o.items[key]; duplicate {
				b.invalid("duplicate Dict key")
			}
			o.put(key, b.into(entry.Value, nil, depth+1))
		}
		return o
	default:
		b.invalid(fmt.Sprintf("unsupported Go value kind %T", v))
	}
	return nil
}
func (b *programBoundary) out(v any, h *hostType, depth int) any {
	b.node(depth)
	b.checkHostGuest(v, h)
	switch x := v.(type) {
	case nil, int64, bool:
		return x
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			b.invalid("non-finite Float")
		}
		return x
	case string:
		return b.text(x)
	case *list:
		if x == nil {
			b.invalid("invalid List")
		}
		defer b.restoreReservation(b.reserve(x.length()))
		defer b.enterGuest(x)()
		items := make([]any, x.length())
		var child *hostType
		if h != nil {
			child = h.listOf
		}
		for i := range items {
			items[i] = b.out(x.item(i), child, depth+1)
		}
		return items
	case *tupleValue:
		if x == nil || len(x.items) < 2 {
			b.invalid("Tuple requires at least two slots")
		}
		defer b.restoreReservation(b.reserve(len(x.items)))
		defer b.enterGuest(x)()
		items := make([]any, len(x.items))
		for i, item := range x.items {
			items[i] = b.out(item, nil, depth+1)
		}
		return ProgramTuple{Items: items}
	case *recordValue:
		if x == nil || x.kind == nil {
			b.invalid("invalid record")
		}
		name := b.text(x.kind.updateLabel())
		if b.p.recordTypes[name] != x.kind || len(x.values) != len(x.kind.fields) {
			b.invalid("unknown or incompatible record")
		}
		defer b.restoreReservation(b.reserve(len(x.values)))
		defer b.enterGuest(x)()
		fields := make(map[string]any, len(x.values))
		host := b.p.hostRecords[x.kind]
		for i, f := range x.kind.fields {
			if f.Contract.Text != "" && !b.recordFieldMatches(x.kind, i, x.values[i]) {
				b.invalid("wrong record field kind " + x.kind.name.Text + "." + f.Name.Text)
			}
			var expected *hostType
			if host != nil {
				expected = host.fields[i]
			}
			fields[b.text(f.Name.Text)] = b.out(x.values[i], expected, depth+1)
		}
		return ProgramRecord{Type: name, Fields: fields}
	case *enumValue:
		if x == nil || x.kind == nil {
			b.invalid("invalid enum")
		}
		typ, variant := b.text(x.kind.label()), b.text(x.name.Text)
		if b.p.enumTypes[typ] != x.kind || x.kind.variants[variant] != x {
			b.invalid("unknown enum or variant")
		}
		return ProgramEnum{Type: typ, Variant: variant}
	case inputResult:
		if x.failure != nil {
			if !programResultCode(x.failure.code) {
				b.invalid("invalid failure Result code")
			}
			if typedJSONEnabled && typedJSONFailureHasDetails(x.failure) {
				b.invalid("structured Result details are not supported at this embedding boundary; extract result.Details in guest")
			}
			return ProgramResultValue{Code: b.text(x.failure.code), Message: b.text(x.failure.message)}
		}
		defer b.restoreReservation(b.reserve(1))
		return ProgramResultValue{OK: true, Value: b.out(x.value, nil, depth+1)}
	case *ordered:
		if x == nil || x.set {
			b.invalid("Set is not a supported output")
		}
		if len(x.keys) > b.remainingNodes()/2 {
			b.invalid("value boundary node budget exceeded")
		}
		defer b.restoreReservation(b.reserve(2 * len(x.keys)))
		defer b.enterGuest(x)()
		entries := make([]ProgramDictEntry, len(x.keys))
		for i, key := range x.keys {
			entries[i] = ProgramDictEntry{Key: b.out(key, nil, depth+1), Value: b.out(x.items[key], nil, depth+1)}
		}
		return ProgramDict{Entries: entries}
	default:
		b.invalid("unsupported guest value kind " + typeName(v))
	}
	return nil
}
