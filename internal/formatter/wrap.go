package formatter

import (
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/lexer"
	"github.com/nutria-lang/nutriac/parser"
	"github.com/nutria-lang/nutriac/token"
)

const preferredWidth = 96

type group struct {
	open          int
	role          parser.LayoutRole
	commas, logic int
	nested        bool
}

// Reflow dense single-line groups only. Existing multiline layout, comments,
// and authored blank lines are not moved. Prefix sums keep width checks
// linear even for deeply nested groups.
func plannedBreaks(pieces []lexer.Lexeme, layout *parser.LayoutInfo) map[int]bool {
	var out map[int]bool
	var stack []group
	lineStart, lineIndent := 0, 0
	width := make([]int, len(pieces)+1)
	comments := make([]int, len(pieces)+1)
	boundary := func(i int) bool {
		return i > 0 && i < len(pieces) && pieces[i-1].At.Line == pieces[i].At.Line &&
			layout.BreakAfter[pieces[i-1].At]
	}
	add := func(i int) {
		if boundary(i) {
			if out == nil {
				out = make(map[int]bool)
			}
			out[i] = true
		}
	}
	// Record only possible sibling separators. The group index identifies
	// depth, including ordinary delimiters that we never expand.
	separators := make(map[int][]int)
	for i, piece := range pieces {
		if i == 0 || piece.At.Line != pieces[i-1].At.Line {
			lineStart, lineIndent = i, 4*len(stack)
		}
		width[i+1] = width[i] + utf8.RuneCountInString(piece.Raw)
		comments[i+1] = comments[i]
		if piece.Kind == lexer.Comment {
			comments[i+1]++
		}
		if i > lineStart && space(pieces[i-1], piece, layout.Roles) {
			width[i+1]++
		}
		if opens(piece.Kind) {
			if len(stack) > 0 {
				stack[len(stack)-1].nested = true
			}
			stack = append(stack, group{open: i, role: layout.Roles[piece.At]})
			continue
		}
		if len(stack) == 0 {
			continue
		}
		g := &stack[len(stack)-1]
		if closes(piece.Kind) {
			depth := len(stack) - 1
			stack = stack[:depth]
			start := g.open
			if i <= start+1 || piece.At.Line != pieces[start].At.Line || comments[i] != comments[start] {
				delete(separators, start)
				continue
			}
			items := g.commas + 1
			if pieces[i-1].Kind == "," {
				items--
			}
			display := width[i+1] - width[start] + 4*depth
			expand := false
			switch g.role {
			case parser.RecordBrace:
				if pieces[start+1].Kind == "..." {
					items--
				}
				expand = items >= 4 || items >= 2 && display > preferredWidth
			case parser.ListLiteralOpen:
				expand = items >= 5 || items >= 3 && display > preferredWidth
				if expand && !g.nested {
					// Ignore whitespace from an inline sibling when measuring
					// how wide the list would be on a line of its own.
					listWidth := display
					if start > lineStart && space(pieces[start-1], pieces[start], layout.Roles) {
						listWidth--
					}
					// A short sequence of numbers is easier to scan inline,
					// whether it is a standalone list or part of a table.
					switch {
					case listWidth <= preferredWidth && numericList(pieces[start+1:i]):
						expand = false
					case depth > 0 && stack[depth-1].role == parser.ListLiteralOpen:
						// Apply before the outer list wraps too, for idempotence.
						expand = !compactListRow(pieces, start, i, stack[depth-1].open, listWidth)
					}
				}
			case parser.GroupParenOpen:
				expand = items == 1 && g.logic >= 2 && width[i+1]-width[lineStart]+lineIndent > preferredWidth
			}
			if expand && boundary(start+1) && boundary(i) {
				add(start + 1)
				for _, separator := range separators[start] {
					add(separator + 1)
				}
				add(i)
			}
			delete(separators, start)
			continue
		}
		switch {
		case piece.Kind == ",":
			g.commas++
			if g.role == parser.RecordBrace || g.role == parser.ListLiteralOpen {
				separators[g.open] = append(separators[g.open], i)
			}
		case g.role == parser.GroupParenOpen && (piece.Kind == "&&" || piece.Kind == "||"):
			g.logic++
			separators[g.open] = append(separators[g.open], i)
		}
	}
	return out
}

// A row is a complete element of the containing list, not a list used as
// part of a larger expression. Count its separator against the line width.
func compactListRow(pieces []lexer.Lexeme, start, end, parent, display int) bool {
	if display > preferredWidth {
		return false
	}
	prev := start - 1
	for prev > parent && (pieces[prev].Kind == token.NL || pieces[prev].Kind == lexer.Comment) {
		prev--
	}
	if prev != parent && pieces[prev].Kind != "," {
		return false
	}
	next := end + 1
	for next < len(pieces) && (pieces[next].Kind == token.NL || pieces[next].Kind == lexer.Comment) {
		next++
	}
	if next == len(pieces) {
		return false
	}
	switch pieces[next].Kind {
	case ",":
		return display < preferredWidth
	case "]":
		return true
	default:
		return false
	}
}

// numericList recognizes only comma-separated numeric literals with optional
// signs. Arithmetic expressions and mixed lists keep normal wrapping rules.
func numericList(pieces []lexer.Lexeme) bool {
	for len(pieces) > 0 {
		if pieces[0].Kind == "-" || pieces[0].Kind == "+" {
			pieces = pieces[1:]
		}
		if len(pieces) == 0 || (pieces[0].Kind != token.Integer && pieces[0].Kind != token.Float) {
			return false
		}
		pieces = pieces[1:]
		if len(pieces) > 0 {
			if pieces[0].Kind != "," {
				return false
			}
			pieces = pieces[1:]
		}
	}
	return true
}
