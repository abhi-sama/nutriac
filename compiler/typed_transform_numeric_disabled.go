//go:build !nutria_experimental_numeric_storage && (!nutria_experimental_typed_loop || nutria_experimental_parallel)

package compiler

import "github.com/nutria-lang/nutriac/token"

func (*machine) compactTypedTransform(token.Pos, *list, *function, *typedTransformPlan, bool, bool) (*list, bool) {
	panic("numeric storage is not enabled")
}
