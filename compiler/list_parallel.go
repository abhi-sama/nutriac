//go:build nutria_experimental_parallel

package compiler

import (
	"io"
	"reflect"
	"runtime"
	"sync"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

const parallelExperimentEnabled = true

type parallelState struct {
	parallelProof                 *parallelProofs
	parallelWorker                bool
	parallelWorkers               int
	parallelRuns, parallelReplays int
}

type parallelListState struct{ mapping int }

func (xs *list) mappingActive() bool { return xs.mapping != 0 }

func registerParallelBuiltins(mod *module) {
	mod.native["Map"] = transformList(false, false)
	mod.native["Filter"] = transformList(true, false)
	mod.native["ParallelMap"] = transformList(false, true)
	mod.native["ParallelFilter"] = transformList(true, true)
}

func isParallelTransform(name string) bool {
	switch name {
	case "list.Map", "list.Filter", "list.ParallelMap", "list.ParallelFilter":
		return true
	default:
		return false
	}
}

func (m *machine) guardParallelFunction(fn *function, at token.Pos) {
	if m.parallelWorker && !m.parallelProof.pure[fn.decl.Name.At] {
		panic(parallelUnsafe{at})
	}
}

// Experimental only. Workers share immutable linked declarations and scalar
// inputs, never the parent machine, its capabilities, or its scratch state.
type parallelProofs struct {
	pure   map[token.Pos]bool
	native map[uintptr]bool
}

type parallelUnsafe struct{ at token.Pos }

func scalarParallelValue(v any) bool {
	switch v.(type) {
	case nil, bool, int64, float64, string, *enumValue:
		return true
	default:
		return false
	}
}

// Code pointers are only a secondary runtime deny guard, not purity proofs.
// A pointer shared by a forbidden native and any allowed native is denied.
func (m *machine) parallelProofs() *parallelProofs {
	if m.parallelProof != nil {
		return m.parallelProof
	}
	a := effectAnalysis{m: m, named: make(map[*function]*effectNode), closures: make(map[*ast.Expr]*effectNode)}
	// Runtime proof discovery also includes test functions. The actual
	// effect scanning and transitive fixed point are the inspector's.
	for _, pkg := range m.loaded {
		for _, f := range pkg.funcs {
			a.addNamed(f)
		}
		for _, f := range pkg.tests {
			a.addNamed(f)
		}
		for _, r := range pkg.records {
			for _, f := range r.methods {
				a.addNamed(f)
			}
		}
	}
	for _, node := range a.nodes {
		a.scan(node, nil)
	}
	a.propagate()
	p := &parallelProofs{pure: make(map[token.Pos]bool), native: make(map[uintptr]bool)}
	add := func(name string, fn builtin) {
		bits, known := nativeEffect(name)
		allowed := known && bits&^(effectFailure|effectLocalMutation|effectSharedMutation|effectBorrowFirst|effectBorrowAll) == 0
		id := reflect.ValueOf(fn).Pointer()
		if prior, ok := p.native[id]; ok {
			allowed = allowed && prior
		}
		p.native[id] = allowed
	}
	for name, fn := range core {
		add("core."+name, fn)
	}
	seen := make(map[*module]bool)
	for _, node := range a.nodes {
		p.pure[node.fn.decl.Name.At] = node.effects&^(effectFailure|effectLocalMutation) == 0
		for _, mod := range node.fn.imports {
			if seen[mod] {
				continue
			}
			seen[mod] = true
			for name, fn := range mod.native {
				add(mod.name+"."+name, fn)
			}
		}
	}
	m.parallelProof = p
	return p
}

func (m *machine) guardParallelNative(fn any, at token.Pos) {
	if m.parallelWorker && !m.parallelProof.native[reflect.ValueOf(fn).Pointer()] {
		panic(parallelUnsafe{at})
	}
}

func transformList(filter, parallel bool) builtin {
	name := "list.Map"
	if filter {
		name = "list.Filter"
	}
	if parallel {
		if filter {
			name = "list.ParallelFilter"
		} else {
			name = "list.ParallelMap"
		}
	}
	return func(m *machine, at token.Pos, args []any) any {
		if len(args) != 2 {
			panic(wrongArgumentCount(at, name, 2, len(args)))
		}
		xs := m.requireList(at, name, args[0])
		fn, ok := args[1].(*function)
		if !ok || len(fn.decl.Params) != 1 || fn.decl.Receiver.Text != "" {
			m.fail(at, "%s expects a Nutria function with one parameter", name)
		}
		if parallel {
			// Native scripts only in the local experiment. No live adapters,
			// REPL session state or WASM execution are involved.
			if m.embedded != nil || runtime.GOOS == "js" || runtime.GOOS == "wasip1" || (!m.parallelWorker && m.loaded == nil) {
				m.fail(at, "%s is experimental and available only in native scripts", name)
			}
			if !m.parallelProofs().pure[fn.decl.Name.At] {
				m.fail(at, "%s requires a provably pure callback", name)
			}
			for _, v := range fn.captured {
				if !scalarParallelValue(v) {
					m.fail(at, "%s requires scalar captures", name)
				}
			}
			for _, v := range xs.items {
				if !scalarParallelValue(v) {
					m.fail(at, "%s requires scalar input items", name)
				}
			}
		}
		m.charge(at, len(xs.items))
		xs.mapping++
		defer func() { xs.mapping-- }()
		if parallel && !m.parallelWorker && len(xs.items) > 0 {
			return m.parallelTransform(at, xs, fn, filter)
		}
		return m.seqTransform(at, xs, fn, filter, parallel)
	}
}

func (m *machine) transformItem(at token.Pos, fn *function, item any, filter, strict bool) any {
	m.step(at)
	v := m.call(fn, at, []any{item})
	if filter {
		if _, ok := v.(bool); !ok {
			m.fail(at, "list.Filter predicate must return a Bool, got %s", typeName(v))
		}
	} else {
		m.requireStorable(at, v)
		if strict && !scalarParallelValue(v) {
			m.fail(at, "list.ParallelMap callback must return a scalar, got %s", typeName(v))
		}
	}
	return v
}

func (m *machine) seqTransform(at token.Pos, xs *list, fn *function, filter, strict bool) *list {
	out := make([]any, 0, len(xs.items))
	for _, item := range xs.items {
		v := m.transformItem(at, fn, item, filter, strict)
		if filter {
			if v.(bool) {
				out = append(out, item)
			}
		} else {
			out = append(out, v)
		}
	}
	return &list{items: out}
}

type parallelChunk struct {
	steps   int
	failure any
}

func (m *machine) parallelTransform(at token.Pos, xs *list, fn *function, filter bool) *list {
	workers := m.parallelWorkers
	if workers == 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers > 8 {
		workers = 8
	}
	if workers > len(xs.items) {
		workers = len(xs.items)
	}
	if workers < 1 {
		workers = 1
	}
	m.parallelRuns++
	out := make([]any, len(xs.items))
	chunks := make([]parallelChunk, workers)
	remaining := DefaultRunSteps + m.stepBudgetDelta - m.steps
	var wg sync.WaitGroup
	// A disjoint contiguous chunk per worker. Divide remaining budget among
	// workers; combined speculative billed work can never exceed the serial
	// remaining budget. If any chunk fails, discard its results and replay
	// on the original machine, preserving error, source location and steps.
	for i := 0; i < workers; i++ {
		start, end := i*len(xs.items)/workers, (i+1)*len(xs.items)/workers
		quota := remaining / workers
		if i < remaining%workers {
			quota++
		}
		w := &machine{
			parallelState: parallelState{parallelProof: m.parallelProof, parallelWorker: true},
			closures:      m.closures, knownCalls: m.knownCalls,
			recordLiterals: m.recordLiterals, enumValues: m.enumValues,
			hasEnums: m.hasEnums, calls: m.calls, nesting: m.nesting,
			stepBudgetDelta: quota - DefaultRunSteps,
			out:             io.Discard, readGrants: map[string]struct{}{},
			testing: m.testing, testFixture: m.testFixture,
		}
		wg.Add(1)
		go func(i, start, end int, w *machine) {
			defer wg.Done()
			defer func() {
				chunks[i] = parallelChunk{steps: w.steps, failure: recover()}
			}()
			for j := start; j < end; j++ {
				out[j] = w.transformItem(at, fn, xs.items[j], filter, true)
			}
		}(i, start, end, w)
	}
	wg.Wait()
	total, replay := 0, false
	for _, c := range chunks {
		total += c.steps
		switch v := c.failure.(type) {
		case nil:
		case parallelUnsafe:
			m.fail(at, "parallel callback violated worker isolation at %s", v.at)
		case *token.Diagnostic:
			replay = true
		default:
			panic(v)
		}
	}
	if replay {
		m.parallelReplays++
		return m.replayTransform(at, xs, fn, filter)
	}
	m.charge(at, total)
	if filter {
		// Stable compaction; false entries and unused backing slots retain no
		// input references. Only the owning goroutine publishes the list.
		n := 0
		for i, v := range out {
			if v.(bool) {
				out[n] = xs.items[i]
				n++
			}
		}
		clear(out[n:])
		out = out[:n]
	}
	return &list{items: out}
}

// Replay on the original machine for precise diagnostics, with the same
// native/function guard as workers; a missed static proof cannot enable an
// external effect during fallback either.
func (m *machine) replayTransform(at token.Pos, xs *list, fn *function, filter bool) (out *list) {
	m.parallelWorker = true
	defer func() {
		m.parallelWorker = false
		if v := recover(); v != nil {
			if unsafe, ok := v.(parallelUnsafe); ok {
				m.fail(at, "parallel callback violated worker isolation at %s", unsafe.at)
			}
			panic(v)
		}
	}()
	return m.seqTransform(at, xs, fn, filter, true)
}
