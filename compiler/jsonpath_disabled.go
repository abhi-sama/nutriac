//go:build !nutria_experimental_jsonpath

package compiler

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

type jpEffectSet = uint16

const effectNoParallel effectSet = 0

const jpDocs = ""

func registerJSONPath(m *module) *module                                         { return m }
func jpNative(string) bool                                                       { return false }
func jpType(any) string                                                          { return "unknown value" }
func jpRetained(any) int                                                         { return 0 }
func (*machine) checkJSONPathLiteral(*ast.Expr, *function, map[string]token.Pos) {}

func jpNativeEffect(string) (effectSet, bool) { return effectUnknown, false }
