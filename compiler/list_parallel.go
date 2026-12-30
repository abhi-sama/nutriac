//go:build !nutria_experimental_typed_loop || nutria_experimental_parallel

package compiler

import (
	"io"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

const parallelExperimentEnabled = true

type parallelState struct {
	typedTransformDisabled        bool // private oracle/benchmark control
	parallelProof                 *parallelProofs
	parallelWorker                bool
	parallelWorkers               int
	parallelRuns, parallelReplays int
	parallelDiscardedSteps        int
	parallelBudget                *parallelBudget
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

func (m *machine) parallelWorkerActive() bool { return m.parallelWorker }

func (m *machine) guardParallelFunction(fn *function, at token.Pos) {
	if m.parallelWorker && !m.parallelProof.pure[fn.decl.Name.At] {
		panic(parallelUnsafe{at})
	}
}

// Workers share immutable linked declarations and scalar
// inputs, never the parent machine, its capabilities, or its scratch state.
type parallelProofs struct {
	typedJSONSerialProofs // Empty in ordinary builds.
	pure                  map[token.Pos]bool
	native                map[uintptr]bool
}

type parallelUnsafe struct{ at token.Pos }

// The regexp handle cannot be mutated through Nutria. Go regex matching
// is safe concurrently; only the immutable compiled pattern is shared.
func parallelImmutableCapture(v any) bool {
	p, ok := v.(*regexPattern)
	return ok && p != nil && p.compiled != nil
}

func scalarParallelValue(v any) bool {
	switch v.(type) {
	case nil, bool, int64, float64, string, *enumValue:
		return true
	default:
		return false
	}
}

// The checked numeric prefix is already known scalar. When a kind changes,
// validate the remaining suffix rather than repeating the prefix scan.
func parallelNumericPrefix(items []any) int {
	if len(items) == 0 {
		return 0
	}
	switch items[0].(type) {
	case int64:
		for i, v := range items {
			if _, ok := v.(int64); !ok {
				return i
			}
		}
		return len(items)
	case float64:
		for i, v := range items {
			if _, ok := v.(float64); !ok {
				return i
			}
		}
		return len(items)
	default:
		return 0
	}
}

// Privately enabled typed parallel transforms can prove a homogeneous
// numeric kind during existing scalar validation, without a second pass.
// Always validate the suffix after the first mismatch.
func (m *machine) validateParallelInputs(at token.Pos, name string, items []any) bool {
	if m.typedTransformEnabled(len(items)) {
		prefix := parallelNumericPrefix(items)
		if prefix == len(items) {
			return true
		}
		items = items[prefix:]
	}
	for _, v := range items {
		if !scalarParallelValue(v) {
			m.fail(at, "%s requires scalar input items", name)
		}
	}
	return false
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
		if typedJSONEnabled && typedJSONNative(name) {
			p.markTypedJSONSerial(id)
		}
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
	if !m.parallelWorker {
		return
	}
	id := reflect.ValueOf(fn).Pointer()
	// The original machine's guarded serial replay has no shared worker
	// budget. Permit only proven natives there, including the narrowly
	// classified typed JSON APIs; spawned workers still deny those APIs.
	if !m.parallelProof.native[id] || (typedJSONEnabled && m.parallelBudget != nil && m.parallelProof.typedJSONSerial(id)) {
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
		typedCandidate := true
		if parallel {
			// Script runs only; never enter host adapters or
			// REPL session state. WASM uses guarded serial execution.
			if m.embedded != nil || (!m.parallelWorker && m.loaded == nil) {
				m.fail(at, "%s is available only in script runs", name)
			}
			if !m.parallelProofs().pure[fn.decl.Name.At] {
				m.fail(at, "%s requires a provably pure callback", name)
			}
			for _, v := range fn.captured {
				if !scalarParallelValue(v) && !parallelImmutableCapture(v) {
					m.fail(at, "%s requires scalar or approved immutable captures", name)
				}
			}
			// Compact numeric Lists are necessarily homogeneous finite scalars.
			// Never materialize a boxed view simply to prove that fact.
			if !numericStorageEnabled || xs.rawNumbers() == nil {
				typedCandidate = m.validateParallelInputs(at, name, xs.boxedView())
			}
		}
		m.charge(at, xs.length())
		xs.mapping++
		defer func() { xs.mapping-- }()
		if typedCandidate {
			if result, ok := m.tryTypedTransform(at, xs, fn, filter, parallel); ok {
				return result
			}
		}
		if parallel && !m.parallelWorker {
			if workers := m.parallelWorkerCount(xs.length(), 0, filter); workers != 0 {
				return m.parallelTransform(at, xs, fn, filter, workers)
			}
			// Even the serial path must enforce the worker deny guards.
			return m.replayTransform(at, xs, fn, filter)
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

// Filter only needs one byte per input to remember the predicate result.
// After all callbacks succeed, allocate exactly the selected output slots.
// Dense results also get an independent backing array, not a view of xs.
func filterResult(xs *list, selected []bool, count int) *list {
	if numericStorageEnabled {
		if raw := xs.rawNumbers(); raw != nil {
			if count == 0 {
				return &list{boxed: []any{}}
			}
			out := make([]uint64, count)
			if count == len(raw.bits) {
				copy(out, raw.bits)
			} else {
				j := 0
				for i, keep := range selected {
					if keep {
						out[j] = raw.bits[i]
						j++
					}
				}
			}
			return newNumericList(raw.kind, out)
		}
	}
	items := xs.boxedView()
	out := make([]any, count)
	if count == len(items) {
		copy(out, items)
	} else if count != 0 {
		n := 0
		for i, keep := range selected {
			if keep {
				out[n] = items[i]
				n++
			}
		}
	}
	return &list{boxed: out}
}

func (m *machine) seqTransform(at token.Pos, xs *list, fn *function, filter, strict bool) *list {
	if filter {
		selected := make([]bool, xs.length())
		count := 0
		for i := 0; i < xs.length(); i++ {
			item := xs.item(i)
			if m.transformItem(at, fn, item, true, strict).(bool) {
				selected[i] = true
				count++
			}
		}
		return filterResult(xs, selected, count)
	}
	out := make([]any, 0, xs.length())
	for i := 0; i < xs.length(); i++ {
		item := xs.item(i)
		out = append(out, m.transformItem(at, fn, item, false, strict))
	}
	return &list{boxed: out}
}

type parallelChunk struct {
	steps    int
	selected int
	failure  any
}

// The shared pool holds unreserved credits. Workers consume reserved
// credits locally; only refills and chunk boundaries synchronize.
type parallelBudget struct {
	available       atomic.Int64
	mu              sync.Mutex
	cond            *sync.Cond
	active, waiting int
	exhausted       bool
}

func (b *parallelBudget) grant(need, batch int) int {
	for {
		available := b.available.Load()
		if available < int64(need) {
			return 0
		}
		grant := max(int64(need), min(int64(batch), available))
		if b.available.CompareAndSwap(available, available-grant) {
			return int(grant)
		}
	}
}

func replenishParallelBudget(m *machine, n int) bool {
	b := m.parallelBudget
	if b == nil {
		return false
	}
	unused := DefaultRunSteps + m.stepBudgetDelta - m.steps
	if grant := b.grant(n-unused, 256); grant > 0 {
		m.stepBudgetDelta += grant
		return true
	}

	// Near the limit, another worker may have credits we need. Return
	// our unused credits and request precisely the next charge. Wait
	// only while another active worker can make progress. If every
	// active worker is waiting and this charge cannot fit, the aggregate
	// budget really is insufficient; the serial oracle chooses the error.
	b.mu.Lock()
	defer b.mu.Unlock()
	m.releaseParallelCreditsLocked()
	b.waiting++
	defer func() { b.waiting-- }()
	for {
		if b.exhausted {
			return false
		}
		if grant := b.grant(n, n); grant > 0 {
			m.stepBudgetDelta += grant
			return true
		}
		if b.waiting == b.active {
			b.exhausted = true
			b.cond.Broadcast()
			return false
		}
		b.cond.Wait()
	}
}

func (m *machine) releaseParallelCreditsLocked() {
	unused := DefaultRunSteps + m.stepBudgetDelta - m.steps
	if unused > 0 {
		m.parallelBudget.available.Add(int64(unused))
		m.stepBudgetDelta -= unused
		m.parallelBudget.cond.Broadcast()
	}
}

func (m *machine) releaseParallelCredits() {
	b := m.parallelBudget
	b.mu.Lock()
	m.releaseParallelCreditsLocked()
	b.mu.Unlock()
}

func (m *machine) retireParallelWorker() {
	b := m.parallelBudget
	b.mu.Lock()
	m.releaseParallelCreditsLocked()
	b.active--
	b.cond.Broadcast()
	b.mu.Unlock()
}

// Parallel APIs may use serial execution; the proof and scalar checks
// are identical. A conservative deterministic heuristic avoids timing
// probes, does not alter logical budgets, and is private to the experiment.
func (m *machine) parallelWorkerCount(items, callbackSteps int, filter bool) int {
	if items == 0 || m.parallelWorker || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		return 0
	}
	// Explicit private controls intentionally bypass thresholds for tests.
	if m.parallelWorkers < 0 {
		return 0 // Private benchmark control: force guarded serial.
	}
	if m.parallelWorkers > 0 {
		return min(8, min(m.parallelWorkers, items))
	}
	workers := min(8, runtime.GOMAXPROCS(0))
	if workers < 2 {
		return 0
	}
	if callbackSteps == 0 {
		// Unknown callback cost: avoid starting a worker for tiny ranges.
		workers = min(workers, items/64)
	} else {
		// Fixed-cost typed kernels can dispatch much more cheaply.
		// Calculate per-worker minimum items without multiplying input size.
		minWork := 4096
		if filter {
			// Mask materialization and compaction raise the crossover.
			minWork = 8192
		}
		minItems := (minWork + callbackSteps - 1) / callbackSteps
		workers = min(workers, items/max(1, minItems))
	}
	if workers < 2 {
		return 0
	}
	return workers
}

func (m *machine) parallelTransform(at token.Pos, xs *list, fn *function, filter bool, workers int) *list {
	m.parallelRuns++
	var out []any
	var selected []bool
	if filter {
		selected = make([]bool, xs.length())
	} else {
		out = make([]any, xs.length())
	}
	chunks := make([]parallelChunk, workers)
	remaining := DefaultRunSteps + m.stepBudgetDelta - m.steps
	var wg sync.WaitGroup
	var next atomic.Int64
	budget := parallelBudget{active: workers}
	budget.cond = sync.NewCond(&budget.mu)
	budget.available.Store(int64(remaining))
	// More chunks than workers let idle workers pick up expensive items.
	// Workers reserve nonoverlapping index ranges, preserving source order.
	// Credits are shared, but the total charged speculation never exceeds
	// the original remaining budget. Near exhaustion workers return unused
	// credits; the serial replay remains the exact correctness oracle.
	chunkSize := max(1, min(256, (xs.length()+workers*16-1)/(workers*16)))
	for i := 0; i < workers; i++ {
		w := &machine{
			parallelState: parallelState{parallelProof: m.parallelProof, parallelWorker: true, parallelBudget: &budget},
			closures:      m.closures, knownCalls: m.knownCalls,
			recordLiterals: m.recordLiterals, enumValues: m.enumValues,
			hasEnums: m.hasEnums, calls: m.calls, nesting: m.nesting,
			stepBudgetDelta: -DefaultRunSteps,
			out:             io.Discard, readGrants: map[string]struct{}{},
			testing: m.testing, testFixture: m.testFixture,
		}
		wg.Add(1)
		go func(i int, w *machine) {
			defer wg.Done()
			count := 0
			defer func() {
				w.retireParallelWorker()
				chunks[i] = parallelChunk{steps: w.steps, selected: count, failure: recover()}
			}()
			for {
				start := int(next.Add(int64(chunkSize))) - chunkSize
				if start >= xs.length() {
					return
				}
				end := min(start+chunkSize, xs.length())
				for j := start; j < end; j++ {
					v := w.transformItem(at, fn, xs.item(j), filter, true)
					if filter {
						if v.(bool) {
							selected[j] = true
							count++
						}
					} else {
						out[j] = v
					}
				}
				w.releaseParallelCredits()
			}
		}(i, w)
	}
	wg.Wait()
	total, count, replay := 0, 0, false
	for _, c := range chunks {
		total += c.steps
		count += c.selected
		switch v := c.failure.(type) {
		case nil:
		case parallelUnsafe, *token.Diagnostic:
			// Neither may determine diagnostic order in a speculative
			// worker; the strict source-order replay decides.
			replay = true
		default:
			panic(v)
		}
	}
	if total > remaining || budget.available.Load() != int64(remaining-total) {
		panic("parallel budget accounting invariant violated")
	}
	if replay {
		m.parallelReplays++
		m.parallelDiscardedSteps += total
		return m.replayTransform(at, xs, fn, filter)
	}
	m.charge(at, total)
	if filter {
		return filterResult(xs, selected, count)
	}
	return &list{boxed: out}
}

// Replay on the original machine for precise diagnostics, with the same
// native/function proof as workers; only explicitly classified serial-only
// natives are additionally admitted. A missed static proof cannot enable an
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
