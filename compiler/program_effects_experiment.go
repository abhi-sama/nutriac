//go:build nutria_experimental_prepared_program

package compiler

import (
	"fmt"
	"slices"
	"sort"

	"github.com/nutria-lang/nutriac/ast"
)

const programEffectExperiment = true

// At most 8 modules × 16 functions × 8 declared effects. Use per-node
// bounded bitsets, not an unbounded string union for every call edge.
type programEffectState struct {
	labels       []string
	nativeLabels map[string][]int
	bits         map[*effectNode][]uint64
}

func newProgramEffectState(schema []ProgramHostModule) programEffectState {
	set := map[string]bool{}
	for _, mod := range schema {
		for _, fn := range mod.Functions {
			for _, fx := range fn.Effects {
				set[fx] = true
			}
		}
	}
	labels := make([]string, 0, len(set))
	for label := range set {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	state := programEffectState{labels: labels, nativeLabels: map[string][]int{}, bits: map[*effectNode][]uint64{}}
	for _, mod := range schema {
		for _, fn := range mod.Functions {
			key := mod.Path + "." + fn.Name
			indices := make([]int, len(fn.Effects))
			for i, fx := range fn.Effects {
				indices[i], _ = slices.BinarySearch(labels, fx)
			}
			state.nativeLabels[key] = indices
		}
	}
	return state
}

func (a *effectAnalysis) recordProgramHostEffects(n *effectNode, key string) bool {
	indices, ok := a.nativeLabels[key]
	if !ok {
		return false
	}
	bits := a.bits[n]
	if bits == nil {
		bits = make([]uint64, (len(a.labels)+63)/64)
		a.bits[n] = bits
	}
	for _, i := range indices {
		bits[i/64] |= 1 << uint(i%64)
	}
	return true
}

// Each graph node can be pending at most once, even in a cycle with
// repeated propagation waves. Reuse a bounded FIFO instead of retaining
// the consumed prefix of an append-only worklist.
type programEffectQueue struct {
	slots               []*effectNode
	head, tail, pending int
}

func (q *programEffectQueue) push(n *effectNode) {
	n.queued = true
	q.slots[q.tail] = n
	q.tail = (q.tail + 1) % len(q.slots)
	q.pending++
}

func (q *programEffectQueue) pop() *effectNode {
	n := q.slots[q.head]
	q.slots[q.head] = nil
	q.head = (q.head + 1) % len(q.slots)
	q.pending--
	n.queued = false
	return n
}

func (a *effectAnalysis) propagateProgramEffects() {
	if len(a.bits) == 0 {
		return
	}
	queue := programEffectQueue{slots: make([]*effectNode, len(a.nodes))}
	for _, n := range a.nodes {
		if a.bits[n] != nil {
			queue.push(n)
		}
	}
	for queue.pending > 0 {
		n := queue.pop()
		for _, caller := range n.callers {
			dst := a.bits[caller]
			if dst == nil {
				dst = make([]uint64, len(a.bits[n]))
				a.bits[caller] = dst
			}
			changed := false
			for i, word := range a.bits[n] {
				merged := dst[i] | word
				if merged != dst[i] {
					changed = true
					dst[i] = merged
				}
			}
			if changed && !caller.queued {
				queue.push(caller)
			}
		}
	}
}
func (a *effectAnalysis) programSummary(n *effectNode) EffectSummary {
	s := n.summary("")
	for i, label := range a.labels {
		if bits := a.bits[n]; len(bits) > 0 && bits[i/64]&(1<<uint(i%64)) != 0 {
			s.Effects = append(s.Effects, label)
			if label != "mutation.local" {
				s.Pure = false
			}
		}
	}
	sort.Strings(s.Effects)
	s.Effects = slices.Compact(s.Effects)
	return s
}

// The normal analyzer scans helpers, methods, closures and calls, then
// propagates effects transitively. An unclassified dynamic edge stays unknown;
// declaring a host function effect does not authorize its invocation.
func analyzeProgramEffects(checker *machine, pkg *module, entries map[string]*function, schema []ProgramHostModule, allowed []string) (map[string]EffectSummary, error) {
	a := effectAnalysis{m: checker, named: make(map[*function]*effectNode), closures: make(map[*ast.Expr]*effectNode), programEffectState: newProgramEffectState(schema)}
	for _, f := range pkg.funcs {
		a.addNamed(f)
	}
	for _, r := range pkg.records {
		for _, f := range r.methods {
			a.addNamed(f)
		}
	}
	sort.Slice(a.nodes, func(i, j int) bool {
		x, y := a.nodes[i].fn.decl.Name.At, a.nodes[j].fn.decl.Name.At
		if x.Line != y.Line {
			return x.Line < y.Line
		}
		return x.Column < y.Column
	})
	count := len(a.nodes)
	for i := 0; i < count; i++ {
		a.scan(a.nodes[i], nil)
	}
	a.propagate()
	a.propagateProgramEffects()
	allow := make(map[string]bool)
	if allowed != nil {
		known := make(map[string]bool)
		for _, fx := range effectLabels {
			known[fx.name] = true
		}
		for _, fx := range a.labels {
			known[fx] = true
		}
		for _, fx := range allowed {
			if !known[fx] || allow[fx] {
				return nil, embeddedConfigError(fmt.Sprintf("unknown or duplicate entry effect %q", fx))
			}
			allow[fx] = true
		}
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make(map[string]EffectSummary, len(entries))
	for _, name := range names {
		s := a.programSummary(a.named[entries[name]])
		if allowed != nil {
			if s.Unknown {
				return nil, embeddedConfigError(fmt.Sprintf("entry %s has unknown effects", name))
			}
			for _, fx := range s.Effects {
				// The existing analyzer defines private local mutation as
				// pure; MayFail is separate and not authority.
				if fx != "mutation.local" && !allow[fx] {
					return nil, embeddedConfigError(fmt.Sprintf("entry %s has disallowed effect %s", name, fx))
				}
			}
		}
		result[name] = s
	}
	return result, nil
}
