package compiler

import (
	"math"
	"reflect"
	"testing"
)

// Test the language-visible list value, rather than comparing a private
// physical backing. Retain exact Float bits, types, ordering and ownership
// flags. The transform tests have scalar results.
func sameListResult(a, b *list) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.length() != b.length() || a.iterating != b.iterating || a.sorting != b.sorting || a.mappingActive() != b.mappingActive() {
		return false
	}
	for i := 0; i < a.length(); i++ {
		x, y := a.item(i), b.item(i)
		if f, ok := x.(float64); ok {
			g, ok := y.(float64)
			if !ok || math.Float64bits(f) != math.Float64bits(g) {
				return false
			}
		} else if !reflect.DeepEqual(x, y) {
			return false
		}
	}
	return true
}

func TestListLogicalStorageAccess(t *testing.T) {
	x := &list{boxed: []any{int64(1), int64(2), int64(3)}}
	alias := x
	x.replace(1, int64(9))
	if alias.item(1) != int64(9) {
		t.Fatal("replacement lost alias")
	}
	slice := x.sliceCopy(0, 2)
	rev := x.reverseCopy()
	slice.replace(0, int64(7))
	rev.replace(0, int64(8))
	if x.item(0) != int64(1) || x.item(2) != int64(3) {
		t.Fatal("copy aliased original")
	}
	x.appendItem("mixed")
	if x.popLast() != "mixed" || x.length() != 3 {
		t.Fatal("append/pop")
	}
}
