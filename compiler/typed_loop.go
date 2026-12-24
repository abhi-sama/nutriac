package compiler

import (
	"math"
	"strconv"

	"github.com/nutria-lang/nutriac/ast"
)

// Experimental, private, opt-in only. All effects and non-scalar values are
// rejected. A failed speculative run publishes neither locals nor steps;
// the interpreter replays the original loop with exact diagnostics.
const loopMaxRegisters = 256

type loopType byte

const (
	loopInt loopType = iota + 1
	loopFloat
	loopBool
)

type loopOp byte

const (
	loopTick loopOp = iota
	loopConst
	loopCopy
	loopAdd
	loopSub
	loopMul
	loopDiv
	loopMod
	loopEq
	loopNe
	loopLt
	loopLe
	loopGt
	loopGe
	loopBranch
	loopJump
)

type loopInstruction struct {
	op        loopOp
	kind      loopType
	dst, a, b int
	bits      uint64
}

type loopSlot struct {
	name    string
	kind    loopType
	id      int
	written bool
}

type loopPlan struct {
	code         []loopInstruction
	slots        []loopSlot
	registers    int
	index        int
	iteratorKind loopType
	fast         loopFastPlan
}

type loopNative func(*[loopMaxRegisters]uint64, int64, int64, bool, int64) (int64, bool)

type typedLoopState struct {
	// Private opt-in: benchmarks, or an explicitly selected combined VM build.
	typedLoopMode                                 bool
	typedLoopUnfused                              bool // benchmark only: retain the original per-op dispatcher
	typedLoopPlans                                map[*ast.Expr]*loopSite
	typedLoopBypassThreshold                      bool // differential tests and threshold benchmarks only
	typedLoopStructuralChecks, typedLoopLowerings int
	typedLoopNative                               func(*loopPlan) loopNative
	typedLoopHits, typedLoopFallbacks             int
	typedLoopListHits                             int
	typedTransformHits, typedTransformFallbacks   int
}

func loopScalar(v any) (loopType, uint64) {
	switch x := v.(type) {
	case int64:
		return loopInt, uint64(x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, 0
		}
		return loopFloat, math.Float64bits(x)
	case bool:
		if x {
			return loopBool, 1
		}
		return loopBool, 0
	}
	return 0, 0
}

// Unlike find, this never consults host modules, closures or builtins,
// and never resolves an input-stream binding.
func loopLocal(f *frame, name string) (any, bool) {
	if f.compact != nil {
		for i := f.compact.used - 1; i >= 0; i-- {
			if f.compact.bindings[i].name == name {
				return f.compact.bindings[i].value, true
			}
		}
	} else {
		for i := len(f.scopes) - 1; i >= 0; i-- {
			if x, ok := f.scopes[i][name]; ok {
				return x, true
			}
		}
	}
	if i, ok := f.fn.paramSlots[name]; ok {
		if i < len(f.params) {
			return f.params[i], true
		}
		return f.extraParams[i-len(f.params)], true
	}
	return nil, false
}

type loopLowerer struct {
	plan              *loopPlan
	names             map[string]int
	kinds             map[int]loopType
	iterator          string
	bad               bool
	shapeOnly         bool
	collectShapeSlots bool
	shapePC           int
}

func (l *loopLowerer) register(kind loopType) int {
	id := l.plan.registers
	l.plan.registers++
	if id >= loopMaxRegisters {
		l.bad = true
	}
	if !l.shapeOnly {
		l.kinds[id] = kind
	}
	return id
}

func (l *loopLowerer) emit(i loopInstruction) int {
	if l.shapeOnly {
		pc := l.shapePC
		l.shapePC++
		if pc >= 512 {
			l.bad = true
		}
		return pc
	}
	pc := len(l.plan.code)
	if pc >= 512 {
		l.bad = true
	}
	l.plan.code = append(l.plan.code, i)
	return pc
}

// Borrow the runtime frame explicitly during lowering. Storing its address
// beside the lowerer's heap-owned maps and plan makes Go's field-insensitive
// escape analysis move every ordinary caller frame onto the heap, even when
// specialization is not selected. Only scalar type facts enter a plan.
func (l *loopLowerer) slot(f *frame, name string) (int, loopType) {
	if id, ok := l.names[name]; ok {
		if l.shapeOnly {
			return id, loopInt
		}
		return id, l.kinds[id]
	}
	if l.shapeOnly {
		if name == "_" {
			l.bad = true
			return 0, 0
		}
		id := l.register(loopInt)
		l.names[name] = id
		// The ordinary typed collection kernels share this lowerer.
		// Do not link the experimental bridge metadata path in releases.
		if typedLoopExperimentEnabled && l.collectShapeSlots {
			l.plan.slots = append(l.plan.slots, loopSlot{name: name, id: id})
		}
		return id, loopInt
	}
	v, ok := loopLocal(f, name)
	kind, _ := loopScalar(v)
	if !ok || kind == 0 || name == "_" {
		l.bad = true
		return 0, 0
	}
	id := l.register(kind)
	l.names[name] = id
	l.plan.slots = append(l.plan.slots, loopSlot{name: name, kind: kind, id: id})
	return id, kind
}

func (l *loopLowerer) tick() { l.emit(loopInstruction{op: loopTick}) }

func (l *loopLowerer) expression(f *frame, e *ast.Expr, depth int) (int, loopType) {
	if e == nil || depth > 32 || l.bad {
		l.bad = true
		return 0, 0
	}
	l.tick()
	var bits uint64
	var kind loopType
	switch e.Kind {
	case "identifier":
		return l.slot(f, e.Text)
	case "integer":
		v, err := strconv.ParseInt(e.Text, 10, 64)
		if err != nil {
			l.bad = true
		}
		kind, bits = loopInt, uint64(v)
	case "float":
		v, err := strconv.ParseFloat(e.Text, 64)
		if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
			l.bad = true
		}
		kind, bits = loopFloat, math.Float64bits(v)
	case "true", "false":
		kind = loopBool
		if e.Kind == "true" {
			bits = 1
		}
	case "binary":
		a, ak := l.expression(f, e.Args[0], depth+1)
		b, bk := l.expression(f, e.Args[1], depth+1)
		if !l.shapeOnly && (ak != bk || ak == 0) {
			l.bad = true
			return 0, 0
		}
		return l.binary(e.Text, a, b, ak)
	default:
		l.bad = true
		return 0, 0
	}
	id := l.register(kind)
	l.emit(loopInstruction{op: loopConst, dst: id, bits: bits})
	return id, kind
}

func (l *loopLowerer) binary(op string, a, b int, kind loopType) (int, loopType) {
	var code loopOp
	switch op {
	case "+":
		code = loopAdd
	case "-":
		code = loopSub
	case "*":
		code = loopMul
	case "/":
		code = loopDiv
	case "%":
		code = loopMod
	case "==":
		code = loopEq
	case "!=":
		code = loopNe
	case "<":
		code = loopLt
	case "<=":
		code = loopLe
	case ">":
		code = loopGt
	case ">=":
		code = loopGe
	default:
		l.bad = true
		return 0, 0
	}
	if !l.shapeOnly && (kind == loopBool && code != loopEq && code != loopNe || kind == loopFloat && code == loopMod) {
		l.bad = true
		return 0, 0
	}
	result := kind
	if code >= loopEq {
		result = loopBool
	}
	id := l.register(result)
	l.emit(loopInstruction{op: code, kind: kind, dst: id, a: a, b: b})
	return id, result
}

func (l *loopLowerer) block(f *frame, stmts []ast.Stmt, depth int) {
	if depth > 16 {
		l.bad = true
		return
	}
	for _, s := range stmts {
		if l.bad {
			return
		}
		l.tick()
		switch s.Kind {
		case "assign":
			name := s.Names[0].Text
			if name == l.iterator {
				l.bad = true
				return
			}
			dst, dk := l.slot(f, name)
			if s.Op != "" {
				l.tick()
			}
			src, sk := l.expression(f, s.Value, 1)
			if !l.shapeOnly && (dk != sk || dk == 0) {
				l.bad = true
				return
			}
			if s.Op != "" {
				src, sk = l.binary(s.Op, dst, src, dk)
				if !l.shapeOnly && sk != dk {
					l.bad = true
					return
				}
			}
			l.emit(loopInstruction{op: loopCopy, dst: dst, a: src})
			for i := range l.plan.slots {
				if l.plan.slots[i].id == dst {
					l.plan.slots[i].written = true
				}
			}
		case "if":
			src, kind := l.expression(f, s.Value, 1)
			if !l.shapeOnly && kind != loopBool {
				l.bad = true
				return
			}
			branch := l.emit(loopInstruction{op: loopBranch, a: src})
			l.block(f, s.Body, depth+1)
			jump := l.emit(loopInstruction{op: loopJump})
			if !l.shapeOnly {
				l.plan.code[branch].dst = len(l.plan.code)
			}
			l.block(f, s.Else, depth+1)
			if !l.shapeOnly {
				l.plan.code[jump].dst = len(l.plan.code)
			}
		default:
			l.bad = true
		}
	}
}

func lowerTypedLoop(f *frame, s ast.Stmt, iteratorKind loopType) *loopPlan {
	return lowerLoop(f, s, false, iteratorKind, false)
}

// The same lowering walk checks structural eligibility without consulting
// runtime values, creating instructions, or building a fused execution plan.
func structurallyEligibleLoop(s ast.Stmt) bool {
	return lowerLoop(nil, s, true, loopInt, false) != nil
}

// typedLoopShapeSlots uses the same bounded structural proof to describe
// the outer bindings needed by a range. Slot kinds are deliberately unknown
// until runtime; the iterator is not an outer binding. Assignment analysis
// marks every potentially written slot, including both branches.
func typedLoopShapeSlots(s ast.Stmt) ([]loopSlot, bool) {
	plan := lowerLoop(nil, s, true, loopInt, true)
	if plan == nil {
		return nil, false
	}
	return plan.slots, true
}

func lowerLoop(f *frame, s ast.Stmt, shapeOnly bool, iteratorKind loopType, collectShapeSlots bool) *loopPlan {
	if len(s.Names) != 1 || s.Names[0].Text == "_" {
		return nil
	}
	p := &loopPlan{iteratorKind: iteratorKind}
	l := &loopLowerer{plan: p, names: map[string]int{}, iterator: s.Names[0].Text, shapeOnly: shapeOnly, collectShapeSlots: collectShapeSlots}
	if !shapeOnly {
		l.kinds = make(map[int]loopType)
	}
	p.index = l.register(iteratorKind)
	l.names[l.iterator] = p.index
	// The interpreter charges one loop step per iteration.
	l.tick()
	l.block(f, s.Body, 0)
	if l.bad {
		return nil
	}
	if !shapeOnly {
		p.fast = fuseLoopPlan(p)
	}
	return p
}

// All register values are unboxed. Checked integer arithmetic and finite
// Float results follow the interpreter. A failure requests interpreter replay.
func loopArithmetic(op loopOp, kind loopType, a, b uint64) (uint64, bool) {
	truth := func(x bool) (uint64, bool) {
		if x {
			return 1, true
		}
		return 0, true
	}
	if kind == loopFloat {
		x, y := math.Float64frombits(a), math.Float64frombits(b)
		var v float64
		switch op {
		case loopAdd:
			v = x + y
		case loopSub:
			v = x - y
		case loopMul:
			v = x * y
		case loopDiv:
			if y == 0 {
				return 0, false
			}
			v = x / y
		case loopEq:
			return truth(x == y)
		case loopNe:
			return truth(x != y)
		case loopLt:
			return truth(x < y)
		case loopLe:
			return truth(x <= y)
		case loopGt:
			return truth(x > y)
		case loopGe:
			return truth(x >= y)
		default:
			return 0, false
		}
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return 0, false
		}
		return math.Float64bits(v), true
	}
	x, y := int64(a), int64(b)
	switch op {
	case loopAdd:
		v, ok := addInt(x, y)
		return uint64(v), ok
	case loopSub:
		if y > 0 && x < math.MinInt64+y || y < 0 && x > math.MaxInt64+y {
			return 0, false
		}
		return uint64(x - y), true
	case loopMul:
		if x == 0 || y == 0 {
			return 0, true
		}
		if x == math.MinInt64 && y == -1 || y == math.MinInt64 && x == -1 {
			return 0, false
		}
		v := x * y
		return uint64(v), v/y == x
	case loopDiv:
		if y == 0 || x == math.MinInt64 && y == -1 {
			return 0, false
		}
		return uint64(x / y), true
	case loopMod:
		if y == 0 {
			return 0, false
		}
		return uint64(x % y), true
	case loopEq:
		return truth(x == y)
	case loopNe:
		return truth(x != y)
	case loopLt:
		return truth(x < y)
	case loopLe:
		return truth(x <= y)
	case loopGt:
		return truth(x > y)
	case loopGe:
		return truth(x >= y)
	}
	return 0, false
}

func (p *loopPlan) execute(v *[loopMaxRegisters]uint64, start, end int64, inclusive bool, budget int64) (int64, bool) {
	left := budget
	for i := start; i < end || inclusive && i == end; i++ {
		v[p.index] = uint64(i)
		for pc := 0; pc < len(p.code); {
			op := p.code[pc]
			pc++
			switch op.op {
			case loopTick:
				if left <= 0 {
					return 0, false
				}
				left--
			case loopConst:
				v[op.dst] = op.bits
			case loopCopy:
				v[op.dst] = v[op.a]
			case loopBranch:
				if v[op.a] == 0 {
					pc = op.dst
				}
			case loopJump:
				pc = op.dst
			default:
				value, ok := loopArithmetic(op.op, op.kind, v[op.a], v[op.b])
				if !ok {
					return 0, false
				}
				v[op.dst] = value
			}
		}
		if i == end {
			break
		}
	}
	return budget - left, true
}

func (m *machine) tryTypedLoop(f *frame, s ast.Stmt, iterable any) bool {
	// Preserve cancellation/depth and parallel accounting exactly by using the
	// original evaluator for these contexts until a native polling protocol exists.
	if !m.typedLoopMode || parallelExperimentEnabled && m.parallelWorkerActive() || m.embedded != nil && m.embedded.done != nil || m.nesting > maxEvalNesting-32 {
		return false
	}
	if xs, ok := iterable.(*list); ok {
		return m.tryTypedNumericList(f, s, xs)
	}
	var start, end int64
	var inclusive bool
	switch r := iterable.(type) {
	case interval:
		if r.step != 1 || r.start > r.end {
			return false
		}
		start, end, inclusive = r.start, r.end, true
	case halfOpenInterval:
		start, end = r.start, r.end
	default:
		return false
	}
	if !m.typedLoopBypassThreshold && !rangeHasMinimumIterations(start, end, inclusive, typedLoopMinIterations) {
		return false
	}
	site := m.typedLoopSite(s)
	if !site.eligible {
		m.typedLoopFallbacks++
		return false
	}
	budget := int64(DefaultRunSteps + m.stepBudgetDelta - m.steps)
	if m.typedLoopNative != nil {
		return m.executeNativeTypedLoop(f, s, site, start, end, inclusive, budget)
	}
	// Keep this register file separate from the native callback. The
	// compiler can prove the Go executor never retains its address.
	var registers [loopMaxRegisters]uint64
	p := m.selectTypedLoopPlan(f, s, site, loopInt, &registers)
	if p == nil {
		m.typedLoopFallbacks++
		return false
	}
	var used int64
	var ok bool
	if m.typedLoopUnfused {
		used, ok = p.execute(&registers, start, end, inclusive, budget)
	} else {
		used, ok = p.fast.execute(&registers, p.index, start, end, inclusive, budget)
	}
	return m.finishTypedLoop(f, p, &registers, budget, used, ok)
}

func (p *loopPlan) loadRegisters(f *frame, registers *[loopMaxRegisters]uint64) bool {
	for _, slot := range p.slots {
		v, ok := loopLocal(f, slot.name)
		kind, bits := loopScalar(v)
		if !ok || kind != slot.kind {
			return false
		}
		registers[slot.id] = bits
	}
	return true
}

func (m *machine) executeNativeTypedLoop(f *frame, s ast.Stmt, site *loopSite, start, end int64, inclusive bool, budget int64) bool {
	// Only the native callback's register file must escape. The callback
	// could retain its address, so keep it isolated from Go execution.
	var registers [loopMaxRegisters]uint64
	p := m.selectTypedLoopPlan(f, s, site, loopInt, &registers)
	if p == nil {
		m.typedLoopFallbacks++
		return false
	}
	native := m.typedLoopNative(p)
	if native == nil {
		m.typedLoopFallbacks++
		return false
	}
	used, ok := native(&registers, start, end, inclusive, budget)
	return m.finishTypedLoop(f, p, &registers, budget, used, ok)
}

func (m *machine) finishTypedLoop(f *frame, p *loopPlan, registers *[loopMaxRegisters]uint64, budget, used int64, ok bool) bool {
	if !ok || used < 0 || used > budget {
		m.typedLoopFallbacks++
		return false
	}
	for _, slot := range p.slots {
		if !slot.written {
			continue
		}
		bits := registers[slot.id]
		switch slot.kind {
		case loopInt:
			f.assign(slot.name, int64(bits))
		case loopFloat:
			f.assign(slot.name, math.Float64frombits(bits))
		case loopBool:
			f.assign(slot.name, bits != 0)
		}
	}
	m.steps += int(used)
	m.typedLoopHits++
	return true
}
