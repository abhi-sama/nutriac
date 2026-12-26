package compiler

// The representation is private and owns a homogeneous finite scalar buffer.
// It never contains interfaces or guest references.
type numericListBacking struct {
	bits []uint64
	kind loopType
}

// Avoid the additional small backing-header allocation for tiny results.
const numericListMinItems = 64
