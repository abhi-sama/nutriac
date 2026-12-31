package token

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type Kind string

type Pos struct {
	File         string
	Line, Column int
}

func (p Pos) String() string { return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column) }

// Point and Span use one-based rune columns and an exclusive end.
type Point struct{ Line, Column int32 }
type Span [4]int32

func (p Pos) Point() Point { return Point{int32(p.Line), int32(p.Column)} }
func Between(start Pos, end Point) Span {
	return Span{int32(start.Line), int32(start.Column), end.Line, end.Column}
}

// WordSpan covers a word on one line. Diagnostics and editor lookups need
// it, not ordinary runs, so keep it out of its many callers for release size.
//
//go:noinline
func WordSpan(at Pos, word string) Span {
	return Between(at, Point{int32(at.Line), int32(at.Column + utf8.RuneCountInString(word))})
}
func (s Span) Valid() bool { return s[0] > 0 && s[1] > 0 && s[2] > 0 && s[3] > 0 }

const InvalidMultilineString = "N1002"

const (
	Unexpected                = "N1001"
	UndefinedName             = "N2001"
	InvalidMatch              = "N2002"
	InvalidCapture            = "N2003"
	UnreachableCode           = "N2004"
	ImportShadow              = "N2005"
	InvalidEnum               = "N2006"
	InvalidTestReturn         = "N2007"
	InvalidMainReturn         = "N2008"
	InvalidRecordFields       = "N2009"
	InvalidCapabilities       = "N2010"
	InvalidPropertyDomain     = "N2011"
	UnresolvedImport          = "N2012"
	ContractMismatch          = "N3001"
	IndexBounds               = "N3002"
	NumericConversion         = "N3003"
	NetworkDenied             = "N3004"
	InvalidClosure            = "N3005"
	InvalidBitwise            = "N3006"
	InvalidRepeat             = "N3007"
	InvalidRandom             = "N3008"
	InvalidRegex              = "N3009"
	InvalidSplit              = "N3010"
	InvalidTrimSpace          = "N3011"
	InvalidJoin               = "N3012"
	InvalidStdin              = "N3013"
	InvalidTextMatch          = "N3014"
	InvalidEnvLookup          = "N3015"
	InvalidGlob               = "N3016"
	InvalidTextReplace        = "N3017"
	InvalidTextFormat         = "N3018"
	EmbeddedRuntime           = "N3019"
	EmbeddedDenied            = "N3020"
	InvalidEmbedConfig        = "N3021"
	EmbeddedStepLimit         = "N3022"
	EmbeddedNotFound          = "N3023"
	FileReadDenied            = "N3024"
	ArgumentCount             = "N3025"
	UnknownRecordMember       = "N3026"
	InvalidArithmeticOperands = "N3027"
	ReturnContractMismatch    = "N3028"
	DiscardedResult           = "N3029"
	RecordUpdateBase          = "N3030"
	InvalidValueType          = "N3031"
	InvalidDatetime           = "N3032"
	ClockDenied               = "N3033"
	StepLimit                 = "N3034"
	DivisionByZero            = "N3035"
	FileCreateDenied          = "N3036"
	ProgramFailure            = "N4001"
	TestAssertion             = "N5001"
	MissingHTTPFixture        = "N5002"
	PropertyNotExercised      = "N5003"
	InvalidCodePoint          = "N3038"
	InvalidResultCode         = "N3039"
	ResultComparison          = "N3040"
	InvalidJSONDocument       = "N3041"
	JSONDocumentLimit         = "N3042"
	InvalidJSONShape          = "N3043"
	InvalidJSONTarget         = "N3044"
)

type Diagnostic struct {
	At         Pos
	Range      Span
	Code       string
	Message    string
	Hint       string
	SourceLine string
	// Details lists further facts, one per line, when Message alone cannot
	// hold them. Each entry is already bounded.
	Details []string
	// MissingGrant distinguishes a grant the runner can add from other denials.
	MissingGrant bool
}

func (d *Diagnostic) Error() string {
	text := d.Message
	if len(d.Details) != 0 {
		text += ": " + strings.Join(d.Details, "; ")
	}
	if d.At == (Pos{}) {
		return text
	}
	return d.At.String() + ": " + text
}

type Token struct {
	Kind Kind
	Text string
	At   Pos
	End  Point
}

func (t Token) Span() Span { return Between(t.At, t.End) }

const (
	EOF        Kind = "end of file"
	NL         Kind = "newline"
	Identifier Kind = "identifier"
	Integer    Kind = "integer"
	Float      Kind = "float"
	String     Kind = "string"
)
