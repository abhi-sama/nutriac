//go:build !nutria_experimental_typed_loop

package compiler

// The scalar IR is shared with collection transforms, but ordinary typed
// range/list loop execution remains a separately gated experiment.
const typedLoopExperimentEnabled = false
