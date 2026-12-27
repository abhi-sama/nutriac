//go:build nutria_experimental_numeric_storage

package compiler

import "math"

const numericStorageEnabled = true

type listNumericState struct{ numeric *numericListBacking }

func (xs *list) rawNumbers() *numericListBacking { return xs.numeric }

func newNumericList(kind loopType, bits []uint64) *list {
	return &list{listNumericState: listNumericState{numeric: &numericListBacking{kind: kind, bits: bits}}}
}

func boxNumeric(kind loopType, bits uint64) any {
	switch kind {
	case loopInt:
		return int64(bits)
	case loopFloat:
		return math.Float64frombits(bits)
	default:
		panic("invalid numeric List kind")
	}
}

func (xs *list) length() int {
	if n := xs.numeric; n != nil {
		return len(n.bits)
	}
	return len(xs.boxed)
}
func (xs *list) capacity() int {
	if n := xs.numeric; n != nil {
		return cap(n.bits)
	}
	return cap(xs.boxed)
}
func (xs *list) item(i int) any {
	if n := xs.numeric; n != nil {
		return boxNumeric(n.kind, n.bits[i])
	}
	return xs.boxed[i]
}

// The only representation transition on an existing List. Called after
// all language-level bounds, mutation, storable-value and budget checks.
// Do not replace the List object: aliases must observe the transition.
func (xs *list) demote() {
	if n := xs.numeric; n != nil {
		// Preserve the existing capacity on conversion. If the caller
		// appends, Go must grow this boxed slice normally: REPL retained
		// state charges the actual resulting capacity, including spare
		// slots, and must match an equivalent boxed append.
		boxed := make([]any, len(n.bits), cap(n.bits))
		for i, bits := range n.bits {
			boxed[i] = boxNumeric(n.kind, bits)
		}
		xs.boxed = boxed
		xs.numeric = nil
	}
}
func (xs *list) replace(i int, value any) {
	if n := xs.numeric; n != nil {
		if kind, bits := loopScalar(value); kind == n.kind {
			n.bits[i] = bits
			return
		}
		xs.demote()
	}
	xs.boxed[i] = value
}
func (xs *list) appendItem(value any) {
	if n := xs.numeric; n != nil {
		if kind, bits := loopScalar(value); kind == n.kind {
			n.bits = append(n.bits, bits)
			return
		}
		xs.demote()
	}
	xs.boxed = append(xs.boxed, value)
}
func (xs *list) popLast() any {
	if n := xs.numeric; n != nil {
		last := len(n.bits) - 1
		v := boxNumeric(n.kind, n.bits[last])
		n.bits = n.bits[:last] // raw scalars have no references to release
		return v
	}
	last := len(xs.boxed) - 1
	item := xs.boxed[last]
	xs.boxed[last] = nil
	xs.boxed = xs.boxed[:last]
	return item
}

// Read-only consumers never demote or cache boxed values on the source.
func (xs *list) boxedView() []any {
	if n := xs.numeric; n != nil {
		out := make([]any, len(n.bits))
		for i, bits := range n.bits {
			out[i] = boxNumeric(n.kind, bits)
		}
		return out
	}
	return xs.boxed
}
func (xs *list) copyBoxedRange(start, end int) []any {
	if n := xs.numeric; n != nil {
		if start == end {
			return nil
		}
		out := make([]any, end-start)
		for i, bits := range n.bits[start:end] {
			out[i] = boxNumeric(n.kind, bits)
		}
		return out
	}
	return append([]any(nil), xs.boxed[start:end]...)
}
func (xs *list) sliceCopy(start, end int) *list {
	if n := xs.numeric; n != nil {
		if start == end {
			return &list{}
		}
		out := make([]uint64, end-start)
		copy(out, n.bits[start:end])
		return newNumericList(n.kind, out)
	}
	return &list{boxed: xs.copyBoxedRange(start, end)}
}
func (xs *list) reverseCopy() *list {
	if n := xs.numeric; n != nil {
		out := make([]uint64, len(n.bits))
		for i, v := range n.bits {
			out[len(out)-1-i] = v
		}
		return newNumericList(n.kind, out)
	}
	items := make([]any, len(xs.boxed))
	for i, v := range xs.boxed {
		items[len(items)-1-i] = v
	}
	return &list{boxed: items}
}
