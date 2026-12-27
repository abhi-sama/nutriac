//go:build !nutria_experimental_numeric_storage

package compiler

const numericStorageEnabled = false

type listNumericState struct{}

func (*list) rawNumbers() *numericListBacking { return nil }
func newNumericList(loopType, []uint64) *list { panic("numeric storage is not enabled") }

// A List owns one mutable storage object. Consumers address logical indices,
// not backing slots. Producer-only allocations fill boxed storage directly.
func (xs *list) length() int              { return len(xs.boxed) }
func (xs *list) capacity() int            { return cap(xs.boxed) }
func (xs *list) item(i int) any           { return xs.boxed[i] }
func (xs *list) replace(i int, value any) { xs.boxed[i] = value }
func (xs *list) appendItem(value any)     { xs.boxed = append(xs.boxed, value) }
func (xs *list) popLast() any {
	last := len(xs.boxed) - 1
	item := xs.boxed[last]
	xs.boxed[last] = nil
	xs.boxed = xs.boxed[:last]
	return item
}

// Only use this for an immediate, read-only bulk consumer. A later
// representation may need to materialize a temporary boxed view.
func (xs *list) boxedView() []any { return xs.boxed }
func (xs *list) copyBoxedRange(start, end int) []any {
	return append([]any(nil), xs.boxed[start:end]...)
}
func (xs *list) sliceCopy(start, end int) *list {
	return &list{boxed: xs.copyBoxedRange(start, end)}
}
func (xs *list) reverseCopy() *list {
	items := make([]any, len(xs.boxed))
	for i, v := range xs.boxed {
		items[len(items)-1-i] = v
	}
	return &list{boxed: items}
}
