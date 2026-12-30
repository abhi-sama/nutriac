//go:build !nutria_experimental_typed_json

package parser

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// TypedJSONSyntax indicates availability for source tooling.
const TypedJSONSyntax = typedJSONSyntax
const typedJSONSyntax = false

type typedJSONParserState struct{}

func (*parser) typedJSONImports([]ast.Import)                        {}
func (*parser) typedJSONCallArgs(*ast.Expr) ([]*ast.Expr, bool)      { return nil, false }
func (*parser) typedJSONContractSuffix(name token.Token) token.Token { return name }
