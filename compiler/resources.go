package compiler

import (
	"strconv"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// This pass runs only when explicitly requested. Reuse the linked effect
// graph to conservatively invalidate length proofs after possible mutation.
type resourceAnalysis struct {
	effects    *effectAnalysis
	states     map[*effectNode]*resourceState
	proofReady bool
	collecting *resourceState
}

type resourceState struct {
	cost         resourceCosts
	callers      []*resourceState
	mayGrow      uint8
	active, done bool
}

func newResourceAnalysis(effects *effectAnalysis) *resourceAnalysis {
	states := make([]resourceState, len(effects.nodes))
	a := &resourceAnalysis{effects: effects, states: make(map[*effectNode]*resourceState, len(states))}
	for i, n := range effects.nodes {
		a.states[n] = &states[i]
	}
	return a
}

type resourceKind uint8

const (
	resourceUnknownKind resourceKind = iota
	resourceOtherKind
	resourceIntKind
	resourceStringKind
	resourceListKind
	resourceDictKind
	resourceSetKind
	resourceRangeKind
	resourceRecordKind
	resourceJSONStreamKind
	resourceTextStreamKind
)

func resourceKindOf(name string) resourceKind {
	switch name {
	case "":
		return resourceUnknownKind
	case "Int":
		return resourceIntKind
	case "String":
		return resourceStringKind
	case "List":
		return resourceListKind
	case "Dict":
		return resourceDictKind
	case "Set":
		return resourceSetKind
	default:
		return resourceOtherKind
	}
}

type resourceValue struct {
	integer, exactLen, upperLen *resourceTerm
	// A length remains usable across statements if it cannot change during
	// the invocation. An ephemeral literal can still be measured directly.
	module    *module
	record    *recordType
	target    *effectNode
	native    resourceNative
	kind      resourceKind
	stableLen bool
	receiver  bool
}

func (a *resourceAnalysis) analyze(n *effectNode, depth int) resourceCosts {
	state := a.states[n]
	if state == nil {
		return resourceCosts{}
	}
	if a.collecting != nil {
		state.callers = append(state.callers, a.collecting)
		return noResourceGrowth()
	}
	if depth > 64 || state.active {
		a.proveZero()
		return a.applyZero(state, resourceCosts{})
	}
	if state.done {
		return a.applyZero(state, state.cost)
	}
	state.active = true
	c := a.applyZero(state, a.scan(n, depth))
	state.cost = c
	state.done = true
	state.active = false
	return c
}

func (a *resourceAnalysis) scan(n *effectNode, depth int) resourceCosts {
	s := resourceScan{a: a, node: n, locals: make(map[string]resourceValue), assigned: make(map[string]bool), depth: depth}
	effectWrites(n.fn.decl.Body, s.assigned)
	for i, p := range n.fn.decl.Params {
		v := resourceValue{}
		for _, c := range n.fn.decl.Contracts {
			if c.Index == i {
				v.kind = resourceKindOf(c.Type.Text)
				break
			}
		}
		for _, c := range n.fn.contracts {
			if c.slot == i {
				v.record = c.record
				break
			}
		}
		switch v.kind {
		case resourceIntKind:
			v.integer = resourceSymbol(resourceParameter, i, p.Text)
		case resourceStringKind, resourceListKind, resourceDictKind, resourceSetKind:
			if v.kind == resourceStringKind || n.effects&(effectSharedMutation|effectUnknown) == 0 {
				v.exactLen = resourceSymbol(resourceLength, i, p.Text)
				v.upperLen = v.exactLen
				v.stableLen = true
			}
		}
		if p.Text == "self" {
			v.record = n.fn.pkg.records[n.fn.decl.Receiver.Text]
		}
		s.bind(p.Text, v)
	}
	return s.block(n.fn.decl.Body, nil)
}

// A clear bit certifies zero logical growth on every execution prefix,
// including nonterminating or budget-limited recursion. A set bit says
// only that zero was not established; it does not imply positive growth.
func (a *resourceAnalysis) proveZero() {
	if a.proofReady {
		return
	}
	a.proofReady = true
	queue := make([]*resourceState, 0, len(a.effects.nodes))
	for _, n := range a.effects.nodes {
		state := a.states[n]
		a.collecting = state
		for i, bound := range a.scan(n, 0) {
			if !bound.zero() {
				state.mayGrow |= 1 << i
			}
		}
		if state.mayGrow != 0 {
			queue = append(queue, state)
		}
	}
	a.collecting = nil
	for head := 0; head < len(queue); head++ {
		node := queue[head]
		for _, caller := range node.callers {
			if combined := caller.mayGrow | node.mayGrow; combined != caller.mayGrow {
				caller.mayGrow = combined
				queue = append(queue, caller)
			}
		}
	}
}

//go:noinline
func (a *resourceAnalysis) applyZero(state *resourceState, c resourceCosts) resourceCosts {
	if a.proofReady {
		for i := range c {
			if state.mayGrow&(1<<i) == 0 {
				c[i] = resourceZero
			}
		}
	}
	return c
}

type resourceScan struct {
	a        *resourceAnalysis
	node     *effectNode
	locals   map[string]resourceValue
	assigned map[string]bool
	depth    int
}

//go:noinline
func (s *resourceScan) bind(name string, v resourceValue) {
	if name == "_" {
		return
	}
	if s.assigned[name] {
		v = resourceValue{}
	}
	if !v.stableLen && s.node.effects&(effectLocalMutation|effectSharedMutation|effectUnknown) != 0 {
		v.exactLen, v.upperLen = nil, nil
	}
	s.locals[name] = v
}

func (s *resourceScan) block(body []ast.Stmt, names []token.Token) resourceCosts {
	introduced := make([]string, 0, len(names))
	bind := func(t token.Token, v resourceValue) {
		s.bind(t.Text, v)
		if t.Text != "_" {
			introduced = append(introduced, t.Text)
		}
	}
	for _, name := range names {
		bind(name, resourceValue{})
	}
	total := noResourceGrowth()
	for _, stmt := range body {
		v, c := s.expr(stmt.Value, 0)
		switch stmt.Kind {
		case "let":
			if s.a.effects.resourceStable[stmt.Value] {
				v.stableLen = true
			}
			bind(stmt.Names[0], v)
		case "letTuple":
			for _, name := range stmt.Names {
				bind(name, resourceValue{})
			}
		case "indexAssign":
			receiver, left := s.expr(stmt.Target.Args[0], 0)
			_, key := s.expr(stmt.Target.Args[1], 0)
			c = left.combine(resourceAdd, key).combine(resourceAdd, c)
			// A compound assignment requires an existing entry.
			// An ordinary assignment to a List replaces one slot.
			if stmt.Op == "" && receiver.kind != resourceListKind {
				c = c.combine(resourceAdd, growth(resourceDict, resourceOne))
			}
		case "for":
			// Range and collection iteration execute the expression once.
			// A JSON item stream can decode additional nested collections
			// even if the body creates nothing.
			if v.kind == resourceUnknownKind {
				c = c.combine(resourceAdd, resourceCosts{nil, nil, resourceZero})
			} else if v.kind == resourceJSONStreamKind {
				// Each selected JSON slot uses at least one input byte.
				// A final recoverable error adds an iteration, but no slots.
				limit := resourceConst(jsonStreamByteLimit)
				c = c.combine(resourceAdd, resourceCosts{limit, limit, resourceZero})
			}
			steps := v.upperLen
			c = c.combine(resourceAdd, s.block(stmt.Body, stmt.Names).repeat(steps))
		case "forCondition":
			// No loop invariant inference in v1. Repeated zero growth
			// remains zero even if the iteration count is unknown.
			c = c.combine(resourceAdd, s.block(stmt.Body, nil)).repeat(nil)
		case "if":
			yes, no := s.block(stmt.Body, nil), s.block(stmt.Else, nil)
			c = c.combine(resourceAdd, yes.combine(resourceMax, no))
		case "match":
			c = c.combine(resourceAdd, s.block(stmt.Match.Success.Body, stmt.Match.Success.Names).
				combine(resourceMax, s.block(stmt.Match.Failure.Body, stmt.Match.Failure.Names)))
		case "matchValue":
			// Several failing guards can execute; conservatively sum
			// their growth and take the maximum of the arm bodies.
			// Guard names are scoped to an arm, so don't resolve them
			// against unrelated bindings.
			arms := noResourceGrowth()
			for _, arm := range stmt.Cases {
				scope := append([]token.Token(nil), arm.Names...)
				for _, name := range scope {
					s.bind(name.Text, resourceValue{})
				}
				_, guard := s.expr(arm.Guard, 0)
				for _, name := range scope {
					delete(s.locals, name.Text)
				}
				c = c.combine(resourceAdd, guard)
				arms = arms.combine(resourceMax, s.block(arm.Body, arm.Names))
			}
			c = c.combine(resourceAdd, arms).combine(resourceAdd, s.block(stmt.Else, nil))
		case "ret", "expr", "assign", "break", "continue":
			// All growth is in the expression, not the binding.
		default:
			c = resourceCosts{}
		}
		total = total.combine(resourceAdd, c)
	}
	for _, name := range introduced {
		delete(s.locals, name)
	}
	return total
}

func (s *resourceScan) expr(e *ast.Expr, depth int) (resourceValue, resourceCosts) {
	if e == nil {
		return resourceValue{}, noResourceGrowth()
	}
	if depth > 128 {
		return resourceValue{}, resourceCosts{}
	}
	f := s.node.fn
	c := noResourceGrowth()
	v := resourceValue{}
	if e.Kind == "closure" {
		// Its body is not evaluated here. Captures are scalar snapshots;
		// unknown captured quantities remain unknown in the callee.
		v.target = s.a.effects.closures[e]
		return v, c
	}
	args := make([]resourceValue, len(e.Args))
	for i, x := range e.Args {
		av, ac := s.expr(x, depth+1)
		args[i] = av
		c = c.combine(resourceAdd, ac)
	}
	switch e.Kind {
	case "identifier":
		if local, ok := s.locals[e.Text]; ok {
			v = local
		} else if m := f.imports[e.Text]; m != nil {
			v.module = m
		} else if fn := f.pkg.funcs[e.Text]; fn != nil {
			v.target = s.a.effects.named[fn]
		} else if core[e.Text] != nil {
			v.native = resourceNativeForCall("core." + e.Text)
		}
	case "member":
		base := args[0]
		if m := base.module; m != nil && exported(e.Text) {
			if fn := m.funcs[e.Text]; fn != nil {
				v.target = s.a.effects.named[fn]
			} else if m.native[e.Text] != nil {
				v.native = resourceNativeForCall(m.name + "." + e.Text)
			}
		} else if r := base.record; r != nil {
			if fn := r.methods[e.Text]; fn != nil && (r.pkg == f.pkg || exported(e.Text)) {
				v.target = s.a.effects.named[fn]
				v.receiver = true
			} else if index, ok := r.slots[e.Text]; ok {
				v.kind = resourceKindOf(r.fields[index].Contract.Text)
				v.record = r.fieldRecords[index]
			}
		}
	case "record":
		target := e.Args[0]
		pkg := f.pkg
		if target.Kind == "member" {
			pkg = f.imports[target.Args[0].Text]
		}
		if pkg != nil {
			v.record = pkg.records[target.Text]
		}
		v.kind = resourceRecordKind
	case "integer":
		v.kind = resourceIntKind
		if n, err := strconv.ParseInt(e.Text, 10, 64); err == nil {
			v.integer = resourceConst(n)
		}
	case "string":
		v.kind = resourceStringKind
		if str, ok := e.StringValue.(string); ok {
			v.exactLen = resourceConst(int64(utf8.RuneCountInString(str)))
			v.upperLen = v.exactLen
		}
		v.stableLen = true
	case "list", "dict", "set":
		n := int64(len(args))
		kind := resourceList
		v.kind = resourceListKind
		if e.Kind == "dict" {
			n /= 2
			kind = resourceDict
			v.kind = resourceDictKind
		}
		if e.Kind == "set" {
			kind = resourceSet
			v.kind = resourceSetKind
		}
		v.upperLen = resourceConst(n)
		if e.Kind != "set" {
			v.exactLen = v.upperLen
		}
		c = c.combine(resourceAdd, growth(kind, v.upperLen))
	case "range", "halfOpenRange":
		v.kind = resourceRangeKind
		v.stableLen = true
		delta := resourceOp(resourceSub, args[1].integer, args[0].integer)
		if e.Kind == "halfOpenRange" {
			v.exactLen = resourceOp(resourceMax, resourceZero, delta)
			v.upperLen = v.exactLen
		} else {
			// Explicit nonzero steps can only visit fewer items than
			// a unit-step inclusive range.
			v.upperLen = resourceOp(resourceAdd, resourceOp(resourceAbs, delta, nil), resourceOne)
			if len(args) == 2 {
				v.exactLen = v.upperLen
			}
		}
	case "binary":
		if e.Text == "+" || e.Text == "-" || e.Text == "*" {
			op := resourceAdd
			if e.Text == "-" {
				op = resourceSub
			} else if e.Text == "*" {
				op = resourceMul
			}
			v.integer = resourceOp(op, args[0].integer, args[1].integer)
			if v.integer != nil {
				v.kind = resourceIntKind
			}
		}
	case "unary":
		if e.Text == "+" {
			v.integer = args[0].integer
		}
		if e.Text == "-" {
			v.integer = resourceOp(resourceSub, resourceZero, args[0].integer)
		}
		if v.integer != nil {
			v.kind = resourceIntKind
		}
	case "call":
		callee := args[0]
		if callee.native != nativeUnclassified {
			value, cost := s.nativeCall(callee.native, args[1:])
			return value, c.combine(resourceAdd, cost)
		}
		if callee.target != nil {
			actual := args[1:]
			if callee.receiver {
				actual = append([]resourceValue{{}}, actual...)
			}
			fn := callee.target.fn
			if fn.decl.Return != nil {
				v.kind = resourceKindOf(fn.decl.Return.Type.Text)
				v.record = fn.returnRecord
			}
			return v, c.combine(resourceAdd, s.a.analyze(callee.target, s.depth+1).substitute(actual))
		}
		return v, resourceCosts{}
	case "true", "false", "null", "float", "tuple", "index", "enumVariant", "recordBase", "recordField":
		// These do not allocate List, Dict or Set slots themselves.
	default:
		return v, resourceCosts{}
	}
	return v, c
}
