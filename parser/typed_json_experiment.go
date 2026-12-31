//go:build nutria_experimental_typed_json

package parser

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// TypedJSONSyntax indicates availability for source tooling.
const TypedJSONSyntax = typedJSONSyntax
const typedJSONSyntax = true

type typedJSONParserState struct {
	jsonAliases map[string]bool
	typeDepth   int
}

func (p *parser) typedJSONImports(imports []ast.Import) {
	for _, i := range imports {
		if i.Path == "enc/json" {
			if p.jsonAliases == nil {
				p.jsonAliases = make(map[string]bool)
			}
			p.jsonAliases[i.Alias.Text] = true
		}
	}
}

// Only explicit contract positions accept bracketed homogeneous collections
// and optional nullability. The canonical text has an exact source span.
func (p *parser) typedJSONContractSuffix(name token.Token) token.Token {
	defer p.enter()()
	p.typeDepth++
	defer func() { p.typeDepth-- }()
	if p.typeDepth > 32 {
		p.unexpected(name, "typed contract nesting limit exceeded")
	}
	if len(name.Text) > 4096 {
		p.unexpected(name, "typed contract text exceeds 4096 bytes")
	}
	if (name.Text == "List" || name.Text == "Dict") && p.eat("[") {
		p.nl()
		first := p.contractName()
		p.nl()
		name.Text += "[" + first.Text
		if name.Text[:5] == "Dict[" {
			p.need(",")
			p.nl()
			second := p.contractName()
			name.Text += "," + second.Text
			p.nl()
		}
		close := p.need("]")
		name.Text += "]"
		name.End = close.End
	}
	if p.eat("?") {
		name.Text += "?"
		name.End = p.ts[p.i-1].End
	}
	if len(name.Text) > 4096 {
		p.unexpected(name, "typed contract text exceeds 4096 bytes")
	}
	return name
}

func (p *parser) typedJSONCallArgs(callee *ast.Expr) ([]*ast.Expr, bool) {
	if callee.Kind != "member" || len(callee.Args) != 1 || callee.Args[0].Kind != "identifier" || !p.jsonAliases[callee.Args[0].Text] {
		return nil, false
	}
	name := callee.Text
	if name != "Decode" && name != "TryDecode" && name != "Encode" && name != "TryEncode" && name != "Schema" {
		return nil, false
	}
	p.nl()
	var args []*ast.Expr
	if name != "Schema" {
		args = append(args, p.delimitedExpr())
		p.nl()
		p.need(",")
		p.nl()
	}
	target := p.contractName()
	args = append(args, &ast.Expr{Kind: "typedJSONTypeOperand", Text: target.Text, At: target.At, Range: target.Span()})
	p.nl()
	if p.eat(",") {
		p.nl()
		// Schema's optional profile is ordinary data, not a type operand.
		if name == "Schema" && !p.at(")") {
			args = append(args, p.delimitedExpr())
			p.nl()
			if p.eat(",") {
				p.nl()
			}
		}
	}
	p.need(")")
	return args, true
}
