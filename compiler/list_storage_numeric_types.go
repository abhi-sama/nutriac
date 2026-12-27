package compiler

// The representation is private and owns a homogeneous finite scalar buffer.
// It never contains interfaces or guest references.
type numericListBacking struct {
	bits []uint64
	kind loopType
}

// Avoid the additional small backing-header allocation for tiny results.
const numericListMinItems = 64

// Compact Lists originate only in a loaded, non-embedded script execution.
// In particular REPL submissions never load a package, and their state meter
// charges Go's actual boxed capacity. Do not introduce a compact producer
// there until the retained-state capacity policy is representation-independent.
// Copies and filters can preserve compact representation only from an already
// compact input; no public REPL or host value can introduce that input.
func (m *machine) compactListsAllowed() bool {
	return numericStorageEnabled && m.loaded != nil && m.embedded == nil && !m.parallelWorkerActive()
}
