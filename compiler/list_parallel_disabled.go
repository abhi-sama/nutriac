//go:build nutria_experimental_typed_loop && !nutria_experimental_parallel

package compiler

import "github.com/nutria-lang/nutriac/token"

const parallelExperimentEnabled = false

type parallelState struct{}
type parallelListState struct{}

func (*list) mappingActive() bool                           { return false }
func registerParallelBuiltins(*module)                      {}
func isParallelTransform(string) bool                       { return false }
func (*machine) parallelWorkerActive() bool                 { return false }
func (*machine) guardParallelFunction(*function, token.Pos) {}
func (*machine) guardParallelNative(any, token.Pos)         {}

func replenishParallelBudget(*machine, int) bool { return false }

func parallelImmutableCapture(any) bool { return false }
