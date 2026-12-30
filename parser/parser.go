package parser

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nutria-lang/nutriac/ast"
	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/token"
)

type parser struct {
	typedJSONParserState
	ts                  []token.Token
	i, depth, loopDepth int
	layout              *LayoutInfo
	repl                bool
	incomplete          bool
	header              bool
	testBody            bool // the innermost callable is a test block
}

func Parse(file, src string) (*ast.Program, error) {
	ts, err := lexer.Scan(file, src)
	if err != nil {
		return nil, err
	}
	return parseTokens(ts, nil)
}

type LayoutRole uint8

const (
	BlockBrace LayoutRole = iota + 1
	RecordBrace
	EnumBrace
	ImportSlash
	UnaryOperator
	TuplePatternOpen
	ListLiteralOpen
	GroupParenOpen
	MembershipOperator
	MembershipBang
)

// LayoutInfo reports grammatical roles and boundaries where the parser
// accepts an optional newline without ending the current statement.
type LayoutInfo struct {
	Roles                   map[token.Point]LayoutRole
	BreakAfter              map[token.Point]bool
	LegacyRecordIntroducers map[token.Point]bool
	LegacyMethodReceivers   map[token.Point]bool
	LegacyReturns           bool
}

// Layout validates syntax and keeps formatting metadata out of runtime ASTs.
func Layout(ts []token.Token) (*LayoutInfo, error) {
	info := &LayoutInfo{Roles: make(map[token.Point]LayoutRole), BreakAfter: make(map[token.Point]bool)}
	if _, err := parseTokens(ts, info); err != nil {
		return nil, err
	}
	return info, nil
}

func parseTokens(ts []token.Token, layout *LayoutInfo) (program *ast.Program, err error) {
	p := parser{ts: ts, layout: layout}
	defer func() {
		if v := recover(); v != nil {
			d, ok := v.(*token.Diagnostic)
			if !ok {
				panic(v)
			}
			program = nil
			err = d
		}
	}()
	return p.program(), nil
}
func (p *parser) cur() token.Token       { return p.ts[p.i] }
func (p *parser) at(k token.Kind) bool   { return p.cur().Kind == k }
func (p *parser) peek(k token.Kind) bool { return p.i+1 < len(p.ts) && p.ts[p.i+1].Kind == k }
func (p *parser) read() token.Token {
	t := p.cur()
	if t.Kind != token.EOF {
		p.i++
	}
	return t
}
func (p *parser) eat(k token.Kind) bool {
	if p.at(k) {
		p.read()
		return true
	}
	return false
}

// Keep building these fatal diagnostics out of the many places that report
// them, which matters for release size.
//
//go:noinline
func (p *parser) fail(at token.Pos, msg string) { panic(&token.Diagnostic{At: at, Message: msg}) }

//go:noinline
func (p *parser) unexpected(t token.Token, message string) {
	p.incomplete = t.Kind == token.EOF
	panic(&token.Diagnostic{At: t.At, Range: t.Span(), Code: token.Unexpected, Message: message})
}
func (p *parser) need(k token.Kind) token.Token {
	if !p.at(k) {
		p.unexpected(p.cur(), fmt.Sprintf("expected %s, found %s", k, p.cur().Kind))
	}
	return p.read()
}
func (p *parser) nl() {
	if p.layout != nil && p.i > 0 {
		p.layout.BreakAfter[p.ts[p.i-1].At.Point()] = true
	}
	for p.eat(token.NL) {
	}
}
func (p *parser) sep() {
	for p.eat(token.NL) || p.eat(";") {
	}
}
func (p *parser) end() {
	if p.at(token.EOF) || p.at("}") {
		return
	}
	if !p.at(token.NL) && !p.at(";") {
		p.unexpected(p.cur(), "expected a newline or semicolon")
	}
	p.sep()
}
func (p *parser) enter() func() {
	p.depth++
	if p.depth > 256 {
		p.fail(p.cur().At, "syntax nesting limit exceeded")
	}
	return func() { p.depth-- }
}
func (p *parser) program() *ast.Program {
	p.sep()
	p.need("pkg")
	out := &ast.Program{Package: p.need(token.Identifier)}
	p.end()
	for p.eat("import") {
		if p.eat("(") {
			p.sep()
			for !p.eat(")") {
				out.Imports = append(out.Imports, p.importSpec())
				if p.eat(",") {
					p.sep()
					continue
				}
				if !p.at(")") {
					p.end()
				}
			}
		} else {
			out.Imports = append(out.Imports, p.importSpec())
		}
		p.end()
	}
	if typedJSONSyntax {
		p.typedJSONImports(out.Imports)
	}
	for !p.at(token.EOF) {
		// Contextual so import core/test and test.ExpectError remain legal.
		if p.at(token.Identifier) && p.cur().Text == "test" {
			p.read()
			name := p.need(token.String)
			var inputs []token.Token
			var domains []ast.TestDomain
			if p.eat("(") {
				p.nl()
				for {
					param := p.need(token.Identifier)
					if param.Text == "_" {
						p.fail(param.At, "property test input must have a name")
					}
					if len(inputs) >= ast.MaxPropertyCases {
						p.invalidProperty(param, "too many property parameters")
					}
					if p.eat(":=") {
						if len(inputs) != len(domains) {
							p.invalidProperty(param, "cannot mix seeded and exhaustive property parameters")
						}
						p.nl()
						domains = append(domains, p.propertyDomain())
					} else {
						if len(inputs) != 0 {
							p.invalidProperty(param, "seeded property tests take one Int input only")
						}
						p.need(":")
						p.nl()
						kind := p.need(token.Identifier)
						if kind.Text != "Int" {
							p.invalidProperty(kind, "seeded property tests generate Int inputs only")
						}
					}
					inputs = append(inputs, param)
					p.nl()
					if p.eat(")") {
						break
					}
					p.need(",")
					p.nl()
					if p.eat(")") {
						break
					}
				}
			}
			p.nl()
			p.testBody = true
			body := p.block()
			p.testBody = false
			out.Tests = append(out.Tests, ast.Test{Name: name, Inputs: inputs, Domains: domains, Body: body})
			p.end()
			continue
		}
		if p.at(token.Identifier) && p.peek("::") {
			if p.layout != nil {
				if p.layout.LegacyMethodReceivers == nil {
					p.layout.LegacyMethodReceivers = make(map[token.Point]bool)
				}
				p.layout.LegacyMethodReceivers[p.cur().At.Point()] = true
			}
			out.Functions = append(out.Functions, p.methodDecl())
			p.end()
			continue
		}
		if isRecordIntroducer(p.cur()) {
			introducer := p.read()
			if p.layout != nil && introducer.Text == "rec" {
				if p.layout.LegacyRecordIntroducers == nil {
					p.layout.LegacyRecordIntroducers = make(map[token.Point]bool)
				}
				p.layout.LegacyRecordIntroducers[introducer.At.Point()] = true
			}
			out.Records = append(out.Records, p.recordDecl())
			p.end()
			continue
		}
		if p.at(token.Identifier) && p.cur().Text == "enum" {
			p.read()
			out.Enums = append(out.Enums, p.enumDecl())
			p.end()
			continue
		}
		p.need("fun")
		out.Functions = append(out.Functions, p.namedFunctionDecl())
		p.end()
	}
	return out
}

func (p *parser) invalidProperty(at token.Token, message string) {
	panic(&token.Diagnostic{At: at.At, Range: at.Span(), Code: token.InvalidPropertyDomain, Message: message})
}

// Named domains resolve during checking. Integer intervals accept only signed literals.
func (p *parser) propertyDomain() ast.TestDomain {
	if p.at(token.Identifier) {
		name := p.contractName()
		return ast.TestDomain{Name: name, At: name.At}
	}
	start, first := p.propertyBound()
	p.nl()
	op := p.cur()
	if !p.eat("..<") {
		p.need("..")
	}
	p.nl()
	_, last := p.propertyBound()
	fail := func(message string) {
		panic(&token.Diagnostic{At: start.At, Range: token.Between(start.At, p.ts[p.i-1].End),
			Code: token.InvalidPropertyDomain, Message: message})
	}
	if op.Kind == "..<" {
		if first >= last {
			fail("exhaustive property range must not be empty")
		}
		last--
	}
	// Unsigned subtraction gives the exact distance even across zero.
	lo, hi := first, last
	if lo > hi {
		lo, hi = hi, lo
	}
	if uint64(hi)-uint64(lo) >= ast.MaxPropertyCases {
		fail(fmt.Sprintf("exhaustive property range exceeds %d cases", ast.MaxPropertyCases))
	}
	return ast.TestDomain{First: first, Last: last, At: start.At}
}

func (p *parser) propertyBound() (token.Token, int64) {
	start := p.cur()
	sign := ""
	if p.eat("-") {
		p.markLast(UnaryOperator)
		sign = "-"
	}
	literal := p.need(token.Integer)
	n, err := strconv.ParseInt(sign+literal.Text, 10, 64)
	if err != nil {
		panic(&token.Diagnostic{At: start.At, Range: token.Between(start.At, literal.End),
			Code: token.InvalidPropertyDomain, Message: "property range bound is outside the Int range"})
	}
	return start, n
}

// The fun introducer has already been consumed. A receiver followed by
// :: distinguishes a method from a free function before parsing parameters.
func (p *parser) namedFunctionDecl() ast.Function {
	if p.at(token.Identifier) && p.peek("::") {
		return p.methodDecl()
	}
	return p.functionTail(p.need(token.Identifier), true)
}

func (p *parser) methodDecl() ast.Function {
	receiver := p.read()
	p.need("::")
	decl := p.functionTail(p.need(token.Identifier), true)
	decl.Receiver = receiver
	if len(decl.Params) == 0 {
		p.unexpected(decl.Name, "the first parameter of a method must be self")
	}
	if decl.Params[0].Text != "self" {
		p.unexpected(decl.Params[0], "the first parameter of a method must be self")
	}
	if len(decl.Contracts) > 0 && decl.Contracts[0].Index == 0 {
		p.unexpected(decl.Contracts[0].Type, "the self parameter cannot have a type contract")
	}
	return decl
}

func (p *parser) functionTail(name token.Token, allowReturnContract bool) ast.Function {
	f := ast.Function{Name: name}
	p.need("(")
	p.nl()
	if !p.eat(")") {
		for {
			f.Params = append(f.Params, p.need(token.Identifier))
			if p.eat(":") {
				p.nl()
				f.Contracts = append(f.Contracts, ast.ParameterContract{
					Index: len(f.Params) - 1,
					Type:  p.contractName(),
				})
			}
			p.nl()
			if p.eat(")") {
				break
			}
			p.need(",")
			p.nl()
			if p.eat(")") {
				break
			}
		}
	}
	p.nl()
	if p.at(token.Identifier) {
		if !allowReturnContract {
			p.unexpected(p.cur(), "anonymous functions cannot declare a return contract")
		}
		f.Return = &ast.ReturnContract{Type: p.contractName()}
		p.nl()
	}
	outerTestBody := p.testBody
	p.testBody = false
	f.Body = p.block()
	p.testBody = outerTestBody
	if f.Return != nil {
		f.Return.Close = p.ts[p.i-1].At
	}
	return f
}

func (p *parser) importSpec() ast.Import {
	if p.at(token.String) {
		t := p.read()
		parts := strings.Split(t.Text, "/")
		a := token.Token{Kind: token.Identifier, Text: parts[len(parts)-1], At: t.At}
		if p.eat("as") {
			a = p.need(token.Identifier)
		}
		return ast.Import{Path: t.Text, Alias: a}
	}
	a := p.need(token.Identifier)
	path := a.Text
	for p.eat("/") {
		p.markLast(ImportSlash)
		a = p.need(token.Identifier)
		path += "/" + a.Text
	}
	if p.eat("as") {
		a = p.need(token.Identifier)
	}
	return ast.Import{Path: path, Alias: a}
}
func (p *parser) markLast(role LayoutRole) {
	if p.layout != nil {
		p.layout.Roles[p.ts[p.i-1].At.Point()] = role
	}
}

func (p *parser) block() []ast.Stmt {
	oldHeader := p.header
	p.header = false
	defer func() { p.header = oldHeader }()

	defer p.enter()()
	p.need("{")
	p.markLast(BlockBrace)
	p.sep()
	var out []ast.Stmt
	for !p.eat("}") {
		if p.at(token.EOF) {
			p.need("}")
		}
		if !p.repl && p.at("let") && p.peek("(") && p.letGroupStart() {
			out = p.letGroup(out)
		} else {
			out = append(out, p.statement())
		}
		p.end()
	}
	p.markLast(BlockBrace)
	return out
}

// letGroupStart distinguishes a declaration group from tuple unpacking.
func (p *parser) letGroupStart() bool {
	i := p.i + 2 // skip let and (
	for p.ts[i].Kind == token.NL {
		i++
	}
	return p.ts[i].Kind == token.Identifier && p.ts[i+1].Kind == "="
}

// letGroup adds ordinary lets directly to the enclosing block: no new scope
// or extra runtime step is needed for the grouping syntax.
func (p *parser) letGroup(out []ast.Stmt) []ast.Stmt {
	p.read() // let
	p.read() // (
	p.nl()
	for {
		name := p.need(token.Identifier)
		p.need("=")
		p.nl()
		out = append(out, ast.Stmt{Kind: "let", At: name.At, Names: []token.Token{name}, Value: p.expr(1)})
		if p.eat(")") {
			return out
		}
		if !p.at(token.NL) {
			p.unexpected(p.cur(), "expected a newline between grouped let bindings or a closing ')'")
		}
		p.nl()
		if p.eat(")") {
			return out
		}
	}
}

func compoundOperator(k token.Kind) string {
	switch k {
	case "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=":
		return string(k)[:len(k)-1]
	}
	return ""
}

func (p *parser) statement() ast.Stmt {
	t := p.cur()
	switch t.Kind {
	case "ret", "return":
		p.read()
		s := ast.Stmt{Kind: "ret", At: t.At}
		if t.Kind == "return" {
			// Keep the existing AST dispatch kind and footprint.
			s.Op = "return"
		} else if p.layout != nil {
			p.layout.LegacyReturns = true
		}
		if !p.at("}") && !p.at(";") && !p.at(token.NL) && !p.at(token.EOF) {
			if p.testBody {
				panic(&token.Diagnostic{
					At:      t.At,
					Range:   t.Span(),
					Code:    token.InvalidTestReturn,
					Message: "test blocks cannot return a value",
					Hint:    "Use test.Equal, test.EqualAll or test.ExpectError to assert an outcome, or bare return to exit early.",
				})
			}
			s.Value = p.expr(1)
		}
		return s
	case "if":
		p.read()
		return p.conditional(t.At)
	case "match":
		p.read()
		return p.match(t.At)
	case "break", "continue":
		p.read()
		if p.loopDepth == 0 {
			p.fail(t.At, string(t.Kind)+" must be inside a loop")
		}
		return ast.Stmt{Kind: string(t.Kind), At: t.At}
	case "for":
		p.read()
		p.nl()
		s := ast.Stmt{Kind: "forCondition", At: t.At}
		if p.at(token.Identifier) && (p.peek(":=") || p.peek(",")) {
			s.Kind = "for"
			s.Names = []token.Token{p.read()}
			if p.eat(",") {
				s.Names = append(s.Names, p.need(token.Identifier))
			}
			p.need(":=")
			p.nl()
		}
		s.Value = p.headerExpr()
		p.nl()
		if s.Kind == "forCondition" {
			p.checkConditionColon()
		}
		s.Body = p.loopBody()
		return s
	case "let":
		p.read()
		kind := "let"
		var names []token.Token
		if p.eat("(") {
			kind = "letTuple"
			names = p.tupleBindings()
		} else {
			name := p.need(token.Identifier)
			if comma := p.cur(); comma.Kind == "," {
				panic(&token.Diagnostic{
					At: comma.At, Range: comma.Span(), Code: token.Unexpected,
					Message: "tuple unpacking requires parentheses around the bindings",
					Hint:    "Use let (a, b) = value.",
				})
			}
			names = []token.Token{name}
		}
		p.need("=")
		p.nl()
		return ast.Stmt{Kind: kind, At: t.At, Names: names, Value: p.expr(1)}
	case token.Identifier:
		if p.peek("=") {
			p.read()
			p.read()
			p.nl()
			return ast.Stmt{Kind: "assign", At: t.At, Names: []token.Token{t}, Value: p.expr(1)}
		}
		if compound := compoundOperator(p.ts[p.i+1].Kind); compound != "" {
			if t.Text == "_" {
				p.unexpected(t, "discard _ cannot be read by a compound assignment")
			}
			p.read()
			op := p.read()
			p.nl()
			return ast.Stmt{Kind: "assign", At: op.At, Names: []token.Token{t}, Op: compound, Value: p.expr(1)}
		}
	}
	left := p.expr(1)
	compound := compoundOperator(p.cur().Kind)
	if p.at("=") || compound != "" {
		op := p.read()
		if left.Kind == "member" {
			p.unexpected(op, "record fields are read-only after construction")
		}
		if left.Kind != "index" {
			if compound != "" {
				p.unexpected(op, "compound assignment target must be a name or indexed list or dictionary")
			}
			p.fail(op.At, "assignment target must be a name or indexed list or dictionary")
		}
		p.nl()
		return ast.Stmt{Kind: "indexAssign", At: op.At, Target: left, Op: compound, Value: p.expr(1)}
	}
	return ast.Stmt{Kind: "expr", At: t.At, Value: left}
}
func (p *parser) match(at token.Pos) ast.Stmt {
	defer p.enter()()
	p.nl()
	s := ast.Stmt{Kind: "match", At: at, Value: p.headerExpr()}
	p.nl()
	p.need("{")
	p.markLast(BlockBrace)
	p.sep()
	if p.isCase() || p.at("else") {
		s.Kind = "matchValue"
		return p.valueMatch(s)
	}
	return p.resultMatch(s)
}

func (p *parser) resultMatch(s ast.Stmt) ast.Stmt {
	s.Match = &ast.ResultMatch{}
	for !p.eat("}") {
		if p.isCase() || p.at("else") {
			p.unexpected(p.cur(), "cannot mix Result arms with case or else")
		}
		label := p.need(token.Identifier)
		var arm *ast.MatchArm
		switch label.Text {
		case "ok":
			arm = &s.Match.Success
		case "err":
			arm = &s.Match.Failure
		default:
			p.fail(label.At, "result match arms must be ok(value) or err(code, message)")
		}
		if len(arm.Names) != 0 {
			p.fail(label.At, "duplicate "+label.Text+" arm in result match")
		}
		p.need("(")
		p.nl()
		arm.Names = []token.Token{p.need(token.Identifier)}
		p.nl()
		if label.Text == "err" {
			p.need(",")
			p.nl()
			arm.Names = append(arm.Names, p.need(token.Identifier))
			p.nl()
		}
		p.need(")")
		p.nl()
		arm.Body = p.matchArm()
		p.sep()
	}
	p.markLast(BlockBrace)
	if len(s.Match.Success.Names) == 0 || len(s.Match.Failure.Names) == 0 {
		p.fail(s.At, "result match requires both ok(value) and err(code, message) arms")
	}
	return s
}

func (p *parser) loopBody() []ast.Stmt {
	p.loopDepth++
	defer func() { p.loopDepth-- }()
	return p.block()
}

func (p *parser) conditional(at token.Pos) ast.Stmt {
	defer p.enter()()
	s := ast.Stmt{Kind: "if", At: at, Value: p.headerExpr()}
	p.nl()
	p.checkConditionColon()
	s.Body = p.block()
	mark := p.i
	p.nl()
	if p.eat("elseif") {
		s.Else = []ast.Stmt{p.conditional(p.ts[p.i-1].At)}
	} else if p.eat("else") {
		p.nl()
		if t := p.cur(); t.Kind == "if" {
			panic(&token.Diagnostic{At: t.At, Range: t.Span(), Code: token.Unexpected,
				Message: "expected {, found if", Hint: `Use "elseif" instead of "else if".`})
		}
		s.Else = p.block()
	} else {
		p.i = mark
	}
	return s
}

// A bare colon cannot continue a predicate. When operands follow, list
// the comparison operators without guessing which ordering was intended.
func (p *parser) checkConditionColon() {
	if !p.at(":") {
		return
	}
	t := p.cur()
	hint := "Use a comparison operator between values: <, >, <=, >=, ==, or !=."
	if p.peek(token.NL) || p.peek(token.EOF) || p.peek("{") {
		hint = "Use '{' to open the block after the condition."
	}
	panic(&token.Diagnostic{At: t.At, Range: t.Span(), Code: token.Unexpected,
		Message: "unexpected ':' in condition", Hint: hint})
}

const (
	membershipPrecedence = 4
	orderingPrecedence   = 5
	unaryPrecedence      = 13
)

var precedence = map[token.Kind]int{
	"||": 1, "&&": 2,
	"==": 3, "!=": 3, "in": membershipPrecedence, "!in": membershipPrecedence, "<": orderingPrecedence, "<=": orderingPrecedence, ">": orderingPrecedence, ">=": orderingPrecedence,
	"..": 6, "..<": 6,
	"|": 7, "^": 8, "&": 9,
	"<<": 10, ">>": 10,
	"+": 11, "-": 11,
	"*": 12, "/": 12, "%": 12,
}

func (p *parser) expr(min int) *ast.Expr {
	return p.exprMode(min, false)
}

func (p *parser) exprMode(min int, membershipRHS bool) *ast.Expr {
	defer p.enter()()
	t := p.read()
	x := &ast.Expr{Kind: string(t.Kind), At: t.At, Text: t.Text}
	comparison := false
	switch t.Kind {
	case token.String:
		x.StringValue = t.Text
	case token.Identifier, token.Integer, token.Float, "true", "false", "null":
	case "fun":
		if p.repl {
			p.unexpected(t, "anonymous functions are not available in the REPL yet")
		}
		x.Kind = "closure"
		// Loop control belongs to the innermost function, not the loop
		// surrounding the expression that creates it.
		depth := p.loopDepth
		p.loopDepth = 0
		decl := p.functionTail(token.Token{Text: "anonymous function", At: t.At}, false)
		p.loopDepth = depth
		x.Lambda = &decl
	case "(":
		p.markLast(GroupParenOpen)
		p.nl()
		if p.at(")") {
			p.unexpected(p.cur(), "empty tuple is not supported")
		}
		first := p.delimitedExpr()
		p.nl()
		if p.eat(",") {
			x.Kind = "tuple"
			x.Args = p.itemsFrom(")", []*ast.Expr{first})
			if len(x.Args) == 1 {
				p.unexpected(t, "a tuple requires at least two values")
			}
		} else {
			p.need(")")
			x = first
		}
	case "!", "-", "+", "~":
		p.markLast(UnaryOperator)
		p.nl()
		x.Kind = "unary"
		x.Args = []*ast.Expr{p.expr(unaryPrecedence)}
	case "[":
		p.markLast(ListLiteralOpen)
		x.Kind = "list"
		x.Args = p.items("]")
	case "{":
		p.nl()
		if p.eat("}") {
			x.Kind = "dict"
			break
		}
		first := p.delimitedExpr()
		p.nl()
		if p.eat(":") {
			x.Kind = "dict"
			p.nl()
			x.Args = []*ast.Expr{first, p.delimitedExpr()}
			p.nl()
			for !p.eat("}") {
				p.need(",")
				p.nl()
				if p.eat("}") {
					break
				}
				key := p.delimitedExpr()
				p.nl()
				p.need(":")
				p.nl()
				x.Args = append(x.Args, key, p.delimitedExpr())
				p.nl()
			}
		} else {
			x.Kind = "set"
			x.Args = []*ast.Expr{first}
			for !p.eat("}") {
				p.need(",")
				p.nl()
				if p.eat("}") {
					break
				}
				x.Args = append(x.Args, p.delimitedExpr())
				p.nl()
			}
		}
	default:
		p.unexpected(t, "expected an expression, found "+string(t.Kind))
	}
	for {
		x.Range = token.Between(t.At, p.ts[p.i-1].End)
		op := p.cur()
		switch op.Kind {
		case "(":
			p.read()
			if typedJSONSyntax {
				if args, ok := p.typedJSONCallArgs(x); ok {
					x = &ast.Expr{Kind: "call", At: op.At, Args: append([]*ast.Expr{x}, args...)}
					continue
				}
			}
			x = &ast.Expr{Kind: "call", At: op.At, Args: append([]*ast.Expr{x}, p.items(")")...)}
			continue
		case "[":
			p.read()
			p.nl()
			index := p.delimitedExpr()
			p.nl()
			p.need("]")
			x = &ast.Expr{Kind: "index", At: op.At, Args: []*ast.Expr{x, index}}
			continue
		case "{":
			if p.recordLiteralStart(x) {
				x = p.recordLiteral(x)
				continue
			}
		case ".":
			p.read()
			name := p.need(token.Identifier)
			x = &ast.Expr{Kind: "member", At: name.At, Text: name.Text, Args: []*ast.Expr{x}}
			continue
		}
		// The word in is an ordinary identifier except in infix position.
		// A contiguous !in there is one operator, but prefix !in still
		// negates an existing identifier named in, just as before.
		if op.Kind == token.Identifier && op.Text == "in" {
			op.Kind = "in"
		} else if op.Kind == "!" && p.peek(token.Identifier) {
			word := p.ts[p.i+1]
			if word.Text == "in" && op.End == word.At.Point() {
				op.Kind, op.Text, op.End = "!in", "!in", word.End
			}
		}
		n := precedence[op.Kind]
		if n < min {
			return x
		}
		member := n == membershipPrecedence
		order := n == orderingPrecedence
		if member && comparison || membershipRHS && order {
			p.unexpected(op, "parenthesize mixed or chained membership comparisons")
		}
		comparison = member || order
		p.read()
		if member {
			if op.Kind == "!in" {
				p.markLast(MembershipBang)
				p.read()
			}
			p.markLast(MembershipOperator)
		}
		p.nl()
		right := p.exprMode(n+1, member)
		if member {
			x = &ast.Expr{Kind: "membership", At: op.At, Text: op.Text, Args: []*ast.Expr{x, right}}
		} else if op.Kind == "..<" || op.Kind == ".." && x.Kind == "halfOpenRange" {
			if x.Kind == "range" || x.Kind == "halfOpenRange" {
				p.fail(op.At, "half-open range accepts only start and end; do not chain range operators")
			}
			x = &ast.Expr{Kind: "halfOpenRange", At: op.At, Args: []*ast.Expr{x, right}}
		} else if op.Kind == ".." {
			if x.Kind == "range" {
				if len(x.Args) == 3 {
					p.fail(op.At, "range accepts only start, end, and one step")
				}
				x.Args = append(x.Args, right)
			} else {
				x = &ast.Expr{Kind: "range", At: op.At, Args: []*ast.Expr{x, right}}
			}
		} else {
			x = &ast.Expr{Kind: "binary", At: op.At, Text: op.Text, Args: []*ast.Expr{x, right}}
		}
	}
}

// tupleBindings parses a flat, exact-size pattern, not an expression.
func (p *parser) tupleBindings() []token.Token {
	p.nl()
	var names []token.Token
	if !p.at(")") {
		for {
			names = append(names, p.need(token.Identifier))
			p.nl()
			if !p.eat(",") {
				break
			}
			p.nl()
			if p.at(")") {
				break
			}
		}
	}
	close := p.need(")")
	if len(names) < 2 {
		p.unexpected(close, "tuple unpacking requires at least two slots")
	}
	return names
}

func (p *parser) items(end token.Kind) []*ast.Expr {
	return p.itemsFrom(end, nil)
}

func (p *parser) itemsFrom(end token.Kind, out []*ast.Expr) []*ast.Expr {
	after := p.ts[p.i-1].End
	p.nl()
	if p.eat(end) {
		return out
	}
	for {
		p.checkMissingCallClose(end, after)
		out = append(out, p.delimitedExpr())
		after = p.ts[p.i-1].End
		p.nl()
		if p.eat(end) {
			return out
		}
		p.checkMissingCallClose(end, after)
		after = p.need(",").End
		p.nl()
		if p.eat(end) {
			return out
		}
	}
}

// At a block or statement boundary the comma is not the omission. Put
// the insertion point on the last line of the call, not on the next token.
func (p *parser) checkMissingCallClose(end token.Kind, after token.Point) {
	if end != ")" {
		return
	}
	t := p.cur()
	var boundary string
	switch t.Kind {
	case "}", ";":
		boundary = fmt.Sprintf("%q", t.Kind)
	case token.EOF:
		boundary = string(token.EOF)
	default:
		return
	}
	t.At.Line, t.At.Column = int(after.Line), int(after.Column)
	t.End = after
	p.unexpected(t, "expected ')' before "+boundary)
}
