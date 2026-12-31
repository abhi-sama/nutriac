package compiler

import "bytes"

const unpairedSurrogate = "JSON string has an unpaired surrogate escape near byte %d"

// surrogateScanner finds \uD800 to \uDFFF escapes that do not form a UTF-16
// pair. They name no character, and encoding/json silently replaces each one
// with U+FFFD. Input can arrive in chunks of any size. Other malformed JSON is
// left to the decoder.
type surrogateScanner struct {
	state int    // 0 plain, 1 after a backslash, 2 to 5 hex digits, -1 malformed
	unit  uint16 // current Unicode escape
	high  bool   // a high surrogate still needs its partner
}

// scan returns the index of the byte that proves a surrogate is unpaired, or -1.
// A malformed escape is left to encoding/json, including any later input.
func (s *surrogateScanner) scan(p []byte) int {
	if s.state < 0 {
		return -1
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch s.state {
		case 0:
			if c != '\\' {
				if s.high {
					return i
				}
				next := bytes.IndexByte(p[i:], '\\')
				if next < 0 {
					return -1
				}
				i += next
			}
			s.state = 1
		case 1:
			switch c {
			case 'u':
				s.state, s.unit = 2, 0
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				s.state = 0
				if s.high {
					return i
				}
			default:
				s.state = -1
				return -1
			}
		default:
			digit := c - '0'
			if digit > 9 {
				digit = (c | 0x20) - 'a'
				if digit > 5 {
					s.state = -1
					return -1
				}
				digit += 10
			}
			s.unit = s.unit<<4 | uint16(digit)
			if s.state < 5 {
				s.state++
				continue
			}
			s.state = 0
			low := s.unit >= 0xDC00 && s.unit <= 0xDFFF
			if low != s.high {
				return i
			}
			s.high = s.unit >= 0xD800 && s.unit < 0xDC00
		}
	}
	return -1
}

// ValidJSONSurrogates reports whether every surrogate escape in a valid JSON
// document is part of a pair.
func ValidJSONSurrogates(data []byte) bool {
	return new(surrogateScanner).scan(data) < 0
}
