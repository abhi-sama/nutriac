package parser

import (
	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

func isRecordIntroducer(t token.Token) bool {
	return t.Kind == token.Identifier && (t.Text == "record" || t.Text == "rec")
}

func (p *parser) recordDecl() ast.Record {
	out := ast.Record{Name: p.need(token.Identifier)}
	p.need("{")
	p.markLast(RecordBrace)
	p.nl()
	for !p.eat("}") {
		field := ast.Field{Name: p.need(token.Identifier)}
		if p.eat(":") {
			p.nl()
			field.Contract = p.contractName()
		}
		out.Fields = append(out.Fields, field)
		p.nl()
		if !p.at("}") {
			p.need(",")
			p.nl()
		}
	}
	p.markLast(RecordBrace)
	return out
}

func (p *parser) headerExpr() *ast.Expr {
	old := p.header
	p.header = true
	x := p.expr(1)
	p.header = old
	return x
}

func (p *parser) delimitedExpr() *ast.Expr {
	old := p.header
	p.header = false
	x := p.expr(1)
	p.header = old
	return x
}

func (p *parser) recordLiteralStart(x *ast.Expr) bool {
	if x.Kind != "identifier" && (x.Kind != "member" || x.Args[0].Kind != "identifier") {
		return false
	}
	if !p.header {
		return true
	}
	// An identifier followed by a colon cannot begin a statement. Empty
	// literals at a header boundary need parentheses to distinguish a block.
	i := p.i + 1
	for p.ts[i].Kind == token.NL {
		i++
	}
	return p.ts[i].Kind == "..." || p.ts[i].Kind == token.Identifier && p.ts[i+1].Kind == ":"
}

func (p *parser) recordLiteral(target *ast.Expr) *ast.Expr {
	p.need("{")
	p.markLast(RecordBrace)
	p.nl()
	out := &ast.Expr{Kind: "record", At: target.At, Args: []*ast.Expr{target}}
	if p.at("...") {
		spread := p.read()
		p.nl()
		base := p.delimitedExpr()
		out.Args = append(out.Args, &ast.Expr{Kind: "recordBase", At: spread.At, Range: spread.Span(), Args: []*ast.Expr{base}})
		p.nl()
		if p.at("}") {
			p.unexpected(p.cur(), "record update requires at least one field override")
		}
		p.need(",")
		p.nl()
		if p.at("}") {
			p.unexpected(p.cur(), "record update requires at least one field override")
		}
	}
	for !p.eat("}") {
		if p.at("...") {
			p.unexpected(p.cur(), "record update accepts one base, before the field overrides")
		}
		field := p.need(token.Identifier)
		p.need(":")
		p.nl()
		value := p.delimitedExpr()
		out.Args = append(out.Args, &ast.Expr{Kind: "recordField", At: field.At, Text: field.Text, Range: field.Span(), Args: []*ast.Expr{value}})
		p.nl()
		if !p.at("}") {
			p.need(",")
			p.nl()
		}
	}
	p.markLast(RecordBrace)
	return out
}
