package parser

import (
	"strconv"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/token"
)

// case is contextual so it remains available as an identifier.
func (p *parser) isCase() bool {
	return p.at(token.Identifier) && p.cur().Text == "case"
}

func (p *parser) valueMatch(s ast.Stmt) ast.Stmt {
	for p.isCase() {
		p.read()
		p.nl()
		arm := p.valuePattern()
		p.nl()
		if p.eat("if") {
			if arm.Type == "" {
				p.unexpected(p.ts[p.i-1], "a match guard requires a type case, such as case Int(n) if n < 2")
			}
			p.nl()
			arm.Guard = p.headerExpr()
			p.nl()
			p.checkConditionColon()
		}
		arm.Body = p.block()
		s.Cases = append(s.Cases, arm)
		p.sep()
	}
	if p.eat("else") {
		p.nl()
		s.Else = p.block()
		if s.Else == nil {
			s.Else = []ast.Stmt{}
		} // explicit empty fallback
		p.sep()
	} else {
		hasEnumArm := false
		for _, arm := range s.Cases {
			hasEnumArm = hasEnumArm || arm.Variant != nil
		}
		if !hasEnumArm || !p.at("}") {
			p.unexpected(p.cur(), "value/type match requires a final else arm; do not mix with ok or err")
		}
	}
	if !p.eat("}") {
		p.unexpected(p.cur(), "else must be the last arm of a value/type match")
	}
	p.markLast(BlockBrace)
	return s
}

func (p *parser) valuePattern() ast.ValueMatchArm {
	t := p.read()
	arm := ast.ValueMatchArm{Pattern: t}
	sign := ""
	if t.Kind == "+" || t.Kind == "-" {
		p.markLast(UnaryOperator)
		sign = t.Text
		p.nl()
		t = p.read()
		if t.Kind != token.Integer && t.Kind != token.Float {
			p.unexpected(t, "expected a numeric literal after the sign")
		}
		arm.Pattern.End = t.End
	}
	switch t.Kind {
	case token.Identifier:
		if p.at(".") {
			arm.Variant = &ast.Expr{Kind: "identifier", Text: t.Text, At: t.At, Range: t.Span()}
			for i := 0; i < 2 && p.eat("."); i++ {
				name := p.need(token.Identifier)
				arm.Variant = &ast.Expr{Kind: "member", Text: name.Text, At: name.At, Range: name.Span(), Args: []*ast.Expr{arm.Variant}}
				arm.Pattern.End = name.End
			}
			return arm
		}
		arm.Type = t.Text
		if p.eat("(") {
			p.nl()
			arm.Names = []token.Token{p.need(token.Identifier)}
			p.nl()
			end := p.need(")")
			arm.Pattern.End = end.End
		}
	case token.Integer:
		n, err := strconv.ParseInt(sign+t.Text, 10, 64)
		if err != nil {
			p.unexpected(arm.Pattern, "integer literal is out of range")
		}
		arm.Literal = n
	case token.Float:
		n, err := strconv.ParseFloat(sign+t.Text, 64)
		if err != nil {
			p.unexpected(arm.Pattern, "float literal is out of range")
		}
		arm.Literal = n
	case token.String:
		arm.Literal = t.Text
	case "true", "false":
		arm.Literal = t.Kind == "true"
	case "null":
		arm.Literal = nil
	default:
		p.unexpected(t, "expected a scalar literal or outer type after case")
	}
	return arm
}
