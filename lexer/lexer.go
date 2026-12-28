package lexer

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/token"
)

type scanner struct {
	runes      []rune
	source     string
	i          int
	pos        token.Pos
	out        []token.Token
	incomplete bool
}

var keywords = map[string]bool{
	"pkg": true, "fun": true, "import": true, "as": true, "ret": true, "return": true, "in": true, "if": true, "elseif": true, "break": true, "continue": true, "let": true, "match": true,
	"else": true, "for": true, "true": true, "false": true, "null": true, "pub": true,
	"class": true, "assert": true,
}

func newScanner(file, src string) (scanner, error) {
	at := token.Pos{File: file, Line: 1, Column: 1}
	if !utf8.ValidString(src) {
		return scanner{}, &token.Diagnostic{At: at, Message: "source must be valid UTF-8"}
	}
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	src = strings.TrimPrefix(src, "\ufeff")
	runes := []rune(src)
	// The probe runs only on small sources with a substantial unread suffix.
	// Do not keep a second large normalized source buffer live.
	if len(runes) < 384 || len(runes) > 2048 {
		src = ""
	}
	return scanner{runes: runes, source: src, pos: at}, nil
}

func Scan(file, src string) ([]token.Token, error) {
	s, err := newScanner(file, src)
	if err != nil {
		return nil, err
	}
	for s.i < len(s.runes) {
		if err := s.next(); err != nil {
			return nil, err
		}
	}
	s.emit(token.EOF, "", s.pos)
	return s.out, nil
}

// ScanInteractive reports recoverable EOF in block comments and raw
// multiline strings, preserving the preceding tokens for syntax checks.
func ScanInteractive(file, src string) ([]token.Token, bool, error) {
	s, err := newScanner(file, src)
	if err != nil {
		return nil, false, err
	}
	for s.i < len(s.runes) {
		if err = s.next(); err != nil {
			if !s.incomplete {
				return nil, false, err
			}
			break
		}
	}
	s.emit(token.EOF, "", s.pos)
	return s.out, s.incomplete, err
}

// Comment is trivia for tooling only; the parser never receives it.
const Comment token.Kind = "comment"

// Lexeme is the source spelling of one token or comment, with normalized
// line endings. Unlike Token.Text, Raw does not decode string escapes.
type Lexeme struct {
	Kind token.Kind
	Raw  string
	At   token.Point
}

// ScanLayout retains comments and original token spelling for the formatter.
// It uses the same scanner as execution, but does not change its token stream.
func ScanLayout(file, src string) ([]token.Token, []Lexeme, error) {
	s, err := newScanner(file, src)
	if err != nil {
		return nil, nil, err
	}
	var pieces []Lexeme
	for s.i < len(s.runes) {
		i, at, before := s.i, s.pos.Point(), len(s.out)
		comment := s.peek(0) == '/' && (s.peek(1) == '/' || s.peek(1) == '*')
		if err := s.next(); err != nil {
			return nil, nil, err
		}
		var kind token.Kind
		switch {
		case comment:
			kind = Comment
		case len(s.out) > before:
			kind = s.out[before].Kind
		default:
			continue // horizontal whitespace
		}
		pieces = append(pieces, Lexeme{kind, string(s.runes[i:s.i]), at})
	}
	s.emit(token.EOF, "", s.pos)
	return s.out, pieces, nil
}

func (s *scanner) peek(offset int) rune {
	if s.i+offset >= len(s.runes) {
		return 0
	}
	return s.runes[s.i+offset]
}
func (s *scanner) take() rune {
	r := s.runes[s.i]
	s.i++
	if r == '\n' {
		s.pos.Line++
		s.pos.Column = 1
	} else {
		s.pos.Column++
	}
	return r
}

// Keep the shared append path out of the many token-specific branches.
//
//go:noinline
func (s *scanner) emit(k token.Kind, v string, at token.Pos) {
	// Delay reservation until a token is actually emitted. For small
	// sources, reserve a modest batch; for medium sources, wait for a
	// full batch before estimating additional capacity.
	if s.out == nil {
		remaining := len(s.runes) - s.i
		if remaining >= 16 && len(s.runes) <= 2048 {
			s.out = make([]token.Token, 0, min(16, remaining/3+8))
		}
	} else if len(s.out) == 16 && len(s.runes) <= 2048 {
		remaining := len(s.runes) - s.i
		capacity := 16 + remaining/3
		if remaining >= 384 {
			capacity = 16 + s.estimatedTokenSlots()
		}
		capacity = min(512, capacity)
		if capacity > 2*cap(s.out) {
			out := make([]token.Token, len(s.out), capacity)
			copy(out, s.out)
			s.out = out
		}
	}
	s.out = append(s.out, token.Token{Kind: k, Text: v, At: at, End: s.pos.Point()})
}

// Estimate only the allocation hint, not the token stream. Long comments and trailing
// horizontal whitespace can reduce the estimate. Normal append growth
// handles underestimates. The caller bounds the normalized source to 2048 runes.
func (s *scanner) estimatedTokenSlots() int {
	newlines := 0
	remaining := len(s.runes) - s.i
	at := s.i
	if len(s.source) != len(s.runes) {
		at = 0
		for i := 0; i < s.i; i++ {
			_, n := utf8.DecodeRuneInString(s.source[at:])
			at += n
		}
	}
	src := s.source[at:]
	// Trailing spaces and tabs need no token slots.
	trimmed := strings.TrimRight(src, " \t")
	remaining -= len(src) - len(trimmed)
	src = trimmed
	// One cheap no-slash fast path, then a forward-only probe. Never
	// search ahead to the same slash repeatedly while skipping quotes.
	if strings.IndexByte(src, '/') < 0 {
		return max(0, remaining) / 3
	}
	for {
		i := strings.IndexAny(src, `/"`)
		if i < 0 || i+1 >= len(src) {
			break
		}
		src = src[i:]
		if src[0] == '"' {
			// Do not interpret comment markers inside a quoted token. Raw
			// multiline strings use indentation-aware closing delimiters:
			// conservatively stop probing the suffix rather than duplicate
			// that lexer here.
			if strings.HasPrefix(src, `"""`) {
				break
			}
			j := 1
			for j < len(src) && src[j] != '"' {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(src) {
				break
			}
			src = src[j+1:]
			continue
		}
		var end int
		switch src[1] {
		case '/':
			end = strings.IndexByte(src[2:], '\n')
			if end < 0 {
				end = len(src)
			} else {
				end += 2
			}
		case '*':
			end = strings.Index(src[2:], "*/")
			if end < 0 {
				end = len(src)
			} else {
				end += 4
			}
		default:
			src = src[1:]
			continue
		}
		if end >= 128 {
			// Block comment newlines are real tokens. Preserve their contribution.
			part := src[:end]
			remaining -= utf8.RuneCountInString(part)
			newlines += strings.Count(part, "\n")
		}
		src = src[end:]
	}
	return max(0, remaining)/3 + newlines
}
func digit(r rune) bool { return r >= '0' && r <= '9' }
func ident(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func (s *scanner) next() error {
	p, i := s.pos, s.i
	r := s.take()
	switch {
	case r == '\n':
		s.emit(token.NL, "\n", p)
	case r == ' ' || r == '\t':
		return nil
	case r == '/' && s.peek(0) == '/':
		for s.i < len(s.runes) && s.peek(0) != '\n' {
			s.take()
		}
	case r == '/' && s.peek(0) == '*':
		s.take()
		for s.i < len(s.runes) {
			if s.peek(0) == '*' && s.peek(1) == '/' {
				s.take()
				s.take()
				return nil
			}
			line := s.pos
			if s.take() == '\n' {
				s.emit(token.NL, "\n", line)
			}
		}
		s.incomplete = true
		return &token.Diagnostic{At: p, Message: "unterminated block comment"}
	case ident(r):
		for ident(s.peek(0)) || unicode.IsDigit(s.peek(0)) {
			s.take()
		}
		word := string(s.runes[i:s.i])
		k := token.Identifier
		if keywords[word] {
			k = token.Kind(word)
		}
		s.emit(k, word, p)
	case digit(r):
		k := token.Integer
		for digit(s.peek(0)) {
			s.take()
		}
		if s.peek(0) == '.' && digit(s.peek(1)) {
			k = token.Float
			s.take()
			for digit(s.peek(0)) {
				s.take()
			}
		}
		if s.peek(0) == 'e' || s.peek(0) == 'E' {
			k = token.Float
			s.take()
			if s.peek(0) == '+' || s.peek(0) == '-' {
				s.take()
			}
			if !digit(s.peek(0)) {
				return &token.Diagnostic{At: p, Message: "expected digits after exponent"}
			}
			for digit(s.peek(0)) {
				s.take()
			}
		}
		s.emit(k, string(s.runes[i:s.i]), p)
	case r == '"':
		if s.peek(0) == '"' && s.peek(1) == '"' {
			return s.multiline(p)
		}
		var hasByteEscape bool
		for s.i < len(s.runes) && s.peek(0) != '\n' {
			if s.take() == '"' {
				value, err := strconv.Unquote(string(s.runes[i:s.i]))
				if err != nil {
					return &token.Diagnostic{At: p, Message: "invalid string escape"}
				}
				// Only byte escapes can turn already-valid source into invalid UTF-8.
				// Check after decoding so consecutive byte escapes can form one rune.
				if hasByteEscape && !utf8.ValidString(value) {
					return &token.Diagnostic{At: p, Range: token.Between(p, s.pos.Point()), Code: token.Unexpected, Message: "string escapes must decode to valid UTF-8"}
				}
				s.emit(token.String, value, p)
				return nil
			}
			if s.runes[s.i-1] == '\\' {
				if s.i == len(s.runes) || s.peek(0) == '\n' {
					break
				}
				escape := s.take()
				hasByteEscape = hasByteEscape || escape == 'x' || ('0' <= escape && escape <= '7')
			}
		}
		return &token.Diagnostic{At: p, Message: "unterminated string"}
	default:
		if r == '!' && s.peek(0) == 'i' && s.peek(1) == 'n' && !ident(s.peek(2)) && !unicode.IsDigit(s.peek(2)) {
			s.take()
			s.take()
			s.emit("!in", "!in", p)
			return nil
		}
		if r == '.' && s.peek(0) == '.' && (s.peek(1) == '<' || s.peek(1) == '.') {
			s.take()
			s.take()
			op := string(s.runes[i:s.i])
			s.emit(token.Kind(op), op, p)
			return nil
		}
		if (r == '<' || r == '>') && s.peek(0) == r {
			s.take()
			if s.peek(0) == '=' {
				s.take()
			}
			op := string(s.runes[i:s.i])
			s.emit(token.Kind(op), op, p)
			return nil
		}
		switch pair := string([]rune{r, s.peek(0)}); pair {
		case "::", ":=", "..", "==", "!=", "<=", ">=", "&&", "||", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=":
			s.take()
			s.emit(token.Kind(pair), pair, p)
			return nil
		}
		if strings.ContainsRune("=+-!/%*<>,;:{}()[].&|^~", r) {
			s.emit(token.Kind(r), string(r), p)
			return nil
		}
		return &token.Diagnostic{At: p, Range: token.Between(p, s.pos.Point()), Code: token.Unexpected, Message: "unexpected character " + strconv.QuoteRune(r)}
	}
	return nil
}
