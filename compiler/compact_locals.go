package compiler

const compactWidth = 8

// Inline, reverse-scanned bindings for validated small functions.
// Retain normal scope maps for closures, binding-bearing match arms, REPL,
// and larger functions; this keeps the linear scan strictly bounded.
type localBinding struct {
	name  string
	value any
}

type compactFrame struct {
	bindings [compactWidth]localBinding
	used     int
	next     *compactFrame
}

// Allocate scratch only when compact calls reach a new concurrent depth.
// Return it on every exit without retaining values. Ordinary calls keep
// the original scope storage and never touch the compact free list.
func (m *machine) callCompact(f *frame) (any, flow) {
	local := m.compactFree
	if local == nil {
		local = &compactFrame{}
	} else {
		m.compactFree = local.next
		local.next = nil
	}
	f.compact = local
	defer func() {
		local.reset(0)
		f.compact = nil
		local.next = m.compactFree
		m.compactFree = local
	}()
	return m.block(f, f.fn.decl.Body, nil)
}

func (f *compactFrame) reset(floor int) {
	clear(f.bindings[floor:f.used])
	f.used = floor
}

func resolveStreamBinding(v any, borrowLine bool) any {
	if b, isLine := v.(*streamBinding); isLine && !borrowLine {
		if b.boxed == nil {
			b.boxed = b.line
		}
		return b.boxed
	}
	return v
}
