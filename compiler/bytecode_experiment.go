//go:build nutria_experimental_vm && !js && !wasip1

// Copyright 2026 Naren Yellavula
// SPDX-License-Identifier: Apache-2.0

package compiler

// This is a deliberately small native experiment. Compile whole functions or
// use the tree walker from entry; never deoptimize after a visible effect.

import (
	"math"
	"strconv"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// ExperimentalVMAvailable reports whether native bytecode was linked.
const ExperimentalVMAvailable = true

func (m *machine) enableBytecode(fuse bool) {
	m.bytecode = newBytecodeState()
	m.bytecode.compactOnly = !fuse
	// Combining the build tags still requires explicit VM activation.
	if fuse && typedLoopExperimentEnabled {
		m.typedLoopMode = true
	}
}
func (m *machine) tryBytecode(fn *function, args []any) (any, flow, bool) {
	// Guarded serial replay can enter the original machine. Until VM
	// instructions implement every worker guard, use the reference evaluator
	// for all worker callbacks, including replay and nested calls.
	if parallelExperimentEnabled && m.parallelWorkerActive() {
		return nil, flowNext, false
	}
	if code := m.bytecodePlan(fn); code != nil {
		value, outcome := m.executeBytecode(fn, code, args)
		return value, outcome, true
	}
	return nil, flowNext, false
}

type bytecodeState struct {
	plans        map[*function]*bytecodePlan
	freeLarge    *bcLargeFrame
	executed     int // instrumentation for parity tests; not printed by the CLI
	measureSteps bool
	vmSteps      int
	compactOnly  bool
}

func newBytecodeState() *bytecodeState {
	return &bytecodeState{plans: make(map[*function]*bytecodePlan)}
}

type bcOp uint8

const (
	bcMeter bcOp = iota
	bcConst
	bcMove
	bcUnary
	bcBinary
	bcBool
	bcJump
	bcFalse
	bcTrue
	bcCall
	bcReturn
	bcDiscard
	bcIndex
	bcMember
	bcIntBound
	bcRangeInit
	bcRangeNext
)

// Ordinary calls always have a destination register. A self jump
// consumes its arguments and restarts without writing a return register.
const bcTailDest = -1

type bcLowerOp struct {
	op      bcOp
	at      token.Pos
	d, a, b int
	data    int
}
type bcCallSite struct {
	expr   *ast.Expr
	target any
	args   []int
	depth  int
}
type bcRange struct {
	first, last, stride int // a bound register or -1 for the implicit stride.
	open                bool
	typed               *bcTypedRange
}
type bcStmtSite struct {
	value   *ast.Expr
	keyword string
}
type bytecodePlan struct {
	ops       []bcInstr
	constants []bcValue
	unary     []*ast.Expr
	operators []bcOperator
	calls     []bcCallSite
	ranges    []bcRange
	stmtSites []bcStmtSite
	accesses  []*ast.Expr
	registers int
	positions []token.Pos
	stepSites []bcStepSite
}
type bcLowerer struct {
	*bytecodePlan
	fn       *function
	valid    bool
	bindings map[string]int
	loops    []*bcLoop
	nextReg  int
	lowered  []bcLowerOp
}
type bcLoop struct {
	breaks, continues []int
}

func (m *machine) bytecodePlan(fn *function) *bytecodePlan {
	// Anonymous functions are distinct runtime capture snapshots, not
	// stable declarations. They are never lowered; even a nil cache entry
	// would retain the closure and its captures until the run ends.
	if m.bytecode == nil || fn.anonymous {
		return nil
	}
	if plan, known := m.bytecode.plans[fn]; known {
		return plan
	}
	plan := lowerBytecodeMode(fn, !m.bytecode.compactOnly)
	m.bytecode.plans[fn] = plan
	return plan
}
func lowerBytecode(fn *function) *bytecodePlan {
	return lowerBytecodeMode(fn, true)
}

func lowerBytecodeMode(fn *function, fuse bool) *bytecodePlan {
	if fn.anonymous || fn.decl.Receiver.Text != "" || len(fn.decl.Params) > 4 {
		return nil
	}
	// The finalized plan must own its own allocation. Returning an interior
	// pointer to an embedded value would keep the lowerer and its wide
	// instruction buffer, binding map and loop scratch reachable.
	c := bcLowerer{bytecodePlan: new(bytecodePlan), fn: fn, valid: true, bindings: make(map[string]int)}
	for _, p := range fn.decl.Params {
		r := c.reg()
		if p.Text != "_" {
			c.bindings[p.Text] = r
		}
	}
	c.block(fn.decl.Body)
	if !c.valid || len(c.lowered) > 2048 || c.registers > 128 {
		return nil
	}
	c.bytecodePlan.pack(c.lowered, fuse)
	return c.bytecodePlan
}
func (c *bcLowerer) reg() int {
	r := c.nextReg
	c.nextReg++
	if c.nextReg > c.registers {
		c.registers = c.nextReg
	}
	return r
}
func (c *bcLowerer) emit(op bcOp, at token.Pos, d, a, b, data int) int {
	i := len(c.lowered)
	c.lowered = append(c.lowered, bcLowerOp{op: op, at: at, d: d, a: a, b: b, data: data})
	return i
}
func (c *bcLowerer) patch(instruction, target int) { c.lowered[instruction].data = target }
func (c *bcLowerer) meter(at token.Pos, depth int) { c.emit(bcMeter, at, 0, 0, 0, depth) }
func (c *bcLowerer) constant(at token.Pos, v any) int {
	dst := c.reg()
	c.emit(bcConst, at, dst, 0, 0, len(c.constants))
	c.constants = append(c.constants, packBC(v))
	return dst
}
func (c *bcLowerer) binary(at token.Pos, op string, a, b int) int {
	dst := c.reg()
	c.emit(bcBinary, at, dst, a, b, len(c.operators))
	c.operators = append(c.operators, bcOperator{op, decodeIntArithmetic(op)})
	return dst
}
func (c *bcLowerer) scoped(body []ast.Stmt, name string, slot int) {
	previous, next := c.bindings, c.nextReg
	c.bindings = make(map[string]int, len(previous)+1)
	for n, r := range previous {
		c.bindings[n] = r
	}
	if name != "" && name != "_" {
		c.bindings[name] = slot
	}
	c.block(body)
	c.bindings, c.nextReg = previous, next
}
func (c *bcLowerer) block(body []ast.Stmt) {
	for _, s := range body {
		if !c.valid || len(c.lowered) > 2048 || c.registers > 128 {
			c.valid = false
			return
		}
		c.meter(s.At, 0)
		keep := c.nextReg
		switch s.Kind {
		case "let":
			n := s.Names[0].Text
			if n == "_" {
				c.expr(s.Value, 1)
			} else {
				// Reserve the persistent slot before evaluating the RHS
				// without bringing its name into scope until after the RHS.
				dst := c.reg()
				keep = c.nextReg
				r := c.expr(s.Value, 1)
				c.emit(bcMove, s.At, dst, r, 0, 0)
				c.bindings[n] = dst
			}
		case "assign":
			dst, ok := c.bindings[s.Names[0].Text]
			if !ok {
				c.valid = false
				return
			}
			var r int
			if s.Op != "" {
				old := c.reg()
				c.emit(bcMove, s.At, old, dst, 0, 0)
				c.meter(s.At, 0)
				r = c.binary(s.At, s.Op, old, c.expr(s.Value, 1))
			} else {
				r = c.expr(s.Value, 1)
			}
			c.emit(bcMove, s.At, dst, r, 0, 0)
		case "ret":
			r := -1
			if s.Value != nil {
				r = c.expr(s.Value, 1)
			}
			// Preserve all existing expression meters and argument order.
			if e := s.Value; tailEnabled && c.valid && len(c.loops) == 0 && e != nil && e.Kind == "call" &&
				len(e.Args)-1 == len(c.fn.decl.Params) && e.Args[0].Kind == "identifier" {
				last := &c.lowered[len(c.lowered)-1]
				if last.op == bcCall && c.calls[last.data].target == c.fn {
					last.d = bcTailDest
					c.nextReg = keep
					continue
				}
			}
			c.emit(bcReturn, s.At, 0, r, 0, len(c.stmtSites))
			c.stmtSites = append(c.stmtSites, bcStmtSite{value: s.Value, keyword: s.ReturnKeyword()})
		case "expr":
			c.emit(bcDiscard, s.At, 0, c.expr(s.Value, 1), 0, len(c.stmtSites))
			c.stmtSites = append(c.stmtSites, bcStmtSite{value: s.Value})
		case "if":
			cond := c.expr(s.Value, 1)
			skip := c.emit(bcFalse, s.Value.At, 0, cond, 0, 0)
			c.scoped(s.Body, "", 0)
			if len(s.Else) == 0 {
				c.patch(skip, len(c.lowered))
			} else {
				done := c.emit(bcJump, s.At, 0, 0, 0, 0)
				c.patch(skip, len(c.lowered))
				c.scoped(s.Else, "", 0)
				c.patch(done, len(c.lowered))
			}
		case "forCondition", "for":
			c.loop(s)
		case "break", "continue":
			if len(c.loops) == 0 {
				c.valid = false
				return
			}
			l := c.loops[len(c.loops)-1]
			j := c.emit(bcJump, s.At, 0, 0, 0, 0)
			if s.Kind == "break" {
				l.breaks = append(l.breaks, j)
			} else {
				l.continues = append(l.continues, j)
			}
		default:
			c.valid = false
		}
		// Statement temporaries never escape the instruction sequence.
		c.nextReg = keep
	}
}
func (c *bcLowerer) loop(s ast.Stmt) {
	l := new(bcLoop)
	c.loops = append(c.loops, l)
	head, exit := -1, -1
	name, slot := "", 0
	if s.Kind == "forCondition" {
		head = len(c.lowered)
		cond := c.expr(s.Value, 1)
		exit = c.emit(bcFalse, s.Value.At, 0, cond, 0, 0)
		c.meter(s.At, 0)
	} else {
		e := s.Value
		if len(s.Names) != 1 || (e.Kind != "range" && e.Kind != "halfOpenRange") {
			c.valid = false
			return
		}
		c.meter(e.At, 1)
		bounds := [3]int{-1, -1, -1}
		for i, arg := range e.Args {
			bounds[i] = c.expr(arg, 2)
			c.emit(bcIntBound, arg.At, 0, bounds[i], 0, 0)
		}
		index := len(c.ranges)
		r := bcRange{first: bounds[0], last: bounds[1], stride: bounds[2], open: e.Kind == "halfOpenRange"}
		if typedLoopExperimentEnabled {
			r.typed = c.typedRange(s)
		}
		c.ranges = append(c.ranges, r)
		c.emit(bcRangeInit, e.At, 0, 0, 0, index)
		head = len(c.lowered)
		name, slot = s.Names[0].Text, c.reg()
		exit = c.emit(bcRangeNext, s.At, slot, index, 0, 0)
		// bcRangeNext charges the iteration after checking that it exists.
	}
	c.scoped(s.Body, name, slot)
	c.emit(bcJump, s.At, 0, 0, 0, head)
	end := len(c.lowered)
	c.patch(exit, end)
	for _, j := range l.breaks {
		c.patch(j, end)
	}
	for _, j := range l.continues {
		c.patch(j, head)
	}
	c.loops = c.loops[:len(c.loops)-1]
}
func (c *bcLowerer) expr(e *ast.Expr, depth int) int {
	if !c.valid || len(c.lowered) > 2048 || c.registers > 128 {
		c.valid = false
		return 0
	}
	c.meter(e.At, depth)
	switch e.Kind {
	case "integer":
		n, err := strconv.ParseInt(e.Text, 10, 64)
		if err != nil {
			c.valid = false
			return 0
		}
		return c.constant(e.At, n)
	case "true", "false":
		return c.constant(e.At, e.Kind == "true")
	case "string":
		return c.constant(e.At, e.StringValue)
	case "null":
		return c.constant(e.At, nil)
	case "identifier":
		if r, ok := c.bindings[e.Text]; ok {
			return r
		}
	case "unary":
		if e.Text == "-" && e.Args[0].Kind == "integer" && e.Args[0].Text == "9223372036854775808" {
			return c.constant(e.At, int64(math.MinInt64))
		}
		a := c.expr(e.Args[0], depth+1)
		r := c.reg()
		c.emit(bcUnary, e.At, r, a, 0, len(c.unary))
		c.unary = append(c.unary, e)
		return r
	case "binary":
		a := c.expr(e.Args[0], depth+1)
		if e.Text == "&&" || e.Text == "||" {
			out := c.reg()
			c.emit(bcBool, e.At, out, a, 0, 0)
			op := bcFalse
			if e.Text == "||" {
				op = bcTrue
			}
			skip := c.emit(op, e.At, 0, out, 0, 0)
			b := c.expr(e.Args[1], depth+1)
			c.emit(bcBool, e.At, out, b, 0, 0)
			c.patch(skip, len(c.lowered))
			return out
		}
		return c.binary(e.At, e.Text, a, c.expr(e.Args[1], depth+1))
	case "index":
		container := c.expr(e.Args[0], depth+1)
		key := c.expr(e.Args[1], depth+1)
		dst := c.reg()
		c.emit(bcIndex, e.At, dst, container, key, len(c.accesses))
		c.accesses = append(c.accesses, e)
		return dst
	case "member":
		// Imported modules remain compile-time call targets only. Value
		// members (record fields) go through the ordinary runtime lookup.
		if e.Args[0].Kind == "identifier" {
			if _, local := c.bindings[e.Args[0].Text]; !local {
				break
			}
		}
		base := c.expr(e.Args[0], depth+1)
		dst := c.reg()
		c.emit(bcMember, e.At, dst, base, 0, len(c.accesses))
		c.accesses = append(c.accesses, e)
		return dst
	case "call":
		if target, ok := c.target(e.Args[0], depth+1); ok && len(e.Args) <= 9 {
			args := make([]int, len(e.Args)-1)
			for i, arg := range e.Args[1:] {
				args[i] = c.expr(arg, depth+1)
			}
			dst := c.reg()
			c.emit(bcCall, e.At, dst, 0, 0, len(c.calls))
			c.calls = append(c.calls, bcCallSite{e, target, args, depth})
			return dst
		}
	}
	c.valid = false
	return 0
}
func (c *bcLowerer) target(e *ast.Expr, depth int) (any, bool) {
	if e.Kind == "identifier" {
		if _, shadowed := c.bindings[e.Text]; shadowed {
			return nil, false
		}
		if _, imported := c.fn.imports[e.Text]; imported {
			return nil, false
		}
		if fn := c.fn.pkg.funcs[e.Text]; fn != nil {
			c.meter(e.At, depth)
			return fn, true
		}
		switch e.Text {
		case "Print", "Println", "Len":
			c.meter(e.At, depth)
			return core[e.Text], true
		}
	}
	if e.Kind == "member" && e.Args[0].Kind == "identifier" {
		alias := e.Args[0]
		if _, shadowed := c.bindings[alias.Text]; shadowed {
			return nil, false
		}
		if mod := c.fn.imports[alias.Text]; mod != nil && mod.name == "text" && e.Text == "Repeat" && len(mod.funcs) == 0 && mod.native["Repeat"] != nil {
			c.meter(e.At, depth)
			c.meter(alias.At, depth+1)
			return mod.native["Repeat"], true
		}
	}
	return nil, false
}

// Most functions fit a stack frame. Reuse larger register slabs at
// different call depths without retaining their values between calls.
type bcLargeFrame struct {
	registers [128]bcValue
	next      *bcLargeFrame
}

func (s *bytecodeState) borrowLarge() *bcLargeFrame {
	f := s.freeLarge
	if f == nil {
		return new(bcLargeFrame)
	}
	s.freeLarge = f.next
	return f
}
func (s *bytecodeState) releaseLarge(f *bcLargeFrame, used int) {
	clear(f.registers[:used])
	f.next = s.freeLarge
	s.freeLarge = f
}

type bcIterator struct {
	next, last, stride int64
	done               bool
}

func (m *machine) executeBytecode(fn *function, p *bytecodePlan, args []any) (any, flow) {
	// VM eligibility limits functions to four parameters.
	var packed [4]bcValue
	for i, v := range args {
		packed[i] = packBC(v)
	}
	value, signal := m.executeBytecodeRegisters(fn, p, packed[:len(args)])
	return value.value(), signal
}

func (m *machine) executeBytecodeRegisters(fn *function, p *bytecodePlan, args []bcValue) (bcValue, flow) {
	m.bytecode.executed++
	ownStart, subcalls := m.steps, 0
	measure := m.bytecode.measureSteps
	if measure {
		defer func() { m.bytecode.vmSteps += m.steps - ownStart - subcalls }()
	}
	var small [32]bcValue
	regs := small[:]
	if p.registers > len(regs) {
		large := m.bytecode.borrowLarge()
		defer m.bytecode.releaseLarge(large, p.registers)
		regs = large.registers[:p.registers]
	}
	copy(regs, args)
	var four [4]bcIterator
	iter := four[:]
	if len(p.ranges) > len(iter) {
		iter = make([]bcIterator, len(p.ranges))
	}
	base := m.nesting
	defer func() { m.nesting = base }()
	for ip := 0; ip < len(p.ops); {
		ins := p.ops[ip]
		ip++
		if ins.count != 0 {
			// Charge a complete span here if all its events are safe.
			// Tight limits and cancellation still replay source events.
			n := int(ins.count)
			if m.embedded == nil && n <= DefaultRunSteps+m.stepBudgetDelta-m.steps && base+int(ins.maxDepth) <= maxEvalNesting {
				m.steps += n
			} else {
				m.meterBytecode(p, ins, base)
			}
		}
		at := p.positions[ins.site]
		switch ins.op {
		case bcMeter: // standalone metering at a control-flow boundary
		case bcConst:
			regs[ins.d] = p.constants[ins.data]
		case bcMove:
			regs[ins.d] = regs[ins.a]
		case bcUnary:
			regs[ins.d] = m.unaryBytecode(p.unary[ins.data], regs[ins.a])
		case bcBinary:
			regs[ins.d] = m.binaryBytecode(at, p.operators[ins.data], regs[ins.a], regs[ins.b])
		case bcBool:
			regs[ins.d] = bcBoolValue(m.bcCondition(at, regs[ins.a]))
		case bcJump:
			ip = int(ins.data)
		case bcTrue, bcFalse:
			if m.bcCondition(at, regs[ins.a]) == (ins.op == bcTrue) {
				ip = int(ins.data)
			}
		case bcCall:
			site := p.calls[ins.data]
			if tailEnabled && ins.d == bcTailDest {
				m.rebindBytecode(fn, site, regs[:p.registers])
				clear(iter[:len(p.ranges)])
				ip = 0
				continue
			}
			before := m.steps
			regs[ins.d] = m.callBytecodeSite(site, base, regs)
			if measure {
				subcalls += m.steps - before
			}
		case bcReturn:
			if ins.a < 0 {
				if fn.decl.Return != nil {
					failReturnContract(fn, at, p.stmtSites[ins.data].keyword, "no value returned")
				}
				return bcValue{}, flowReturn
			}
			v := regs[ins.a]
			if isClosure(v.boxed) {
				panic(closureReturnDiagnostic(p.stmtSites[ins.data].value))
			}
			if fn.decl.Return != nil {
				m.checkReturnContract(fn, at, p.stmtSites[ins.data].keyword, v.value())
			}
			return v, flowReturn
		case bcDiscard:
			if _, result := regs[ins.a].boxed.(inputResult); result {
				panic(discardedResult(ast.Stmt{At: at, Value: p.stmtSites[ins.data].value}))
			}
		case bcIndex:
			regs[ins.d] = packBC(m.index(at, p.accesses[ins.data].Args[1], regs[ins.a].value(), regs[ins.b].value()))
		case bcMember:
			expr := p.accesses[ins.data]
			// Ordinary member reads only require the caller's package and
			// do not look up or mutate its local bindings.
			member, _ := m.member(&frame{fn: fn}, expr, regs[ins.a].value(), false)
			regs[ins.d] = packBC(member)
		case bcIntBound:
			if regs[ins.a].kind != bcInteger {
				m.fail(at, "range values must be integers")
			}
		case bcRangeInit:
			r := p.ranges[ins.data]
			first, last := regs[r.first].number, regs[r.last].number
			stride := int64(1)
			if first > last {
				stride = -1
			}
			if r.stride >= 0 {
				stride = regs[r.stride].number
			}
			if !r.open && (stride == 0 || first < last && stride < 0 || first > last && stride > 0) {
				m.fail(at, "range step must move toward the endpoint and must not be zero")
			}
			empty := r.open && first >= last
			if r.open && !empty {
				last--
			}
			// The range expression has already been evaluated and charged.
			// Try the typed executor before the first iteration. On failure
			// it publishes neither steps nor registers, so the VM resumes
			// at its ordinary range head without replaying the prefix.
			if typedLoopExperimentEnabled && !empty && stride == 1 && r.typed != nil {
				before := m.steps
				if m.tryBytecodeTypedRange(fn, r.typed, regs, first, last) {
					empty = true
					if measure {
						subcalls += m.steps - before
					}
				}
			}
			iter[ins.data] = bcIterator{first, last, stride, empty}
		case bcRangeNext:
			r := &iter[ins.a]
			if r.done {
				ip = int(ins.data)
				continue
			}
			m.step(at)
			i := r.next
			regs[ins.d] = bcValue{kind: bcInteger, number: i}
			next, ok := addInt(i, r.stride)
			r.done = i == r.last || !ok || r.stride > 0 && next > r.last || r.stride < 0 && next < r.last
			r.next = next
		}
	}
	return bcValue{}, flowNext
}

func (m *machine) callBytecodeSite(site bcCallSite, base int, regs []bcValue) bcValue {
	m.nesting = base + site.depth
	defer func() { m.nesting = base }()
	if fn, ok := site.target.(*function); ok && len(site.args) == len(fn.decl.Params) &&
		len(fn.contracts) == 0 && fn.decl.Return == nil {
		if plan := m.bytecodePlan(fn); plan != nil {
			return m.callDirectBytecode(fn, plan, site, regs)
		}
	}
	// Share the tree walker's argument scratch. Nested calls always have
	// deeper expression nesting; native calls must not retain the slice.
	var args []any
	if n := len(site.args); n != 0 {
		if n <= callScratchWidth && m.nesting <= callScratchDepth {
			if m.callScratch == nil {
				m.callScratch = new([callScratchDepth][callScratchWidth]any)
			}
			args = m.callScratch[m.nesting-1][:n:n]
			defer clear(args)
		} else {
			args = make([]any, n)
		}
	}
	for i, r := range site.args {
		args[i] = regs[r].value()
	}
	switch t := site.target.(type) {
	case *function:
		return packBC(m.call(t, site.expr.At, args, site.expr.Args[1:]...))
	case builtin:
		return packBC(t(m, site.expr.At, args))
	}
	panic("invalid bytecode call target")
}

// Direct calls only skip boxing, not source metering or the call-depth
// guard. Contracted calls continue through the ordinary call boundary.
func (m *machine) callDirectBytecode(fn *function, p *bytecodePlan, site bcCallSite, regs []bcValue) bcValue {
	m.calls++
	defer func() { m.calls-- }()
	if m.calls > 128 {
		m.fail(site.expr.At, "call depth limit exceeded")
	}
	var args [4]bcValue
	for i, r := range site.args {
		args[i] = regs[r]
	}
	result, _ := m.executeBytecodeRegisters(fn, p, args[:len(site.args)])
	return result
}

// VM functions have at most four parameters. Snapshot before overwriting
// registers so both swaps and repeated sources work without boxing.
func (m *machine) rebindBytecode(fn *function, site bcCallSite, regs []bcValue) {
	var next [4]bcValue
	for i, r := range site.args {
		next[i] = regs[r]
	}
	if len(fn.contracts) > 0 {
		var boxed [4]any
		for i := range site.args {
			boxed[i] = next[i].value()
		}
		m.checkContracts(fn, site.expr.At, boxed[:len(site.args)], site.expr.Args[1:])
	}
	copy(regs, next[:len(site.args)])
	clear(regs[len(site.args):])
}
