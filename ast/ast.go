package ast

import "github.com/nutria-lang/nutriac/token"

type Program struct {
	Package   token.Token
	Imports   []Import
	Functions []Function
	Records   []Record
	Enums     []Enum
	Tests     []Test
}
type Test struct {
	Name    token.Token
	Inputs  []token.Token
	Domains []TestDomain // nil selects seeded generation for a single Int input
	Body    []Stmt
}

// TestDomain is a finite named domain or a nonempty integer interval in source order.
type TestDomain struct {
	First, Last int64
	Name        token.Token // Bool or a local/imported enum; empty for an integer range
	At          token.Pos
}

const MaxPropertyCases = 256

type Import struct {
	Path  string
	Alias token.Token
}
type Enum struct {
	Name     token.Token
	Variants []token.Token
}
type Record struct {
	Name   token.Token
	Fields []Field
}
type Field struct {
	Name, Contract token.Token
}
type Function struct {
	Receiver  token.Token // record type name for a method, otherwise zero
	Name      token.Token
	Params    []token.Token
	Contracts []ParameterContract
	Body      []Stmt
	Return    *ReturnContract
}
type ReturnContract struct {
	Type  token.Token
	Close token.Pos // closing brace, for fallthrough diagnostics
}
type ParameterContract struct {
	Index int
	Type  token.Token
}
type Stmt struct {
	Kind       string
	At         token.Pos
	Names      []token.Token
	Op         string // compound assignment operator; canonical return spelling for diagnostics
	Target     *Expr
	Value      *Expr
	Body, Else []Stmt
	Match      *ResultMatch
	Cases      []ValueMatchArm
}

// ReturnKeyword preserves the actual source spelling for diagnostic spans.
func (s *Stmt) ReturnKeyword() string {
	if s.Op == "return" {
		return "return"
	}
	return "ret"
}

// ValueMatchArm is a scalar, enum variant, outer type, or flat tuple pattern.
type ValueMatchArm struct {
	Pattern        token.Token
	Type           string
	Literal        any
	Variant        *Expr            // qualified enum variant, resolved without evaluation
	Tuple          []TupleMatchSlot // nil for non-tuple arms
	TupleFollowers int              // compiler-only: adjacent cases with the same shape and first slot
	Guard          *Expr            // optional Boolean predicate on a type or tuple case
	MatchArm
}
type TupleMatchSlot struct {
	Pattern  token.Token
	Literal  any
	Variant  *Expr
	Wildcard bool
}
type ResultMatch struct {
	Success, Failure MatchArm
}
type MatchArm struct {
	Names []token.Token
	Body  []Stmt
}
type Expr struct {
	Kind        string
	At          token.Pos
	Text        string
	Args        []*Expr
	Lambda      *Function
	StringValue any // decoded string cached in its runtime representation; set on a member that another member reads from
	Range       token.Span
}
