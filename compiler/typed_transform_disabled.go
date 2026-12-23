//go:build nutria_experimental_parallel && !nutria_experimental_typed_loop

package compiler

import "github.com/nutria-lang/nutriac/token"

func (*machine) typedTransformEnabled(int) bool { return false }

func (m *machine) tryTypedTransform(at token.Pos, xs *list, fn *function, filter, parallel bool) (*list, bool) {
	return nil, false
}
