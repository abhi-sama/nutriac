// Package formatter rewrites layout and canonicalizes legacy record declarations.
package formatter

import (
	"fmt"
	"strings"

	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/parser"
	"github.com/nutria-lang/nutriac/token"
)

const MaxSourceBytes = 1 << 20

// Format preserves existing line breaks, comments, and raw token spelling
// except for legacy record/method declaration heads and ret keywords.
// It inserts new breaks only at parser-confirmed continuation boundaries.
// It parses only this file; it does not resolve names or run user code.
func Format(file, src string) (string, error) {
	if len(src) > MaxSourceBytes {
		return "", sizeError(file, "source")
	}
	tokens, pieces, err := lexer.ScanLayout(file, src)
	if err != nil {
		return "", locate(err, src)
	}
	layout, err := parser.Layout(tokens)
	if err != nil {
		return "", locate(err, src)
	}

	roles := layout.Roles
	// Only parser-confirmed legacy declaration heads may change. Normalize
	// the expected token stream before the final token preservation check.
	tokens = canonicalDeclarationTokens(tokens, layout)
	if len(layout.LegacyRecordIntroducers) != 0 || len(layout.LegacyMethodReceivers) != 0 || layout.LegacyReturns {
		for i := range pieces {
			if pieces[i].Kind == "ret" {
				pieces[i].Kind, pieces[i].Raw = "return", "return"
				continue
			}
			if pieces[i].Kind != token.Identifier {
				continue
			}
			if layout.LegacyRecordIntroducers[pieces[i].At] {
				pieces[i].Raw = "record"
			} else if layout.LegacyMethodReceivers[pieces[i].At] {
				// Keep the receiver's original position for layout roles and
				// width planning, but emit its canonical declaration prefix.
				pieces[i].Raw = "fun " + pieces[i].Raw
			}
		}
	}
	wrap := plannedBreaks(pieces, layout)
	var inserted map[int]bool
	mixedEndings := strings.ContainsRune(src, '\r')
	if mixedEndings && len(wrap) != 0 {
		inserted = make(map[int]bool)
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
		if !start && wrap[i] {
			if inserted != nil {
				inserted[out.Len()] = true
			}
			out.WriteByte('\n')
			start = true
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
	if mixedEndings {
		result = keepLineEndings(result, src, inserted)
	}
	if len(result) > MaxSourceBytes {
		return "", sizeError(file, "formatted source")
	}
	if result != src {
		// Retain the original newline-sensitive check when not wrapping.
		// When wrapping, check token spelling/order and parse the output too.
		after, scanErr := lexer.Scan(file, result)
		valid := scanErr == nil && sameTokens(tokens, after)
		if scanErr == nil && len(wrap) != 0 {
			valid = sameTokens(withoutNewlines(tokens), withoutNewlines(after))
			if valid {
				_, parseErr := parser.Parse(file, result)
				valid = parseErr == nil
			}
		}
		if !valid {
			return "", &token.Diagnostic{At: token.Pos{File: file},
				Message: "formatter could not preserve the source tokens; no output written"}
		}
	}
	return result, nil
}

func canonicalDeclarationTokens(tokens []token.Token, layout *parser.LayoutInfo) []token.Token {
	if len(layout.LegacyRecordIntroducers) == 0 && len(layout.LegacyMethodReceivers) == 0 && !layout.LegacyReturns {
		return tokens
	}
	expected := tokens[:0]
	if len(layout.LegacyMethodReceivers) != 0 {
		expected = make([]token.Token, 0, len(tokens)+len(layout.LegacyMethodReceivers))
	}
	for _, t := range tokens {
		if t.Kind == "ret" {
			t.Kind, t.Text = "return", "return"
		} else if t.Kind == token.Identifier {
			if layout.LegacyRecordIntroducers[t.At.Point()] {
				t.Text = "record"
			} else if layout.LegacyMethodReceivers[t.At.Point()] {
				expected = append(expected, token.Token{Kind: "fun", Text: "fun"})
			}
		}
		expected = append(expected, t)
	}
	return expected
}

func space(a, b lexer.Lexeme, roles map[token.Point]parser.LayoutRole) bool {
	if parser.TypedJSONSyntax && b.Kind == "?" {
		return false
	}
	if a.Kind == lexer.Comment || b.Kind == lexer.Comment {
		return true
	}
	ar, br := roles[a.At], roles[b.At]
	if ar == parser.MembershipBang {
		return false
	}
	if ar == parser.MembershipOperator || br == parser.MembershipOperator || br == parser.MembershipBang {
		return true
	}
	if br == parser.TuplePatternOpen {
		return true
	}
	switch b.Kind {
	case ")", "]", ",", ";", ":", "::", ".", "..", "..<":
		return false
	case "}":
		return (br == parser.BlockBrace || br == parser.RecordBrace || br == parser.EnumBrace) && a.Kind != "{"
	}
	switch a.Kind {
	case "(", "[", ".", "::", "..", "..<", "...":
		return false
	case "{":
		return ar == parser.BlockBrace || (ar == parser.RecordBrace || ar == parser.EnumBrace) && b.Kind != "}"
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
func keepLineEndings(formatted, src string, inserted map[int]bool) string {
	var out strings.Builder
	out.Grow(len(formatted))
	offset := 0
	last := "\n"
	for {
		n := strings.IndexByte(formatted, '\n')
		if n < 0 {
			out.WriteString(formatted)
			return out.String()
		}
		end := strings.IndexAny(src, "\r\n")
		if inserted[offset+n] {
			out.WriteString(formatted[:n])
			if end >= 0 {
				last = originalEnding(src[end:])
			}
			out.WriteString(last)
			formatted = formatted[n+1:]
			offset += n + 1
			continue
		}
		size := 1
		if src[end] == '\r' && end+1 < len(src) && src[end+1] == '\n' {
			size = 2
		}
		out.WriteString(formatted[:n])
		last = src[end : end+size]
		out.WriteString(last)
		formatted, src = formatted[n+1:], src[end+size:]
		offset += n + 1
	}
}

func originalEnding(src string) string {
	if strings.HasPrefix(src, "\r\n") {
		return "\r\n"
	}
	return src[:1]
}

func withoutNewlines(tokens []token.Token) []token.Token {
	var out []token.Token
	for _, t := range tokens {
		if t.Kind != token.NL {
			out = append(out, t)
		}
	}
	return out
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
