//go:build !nutria_experimental_typed_loop

package compiler

import "github.com/nutria-lang/nutriac/ast"

const typedLoopExperimentEnabled = false

type typedLoopState struct{}

func (*machine) tryTypedLoop(*frame, ast.Stmt, any) bool { return false }
