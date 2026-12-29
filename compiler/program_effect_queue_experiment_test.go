//go:build nutria_experimental_prepared_program

package compiler

import "testing"

func TestProgramEffectQueueAndPropagation(t *testing.T) {
	// Repeated FIFO waves reuse exactly the fixed graph-sized array.
	nodes := []*effectNode{{}, {}, {}}
	q := programEffectQueue{slots: make([]*effectNode, len(nodes))}
	for wave := 0; wave < 100; wave++ {
		for _, n := range nodes {
			q.push(n)
		}
		if q.pending != len(nodes) || len(q.slots) != len(nodes) {
			t.Fatal(q)
		}
		for _, n := range nodes {
			if got := q.pop(); got != n || n.queued {
				t.Fatal("FIFO or queued flag", got, n)
			}
		}
		if q.pending != 0 {
			t.Fatal(q)
		}
		for _, n := range q.slots {
			if n != nil {
				t.Fatal("retained consumed entry")
			}
		}
	}
	// Distinct bits in a cycle need repeated propagation waves. Include
	// a detached node and an outgoing edge to a caller outside the SCC.
	a, b, c, d, e := &effectNode{}, &effectNode{}, &effectNode{}, &effectNode{}, &effectNode{}
	a.callers = []*effectNode{b}
	b.callers = []*effectNode{c}
	c.callers = []*effectNode{a, d}
	graph := effectAnalysis{nodes: []*effectNode{a, b, c, d, e}, programEffectState: programEffectState{
		bits: map[*effectNode][]uint64{a: {1, 0}, b: {2, 0}, c: {0, 1}},
	}}
	graph.propagateProgramEffects()
	for _, n := range []*effectNode{a, b, c, d} {
		bits := graph.bits[n]
		if len(bits) != 2 || bits[0] != 3 || bits[1] != 1 || n.queued {
			t.Fatal("missing effects or stale queue flag", bits, n)
		}
	}
	if graph.bits[e] != nil {
		t.Fatal("unreachable node received effects")
	}
}
