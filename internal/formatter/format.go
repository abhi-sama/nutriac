// Package formatter rewrites horizontal layout without rewriting the program.
package formatter

import (
	"fmt"
	"strings"

	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/parser"
	"github.com/nutria-lang/nutriac/token"
)

const MaxSourceBytes = 1 << 20

// Format preserves physical line breaks, comments, and the raw spelling and
// order of every token. It parses only this file; it neither resolves imports
// or names nor runs user code.
func Format(file, src string) (string, error) {
	if len(src) > MaxSourceBytes {
		return "", sizeError(file, "source")
	}
	tokens, pieces, err := lexer.ScanLayout(file, src)
	if err != nil {
		return "", locate(err, src)
	}
	roles, err := parser.Layout(tokens)
	if err != nil {
		return "", locate(err, src)
	}

	var out strings.Builder
	out.Grow(len(src))
	if strings.HasPrefix(src, "\ufeff") {
		out.WriteString("\ufeff")
	}
	depth := 0
	start := true
	var prev lexer.Lexeme
	for i, piece := range pieces {
		if piece.Kind == token.NL {
			out.WriteByte('\n')
			start = true
			continue
		}
		if start {
			indent := depth
			for j := i; j < len(pieces) && closes(pieces[j].Kind); j++ {
				indent--
			}
			if indent > 0 {
				out.WriteString(strings.Repeat(" ", 4*indent))
			}
		} else if space(prev, piece, roles) {
			out.WriteByte(' ')
		}
		out.WriteString(piece.Raw)
		if opens(piece.Kind) {
			depth++
		} else if closes(piece.Kind) {
			depth--
		}
		start, prev = false, piece
		if out.Len() > MaxSourceBytes {
			return "", sizeError(file, "formatted source")
		}
	}
	result := out.String()
	if strings.ContainsRune(src, '\r') {
		result = keepLineEndings(result, src)
	}
	if len(result) > MaxSourceBytes {
		return "", sizeError(file, "formatted source")
	}
	if result != src {
		// A whitespace edit must not merge tokens or change a statement boundary.
		// Lexical equivalence (including newline tokens) implies the same parse.
		after, scanErr := lexer.Scan(file, result)
		if scanErr != nil || !sameTokens(tokens, after) {
			return "", &token.Diagnostic{At: token.Pos{File: file},
				Message: "formatter could not preserve the source tokens; no output written"}
		}
	}
	return result, nil
}

func space(a, b lexer.Lexeme, roles map[token.Point]parser.LayoutRole) bool {
	if a.Kind == lexer.Comment || b.Kind == lexer.Comment {
		return true
	}
	ar, br := roles[a.At], roles[b.At]
	if br == parser.TuplePatternOpen {
		return true
	}
	switch b.Kind {
	case ")", "]", ",", ";", ":", "::", ".", "..", "..<":
		return false
	case "}":
		return (br == parser.BlockBrace || br == parser.RecordBrace) && a.Kind != "{"
	}
	switch a.Kind {
	case "(", "[", ".", "::", "..", "..<", "...":
		return false
	case "{":
		return ar == parser.BlockBrace || ar == parser.RecordBrace && b.Kind != "}"
	}
	if ar == parser.ImportSlash || br == parser.ImportSlash || ar == parser.UnaryOperator {
		return false
	}
	if (b.Kind == "(" || b.Kind == "[") && endsValue(a.Kind) || b.Kind == "(" && a.Kind == "fun" {
		return false
	}
	return true
}

func opens(k token.Kind) bool  { return k == "(" || k == "[" || k == "{" }
func closes(k token.Kind) bool { return k == ")" || k == "]" || k == "}" }

func endsValue(k token.Kind) bool {
	switch k {
	case token.Identifier, token.Integer, token.Float, token.String, "true", "false", "null", ")", "]", "}":
		return true
	}
	return false
}

func sameTokens(a, b []token.Token) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Text != b[i].Text {
			return false
		}
	}
	return true
}

// The lexer normalizes physical line endings. Restore each original newline
// sequence, including those in multiline comments and mixed-ending files.
func keepLineEndings(formatted, src string) string {
	var out strings.Builder
	out.Grow(len(formatted))
	for {
		n := strings.IndexByte(formatted, '\n')
		if n < 0 {
			out.WriteString(formatted)
			return out.String()
		}
		end := strings.IndexAny(src, "\r\n")
		size := 1
		if src[end] == '\r' && end+1 < len(src) && src[end+1] == '\n' {
			size = 2
		}
		out.WriteString(formatted[:n])
		out.WriteString(src[end : end+size])
		formatted, src = formatted[n+1:], src[end+size:]
	}
}

func locate(err error, src string) error {
	if d, ok := err.(*token.Diagnostic); ok && d.At.Line > 0 {
		lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n"), "\n")
		if d.At.Line <= len(lines) {
			d.SourceLine = lines[d.At.Line-1]
			if d.At.Line == 1 {
				d.SourceLine = strings.TrimPrefix(d.SourceLine, "\ufeff")
			}
		}
	}
	return err
}

func sizeError(file, label string) error {
	return &token.Diagnostic{At: token.Pos{File: file},
		Message: fmt.Sprintf("%s exceeds %d byte limit", label, MaxSourceBytes)}
}
