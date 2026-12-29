package compiler

import "bytes"

const unpairedSurrogate = "JSON string has an unpaired surrogate escape near byte %d"

// surrogateScanner finds \uD800 to \uDFFF escapes that do not form a UTF-16
// pair. They name no character, and encoding/json silently replaces each one
// with U+FFFD. Input can arrive in chunks of any size. Other malformed JSON is
// left to the decoder.
type surrogateScanner struct {
	state int  // 0 in plain text, 1 after a backslash, 2 to 5 at each hex digit
	d     bool // the first hex digit is D
	high  bool // a high surrogate still needs its partner
}

// scan returns the index of the byte that shows a surrogate is unpaired, or -1.
func (s *surrogateScanner) scan(p []byte) int {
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
			s.state = 0
			if c == 'u' {
				s.state = 2
			} else if s.high {
				return i
			}
		case 2:
			s.d = c == 'd' || c == 'D'
			s.state = 3
		case 3:
			// D8 to DB start a high surrogate, DC to DF a low one.
			surrogate := s.d && c >= '8'
			low := surrogate && c|0x20 >= 'c'
			if low != s.high {
				return i
			}
			s.high = surrogate && !low
			s.state = 4
		case 4:
			s.state = 5
		default:
			s.state = 0
		}
	}
	return -1
}

// ValidJSONSurrogates reports whether every surrogate escape in a valid JSON
// document is part of a pair.
func ValidJSONSurrogates(data []byte) bool {
	return new(surrogateScanner).scan(data) < 0
}
