package parser

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func (p *parser) contractName() token.Token {
	name := p.need(token.Identifier)
	if p.eat(".") {
		member := p.need(token.Identifier)
		name.Text += "." + member.Text
		name.End = member.End
	}
	if typedJSONSyntax {
		return p.typedJSONContractSuffix(name)
	}
	return name
}

func (p *parser) enumDecl() ast.Enum {
	out := ast.Enum{Name: p.need(token.Identifier)}
	p.need("{")
	p.markLast(EnumBrace)
	p.nl()
	if p.at("}") {
		p.unexpected(p.cur(), "an enum must declare at least one variant")
	}
	for !p.eat("}") {
		out.Variants = append(out.Variants, p.need(token.Identifier))
		p.nl()
		if !p.at("}") {
			p.need(",")
			p.nl()
		}
	}
	p.markLast(EnumBrace)
	return out
}
