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
	effects *effectAnalysis
	cache   map[*effectNode]resourceCosts
	active  map[*effectNode]bool

	// Lazily built only when a recursive call or a call-depth cutoff
	// prevents ordinary numerical analysis. Separate growth bits are
	// deliberately independent of the effect/purity lattice.
	zeroProof  map[*effectNode]*resourceGrowthProof
	collecting *resourceGrowthProof
}

type resourceValue struct {
	kind                        string
	integer, exactLen, upperLen *resourceTerm
	// A length remains usable across statements if it cannot change during
	// the invocation. An ephemeral literal can still be measured directly.
	stableLen bool
	module    *module
	record    *recordType
	target    *effectNode
	receiver  bool
	native    string
}

func (a *resourceAnalysis) analyze(n *effectNode, depth int) resourceCosts {
	if n == nil {
		return resourceCosts{}
	}
	if a.collecting != nil {
		// During the zero-proof scan, omit a resolved callee's cost
		// locally but record the dependency. The worklist below
		// restores all categories that the callee may grow.
		if target := a.zeroProof[n]; target != nil {
			target.callers = append(target.callers, a.collecting)
			return noResourceGrowth()
		}
		return resourceCosts{}
	}
	if depth > 64 || a.active[n] {
		a.proveZero()
		return a.applyZero(n, resourceCosts{})
	}
	if c, ok := a.cache[n]; ok {
		return a.applyZero(n, c)
	}
	a.active[n] = true
	defer delete(a.active, n)
	c := a.applyZero(n, a.scan(n, depth))
	a.cache[n] = c
	return c
}

func (a *resourceAnalysis) scan(n *effectNode, depth int) resourceCosts {
	s := resourceScan{a: a, node: n, locals: make(map[string]resourceValue), assigned: make(map[string]bool), depth: depth}
	effectWrites(n.fn.decl.Body, s.assigned)
	for i, p := range n.fn.decl.Params {
		v := resourceValue{}
		for _, c := range n.fn.decl.Contracts {
			if c.Index == i {
				v.kind = c.Type.Text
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
		case "Int":
			v.integer = resourceSymbol("parameter", i, p.Text)
		case "String", "List", "Dict", "Set":
			if v.kind == "String" || n.effects&(effectSharedMutation|effectUnknown) == 0 {
				v.exactLen = resourceSymbol("length", i, p.Text)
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
type resourceGrowthProof struct {
	mayGrow uint8
	callers []*resourceGrowthProof
}

func (a *resourceAnalysis) proveZero() {
	if a.zeroProof != nil {
		return
	}
	a.zeroProof = make(map[*effectNode]*resourceGrowthProof, len(a.effects.nodes))
	for _, n := range a.effects.nodes {
		a.zeroProof[n] = &resourceGrowthProof{}
	}
	queue := make([]*resourceGrowthProof, 0, len(a.effects.nodes))
	for _, n := range a.effects.nodes {
		proof := a.zeroProof[n]
		a.collecting = proof
		for i, bound := range a.scan(n, 0) {
			if !bound.zero() {
				proof.mayGrow |= 1 << i
			}
		}
		if proof.mayGrow != 0 {
			queue = append(queue, proof)
		}
	}
	a.collecting = nil
	// Bits only increase, so even mutually recursive groups converge.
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

func (a *resourceAnalysis) applyZero(n *effectNode, c resourceCosts) resourceCosts {
	if proof := a.zeroProof[n]; proof != nil {
		for i := range c {
			if proof.mayGrow&(1<<i) == 0 {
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
			c = left.combine("+", key).combine("+", c)
			// A compound assignment requires an existing entry.
			// An ordinary assignment to a List replaces one slot.
			if stmt.Op == "" && receiver.kind != "List" {
				c = c.combine("+", growth(resourceDict, resourceOne))
			}
		case "for":
			// Range and collection iteration execute the expression once.
			// A JSON item stream can decode additional nested collections
			// even if the body creates nothing.
			if v.kind == "" {
				c = c.combine("+", resourceCosts{nil, nil, resourceZero})
			} else if v.kind == "jsonstream" {
				// Each selected JSON slot uses at least one input byte.
				// A final recoverable error adds an iteration, but no slots.
				limit := resourceConst(jsonStreamByteLimit)
				c = c.combine("+", resourceCosts{limit, limit, resourceZero})
			}
			steps := v.upperLen
			c = c.combine("+", s.block(stmt.Body, stmt.Names).repeat(steps))
		case "forCondition":
			// No loop invariant inference in v1. Repeated zero growth
			// remains zero even if the iteration count is unknown.
			c = c.combine("+", s.block(stmt.Body, nil)).repeat(nil)
		case "if":
			yes, no := s.block(stmt.Body, nil), s.block(stmt.Else, nil)
			c = c.combine("+", yes.combine("max", no))
		case "match":
			c = c.combine("+", s.block(stmt.Match.Success.Body, stmt.Match.Success.Names).
				combine("max", s.block(stmt.Match.Failure.Body, stmt.Match.Failure.Names)))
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
				c = c.combine("+", guard)
				arms = arms.combine("max", s.block(arm.Body, arm.Names))
			}
			c = c.combine("+", arms).combine("+", s.block(stmt.Else, nil))
		case "ret", "expr", "assign", "break", "continue":
			// All growth is in the expression, not the binding.
		default:
			c = resourceCosts{}
		}
		total = total.combine("+", c)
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
		c = c.combine("+", ac)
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
			v.native = "core." + e.Text
		}
	case "member":
		base := args[0]
		if m := base.module; m != nil && exported(e.Text) {
			if fn := m.funcs[e.Text]; fn != nil {
				v.target = s.a.effects.named[fn]
			} else if m.native[e.Text] != nil {
				v.native = m.name + "." + e.Text
			}
		} else if r := base.record; r != nil {
			if fn := r.methods[e.Text]; fn != nil && (r.pkg == f.pkg || exported(e.Text)) {
				v.target = s.a.effects.named[fn]
				v.receiver = true
			} else if index, ok := r.slots[e.Text]; ok {
				v.kind = r.fields[index].Contract.Text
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
		v.kind = "record"
	case "integer":
		v.kind = "Int"
		if n, err := strconv.ParseInt(e.Text, 10, 64); err == nil {
			v.integer = resourceConst(n)
		}
	case "string":
		v.kind = "String"
		if str, ok := e.StringValue.(string); ok {
			v.exactLen = resourceConst(int64(utf8.RuneCountInString(str)))
			v.upperLen = v.exactLen
		}
		v.stableLen = true
	case "list", "dict", "set":
		n := int64(len(args))
		kind := resourceList
		v.kind = "List"
		if e.Kind == "dict" {
			n /= 2
			kind = resourceDict
			v.kind = "Dict"
		}
		if e.Kind == "set" {
			kind = resourceSet
			v.kind = "Set"
		}
		v.upperLen = resourceConst(n)
		if e.Kind != "set" {
			v.exactLen = v.upperLen
		}
		c = c.combine("+", growth(kind, v.upperLen))
	case "range", "halfOpenRange":
		v.kind = "range"
		v.stableLen = true
		delta := resourceOp("-", args[1].integer, args[0].integer)
		if e.Kind == "halfOpenRange" {
			v.exactLen = resourceOp("max", resourceZero, delta)
			v.upperLen = v.exactLen
		} else {
			// Explicit nonzero steps can only visit fewer items than
			// a unit-step inclusive range.
			v.upperLen = resourceOp("+", resourceOp("abs", delta, nil), resourceOne)
			if len(args) == 2 {
				v.exactLen = v.upperLen
			}
		}
	case "binary":
		if e.Text == "+" || e.Text == "-" || e.Text == "*" {
			v.integer = resourceOp(e.Text, args[0].integer, args[1].integer)
			if v.integer != nil {
				v.kind = "Int"
			}
		}
	case "unary":
		if e.Text == "+" {
			v.integer = args[0].integer
		}
		if e.Text == "-" {
			v.integer = resourceOp("-", resourceZero, args[0].integer)
		}
		if v.integer != nil {
			v.kind = "Int"
		}
	case "call":
		callee := args[0]
		if callee.native != "" {
			value, cost := s.nativeCall(callee.native, args[1:])
			return value, c.combine("+", cost)
		}
		if callee.target != nil {
			actual := args[1:]
			if callee.receiver {
				actual = append([]resourceValue{{}}, actual...)
			}
			fn := callee.target.fn
			if fn.decl.Return != nil {
				v.kind = fn.decl.Return.Type.Text
				v.record = fn.returnRecord
			}
			return v, c.combine("+", s.a.analyze(callee.target, s.depth+1).substitute(actual))
		}
		return v, resourceCosts{}
	case "true", "false", "null", "float", "tuple", "index", "enumVariant", "recordBase", "recordField":
		// These do not allocate List, Dict or Set slots themselves.
	default:
		return v, resourceCosts{}
	}
	return v, c
}
