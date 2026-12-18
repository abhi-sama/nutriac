package lexer

import (
	"strings"

	"github.com/nutria-lang/nutriac/token"
)

func horizontal(r rune) bool { return r == ' ' || r == '\t' }

func (s *scanner) triple() bool {
	return s.peek(0) == '"' && s.peek(1) == '"' && s.peek(2) == '"'
}

func (s *scanner) multiline(at token.Pos) error {
	// next consumed the first quote; leave the newline after the closing
	// delimiter (and any suffix punctuation) to the ordinary scanner.
	s.take()
	s.take()
	for horizontal(s.peek(0)) {
		s.take()
	}
	if s.peek(0) != '\n' {
		return multilineError(at, 3, "opening triple quote must be followed by a newline")
	}
	s.take()
	start := s.i
	for s.i < len(s.runes) {
		line := s.i
		for horizontal(s.peek(0)) {
			s.take()
		}
		if s.triple() {
			margin := s.runes[line:s.i]
			s.take()
			s.take()
			s.take()
			value, err := dedentMultiline(s.runes[start:line], margin, at)
			if err != nil {
				return err
			}
			s.emit(token.String, value, at)
			return nil
		}
		for s.i < len(s.runes) && s.take() != '\n' {
		}
	}
	s.incomplete = true
	return multilineError(at, 3, "unterminated multiline string; expected a closing triple quote at the start of a line")
}

func dedentMultiline(body, margin []rune, at token.Pos) (string, error) {
	// Only physical line breaks between content lines belong to the value.
	// Preserve any extra empty lines above the closing delimiter.
	if len(body) > 0 {
		body = body[:len(body)-1]
	}
	var out strings.Builder
	line, start := at.Line+1, 0
	for i := 0; i <= len(body); i++ {
		if i < len(body) && body[i] != '\n' {
			continue
		}
		piece := body[start:i]
		prefix := 0
		for prefix < len(piece) && prefix < len(margin) && piece[prefix] == margin[prefix] {
			prefix++
		}
		if prefix < len(margin) {
			blank := true
			for _, r := range piece[prefix:] {
				if !horizontal(r) {
					blank = false
					break
				}
			}
			if !blank {
				p := token.Pos{File: at.File, Line: line, Column: prefix + 1}
				return "", multilineError(p, 1, "multiline string line must start with the closing delimiter's indentation")
			}
			prefix = len(piece)
		}
		for _, r := range piece[prefix:] {
			out.WriteRune(r)
		}
		if i < len(body) {
			out.WriteByte('\n')
		}
		start = i + 1
		line++
	}
	return out.String(), nil
}

func multilineError(at token.Pos, width int, message string) error {
	end := at
	end.Column += width
	return &token.Diagnostic{At: at, Range: token.Between(at, end.Point()), Code: token.InvalidMultilineString, Message: message}
}
