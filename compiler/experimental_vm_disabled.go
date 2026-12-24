//go:build !nutria_experimental_vm || js || wasip1

package compiler

// ExperimentalVMAvailable reports whether native bytecode was linked.
const ExperimentalVMAvailable = false

type bytecodeState struct{}

func (*machine) enableBytecode(bool) {}

func (*machine) tryBytecode(*function, []any) (any, flow, bool) {
	return nil, flowNext, false
}
